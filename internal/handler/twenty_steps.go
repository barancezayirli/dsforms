package handler

import (
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/twenty"
	"github.com/barancezayirli/formward/internal/underway"
)

// Featured is a Limits that says whether a plan has a feature, and known is false where that
// can't be read. A Limits that is none has every one, as an install does.
type Featured interface {
	Feature(f plan.Feature) (has, known bool)
}

// twentyDoer does the steps to Twenty, as the plan of limits lets it.
func twentyDoer(with Doing, limits Limits, work *underway.Work) *twenty.Doer {
	does := &twenty.Doer{Of: with.Twenty, Turns: with.Turns, Now: limits.Now, Stopping: work.Stopping()}
	if does.Turns == nil {
		does.Turns = new(twenty.Turns)
	}
	if of, is := limits.(Featured); is {
		does.Plan = func() (bool, bool) { return of.Feature(plan.Twenty) }
	}
	return does
}
