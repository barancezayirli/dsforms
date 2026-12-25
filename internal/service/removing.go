package service

import "errors"

var (
	// ErrOtherName is that what was typed isn't the name of the organization.
	ErrOtherName = errors.New("that is not the name of the organization")
	// ErrPaidFor is that something is paid that goes on by itself: it has to be cancelled first.
	ErrPaidFor = errors.New("the organization pays for something that goes on")
)

// Deleted is an organization that is being deleted, with who it is at Stripe and what it pays
// there, "" where that is nothing.
type Deleted struct{ ID, Customer, Subscription string }

// DeleteOrganization is the first step of deleting an organization, in one write: from then on
// nobody finds it by anything they have, and nobody joins it or adds anything to it. by has to be
// an owner of it at that moment (ErrMayNot, also where there is none such), what is paid has to
// have an end (ErrPaidFor), and typed has to be its name (ErrOtherName), asked in that order. What
// it still holds goes with OrganizationGone. It is nobody's free organization any more.
//
// typed is the name where the letters are the same: blanks at its ends and how many stand
// between two words don't matter, as nobody sees them on a page.
func (m *Main) DeleteOrganization(id, typed, by string) error { panic("todo") }

// BeingDeleted are those whose first step is done and whose last one is not.
func (m *Main) BeingDeleted() ([]Deleted, error) { panic("todo") }

// OrganizationGone is the last step: every row of an organization that is being deleted goes, in
// one write. One that nobody deletes stays, and one that is gone already is no error.
func (m *Main) OrganizationGone(id string) error { panic("todo") }
