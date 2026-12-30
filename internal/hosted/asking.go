package hosted

import (
	"fmt"
	"log"
	"time"

	"github.com/barancezayirli/formward/internal/handler"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/urlsafe"
)

// What the pages of one organization ask the main database about its plan, where something
// of it is used up: read at each question, so that a change holds at the next look.

var _ handler.PlanAsked = AgentPages{}

// moreOf is whom somebody of the organization id asks for more than its plan has, and, where
// plans are sold, which of them have more. Where only those can't be read the rest is given
// beside the error.
func moreOf(main *service.Main, id, contact string, sells bool, now time.Time) (handler.More, error) {
	organization, err := main.Organization(id)
	if err != nil {
		return handler.More{}, err
	}
	members, err := main.Members(id)
	if err != nil {
		return handler.More{}, err
	}
	more := handler.More{Organization: organization.Name, Contact: contact, Owners: ownersOf(members)}
	if sells {
		more.Plans, err = plansFor(main, id, now)
	}
	return more, err
}

// plansPage is where the plans of the organization id are chosen, below the service's address.
func plansPage(id string) (string, bool) {
	root, ok := urlsafe.Root(id)
	return root + "/admin/plan/choose", ok
}

// plansFor says of what a plan on sale helps the organization id. Forms and people stay, so one
// has to have room for one more than there are now. Messages and emails are counted anew with
// each month, so a higher number than the one that holds is enough.
func plansFor(main *service.Main, id string, now time.Time) (plans handler.Plans, err error) {
	at, ok := plansPage(id)
	if !ok {
		return plans, service.ErrNotFound
	}
	has, with, err := main.WithEachPlan(id)
	if err != nil {
		return plans, err
	}
	used, err := main.Usage(id)
	if err != nil {
		return plans, err
	}
	plans.At = at
	for _, one := range with {
		plans.Forms = plans.Forms || one.Forms > used.Forms
		plans.Users = plans.Users || one.Users > used.Users
		plans.Messages = plans.Messages || one.Messages > has.Messages
		plans.Emails = plans.Emails || one.Emails > has.Emails
		for _, f := range plan.AllFeatures {
			of := plans.Of(f)
			*of = *of || one.Has(f) && !has.Has(f)
		}
	}
	plans.AddEmail, err = addsEmail(main, id, now)
	return plans, err
}

// roomOf is how one limit of the organization id and what is used of it stand to each other.
func roomOf(main *service.Main, id string, limit plan.Limit) (plan.Room, error) {
	may, err := main.InForce(id)
	if err != nil {
		return plan.Room{}, err
	}
	usage, err := main.Usage(id)
	if err != nil {
		return plan.Room{}, err
	}
	return may.Room(limit, usage), nil
}

// More is whom to ask for more.
func (a AgentPages) More() (handler.More, error) {
	return moreOf(a.Main, a.ID, a.Contact, a.Sells, a.Now())
}

// HiddenMore is what an agent is told after why a text is kept back, where whoever it acts for
// may or may not change the plan.
func (a AgentPages) HiddenMore(changesThePlan bool) string {
	if !a.Sells {
		return ""
	}
	more, err := a.More()
	if err != nil {
		log.Printf("organization %s: the plans for an agent: %v", a.ID, err)
		return ""
	}
	return handler.Asking{More: more, Changes: changesThePlan}.ForAgent(more.Plans.Messages)
}

// InForce is what the plan and its exception allow now.
func (a AgentPages) InForce() (plan.InForce, error) { return a.Main.InForce(a.ID) }

// Now is the service's clock.
func (a AgentPages) Now() time.Time {
	if a.Clock == nil {
		return time.Now()
	}
	return a.Clock()
}

// Joined is since when the person has been a member.
func (a AgentPages) Joined(userID string) (time.Time, error) {
	members, err := a.Main.Members(a.ID)
	if err != nil {
		return time.Time{}, err
	}
	for _, one := range members {
		if one.UserID == userID {
			return one.Since, nil
		}
	}
	return time.Time{}, fmt.Errorf("%s is no member of organization %s", userID, a.ID)
}

// People are the email addresses of everybody who is in the organization now.
func (a AgentPages) People() ([]string, error) {
	members, err := a.Main.Members(a.ID)
	if err != nil {
		return nil, err
	}
	all := make([]string, len(members))
	for i, one := range members {
		all[i] = one.Email
	}
	return all, nil
}

// Left are the addresses of those who are out of the organization and still to be taken off its
// forms (SettleLeavers).
func (a AgentPages) Left() ([]string, error) { return a.Main.Leavers(a.ID) }

// Answering are the ids of the forms and waitlists of the organization that answer under
// their public address.
func (a AgentPages) Answering() (map[string]bool, error) {
	all, err := a.Main.Addresses(a.ID)
	if err != nil {
		return nil, err
	}
	ids := make(map[string]bool, len(all))
	for _, one := range all {
		ids[one.ID] = true
	}
	return ids, nil
}

// Room is that of one limit now.
func (a AgentPages) Room(limit plan.Limit) (plan.Room, error) { return roomOf(a.Main, a.ID, limit) }
