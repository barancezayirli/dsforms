package hosted

import (
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/handler"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/sender"
)

// What stands for a number that can't be read.
const unread = "—"

// Plan is the plan's page: what an organization uses beside what its plan has, what its
// exception changes, and what waits.
func (o *Organization) Plan(w http.ResponseWriter, r *http.Request) {
	organization, err := o.Main.Organization(o.ID)
	if err != nil {
		o.broke(w, err)
		return
	}
	may, err := o.Main.InForce(o.ID)
	if err != nil {
		o.broke(w, err)
		return
	}
	// The pages of the organization have this from their Base; a page made here asks alike.
	asked := AgentPages{Main: o.Main, ID: o.ID, Contact: o.Accounts.Contact, Clock: o.Accounts.Now}
	base := o.Base
	base.Plan = asked
	now := asked.Now()

	d := handler.PlanData{PageData: o.Shell(w, r, "Plan", "plan"), Name: handler.Isolate(organization.Name),
		Plan: may.Name, Has: may.Name}
	missing := func(what string, err error) bool {
		if err == nil {
			return false
		}
		log.Printf("organization %s: the plan's page: %s: %v", o.ID, what, err)
		d.Degraded = true
		return true
	}

	more, err := asked.More()
	missing("whom to ask", err)
	asking := handler.Asking{More: more, Changes: o.Can(r, roles.ChangePlan)}
	d.Mail, d.Whom = asking.Mail(), asking.Whom()

	messages := handler.PlanRow{Label: "Submissions this month", Says: unread,
		Note: "Counts start again on " + plan.NextMonth(now).Format("January 2") + "."}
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

	days, err := o.Store.Waiting(access.AllForms())
	missing("what waits", err)
	box, whole := base.Waiting(r, o.Store.Tally, days)
	d.Degraded = d.Degraded || !whole
	switch {
	case box != nil:
		d.Boxes = append(d.Boxes, box)
	case messages.Known && room.Full():
		d.Boxes = append(d.Boxes, asking.Reached(room))
	case messages.Known && room.Near():
		left := room.Of - room.Used
		d.Near = sender.Count(left) + " submissions left this month. More than that are kept for a month, not lost."
		if left == 1 {
			d.Near = "1 submission left this month. More than that are kept for a month, not lost."
		}
	}

	agreed, last, err := o.Main.Agreed(o.ID)
	if missing("what was agreed", err) {
		agreed, last = may.Plan, time.Time{}
	}
	var extras int
	d.Lines, extras = lines(may.Plan, agreed)
	if extras > 0 {
		d.Has += ", with extras"
	}
	if changed := changes(may.Plan, agreed); len(changed) > 0 {
		layout := "January 2"
		if last.Year() != now.UTC().Year() {
			layout = "January 2, 2006"
		}
		d.Agreed = "You have " + listed(changed) + ", agreed with us until " + last.Format(layout) + "."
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

// some is a number with its noun.
func some(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return sender.Count(n) + " " + many
}

// lines are what the plan has, with what is more than agreed marked, and how many are.
func lines(has, agreed plan.Plan) (all []handler.PlanLine, extras int) {
	number := func(n, usual int, one, many string) handler.PlanLine {
		return handler.PlanLine{Text: some(n, one, many), In: true, Extra: n > usual}
	}
	on := func(text string, is, usual bool) handler.PlanLine {
		return handler.PlanLine{Text: text, In: is, Extra: is && !usual}
	}
	all = []handler.PlanLine{
		number(has.Forms, agreed.Forms, "form", "forms"),
		number(has.Users, agreed.Users, "user", "users"),
		number(has.Messages, agreed.Messages, "submission a month", "submissions a month"),
		on("Emails for new messages", has.Notices, agreed.Notices),
		on("Emails to waitlists", has.WaitlistMail, agreed.WaitlistMail),
		on("Agents", has.Agents, agreed.Agents),
	}
	for _, one := range all {
		if one.Extra {
			extras++
		}
	}
	return all, extras
}

// changes names each thing that the organization has otherwise than its plan.
func changes(has, agreed plan.Plan) (all []string) {
	number := func(n, usual int, one, many string) {
		if n != usual {
			all = append(all, some(n, one, many)+" instead of "+sender.Count(usual))
		}
	}
	number(has.Forms, agreed.Forms, "form", "forms")
	number(has.Users, agreed.Users, "user", "users")
	number(has.Messages, agreed.Messages, "submission a month", "submissions a month")
	if has.HeldDays != agreed.HeldDays {
		all = append(all, "spam held for "+some(has.HeldDays, "day", "days")+" instead of "+sender.Count(agreed.HeldDays))
	}
	on := func(is, usual bool, what string) {
		switch {
		case is && !usual:
			all = append(all, what)
		case !is && usual:
			all = append(all, "no "+what)
		}
	}
	on(has.Notices, agreed.Notices, "emails for new messages")
	on(has.WaitlistMail, agreed.WaitlistMail, "emails to waitlists")
	on(has.Agents, agreed.Agents, "agents")
	return all
}

// listed is some things in a sentence.
func listed(all []string) string {
	if len(all) < 2 {
		return strings.Join(all, "")
	}
	return strings.Join(all[:len(all)-1], ", ") + " and " + all[len(all)-1]
}
