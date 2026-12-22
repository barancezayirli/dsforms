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
	"github.com/barancezayirli/formward/internal/safe"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/underway"
)

// Store is the subset of *store.Store the worker needs.
type Store interface {
	NextPendingDeliveries(limit int) ([]store.Delivery, error)
	GetBroadcast(id string) (store.Broadcast, error)
	DeliveryRecipient(deliveryID string) (store.Recipient, error)
	StartDelivery(id string) (bool, error)
	ReturnDelivery(id string) error
	SettleDeliveries() error
	MarkDeliverySent(id string) error
	MarkDeliveryFailed(id, errMsg string, maxAttempts int) error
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
	BatchSize   int            // deliveries pulled per pass
	MaxAttempts int            // attempts before a delivery is marked failed
	Throttle    time.Duration  // pause between individual sends
	Idle        time.Duration  // poll interval when the queue is empty

	signal     chan struct{}
	signalOnce sync.Once
	startOnce  sync.Once
	sleepFn    func() // overridable in tests; nil → time.Sleep(Throttle) when Throttle > 0, else no-op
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
	// Between two rounds no email is under way, so a row that says so has no
	// answer to come.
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

// sendOne sends one delivery and records what became of it. It says false when a
// stop has begun: then none is begun, and one that was cut off before it could
// have arrived stays as it was, with no try counted. The error is of a record
// that could not be written.
func (w *Worker) sendOne(d store.Delivery, bcache map[string]store.Broadcast) (bool, error) {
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
			return true, w.Store.MarkDeliveryFailed(d.ID, "broadcast lookup failed", w.MaxAttempts)
		}
		bcache[d.BroadcastID] = loaded
		b = loaded
	}

	if w.Mailer == nil {
		return true, w.Store.MarkDeliveryFailed(d.ID, store.ReasonNoMailer, w.MaxAttempts)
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
		return true, w.Store.MarkDeliveryFailed(d.ID, "recipient lookup failed", w.MaxAttempts)
	}
	subject, mail := letter.ForWaitlist(to.Waitlist, b.Subject, b.Body,
		letter.Person{Name: to.Name, Email: d.Email, Position: to.Position})

	// Written before the email is handed over, so that whatever ends the program
	// from here on, it is not sent twice. One that can't be written is not sent.
	started, err := w.Store.StartDelivery(d.ID)
	if err != nil || !started {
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
	sendErr := w.sendGuarded(d.Email, subject, mail)
	// The stop ended the send. Its error names the address, and is not logged.
	cut := errors.Is(sendErr, context.Canceled)
	var lost mayHaveArrived
	switch {
	case errors.As(sendErr, &lost):
		// Never sent again: its one try was the last.
		if !cut {
			log.Printf("broadcaster: delivery %s: %v", d.ID, sendErr)
		}
		err = w.Store.MarkDeliveryFailed(d.ID, lost.Unconfirmed(), 1)
	case cut:
		err = w.Store.ReturnDelivery(d.ID)
	case sendErr != nil:
		err = w.Store.MarkDeliveryFailed(d.ID, sendErr.Error(), w.MaxAttempts)
	default:
		err = w.recordSent(d.ID)
	}
	if err != nil {
		return true, err
	}
	if cut {
		w.Work.GiveUp("email")
		return false, nil
	}
	w.sleep()
	return true, nil
}

// recordSent writes down that an email went out.
func (w *Worker) recordSent(id string) error {
	err := w.Store.MarkDeliverySent(id)
	if err == nil {
		return nil
	}
	// The mail went out and we cannot record it. Logging and moving on would
	// leave the row as it is with its attempts untouched.
	//
	// So it is counted as an attempt. That is deliberately the safer lie:
	// the row ends up labelled failed when the mail actually arrived,
	// while the alternative is unbounded duplicates to a real recipient.
	// The error text carries the truth for whoever reads the row, and
	// MaxAttempts caps the duplicates at a handful instead of forever.
	log.Printf("broadcaster: delivery %s was SENT but could not be recorded: %v", id, err)
	recordErr := fmt.Sprintf("%s (%v) — this address may receive the broadcast more than once",
		store.ReasonSentUnsaved, err)
	// When that can't be written either, the row stays under way, and is given up
	// once the data takes writes again.
	return w.Store.MarkDeliveryFailed(id, recordErr, w.MaxAttempts)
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
	safe.Do("broadcaster: run", func() {
		n, err = w.RunOnce()
		panicked = false
	})
	if panicked {
		return 0, errors.New("panic in RunOnce")
	}
	return n, err
}

// sendGuarded calls the mailer, converting a panic into an ordinary error so one
// malformed recipient costs that delivery rather than the batch or the process.
func (w *Worker) sendGuarded(to, subject string, l letter.Letter) (err error) {
	panicked := true
	safe.Do("broadcaster: send to "+to, func() {
		err = w.Mailer.SendLetter(to, subject, l)
		panicked = false
	})
	if panicked {
		return fmt.Errorf("panic while sending to %s", to)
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
		return 3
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
