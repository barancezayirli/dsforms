package hosted

// What follows once whoever runs the service said yes to a deletion (asked_page.go): it goes the way of
// every deletion, and whoever had it is told why.

import (
	"context"
	"time"

	"github.com/barancezayirli/formward/internal/date"
	"github.com/barancezayirli/formward/internal/letter"
	"github.com/barancezayirli/formward/internal/sender"
	"github.com/barancezayirli/formward/internal/service"
)

// DeleteAsked carries out what a question asks for, once whoever runs the service has said yes to it on its page.
// read is the mark of the reason that they read. It returns once nobody finds what goes any more. The errors are
// those of service.DeleteAsked, and nothing is changed then.
func (b *Background) DeleteAsked(ctx context.Context, id, read string, by service.By) error {
	q, err := b.o.Main.Question(id)
	if err != nil {
		return err
	}
	var left []string // whose forms may still write to an account that goes
	if q.What == service.AskAccount {
		all, err := b.o.Main.MembershipsOf(q.About)
		if err != nil {
			return err
		}
		for _, one := range all {
			left = append(left, one.Organization)
		}
	} else {
		// As Delete does: it may have been cancelled, or begun to be paid again, a moment ago.
		shut, err := IsSuspended(b.o.Main, q.About)
		if err != nil {
			return err
		}
		if !shut {
			b.askNow(ctx, q.About)
		}
	}
	if err := b.o.Main.DeleteAsked(id, read, by); err != nil {
		return err
	}
	if q.What == service.AskAccount {
		b.Left(left)
	} else {
		b.o.Work.Go("", func() { b.finishDeletions(untilStop{context.Background(), b.o.Work}) })
	}
	b.tellDeletions()
	return nil
}

// tellDeletions sends the emails of deletions that are still to go, beside whoever asks: no mail server holds
// anything up. At most one such sending waits.
func (b *Background) tellDeletions() {
	if b.o.Accounts == nil {
		return
	}
	// A key of its own: the emails of suspensions wait under "", and those of limits under an organization.
	b.limitMail.Later(b.o.Work, "deletions", "\x00deletions", struct{}{}, func(take func() struct{}) {
		take()
		letters, err := b.o.Main.LettersOfDeletions()
		b.say("the emails of a deletion", "", err)
		for _, one := range letters {
			if b.o.Work.Stopped() {
				return
			}
			b.tellDeleted(one)
		}
	})
}

// tellDeleted sends one of them, unless it has gone: whoever read the list may have read it before another
// sent it, and a stop may have come before it was taken off.
func (b *Background) tellDeleted(one service.Letter) {
	e := b.o.Accounts.deletedLetter(one.Name, one.Reason, one.At)
	if b.onceInGaps(one.Mark(), func() bool {
		return b.send("the email of a deletion", one.Email, e, "person "+one.UserID)
	}) {
		b.say("the emails of a deletion", "", b.o.Main.LetterSent(one))
	}
}

// deletedLetter is planning/design/batch-10/email.service.deleted. name is that of the organization, "" where
// it was the account of whoever is written to.
func (a *Accounts) deletedLetter(name, why string, at time.Time) email {
	title, says := "Your account is deleted", "We deleted it on "+date.Day(at)+"."
	if name != "" {
		title = letter.Apart(letter.NameInASentence(name)) + " is deleted"
		says = "We deleted its forms, messages, waitlists and members on " + date.Day(at) + "."
	}
	e := written(title, title, says, "", "", "You did not ask for this? Answer this email.")
	e.Body, e.Quoted = []letter.Span{{Text: sender.Visible(why)}}, true
	return e
}
