package handler

import (
	"net/http"

	"github.com/barancezayirli/formward/internal/plan"
)

// NotInPlan is the part not-in-plan, for whoever sent r. in says that the plan of the organization
// has the feature; an install has every one. Where it has not, box says so and where to get it, as
// the box of a limit does, and is nil for whoever may not see the plan. An error without a box is a
// plan that can't be read: that is neither yes nor no, and nothing says "not in your plan". One
// beside a box is that whom to ask can't be read, and the box stands without it.
func (b *Base) NotInPlan(r *http.Request, f plan.Feature) (box map[string]any, in bool, err error) {
	panic("todo")
}
