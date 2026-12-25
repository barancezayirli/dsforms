package service

import (
	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/plan"
)

// Extra is what is paid beside a plan.
type Extra struct {
	ID, Name string
	plan.Extra
	pay.Offer
}

// TakeCatalogue has what is sold in Stripe hold here, in one write: all of it or nothing. The
// limits change at once for whoever has a plan or an extra, and only those whose limits are
// others now are to be looked at. What the list doesn't have is no longer sold, and stays with
// whoever has it. A list that can't be, with no first plan or with a number that nobody can
// have set, is refused.
func (m *Main) TakeCatalogue(c pay.Catalogue) error { panic("todo") }

// OnSale is what somebody can choose now, in the order it is shown.
func (m *Main) OnSale() (plans []Plan, extras []Extra, err error) { panic("todo") }
