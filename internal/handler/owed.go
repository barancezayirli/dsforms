package handler

import (
	"errors"
	"sync/atomic"
	"time"

	"github.com/barancezayirli/formward/internal/letter"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/underway"
)

// What goes out by itself and is counted: the notices of messages, which internal/steps
// sends, and the confirmations of sign-ups.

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

// owes says which of the two a form has still to be told of a message that is held: what
// giving it back would send. It is for the page to say so, and decides nothing that is sent.
func owes(n Notifier, wh WebhookSender, form store.Form, sub store.Submission) (email, chat bool) {
	return !sub.Notified && emails(n, form),
		(sub.ChatOwed || !sub.Notified && !sub.ChatTold) && chats(wh, form)
}

// Confirm sends the confirmation of a sign-up, in the words of its waitlist.
func Confirm(m ConfirmationMailer, wl store.Waitlist, email, name string, position int) error {
	subject, l := letter.ForWaitlist(wl.Name, wl.ConfirmSubject, wl.ConfirmBody,
		letter.Person{Name: name, Email: email, Position: position})
	return m.SendLetter(email, subject, l)
}
