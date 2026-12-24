package handler

import (
	"net/http"

	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/sender"
)

// What the pages say where a plan has no emails of a kind, before anything is typed
// (ORG-R15, ORG-R16): in the one box of a limit, beside the field it is about.

// What a box of a plan without emails says still works.
const (
	noNoticeEmails = "New messages stay in the app, and no email goes out. An address you set here is kept, and used again with a bigger plan."
	noConfirmation = "New sign-ups get no confirmation. What you write here is kept, and used again with a bigger plan."
)

func hasNoticeEmails(may plan.InForce) bool { return may.Notices }
func hasWaitlistMail(may plan.InForce) bool { return may.WaitlistMail }

// noEmail is the box for whoever sent r where the plan has no such emails, and nil where it
// has them or there is no plan. degraded says that something of it could not be read: then
// nothing is claimed, or the box stands without whom to ask.
func (b *Base) noEmail(r *http.Request, has func(plan.InForce) bool, still string) (box map[string]any, degraded bool) {
	if isNil(b.Plan) {
		return nil, false
	}
	may, err := b.Plan.InForce()
	if logged("emails: the plan", err) || has(may) {
		return nil, err != nil
	}
	a, err := b.asking(r)
	return a.box("envelope", "Email is not in your plan", still), logged("emails: whom to ask", err)
}

// toWriteTo is what still works for a waitlist whose people can't be written to. people is
// how many are on it, or unknownFigure.
func toWriteTo(people figure) string {
	if people == unknownFigure || people == 0 {
		return "To write to a waitlist you need a bigger plan."
	}
	return "To write to the " + Counted(int(people), "person", "people") + " on this list you need a bigger plan. You can still export them."
}

// stoppedAt is what an email that the plan holds up says of itself.
func stoppedAt(sent, total int) string {
	return sender.Count(sent) + " of " + sender.Count(total) + " people got it. It goes on by itself when email is in your plan again."
}
