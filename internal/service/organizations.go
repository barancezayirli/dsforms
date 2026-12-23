package service

import "time"

// Organization is what owns forms, messages, waitlists and rules.
type Organization struct {
	ID     string // random, and one plain part of an address
	Name   string
	Plan   string // the plan's id
	MadeBy string // an account's id
	MadeAt time.Time
}

// CreateOrganization makes one on the first plan, with whoever makes it as its owner. That is
// ErrNotOpen without such a plan, and ErrOneOnFirstPlan for whoever has a free one already:
// one they made that is on the first plan, or that was made there and got no other plan since,
// also when another plan is the first one by now. It counts for whoever made it, not for who
// owns it, and also after they left it.
func (m *Main) CreateOrganization(name, userID string) (Organization, error) { panic("todo") }

// Organization is one by its id.
func (m *Main) Organization(id string) (Organization, error) { panic("todo") }

// Organizations is every one, the oldest first.
func (m *Main) Organizations() ([]Organization, error) { panic("todo") }

// RenameOrganization gives one another name. Two can have the same.
func (m *Main) RenameOrganization(id, name string) error { panic("todo") }

// PutOnPlan gives an organization another plan. Its exception stays. Putting it on the first
// one is ErrOneOnFirstPlan when whoever made it has another free one.
func (m *Main) PutOnPlan(organization, plan string) error { panic("todo") }
