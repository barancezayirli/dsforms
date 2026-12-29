package handler

import (
	"github.com/barancezayirli/formward/internal/plan"
	runs "github.com/barancezayirli/formward/internal/steps"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/twenty"
)

// Featured is a Limits that says whether a plan has a feature, and known is false where that
// can't be read. A Limits that is none has every one, as an install does.
type Featured interface {
	Feature(f plan.Feature) (has, known bool)
}

// SavesToTwenty has r do the steps to Twenty of a data file, as the plan of limits lets it. It
// takes the clock that r has by now.
func SavesToTwenty(r *runs.Runner, turns *twenty.Turns, data twenty.Connections, limits Limits) {
	does := &twenty.Doer{Of: data, Turns: turns, Now: r.Now, Stopping: r.Work.Stopping()}
	if of, is := limits.(Featured); is {
		does.Plan = func() (bool, bool) { return of.Feature(plan.Twenty) }
	}
	r.Do[string(store.StepTwenty)] = does
}
