// Package setup has the rules for setting up a form: what it may be called, where its messages and
// its visitors may be sent, what it may give, and what of that waits for a person (decision record
// 0009). The pages of the admin and the tools of an agent ask it alike, so that both refuse the
// same with the same sentence. It reads and writes nothing but for the guard and the plan that it is
// handed.
package setup

import (
	"errors"

	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/reach"
)

// Mistake is why something can't be saved as it was typed: the field that it is about, as its page
// calls it, and the sentence for whoever typed it.
type Mistake struct{ Field, Text string }

// Plan is what is asked of the plan of an organization.
type Plan interface {
	// InForce is what the plan and its exception allow now.
	InForce() (plan.InForce, error)
}

// Rules are those of an install, or of one organization of the hosted service. The zero one is an
// install's, which calls any address and has every feature.
type Rules struct {
	Hosted bool
	// Judge says whether an address that was typed may be called, as of reach.Guard, with
	// lookingUp also by where its name leads. nil on an install.
	Judge func(address string, lookingUp bool) error
	// Plan is nil on an install, where nothing is asked.
	Plan Plan
}

// inside says whether an address is one that is not called. One that could not be judged is judged
// again at each call, so it is taken.
func (r Rules) inside(address string, lookingUp bool) bool {
	return r.Judge != nil && errors.Is(r.Judge(address, lookingUp), reach.ErrRefused)
}
