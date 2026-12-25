package hosted

import (
	"context"
	"errors"
	"fmt"
	"log"
	"maps"
	"slices"

	"github.com/barancezayirli/formward/internal/handler"
	"github.com/barancezayirli/formward/internal/letter"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/store"
)

// Whether an organization may send an email now is decided here alone, right before each
// (PAY-R17): a plan can have no emails, and the others a number for each month, of which one
// is counted before it is handed to the mail server. Notices to a chat and the emails of the
// service itself are not asked about.

// mayMail is how many emails a month the organization has. The error is handler.ErrLeftOut
// where it has none, and handler.ErrHeldBack where that can't be read, which the log says once.
func (b *Background) mayMail(organization string) (emails int, err error) {
	may, err := b.o.Main.InForce(organization)
	// Said once, until it can be read again: whoever sends asks before each email.
	b.say("may an email go out", organization, err)
	switch {
	case err != nil:
		return 0, handler.ErrHeldBack
	case may.Emails == 0:
		return 0, handler.ErrLeftOut
	}
	return may.Emails, nil
}

// oneEmail counts one email of a month that has so many, right before it is handed over:
// handler.ErrLeftOut where none is left, and handler.ErrHeldBack where that can't be said or
// noted. went is told what became of it, with false for one that surely was not sent, which
// is given back. One that leaves few, or none, has the owners told, beside all else: whoever
// calls went has noted what became of the email, or does so right after.
func (b *Background) oneEmail(organization string, emails int) (went func(handed bool), err error) {
	// A count waits where the main database is busy, and whoever sends is held open for it.
	// So few wait at once: the rest stay owed, and are told when a place is free.
	if !b.counting.Try() {
		return nil, errNoPlace
	}
	defer b.counting.Give()
	of, ok, err := b.o.Main.TakeEmail(organization)
	back := func() {
		if err := b.o.Main.GiveEmailBack(of); err != nil {
			log.Printf("organization %s: an email that was not sent stays counted: %v", organization, err)
		}
	}
	// Asked before it goes, with this one counted: after it nothing is asked but where the
	// owners are to be told.
	var used int
	if err == nil && ok {
		if used, err = b.o.Main.EmailsUsed(organization); err != nil {
			back()
		}
	}
	b.say("the count of emails", organization, err)
	switch {
	case err != nil:
		return nil, handler.ErrHeldBack
	case !ok:
		return nil, handler.ErrLeftOut
	}
	few := plan.Room{Of: emails, Used: used}.Near()
	return func(handed bool) {
		switch {
		case !handed:
			back()
		case few:
			b.o.Work.Go("", func() { b.lookAtEmails(organization) })
		}
	}, nil
}

// errNoPlace is that of an email that found no place to be counted.
var errNoPlace = fmt.Errorf("no place to be counted: %w", handler.ErrHeldBack)

// count is oneEmail for a message or a sign-up. One that finds no place to be counted says,
// once it is noted as owed, that it is to be told of again: no other look would, before the
// night. after is told what became
// of the email; one that is given back is given back beside all else, so that noting it waits
// for nothing.
func (p planned) count(emails int) (after func(err error) (handed bool), err error) {
	went, err := p.b.oneEmail(p.organization, emails)
	if errors.Is(err, errNoPlace) {
		return nil, &handler.HeldBackFor{Err: err, Owed: p.noted}
	}
	if err != nil {
		return nil, err
	}
	return func(sent error) bool {
		if sent == nil || handler.Unsure(sent) {
			went(true)
			return true
		}
		p.b.o.Work.Go("", func() { went(false) })
		return false
	}, nil
}

// tellCounted tells one email of an organization once a place to count is free: until then
// nothing is open for it. It is kept in memory alone: after a stop the data has it as owed.
func (b *Background) tellCounted(id string, one handler.Waiting) {
	b.mu.Lock()
	// Beyond so many, one is left for the next change or night.
	if of := b.uncounted[id]; len(of) < b.o.Uncounted {
		if of == nil {
			of = map[handler.Waiting]bool{}
			b.uncounted[id] = of
		}
		of[one] = true
	}
	b.mu.Unlock()
	b.countLater.Later(b.o.Work, "", id, struct{}{}, func(take func() struct{}) {
		if !b.counting.Take(b.o.Work.Stopping()) {
			return
		}
		b.counting.Give()
		take()
		b.mu.Lock()
		waiting := slices.Collect(maps.Keys(b.uncounted[id]))
		delete(b.uncounted, id)
		b.mu.Unlock()
		b.say("emails that waited to be counted", id, b.tellWaiting(untilStop{context.Background(), b.o.Work}, id, waiting, new(handler.Count)))
	})
}

// usualUncounted bounds what is kept of one organization while the main database is busy.
const usualUncounted = 1000

// Mail sends the emails of an organization by m, for its pages and for what goes on when
// nobody asks. It gives nil for nil.
func (b *Background) Mail(organization string, m Emails) Outbox {
	if m == nil {
		return nil
	}
	return planned{m, b, organization, func(one handler.Waiting) { b.tellCounted(organization, one) }}
}

// welcomesToOne is how many confirmations of sign-ups and links that ask for a yes one address
// gets in a day, of all organizations together: somebody else typed the address. welcomesOfOne is how many of
// them are one organization's at most, so that the others can still thank whoever signs up.
const welcomesToOne, welcomesOfOne = 10, 3

type planned struct {
	emails       Emails
	b            *Background
	organization string
	// noted is called once an email that found no place to be counted is noted as owed: not
	// before, or whoever looks then finds nothing.
	noted func(handler.Waiting)
}

func (p planned) SendNotification(form store.Form, sub store.Submission) error {
	emails, err := p.b.mayMail(p.organization)
	if err != nil {
		return err
	}
	outside, err := p.b.mayGet(p.organization, form.EmailTo, sub.CreatedAt)
	if err != nil {
		return err
	}
	send := func() error { return p.emails.SendNotification(form, sub) }
	if outside {
		organization, err := p.b.o.Main.Organization(p.organization)
		p.b.say("the name for an email of a message", p.organization, err)
		if err != nil {
			return handler.ErrHeldBack
		}
		send = func() error { return p.emails.SendNotificationOutside(form, sub, quoted(organization.Name)) }
	}
	after, err := p.count(emails)
	if err != nil {
		return err
	}
	err = send()
	after(err)
	return err
}

// SendLetter sends the confirmation of a sign-up. One address gets so many in a day, and
// beyond that none, also not later. One that was surely not handed over is not counted, by
// the day or by the month.
func (p planned) SendLetter(to, subject string, l letter.Letter) error {
	emails, err := p.b.mayMail(p.organization)
	if err != nil {
		return err
	}
	back, ok := p.b.oneOfTheDay(p.organization, to)
	if !ok {
		return handler.ErrLeftOut
	}
	after, err := p.count(emails)
	if err != nil {
		back()
		return err
	}
	err = p.emails.SendLetter(to, subject, l)
	if !after(err) {
		back()
	}
	return err
}

// oneOfTheDay takes one of the emails of the day that an address somebody typed gets from an
// organization, a confirmation of a sign-up and a link that asks for its yes alike. back
// gives it back, for one that was surely not handed over.
func (b *Background) oneOfTheDay(organization, to string) (back func(), ok bool) {
	// The one of the organization first: what it refuses uses up nothing of the other.
	whose := countedAs(to)
	ofOne, ok := b.welcomesOfOne.Try(whose + " " + organization)
	if !ok {
		return nil, false
	}
	ofAll, ok := b.welcomes.Try(whose)
	if !ok {
		ofOne()
		log.Printf("an address has its emails of the day: organization %s sends it none", organization)
		return nil, false
	}
	return func() { ofOne(); ofAll() }, true
}
