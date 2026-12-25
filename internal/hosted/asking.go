package hosted

import (
	"fmt"
	"time"

	"github.com/barancezayirli/formward/internal/handler"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/service"
)

// What the pages of one organization ask the main database about its plan, where something
// of it is used up: read at each question, so that a change holds at the next look.

var _ handler.PlanAsked = AgentPages{}

// moreOf is whom somebody of the organization id asks for more than its plan has.
func moreOf(main *service.Main, id, contact string) (handler.More, error) {
	organization, err := main.Organization(id)
	if err != nil {
		return handler.More{}, err
	}
	members, err := main.Members(id)
	if err != nil {
		return handler.More{}, err
	}
	return handler.More{Organization: organization.Name, Contact: contact, Owners: ownersOf(members)}, nil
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
func (a AgentPages) More() (handler.More, error) { return moreOf(a.Main, a.ID, a.Contact) }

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
