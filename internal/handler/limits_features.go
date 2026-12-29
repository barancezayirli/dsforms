package handler

import (
	"net/http"

	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/roles"
)

// absent is what the box of a feature that is not in the plan says.
type absent struct{ icon, title, still string }

// notInPlan has the words of each feature. The title and picture of the one about the name are
// as drawn (settings.branding.plan).
var notInPlan = map[plan.Feature]absent{
	plan.Agents: {"robot", "Agents are not in your plan",
		"With agents in your plan you can let an agent read, sort and set up your forms."},
	plan.Twenty:  {"paper-plane-tilt", "Twenty is not in your plan", "With Twenty in your plan you can send the people who write to you to Twenty."},
	plan.Freebie: {"package", "A freebie is not in your plan", "With a freebie in your plan you can give something to whoever signs up."},
	plan.OwnName: {"paint-brush", "Taking the name off is not in your plan", "With this in your plan you can show only your own name."},
}

// Of is where p says whether a plan on sale has the feature that theirs has not, and nil for a
// feature that it does not know.
func (p *Plans) Of(f plan.Feature) *bool {
	switch f {
	case plan.Agents:
		return &p.Agents
	case plan.Twenty:
		return &p.Twenty
	case plan.Freebie:
		return &p.Freebie
	case plan.OwnName:
		return &p.OwnName
	}
	return nil
}

// box is that of a feature that is not in the plan, for whoever asks.
func (a Asking) box(f plan.Feature) map[string]any {
	words := notInPlan[f]
	helps := a.Plans.Of(f)
	return a.Box(helps != nil && *helps, words.icon, words.title, words.still)
}

// NotInPlan is the part not-in-plan, for whoever sent r. in says that the plan of the organization
// has the feature; an install has every one. Where it has not, box says so and where to get it, as
// the box of a limit does, and is nil for whoever may not see the plan. An error without a box is a
// plan that can't be read: that is neither yes nor no, and nothing says "not in your plan". One
// beside a box is that whom to ask can't be read, and the box stands without it.
func (b *Base) NotInPlan(r *http.Request, f plan.Feature) (box map[string]any, in bool, err error) {
	if isNil(b.Plan) {
		return nil, true, nil
	}
	may, err := b.Plan.InForce()
	if err != nil {
		return nil, false, err
	}
	if may.Has(f) {
		return nil, true, nil
	}
	if !b.Can(r, roles.SeePlan) {
		return nil, false, nil
	}
	a, err := b.asking(r)
	return a.box(f), false, err
}
