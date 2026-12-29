package hosted

import (
	"log"
	"net/http"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/handler"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/sender"
	"github.com/barancezayirli/formward/internal/sqlfile"
)

// What stands for a number that can't be read.
const unread = "—"

// underPlan is the shell of a page under Plan: the header says where it is, and the tab what
// the page itself is headed.
func (o *Organization) underPlan(w http.ResponseWriter, r *http.Request, heading string) handler.PageData {
	d := o.Shell(w, r, heading, "plan")
	d.Bar = "Plan"
	return d
}

// Plan is the plan's page: what an organization uses beside what its plan has, what its
// exception changes, and what waits.
func (o *Organization) Plan(w http.ResponseWriter, r *http.Request) {
	// Before all else is read: what is paid may have been confirmed just now.
	var d handler.PlanData
	r, said, done := o.confirming(w, r, &d)
	if done {
		return
	}
	o.changing(r, &d) // before the limits, which what it finds out changes
	organization, err := o.Main.Organization(o.ID)
	if err != nil {
		o.Broke(w, err)
		return
	}
	may, with, usual, err := o.Main.PlanHas(o.ID)
	if err != nil {
		o.Broke(w, err)
		return
	}
	now := o.Base.Plan.Now()

	degraded := d.Degraded
	d.PageData, d.Name = o.underPlan(w, r, "Plan"), handler.Isolate(organization.Name)
	d.Degraded = d.Degraded || degraded
	d.Plan, d.Has = may.Name, may.Name
	if said != "" {
		d.Flash = &handler.FlashData{Type: "success", Message: said}
	}
	missing := func(what string, err error) bool {
		if err == nil {
			return false
		}
		log.Printf("organization %s: the plan's page: %s: %v", o.ID, what, err)
		d.Degraded = true
		return true
	}

	more, err := o.Base.Plan.More()
	missing("whom to ask", err)
	asking := handler.Asking{More: more, Changes: o.Can(r, roles.ChangePlan)}
	d.Mail, d.Whom = asking.Mail(), asking.Whom()
	o.offers(&d, asking)

	d.Again = "Counts start again on " + handler.Day(plan.NextMonth(now)) + "."
	messages := handler.PlanRow{Label: "Submissions this month", Says: unread}
	tally, err := o.Store.Tally(plan.Month(now))
	room := may.Room(plan.Messages, plan.Usage{Messages: tally.Accepted})
	if !missing("the messages of the month", err) {
		fill(&messages, room, room.Full())
	}

	forms := handler.PlanRow{Label: "Forms", Says: unread}
	if n, err := o.Main.Forms(o.ID); !missing("the forms", err) {
		room := may.Room(plan.Forms, plan.Usage{Forms: n})
		fill(&forms, room, room.Used > room.Of)
	}

	users := handler.PlanRow{Label: "Users", Says: unread}
	if n, err := o.Main.People(o.ID); !missing("the people", err) {
		room := may.Room(plan.Users, plan.Usage{Users: n})
		fill(&users, room, room.Used > room.Of)
		invites, err := o.Main.Invites(o.ID)
		switch {
		case missing("the invites", err):
		case len(invites) == 1:
			users.Says += ", 1 invite"
		case len(invites) > 1:
			users.Says += ", " + sender.Count(len(invites)) + " invites"
		case n == 1:
			users.Says += ", you"
		}
	}
	d.Rows = []handler.PlanRow{messages, forms, users}
	o.usedEmails(&d, may, now)

	days, err := o.Store.Waiting(access.AllForms())
	missing("what waits", err)
	box, whole := o.WaitingFor(asking, o.Store.Tally, days)
	d.Degraded = d.Degraded || !whole
	switch {
	case box != nil:
		d.Boxes = append(d.Boxes, box)
	case messages.Known && room.Full():
		d.Boxes = append(d.Boxes, asking.Reached(room))
	}
	// Said beside what waits too: that is of the months before, this of the one that runs.
	if messages.Known && room.Near() && !room.Full() {
		left := room.Of - room.Used
		d.Near = handler.Counted(left, "submission", "submissions") + " left this month. More than that are kept for a month, not lost."
	}

	agreed, last, err := o.Main.Agreed(o.ID)
	if missing("what was agreed", err) {
		agreed, last = may.Plan, time.Time{}
	}
	// The card with the plan's name lists what the plan has: what was added to it stands in the
	// card of the extras, and all of it together in what is used.
	d.Lines = lines(with, usual)
	if changed := changes(may.Plan, agreed); len(changed) > 0 {
		d.Agreed = "You have " + sqlfile.List(changed) + ", agreed with us until " + handler.DaySince(last, now) + "."
	}
	o.Render(w, "plan.html", d)
}

// fill says in a row how much of a room is used.
func fill(row *handler.PlanRow, room plan.Room, over bool) {
	row.Known, row.Over = true, over
	row.Says = sender.Count(room.Used) + " of " + sender.Count(room.Of)
	switch {
	case room.Full():
		row.Percent = 100
	case room.Of > 0:
		row.Percent = handler.Percent(room.Used, room.Of)
	}
}

// lines are what the organization has, with what its exception gives beyond its plan and
// extras marked.
func lines(has, without plan.Plan) []handler.PlanLine {
	number := func(n, usual int, one, many string) handler.PlanLine {
		return handler.PlanLine{Text: handler.Counted(n, one, many), In: n > 0, Agreed: n > usual}
	}
	all := []handler.PlanLine{
		number(has.Forms, without.Forms, "form", "forms"),
		number(has.Users, without.Users, "user", "users"),
		number(has.Messages, without.Messages, "submission a month", "submissions a month"),
		number(has.Emails, without.Emails, "email a month", "emails a month"),
	}
	for _, f := range plan.AllFeatures {
		in := plan.InForce{Plan: has}.Has(f)
		all = append(all, handler.PlanLine{Text: features[f].line, In: in, Agreed: in && !(plan.InForce{Plan: without}).Has(f)})
	}
	return all
}

// changes names each thing that the organization has otherwise than its plan.
func changes(has, agreed plan.Plan) (all []string) {
	number := func(n, usual int, one, many string) {
		if n != usual {
			all = append(all, handler.Counted(n, one, many)+" instead of "+sender.Count(usual))
		}
	}
	number(has.Forms, agreed.Forms, "form", "forms")
	number(has.Users, agreed.Users, "user", "users")
	number(has.Messages, agreed.Messages, "submission a month", "submissions a month")
	if has.HeldDays != agreed.HeldDays {
		all = append(all, "spam held for "+handler.Counted(has.HeldDays, "day", "days")+" instead of "+sender.Count(agreed.HeldDays))
	}
	number(has.Emails, agreed.Emails, "email a month", "emails a month")
	for _, f := range plan.AllFeatures {
		switch is, was := (plan.InForce{Plan: has}).Has(f), (plan.InForce{Plan: agreed}).Has(f); {
		case is && !was:
			all = append(all, features[f].given)
		case !is && was:
			all = append(all, features[f].taken)
		}
	}
	return all
}
