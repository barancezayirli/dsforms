package hosted

import (
	"log"

	"github.com/barancezayirli/formward/internal/handler"
	"github.com/barancezayirli/formward/internal/letter"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/store"
)

// Whether an organization may send an email now is decided here alone, right before each
// (ORG-R16): a plan can have no emails of messages, or none to a waitlist. Notices to a chat
// and the emails of the service itself are not asked about.

func noticeEmails(may plan.InForce) bool { return may.Notices }
func waitlistMail(may plan.InForce) bool { return may.WaitlistMail }

// mayMail is nil where the plan has these emails, handler.ErrLeftOut where it has none, and
// handler.ErrHeldBack where it can't be read, which the log says once.
func (b *Background) mayMail(organization string, has func(plan.InForce) bool) error {
	may, err := b.o.Main.InForce(organization)
	// Said once, until it can be read again: whoever sends asks before each email.
	b.say("may an email go out", organization, err)
	switch {
	case err != nil:
		return handler.ErrHeldBack
	case !has(may):
		return handler.ErrLeftOut
	}
	return nil
}

// Mail sends the emails of an organization by m, for its pages and for what goes on when
// nobody asks. It gives nil for nil.
func (b *Background) Mail(organization string, m Emails) Outbox {
	if m == nil {
		return nil
	}
	return planned{m, b, organization}
}

// welcomesToOne is how many confirmations of sign-ups and links that ask for a yes one address
// gets in a day, of all organizations together: somebody else typed the address. welcomesOfOne is how many of
// them are one organization's at most, so that the others can still thank whoever signs up.
const welcomesToOne, welcomesOfOne = 10, 3

type planned struct {
	emails       Emails
	b            *Background
	organization string
}

func (p planned) SendNotification(form store.Form, sub store.Submission) error {
	if err := p.b.mayMail(p.organization, noticeEmails); err != nil {
		return err
	}
	outside, err := p.b.mayGet(p.organization, form.EmailTo, sub.CreatedAt)
	switch {
	case err != nil:
		return err
	case !outside:
		return p.emails.SendNotification(form, sub)
	}
	organization, err := p.b.o.Main.Organization(p.organization)
	p.b.say("the name for an email of a message", p.organization, err)
	if err != nil {
		return handler.ErrHeldBack
	}
	return p.emails.SendNotificationOutside(form, sub, quoted(organization.Name))
}

// SendLetter sends the confirmation of a sign-up. One address gets so many in a day, and
// beyond that none, also not later. One that was surely not handed over is not counted.
func (p planned) SendLetter(to, subject string, l letter.Letter) error {
	if err := p.b.mayMail(p.organization, waitlistMail); err != nil {
		return err
	}
	back, ok := p.b.oneOfTheDay(p.organization, to)
	if !ok {
		return handler.ErrLeftOut
	}
	err := p.emails.SendLetter(to, subject, l)
	if err != nil && !handler.Unsure(err) {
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
