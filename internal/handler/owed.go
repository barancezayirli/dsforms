package handler

import (
	"errors"
	"fmt"
	"log"
	"sync/atomic"
	"time"

	"github.com/barancezayirli/formward/internal/letter"
	"github.com/barancezayirli/formward/internal/safe"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/underway"
)

// What a message that was given back or let in is still to be told of, and the telling of
// it. Whoever gives one back and the hosted service's night both send from here, and may
// do so at one moment: each way of each message is claimed right before it is handed over,
// and the claim alone decides whether it is still owed.

// Notes is what the data keeps of what was told of a message.
type Notes interface {
	ClaimMessage(id string, way store.Way, now time.Time, tried int) (store.Submission, bool, error)
	Unclaim(id string, way store.Way) error
	MarkNotified(id string) error
	MarkChatTold(id string) error
	SendFailed(id string, way store.Way) (givenUp int, err error)
}

// Count is what became of notices, for whoever wants to say it. A nil one counts nothing.
// Sends that run beside each other may share one.
type Count struct{ Sent, Unsure, Failed, GivenUp atomic.Int64 }

// Note counts one that was handed over: err is what the send said. It says whether the
// notice is done with, and so is not to be sent again: it arrived, or it may have, which
// nobody can find out.
func (c *Count) Note(err error) (done bool) {
	done = err == nil || Unsure(err)
	if c != nil {
		switch {
		case err == nil:
			c.Sent.Add(1)
		case done:
			c.Unsure.Add(1)
		default:
			c.Failed.Add(1)
		}
	}
	return done
}

// Unsure says that what a send answered leaves open whether it arrived.
func Unsure(err error) bool {
	var unsure interface{ Unconfirmed() string }
	return errors.As(err, &unsure)
}

// What a sender answers that was given nothing to hand over: it is decided in one place
// whether an email may go out (hosted.Background.Mail).
var (
	// ErrLeftOut: there is no such email here, and none is sent later.
	ErrLeftOut = errors.New("no such email is sent")
	// ErrHeldBack: whether it may go out can't be said, so it stays owed.
	ErrHeldBack = errors.New("whether it may be sent can't be said")
)

// Waiting is one email that was held back: that of a message, or the confirmation of a
// sign-up. Tried is how often it may have failed for whoever asked for it to still send it.
type Waiting struct {
	Entry bool // a sign-up, else a message
	ID    string
	Tried int
	Came  time.Time // when the message or the sign-up came in
}

// HeldBackFor is ErrHeldBack of a sender that says when it can be asked again: Owed is called
// once it is noted that the email is owed, and not before, or whoever looks then finds nothing.
type HeldBackFor struct {
	Err  error
	Owed func(Waiting)
}

func (h *HeldBackFor) Error() string { return h.Err.Error() }

func (h *HeldBackFor) Unwrap() []error { return []error{h.Err, ErrHeldBack} }

// HeldBack notes with owe that the email stays owed, and then tells whoever held it back
// which it is. err is what the send said: after any other, owe is all that is done.
func HeldBack(err error, one Waiting, owe func() error) error {
	noted := owe()
	var until *HeldBackFor
	if errors.As(err, &until) {
		until.Owed(one)
	}
	return noted
}

// Answered notes what became of a notice that was claimed and handed over: err is what the
// send said. unclaim gives the claim back with no try counted, sent notes that the notice
// is owed no more, and failed counts a try and says how many ways it gave up.
func Answered(work *underway.Work, kind string, count *Count, err error, unclaim, sent func() error, failed func() (int, error)) error {
	switch {
	case errors.Is(err, ErrLeftOut):
		return sent()
	case errors.Is(err, ErrHeldBack):
		return unclaim()
	// One that a stop cut off is neither sent nor failed; but one that may have
	// arrived is not sent again, whatever ended it.
	case cutOff(err) && !Unsure(err):
		defer work.GiveUp(kind)
		return unclaim()
	case count.Note(err):
		return sent()
	}
	givenUp, err := failed()
	count.GaveUp(givenUp)
	return err
}

// GaveUp counts ways of sending that are tried no more.
func (c *Count) GaveUp(n int) {
	if c != nil {
		c.GivenUp.Add(int64(n))
	}
}

// Telling is whoever sends what messages are still to be told of.
type Telling struct {
	Work     *underway.Work
	Log      string // begins the log line of a send that fails; "" writes none
	Notifier Notifier
	Webhook  WebhookSender
	Notes    Notes
	Count    *Count
	now      func() time.Time // the clock that claims go by: NewTelling takes it

	// Hosted says that a night sends again what failed: an attempt is counted, a way
	// that nobody can be told by is not told later, and of a panic the log has the type
	// alone.
	Hosted bool
	Tries  int // what failed more often than this is left

	// Trouble is told what the data could not do. Nil writes it to the log.
	Trouble func(error)
}

// NewTelling is t, with the clock that its claims go by. It is the one way to make a
// Telling that can send, so that none goes by another clock than the night that sends again.
func NewTelling(now func() time.Time, t Telling) Telling {
	t.now = now
	return t
}

// way is one of the ways in which a message is told of.
type way struct {
	of           store.Way
	kind, called string
	wanted       bool // the form says where, and there is something to send with
	send         func(store.Form, store.Submission) error
}

// ways are the email and the webhook of a form. They are separate promises to the
// operator, sent apart, so that a slow or dead server of one costs the other nothing.
func ways(n Notifier, wh WebhookSender, form store.Form) []way {
	email := way{of: store.ByEmail, kind: emailKind, called: "email", wanted: emails(n, form)}
	chat := way{of: store.ByChat, kind: webhookKind, called: "webhook", wanted: chats(wh, form)}
	if email.wanted {
		email.send = n.SendNotification
	}
	if chat.wanted {
		chat.send = wh.Send
	}
	return []way{email, chat}
}

// owes says which of the two a form has still to be told of a message that is held: what
// giving it back would send. It is for the page to say so, and decides nothing that is sent.
func owes(n Notifier, wh WebhookSender, form store.Form, sub store.Submission) (email, chat bool) {
	return !sub.Notified && emails(n, form),
		(sub.ChatOwed || !sub.Notified && !sub.ChatTold) && chats(wh, form)
}

// Owed is what goes out about a message that is in the inbox again, or at last: a send for
// each way that it has still to be told by. Each hands over only what it can claim, so what
// is read of sub here does no more than leave out what can't be claimed. Where a night sends
// again, a way that nobody is there to be told by is noted as told right here.
func (t Telling) Owed(form store.Form, sub store.Submission) (out []Outbound) {
	for _, w := range ways(t.Notifier, t.Webhook, form) {
		switch {
		case w.of == store.ByEmail && sub.Notified, w.of == store.ByChat && !sub.ChatOwed:
		case w.wanted:
			out = append(out, Outbound{w.kind, func() { t.send(w, form, sub.ID) }})
		case t.Hosted:
			if _, mine := t.claim(w, sub.ID); mine {
				t.told(w, sub.ID)
			}
		}
	}
	return out
}

func (t Telling) claim(w way, id string) (sub store.Submission, mine bool) {
	sub, mine, err := t.Notes.ClaimMessage(id, w.of, t.now(), t.Tries)
	if err != nil {
		t.trouble(fmt.Errorf("claim the %s of submission %s: %w", w.called, id, err))
	}
	return sub, mine
}

// told notes that a way of a message is owed no more.
func (t Telling) told(w way, id string) {
	mark := t.Notes.MarkNotified
	if w.of == store.ByChat {
		mark = t.Notes.MarkChatTold
	}
	t.trouble(mark(id))
}

// send claims one way of one message, hands it over and notes what became of it.
func (t Telling) send(w way, form store.Form, id string) {
	sub, mine := t.claim(w, id)
	if !mine {
		return
	}
	err := safe.Error(func() error { return w.send(form, sub) })
	var broke *safe.Panic
	switch {
	case errors.As(err, &broke):
		log.Printf("panic in the %s of submission %s: %s\n%s", w.called, id, broke.Words(t.Hosted), broke.Stack)
	case err != nil && !cutOff(err) && !notGiven(err) && t.Log != "":
		log.Printf("%s: %s failed for submission %s: %s", t.Log, w.called, id, t.Work.Cleaned(err))
	}
	unclaim := func() error {
		return HeldBack(err, Waiting{ID: id, Tried: t.Tries, Came: sub.CreatedAt}, func() error { return t.Notes.Unclaim(id, w.of) })
	}
	t.trouble(Answered(t.Work, w.kind, t.Count, err, unclaim,
		func() error { t.told(w, id); return nil },
		func() (int, error) {
			if t.Hosted {
				return t.Notes.SendFailed(id, w.of)
			}
			return 0, unclaim() // an install tries as often as it is asked
		}))
}

// notGiven says that nothing was handed over, because of the plan.
func notGiven(err error) bool { return errors.Is(err, ErrLeftOut) || errors.Is(err, ErrHeldBack) }

func (t Telling) trouble(err error) {
	switch {
	case err == nil:
	case t.Trouble != nil:
		t.Trouble(err)
	default:
		log.Printf("note what was told: %v", err)
	}
}

// Confirm sends the confirmation of a sign-up, in the words of its waitlist.
func Confirm(m ConfirmationMailer, wl store.Waitlist, email, name string, position int) error {
	subject, l := letter.ForWaitlist(wl.Name, wl.ConfirmSubject, wl.ConfirmBody,
		letter.Person{Name: name, Email: email, Position: position})
	return m.SendLetter(email, subject, l)
}
