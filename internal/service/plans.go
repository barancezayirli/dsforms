package service

import "github.com/barancezayirli/formward/internal/plan"

// Plan is one that organizations can have. Its Name is the one people see.
type Plan struct {
	ID string
	plan.Plan
	First bool // new organizations get it; one plan is it
}

// PlanChange is what is said about a plan. What is nil, or not said, stays as it is.
type PlanChange struct {
	Name *string
	plan.Change
	First bool // it becomes the first one, in place of the one that was
}

// SetPlan changes a plan, or makes one when there is none with this id: then every setting has
// to be said, and so has its name. The very first plan is the first one by itself. It holds
// from the next question on.
func (m *Main) SetPlan(id string, c PlanChange) (Plan, error) { panic("todo") }

// Plans is every plan, by id.
func (m *Main) Plans() ([]Plan, error) { panic("todo") }

// FirstPlan is the one new organizations get, or ErrNotOpen.
func (m *Main) FirstPlan() (Plan, error) { panic("todo") }

// Over is how many organizations of a plan use more forms, people or messages than is in
// force for them now.
func (m *Main) Over(planID string) (int, error) { panic("todo") }

// Exception is what one organization has instead of its plan's settings, and why. The reason
// is for whoever runs the service, never for the customer.
type Exception struct {
	Organization string
	plan.Exception
	Why string
}

// SetException gives an organization an exception, in place of the one it had.
func (m *Main) SetException(e Exception) error { panic("todo") }

// EndException takes it away again.
func (m *Main) EndException(organization string) error { panic("todo") }

// Exceptions is every one that is kept, also when its last day is over.
func (m *Main) Exceptions() ([]Exception, error) { panic("todo") }

// InForce is what an organization may use now: its plan with its exception. One that is
// broken in the data is an error.
func (m *Main) InForce(organization string) (plan.InForce, error) { panic("todo") }
