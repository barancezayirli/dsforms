package hosted

import (
	"context"
	"errors"
	"fmt"
	"log"
	"maps"
	"slices"
	"strings"

	"github.com/barancezayirli/formward/internal/handler"
	"github.com/barancezayirli/formward/internal/letter"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/sender"
	"github.com/barancezayirli/formward/internal/service"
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
		return 0, handler.LeftOut{Reason: store.WhyPlan, Said: "The plan has no emails"}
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
		return nil, handler.LeftOut{Reason: store.WhyUsedUp, Said: "The emails of the month are used up"}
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
// night. after is told what became of the email; one that is given back is given back beside all
// else, so that noting it waits for nothing.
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

// unsent is what is held in memory of the emails of one organization that found no place to be
// counted, under Background.mu.
type unsent struct {
	kept    map[handler.Waiting]int // noted, for a look that waits for a place; each with when, among these
	telling int                     // those that a look has in hand
	more    bool                    // there were more than are held: all of it is to be looked at
}

func (b *Background) unsentOf(id string) *unsent {
	of := b.uncounted[id]
	if of == nil {
		of = &unsent{kept: map[handler.Waiting]int{}}
		b.uncounted[id] = of
	}
	return of
}

// full says that no more emails of the organization are held in memory: those in hand count as
// those that are kept do.
func (b *Background) full(of *unsent) bool { return len(of.kept)+of.telling >= b.o.Uncounted }

func (b *Background) forgetWhereNone(id string, of *unsent) {
	if len(of.kept) == 0 && of.telling == 0 && !of.more {
		delete(b.uncounted, id)
	}
}

// hand has a look hold one more email, which it gives up with done. Where no more are held it
// says no, and the organization is looked at in full later.
func (b *Background) hand(id string) bool {
	b.mu.Lock()
	of := b.unsentOf(id)
	held := !b.full(of)
	if held {
		of.telling++
	} else {
		of.more = true
	}
	b.mu.Unlock()
	if !held {
		b.tellLater(id)
	}
	return held
}

func (b *Background) done(id string, emails int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	of := b.unsentOf(id)
	of.telling -= emails
	b.forgetWhereNone(id, of)
}

// tellCounted tells one email of an organization once a place to count is free: until then
// nothing is open for it. It is kept in memory alone: after a stop the data has it as owed.
// Beyond so many only a mark is kept, and the whole organization is looked at for what never
// failed. One that did, in an earlier night, as after "Not spam", may then wait for the night.
func (b *Background) tellCounted(id string, one handler.Waiting) {
	b.mu.Lock()
	of := b.unsentOf(id)
	switch _, held := of.kept[one]; {
	case held:
	case b.full(of):
		of.more = true
	default:
		of.kept[one] = len(of.kept)
	}
	b.mu.Unlock()
	b.tellLater(id)
}

// tellLater has one look for the organization wait for a place, where none does.
func (b *Background) tellLater(id string) {
	b.countLater.Later(b.o.Work, "", id, struct{}{}, func(take func() struct{}) {
		if !b.counting.Take(b.o.Work.Stopping()) {
			return
		}
		b.counting.Give()
		take()
		b.mu.Lock()
		of := b.unsentOf(id)
		// As they were noted: that is the order of those that came in within one second.
		waiting := slices.SortedFunc(maps.Keys(of.kept), func(x, y handler.Waiting) int { return of.kept[x] - of.kept[y] })
		more := of.more
		of.telling += len(waiting)
		clear(of.kept)
		of.more = false
		b.forgetWhereNone(id, of)
		b.mu.Unlock()
		ctx, count := untilStop{context.Background(), b.o.Work}, new(handler.Count)
		err := b.tellWaiting(ctx, id, waiting, count)
		if more {
			err = errors.Join(err, b.tell(ctx, id, 0, count))
		}
		b.say("emails that waited to be counted", id, err)
	})
}

// usualUncounted bounds what is held in memory of one organization while the main database is busy.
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

// withContext is what of the Emails of the program ends a send with a context.
type withContext interface {
	Sending(ctx context.Context) func(store.Form, store.Submission) error
	SendingOutside(ctx context.Context) func(store.Form, store.Submission, string, string) error
}

// SendLetter ends with ctx where the program's sender can end a letter (handler.LetterEnder).
func (e endsWith) SendLetter(to, subject string, l letter.Letter) error {
	if ends, can := e.Emails.(handler.LetterEnder); can {
		return ends.SendingLetter(e.ctx)(to, subject, l)
	}
	return e.Emails.SendLetter(to, subject, l)
}

// Within is p for one send of a message, which the end of ctx ends where the sender of the
// program can be ended (handler.ContextNotifier).
func (p planned) Within(ctx context.Context) handler.Notifier {
	if ends, can := p.emails.(withContext); can {
		p.emails = endsWith{p.emails, ends, ctx} // of this send alone: p is a copy
	}
	return p
}

// endsWith is the Emails of the program whose sends of a message end with ctx.
type endsWith struct {
	Emails
	ends withContext
	ctx  context.Context
}

func (e endsWith) SendNotification(form store.Form, sub store.Submission) error {
	return e.ends.Sending(e.ctx)(form, sub)
}

func (e endsWith) SendNotificationOutside(form store.Form, sub store.Submission, organization, ends string) error {
	return e.ends.SendingOutside(e.ctx)(form, sub, organization, ends)
}

func (p planned) SendNotification(form store.Form, sub store.Submission) error {
	emails, err := p.b.mayMail(p.organization)
	if err != nil {
		return err
	}
	outside, err := p.b.mayGet(p.organization, form.EmailTo, sub.CreatedAt, "may an address get the messages")
	if err != nil {
		return err
	}
	send := func() error { return p.emails.SendNotification(form, sub) }
	if outside != "" {
		organization, err := p.b.o.Main.Organization(p.organization)
		p.b.say("the name for an email of a message", p.organization, err)
		if err != nil {
			return handler.ErrHeldBack
		}
		// Without its link none goes, so the key is made first.
		key, err := p.b.o.Main.NoticeEndKey(p.organization, outside)
		p.b.say("the link that ends the emails of an address", p.organization, err)
		if err != nil {
			return handler.ErrHeldBack
		}
		ends := strings.TrimRight(p.b.o.Site, "/") + noticeEndPath + key
		send = func() error { return p.emails.SendNotificationOutside(form, sub, quoted(organization.Name), ends) }
	}
	after, err := p.count(emails)
	if err != nil {
		return err
	}
	// Counting waits its turn to write, and meanwhile a no may have been answered, or a member
	// taken out: what an address may get is read last, and what was counted is given back.
	if _, err := p.b.mayGet(p.organization, form.EmailTo, sub.CreatedAt, "may an address still get the messages"); err != nil {
		after(err)
		return err
	}
	err = send()
	after(err)
	return err
}

// MayGive says whether the plan has the freebie, and whose name its email is of.
func (p planned) MayGive() (brand string, err error) {
	may, err := p.b.o.Main.InForce(p.organization)
	var organization service.Organization
	if err == nil {
		organization, err = p.b.o.Main.Organization(p.organization)
	}
	p.b.say("may a freebie go out", p.organization, err)
	switch {
	case err != nil:
		return "", handler.ErrHeldBack
	case !may.Has(plan.Freebie):
		return "", handler.LeftOut{Reason: store.WhyPlan, Said: "The plan has no freebie"}
	}
	return organization.Name, nil
}

// Brand is whose name an email of this organization is of.
func (p planned) Brand() (string, error) {
	organization, err := p.b.o.Main.Organization(p.organization)
	return organization.Name, err
}

// SendLetter sends the confirmation of a sign-up, or the email of a freebie. One address gets so many in a day, and
// beyond that none, also not later. One that was surely not handed over is not counted, by
// the day or by the month.
func (p planned) SendLetter(to, subject string, l letter.Letter) error {
	emails, err := p.b.mayMail(p.organization)
	if err != nil {
		return err
	}
	back, ok := p.b.oneOfTheDay(p.organization, to)
	if !ok {
		return handler.OutOfDay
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
	whose := sender.CountedBox(to)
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
