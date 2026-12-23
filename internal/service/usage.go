package service

import "github.com/barancezayirli/formward/internal/plan"

// Tally is how many messages came in one month, as the organization's own database counts.
type Tally struct{ Accepted, Held int }

// CopyTally copies an organization's own tally of a month ("2027-01", as plan.Month gives it).
// A copy that comes late never makes a number smaller.
func (m *Main) CopyTally(organization, month string, t Tally) error { panic("todo") }

// Tally is what was copied for a month, and nothing for one without a copy.
func (m *Main) Tally(organization, month string) (Tally, error) { panic("todo") }

// Usage is what an organization uses: the forms that are there, people with the invites that
// wait, and the messages of this month.
func (m *Main) Usage(organization string) (plan.Usage, error) { panic("todo") }
