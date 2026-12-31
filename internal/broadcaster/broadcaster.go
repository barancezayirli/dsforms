// Package broadcaster runs a background worker that drains pending broadcast
// deliveries, sending one email per recipient with throttling and retry. It is
// safe across restarts: pending deliveries left by a previous run are resumed.
// Idempotency is enforced by the store — NextPendingDeliveries returns only
// status='pending' rows, so deliveries already marked sent are never fetched again.
package broadcaster

import (
	"context"
	"errors"
	"fmt"
	"log"
	"sync"
	"time"

	"github.com/barancezayirli/formward/internal/letter"
	"github.com/barancezayirli/formward/internal/steps"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/underway"
)

// Store is the subset of *store.Store the worker needs.
type Store interface {
	NextPendingDeliveries(limit int) ([]store.Delivery, error)
	GetBroadcast(id string) (store.Broadcast, error)
	DeliveryRecipient(deliveryID string) (store.Recipient, error)
	LeaveKey(waitlistID, email string) (string, error)
	Postal() (string, error)
	StartDelivery(id string) (bool, error)
	ReturnDelivery(id string) error
	SettleDeliveries() error
	MarkDeliverySent(id string) error
	MarkDeliveryFailed(id, errMsg string, maxAttempts int, next time.Time) error
	DeliveryWaits(id string, until time.Time) error
	HasPendingDeliveries(broadcastID string) (bool, error)
	ListSendingBroadcasts() ([]string, error)
	MarkBroadcastDone(id string) error
}

// Compile-time check that the concrete store satisfies the Store interface.
var _ Store = (*store.Store)(nil)

// Mailer sends one email. Implemented by *mail.Mailer.
type Mailer interface {
	SendLetter(to, subject string, l letter.Letter) error
}

// waits are how long an email that was not taken for now waits before its next try, after the
// first that failed, the second, and every later one.
var waits = [...]time.Duration{time.Minute, 10 * time.Minute, 30 * time.Minute}

// mayHaveArrived is what the error of a send is when the email was handed over
// and never confirmed. Unconfirmed is the reason as a person reads it.
type mayHaveArrived interface {
	error
	Unconfirmed() string
}

// Worker drains the delivery queue. Exported configuration fields (Store,
// Mailer, BatchSize, MaxAttempts, Throttle, Idle) must be set before Start()
// and must not be mutated afterward (they are read by the worker goroutine
// without synchronization).
type Worker struct {
	Store       Store
	Mailer      Mailer
	Work        *underway.Work // counts each email, and ends the worker at a stop
	Site        string         // the service's own address, for the link to leave
	BatchSize   int            // deliveries pulled per pass
	MaxAttempts int            // attempts before a delivery is marked failed
	Throttle    time.Duration  // pause between individual sends
	Idle        time.Duration  // poll interval when the queue is empty
	Turns       *Turns         // shared with other workers; nil is on its own

	// Now is the clock by which an email that a mail server did not take for now waits for its
	// next try; nil is the time of day.
	Now func() time.Time

	// May says whether an email may go out now, and is asked right before each. Where it
	// may not, or that can't be said, the rest stay as they are, with no try counted. Nil
	// is always.
	May func() (bool, error)

	// Sent is told, after each email that May let through, whether it was handed over or may
	// have been: with false it surely was not sent. Nil is none.
	Sent func(handed bool)

	// Failed is told of an email that could not be handed over, but for one that a stop cut off,
	// once what became of it is noted. Nil is nobody.
	Failed func(to string, err error)

	// Organization is the name of whose waitlists these are, which stands in each email; one whose
	// name can't be read waits, with no try counted. Nil is an install, which has none.
	Organization func() (string, error)

	signal     chan struct{}
	signalOnce sync.Once
	startOnce  sync.Once
	// unwritten writes down the answer to the last email, when the data did not
	// take it, see keep. There is never more than one: a round ends at the first
	// that is not written, and none is sent before it is.
	unwritten func() error
	takeBack  func() bool // unwritten, from what a stop does
	sleepFn   func()      // overridable in tests; nil → time.Sleep(Throttle) when Throttle > 0, else no-op
}

func (w *Worker) sleep() {
	if w.sleepFn != nil {
		w.sleepFn()
		return
	}
	if w.Throttle > 0 {
		select {
		case <-time.After(w.Throttle):
		case <-w.Work.Stopping():
		}
	}
}

// ensureSignal lazily creates the wakeup channel exactly once, race-free.
func (w *Worker) ensureSignal() {
	w.signalOnce.Do(func() {
		w.signal = make(chan struct{}, 1)
	})
}

// RunOnce processes one batch of pending deliveries, then finalizes any
// broadcasts that have no pending deliveries left. Returns the number processed.
// When what became of one cannot be written down it ends with that error.
func (w *Worker) RunOnce() (int, error) {
	if answer := w.unwritten; answer != nil {
		// A stop that has begun writes it, and this round has nothing to do.
		if !w.takeBack() {
			return 0, nil
		}
		// Let go of first: a try that breaks is the last one, and costs this
		// answer alone. Settling then says that its email may have arrived.
		w.unwritten = nil
		if err := w.writeKept(answer); err != nil {
			return 0, err
		}
	}
	// Between two rounds no email is under way, and every answer that is known is
	// written, so a row that says so has none to come.
	if err := w.Store.SettleDeliveries(); err != nil {
		return 0, err
	}
	ds, err := w.Store.NextPendingDeliveries(w.BatchSize)
	if err != nil {
		return 0, err
	}

	bcache := map[string]store.Broadcast{}
	processed := 0
	for _, d := range ds {
		// Those that wait come last, so nothing from here on is due.
		if d.WaitsUntil.After(w.now()) {
			break
		}
		went, err := w.sendOne(d, bcache)
		if err != nil {
			return processed, fmt.Errorf("delivery %s: %w", d.ID, err)
		}
		if !went {
			break
		}
		processed++
	}

	w.finalize()
	return processed, nil
}

func (w *Worker) now() time.Time {
	if w.Now != nil {
		return w.Now()
	}
	return time.Now()
}

// sendOne sends one delivery and records what became of it. It says false when a
// stop has begun: then none is begun, and one that was cut off before it could
// have arrived stays as it was, with no try counted. The error is of a record
// that could not be written.
func (w *Worker) sendOne(d store.Delivery, bcache map[string]store.Broadcast) (_ bool, err error) {
	// Waited for before anything of this email is begun: a stop ends the wait, and
	// the email stays to be sent.
	turn := w.Turns
	if !turn.take(w.Work.Stopping()) {
		return false, nil
	}
	held := true
	give := func() {
		if held {
			held = false
			turn.give()
		}
	}
	defer give()
	done, ok := w.Work.Round("email")
	if !ok {
		return false, nil
	}
	defer done()
	b, ok := bcache[d.BroadcastID]
	if !ok {
		loaded, gerr := w.Store.GetBroadcast(d.BroadcastID)
		if gerr != nil {
			log.Printf("broadcaster: get broadcast %s: %v", d.BroadcastID, gerr)
			return true, w.Store.MarkDeliveryFailed(d.ID, "broadcast lookup failed", w.MaxAttempts, time.Time{})
		}
		bcache[d.BroadcastID] = loaded
		b = loaded
	}

	if w.Mailer == nil {
		return true, w.Store.MarkDeliveryFailed(d.ID, store.ReasonNoMailer, w.MaxAttempts, time.Time{})
	}

	// Each person reads their own name and place, under the waitlist's name.
	// Without it the email is not sent.
	to, rerr := w.Store.DeliveryRecipient(d.ID)
	// Its person was removed from the waitlist after this batch was read, and
	// the delivery went with them.
	if errors.Is(rerr, store.ErrNotFound) {
		return true, nil
	}
	if rerr != nil {
		log.Printf("broadcaster: recipient of %s: %v", d.ID, rerr)
		return true, w.Store.MarkDeliveryFailed(d.ID, "recipient lookup failed", w.MaxAttempts, time.Time{})
	}
	subject, mail := letter.ForWaitlist(to.Waitlist, b.Subject, b.Body,
		letter.Person{Name: to.Name, Email: d.Email, Position: to.Position})

	// Without its link the email is not sent, and is tried in a later round.
	key, kerr := w.Store.LeaveKey(b.WaitlistID, d.Email)
	if errors.Is(kerr, store.ErrNotFound) {
		// They left: what waits to go to them went with them, and what an older
		// version queued since is ended here.
		return true, w.Store.MarkDeliveryFailed(d.ID, "They are not on the list any more.", 1, time.Time{})
	}
	if kerr != nil {
		return false, kerr
	}
	mail.Leave = letter.LeaveAt(w.Site, b.WaitlistID, key)

	// Who writes and where people can write to them, as each is now. An email waits for both.
	if err := letter.Foot(w.Organization, w.Store.Postal)(&mail); err != nil {
		return false, err
	}

	// Asked last of all, right before it would go.
	if w.May != nil {
		if may, err := w.May(); err != nil || !may {
			return false, err
		}
	}

	sent := func(handed bool) {
		if w.Sent != nil {
			w.Sent(handed)
		}
	}

	// Written before the email is handed over, so that whatever ends the program
	// from here on, it is not sent twice. One that can't be written is not sent.
	started, err := w.Store.StartDelivery(d.ID)
	if err != nil || !started {
		sent(false)
		return true, err
	}

	// The send is guarded per delivery, not per batch. A panic here used to
	// escape RunOnce, and once the worker loop recovered it the loop saw
	// n = 0, err = nil — indistinguishable from an empty queue. So the
	// poisoned row was retried every Idle interval forever, its attempts
	// never incremented, its broadcast never finalized, and the operator's
	// progress page never resolved. Treating a panic as a failed send lets
	// it exhaust MaxAttempts and stop, which is what an erroring send
	// already did.
	sendErr := w.sendGuarded(d.ID, d.Email, subject, mail)
	give() // the others wait for the mail server, and for nothing of this one
	// The stop ended the send. Its error names the address, and is not logged.
	cut := errors.Is(sendErr, context.Canceled)
	// What became of it, kept until the data takes it: asked again, the mail
	// server would get the email twice.
	var answer func() error
	var lost mayHaveArrived
	switch {
	case errors.As(sendErr, &lost):
		// Never sent again: its one try was the last.
		if !cut {
			log.Printf("broadcaster: delivery %s: %s", d.ID, w.Work.Cleaned(sendErr))
		}
		why := lost.Unconfirmed()
		answer = func() error { return w.Store.MarkDeliveryFailed(d.ID, why, 1, time.Time{}) }
	case cut:
		answer = func() error { return w.Store.ReturnDelivery(d.ID) }
	case sendErr != nil:
		why := sendErr.Error()
		answer = func() error { return w.Store.MarkDeliveryFailed(d.ID, why, w.MaxAttempts, time.Time{}) }
		// What may be taken later waits before it is tried again: not a clear no, nor a send
		// that broke off.
		if !errors.Is(sendErr, errPanicked) && steps.Result(sendErr).Is == steps.Failed {
			until := w.now().Add(waits[min(d.Attempts, len(waits)-1)])
			count := answer
			answer = func() error {
				if err := w.Store.DeliveryWaits(d.ID, until); err != nil {
					return err
				}
				return count()
			}
		}
	default:
		answer = func() error { return w.Store.MarkDeliverySent(d.ID) }
	}
	if cut {
		// Counted as given up once what became of it is written.
		write := answer
		answer = func() error {
			err := write()
			if err == nil {
				w.Work.GiveUp("email")
			}
			return err
		}
	}
	// Told after the answer is noted: nothing that whoever is told does holds that up.
	handed := sendErr == nil || errors.As(sendErr, &lost) || errors.Is(sendErr, errPanicked)
	err = answer()
	sent(handed)
	if sendErr != nil && !cut && w.Failed != nil {
		w.Failed(d.Email, sendErr)
	}
	if err != nil {
		w.keep(answer)
		return true, err
	}
	if cut {
		return false, nil
	}
	w.sleep()
	return true, nil
}

// keep holds on to an answer that the data did not take. It is tried before the
// next round, or once more at a stop, whichever comes first. A stop that can't
// write it either counts the email as given up.
func (w *Worker) keep(answer func() error) {
	w.unwritten = answer
	w.takeBack = w.Work.AtStop("email", func() {
		if err := answer(); err != nil {
			log.Printf("broadcaster: at the stop: %v", err)
			w.Work.GiveUp("email")
		}
	})
}

// writeKept tries a kept answer again. Its email is under way while it does, so
// that a stop which begins now waits for it.
func (w *Worker) writeKept(answer func() error) error {
	done := w.Work.Begin("email")
	defer done()
	err := answer()
	if err != nil {
		w.keep(answer)
	}
	return err
}

// runOnceSafely is RunOnce with any escaping panic turned into an error.
//
// The distinction matters more than it looks. Recovering and leaving n = 0,
// err = nil is indistinguishable from "the queue is empty", so the loop takes
// the idle wait and retries the same poisoned batch forever without ever
// advancing its attempt count. Surfacing it as an error routes it to the
// sleep-and-log path, where a persistent failure at least stays visible.
func (w *Worker) runOnceSafely() (n int, err error) {
	panicked := true
	w.Work.Do("broadcaster: run", func() {
		n, err = w.RunOnce()
		panicked = false
	})
	if panicked {
		return 0, errors.New("panic in RunOnce")
	}
	return n, err
}

// errPanicked is a send that broke off: nobody knows how far it got.
var errPanicked = errors.New("panic")

// sendGuarded calls the mailer, converting a panic into an ordinary error so one
// malformed recipient costs that delivery rather than the batch or the process.
func (w *Worker) sendGuarded(id, to, subject string, l letter.Letter) (err error) {
	// Where the log has nobody's address, the delivery is named by its id.
	whom := to
	if w.Work.Hides() {
		whom = "delivery " + id
	}
	panicked := true
	w.Work.Do("broadcaster: send to "+whom, func() {
		err = w.Mailer.SendLetter(to, subject, l)
		panicked = false
	})
	if panicked {
		return fmt.Errorf("%w while sending to %s", errPanicked, to)
	}
	return err
}

// finalize marks any 'sending' broadcast with no remaining pending deliveries done.
func (w *Worker) finalize() {
	ids, err := w.Store.ListSendingBroadcasts()
	if err != nil {
		log.Printf("broadcaster: list sending broadcasts: %v", err)
		return
	}
	for _, id := range ids {
		pending, err := w.Store.HasPendingDeliveries(id)
		if err != nil {
			log.Printf("broadcaster: has pending %s: %v", id, err)
			continue
		}
		if !pending {
			if err := w.Store.MarkBroadcastDone(id); err != nil {
				log.Printf("broadcaster: mark done %s: %v", id, err)
			}
		}
	}
}

// Tries is after how many attempts a worker with this setting gives a delivery up.
func Tries(set int) int {
	if set <= 0 {
		return 4
	}
	return set
}

// Start launches the worker. It runs until a stop begins, waking on Notify() or
// every Idle interval to check for new work. Calling Start() more than once is a
// no-op; only one worker is ever launched.
func (w *Worker) Start() {
	w.startOnce.Do(func() {
		if w.BatchSize <= 0 {
			w.BatchSize = 50
		}
		w.MaxAttempts = Tries(w.MaxAttempts)
		if w.Idle <= 0 {
			w.Idle = 5 * time.Second
		}
		w.ensureSignal()
		// A round is counted under no name: a stop waits for it, and its emails
		// are counted by themselves.
		w.Work.Whenever("", w.Idle, w.signal, func() {
			for !w.Work.Stopped() {
				n, err := w.runOnceSafely()
				if err != nil {
					log.Printf("broadcaster: run error: %v", err)
				}
				if err != nil || n == 0 {
					return
				}
			}
		})
	})
}

// Notify signals the worker that new deliveries may be available (non-blocking).
func (w *Worker) Notify() {
	w.ensureSignal()
	select {
	case w.signal <- struct{}{}:
	default:
	}
}
