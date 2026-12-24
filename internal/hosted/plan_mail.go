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
func (b *Background) Mail(organization string, m Emails) Emails {
	if m == nil {
		return nil
	}
	return planned{m, b, organization}
}

// welcomesToOne is how many confirmations of sign-ups one address gets in a day, of all
// organizations together: whoever signs up types the address. welcomesOfOne is how many of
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
	return p.emails.SendNotification(form, sub)
}

// SendLetter sends the confirmation of a sign-up. One address gets so many in a day, and
// beyond that none, also not later. One that was surely not handed over is not counted.
func (p planned) SendLetter(to, subject string, l letter.Letter) error {
	if err := p.b.mayMail(p.organization, waitlistMail); err != nil {
		return err
	}
	// The one of the organization first: what it refuses uses up nothing of the other.
	whose := countedAs(to)
	ofOne, ok := p.b.welcomesOfOne.Try(whose + " " + p.organization)
	if !ok {
		return handler.ErrLeftOut
	}
	ofAll, ok := p.b.welcomes.Try(whose)
	if !ok {
		ofOne()
		log.Printf("an address has its confirmations of the day: organization %s sends it none for a sign-up", p.organization)
		return handler.ErrLeftOut
	}
	err := p.emails.SendLetter(to, subject, l)
	if err != nil && !handler.Unsure(err) {
		ofOne()
		ofAll()
	}
	return err
}
