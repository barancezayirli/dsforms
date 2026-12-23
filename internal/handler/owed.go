package handler

import (
	"errors"
	"log"
	"sync/atomic"

	"github.com/barancezayirli/formward/internal/letter"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/underway"
)

// What a message that was given back or let in is still to be told of, and the noting of
// it. Whoever gives one back and the hosted service's night both send from here.

// Notes is what the data keeps of what was told of a message.
type Notes interface {
	MarkNotified(id string) error
	MarkChatTold(id string) error
	SendFailed(id string) (givenUp int, err error)
}

// Count is what became of notices, for whoever wants to say it. A nil one counts nothing.
// Sends that run beside each other may share one.
type Count struct{ Sent, Unsure, Failed, GivenUp atomic.Int64 }

// Note counts one that was handed over: err is what the send said. It says whether the
// notice is done with, and so is not to be sent again: it arrived, or it may have, which
// nobody can find out.
func (c *Count) Note(err error) (done bool) {
	var unsure interface{ Unconfirmed() string }
	of := func(c *Count) *atomic.Int64 {
		switch {
		case err == nil:
			return &c.Sent
		case errors.As(err, &unsure):
			return &c.Unsure
		}
		return &c.Failed
	}
	if c != nil {
		of(c).Add(1)
	}
	return err == nil || errors.As(err, &unsure)
}

// GaveUp counts ways of sending that are tried no more.
func (c *Count) GaveUp(n int) {
	if c != nil {
		c.GivenUp.Add(int64(n))
	}
}

// owes says which of the two a form has still to be told of a message: of one that is held,
// what giving it back would send.
func owes(n Notifier, wh WebhookSender, form store.Form, sub store.Submission) (email, chat bool) {
	return !sub.Notified && emails(n, form),
		(sub.ChatOwed || !sub.Notified && !sub.ChatTold) && chats(wh, form)
}

// Owed is what goes out about a message that is in the inbox again, or at last: what it
// still has to be told of, each way noted by itself once it went, so that neither goes
// twice. Where one failed, the message is noted to have failed once. With no ctx nothing
// of a send is logged: an error of a mail server has the address in it.
func Owed(work *underway.Work, ctx string, n Notifier, wh WebhookSender, form store.Form, sub store.Submission, notes Notes, count *Count) []Outbound {
	email, chat := owes(n, wh, form, sub)
	if !email {
		n = nil
	}
	if !chat {
		wh = nil
	}
	var left atomic.Int32
	var failed atomic.Bool
	out := deliveries(work, ctx, n, wh, form, sub, func(kind string, err error) {
		// One that a stop cut off is neither sent nor failed.
		if !cutOff(err) {
			if count.Note(err) {
				mark := notes.MarkNotified
				if kind == webhookKind {
					mark = notes.MarkChatTold
				}
				if err := mark(sub.ID); err != nil {
					log.Printf("note what was told of submission %s: %v", sub.ID, err)
				}
			} else {
				failed.Store(true)
			}
		}
		if left.Add(-1) == 0 && failed.Load() {
			givenUp, err := notes.SendFailed(sub.ID)
			if err != nil {
				log.Printf("note what failed of submission %s: %v", sub.ID, err)
			}
			count.GaveUp(givenUp)
		}
	})
	left.Store(int32(len(out)))
	return out
}

// LeaveOut notes what a message was still to be told and will not be: the form has no
// address for it by now, or there is nothing to send with. So it is not sent later.
func LeaveOut(n Notifier, wh WebhookSender, form store.Form, sub store.Submission, notes Notes) error {
	email, chat := owes(n, wh, form, sub)
	if !sub.Notified && !email {
		if err := notes.MarkNotified(sub.ID); err != nil {
			return err
		}
	}
	if sub.ChatOwed && !chat {
		return notes.MarkChatTold(sub.ID)
	}
	return nil
}

// Confirm sends the confirmation of a sign-up, in the words of its waitlist.
func Confirm(m ConfirmationMailer, wl store.Waitlist, email, name string, position int) error {
	subject, l := letter.ForWaitlist(wl.Name, wl.ConfirmSubject, wl.ConfirmBody,
		letter.Person{Name: name, Email: email, Position: position})
	return m.SendLetter(email, subject, l)
}
