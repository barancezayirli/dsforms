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
// ErrNotOpen without such a plan, and ErrOneOnFirstPlan for whoever has made one there.
func (m *Main) CreateOrganization(name, userID string) (Organization, error) { panic("todo") }

// Organization is one by its id.
func (m *Main) Organization(id string) (Organization, error) { panic("todo") }

// Organizations is every one, the oldest first.
func (m *Main) Organizations() ([]Organization, error) { panic("todo") }

// RenameOrganization gives one another name. Two can have the same.
func (m *Main) RenameOrganization(id, name string) error { panic("todo") }

// PutOnPlan gives an organization another plan. Its exception stays.
func (m *Main) PutOnPlan(organization, plan string) error { panic("todo") }
