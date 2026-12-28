package handler

import (
	"net/http"
	"time"

	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/sender"
)

// What the pages say where a plan has no emails, or those of the month are used, before anything is typed
// (ORG-R15, ORG-R16): in the one box of a limit, beside the field it is about.

// What a box of a plan without emails says still works.
const (
	noNoticeEmails = "New messages stay in the app, and no email goes out. An address you set here is kept, and used again with a bigger plan."
	noConfirmation = "New sign-ups get no confirmation. What you write here is kept, and used again with a bigger plan."
)

// What a box says where email can be added to the plan.
const noEmailTitle = "Email is not in your plan"

// emailWords is what a box of a page without emails says.
type emailWords struct{ title, still string }

var (
	noticesAdded = emailWords{"No emails are sent about new messages",
		"New messages still arrive in the inbox. Add email to your plan, and each new message is sent to the address below."}
	confirmationsAdded = emailWords{noEmailTitle,
		"New sign-ups still join the list, and get no confirmation. What you write here is kept, and used once email is in your plan."}
)

// noEmail is the box for whoever sent r where the plan has no emails, and nil where it has
// them or there is no plan. degraded says that something of it could not be read: then
// nothing is claimed, or the box stands without whom to ask.
func (b *Base) noEmail(r *http.Request, still string) (box map[string]any, degraded bool) {
	return b.noEmailOr(r, still, emailWords{noEmailTitle, still})
}

// noEmailOr is noEmail, with the words for where email can be added. Such a box is marked
// "Above": it speaks of what stands below it.
func (b *Base) noEmailOr(r *http.Request, still string, added emailWords) (box map[string]any, degraded bool) {
	if isNil(b.Plan) {
		return nil, false
	}
	may, err := b.Plan.InForce()
	if logged("emails: the plan", err) || may.Emails > 0 {
		return nil, err != nil
	}
	a, err := b.asking(r)
	of, helps := a.ForEmail(false)
	says := emailWords{noEmailTitle, still}
	if a.Plans.AddEmail != "" {
		says = added
	}
	box = of.Box(helps, "envelope", says.title, says.still)
	if a.Plans.AddEmail != "" {
		box["Above"] = true
	}
	return box, logged("emails: whom to ask", err)
}

// usedUp is the box for whoever sent r where the plan has emails and all of this month are
// used, and nil otherwise. still is what that means here, given the day on which they start
// again. degraded is as noEmail has it.
func (b *Base) usedUp(r *http.Request, still func(again string) string) (box map[string]any, degraded bool) {
	if isNil(b.Plan) {
		return nil, false
	}
	room, err := b.Plan.Room(plan.Emails)
	if logged("emails: the count", err) || room.Of == 0 || !room.Full() {
		return nil, err != nil
	}
	now := b.Plan.Now()
	a, err := b.asking(r)
	a, helps := a.ForEmail(true)
	return a.Box(helps, "envelope", EmailsAllUsed(room.Of, now), still(Day(plan.NextMonth(now)))), logged("emails: whom to ask", err)
}

// emailsLeft says whether so many more emails could all go out now, so that a page may promise
// them. Where that can't be read nothing is held back from what the page says.
func (b *Base) emailsLeft(n int) bool {
	if isNil(b.Plan) {
		return true
	}
	room, err := b.Plan.Room(plan.Emails)
	return logged("emails: the count", err) || room.Fits(n) == n
}

// later is what is asked before an email to a waitlist where not all of its people may get it
// now, and "" where they do. people is how many they are, or unknownFigure.
func (b *Base) later(people figure) string {
	if isNil(b.Plan) {
		return ""
	}
	room, err := b.Plan.Room(plan.Emails)
	if logged("emails: the count", err) {
		return unsureWhoGetsIt
	}
	again := "from " + Day(plan.NextMonth(b.Plan.Now())) + ", or sooner with more emails."
	switch {
	case room.Full():
		return "It waits, and goes out " + again
	case people == unknownFigure:
		return unsureWhoGetsIt
	case room.Fits(int(people)) == int(people):
		return ""
	}
	left := room.Of - room.Used
	return sender.Count(left) + " of the " + Counted(int(people), "person", "people") + " " + noun(left, "gets", "get") +
		" it now. The rest wait, and get it " + again
}

// unsureWhoGetsIt is asked where nobody knows whether the emails that are left are enough.
const unsureWhoGetsIt = "It goes out as far as the emails of this month reach, and the rest wait."

// EmailsAllUsed is what is said where all the emails of a month are used: of is how many it
// has, and month a moment of it.
func EmailsAllUsed(of int, month time.Time) string {
	are := " are used"
	if of == 1 {
		are = " is used"
	}
	return "The " + Counted(of, "email", "emails") + " of " + month.UTC().Format("January") + are
}

// toWriteTo is what still works for a waitlist whose people can't be written to. people is
// how many are on it, or unknownFigure.
func toWriteTo(people figure) string {
	if people == unknownFigure || people == 0 {
		return "To write to a waitlist you need a bigger plan."
	}
	return "To write to the " + Counted(int(people), "person", "people") + " on this list you need a bigger plan. You can still export them."
}

// toWriteToAdded is toWriteTo where email can be added.
func toWriteToAdded(people figure) emailWords {
	if people == unknownFigure || people == 0 {
		return emailWords{noEmailTitle, "To write to a waitlist add email to your plan."}
	}
	return emailWords{noEmailTitle, "Add email to your plan to write to the " + Counted(int(people), "person", "people") + " on this list. You can still export them."}
}

// stoppedAt is what an email that can't go now says of itself: how far it got, and when it
// goes on.
func stoppedAt(sent, total int, when string) string {
	return sender.Count(sent) + " of " + sender.Count(total) + " people got it. It goes on by itself " + when + "."
}
