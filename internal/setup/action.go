package setup

import (
	"github.com/barancezayirli/formward/internal/screen"
	"github.com/barancezayirli/formward/internal/sender"
	"github.com/barancezayirli/formward/internal/store"
)

// An action as an agent asks for it, and a block rule that it asks to have tried.

const (
	pageForTag         = "The page that a visitor lands on is for every message, so it takes no tag."                            // not drawn
	twentyNotConnected = "Twenty is not connected. A person connects it first."                                                  // not drawn
	noIPRule           = "A rule for an IP address or a network can't be tried by an agent. A person adds one on the Spam page." // not drawn
)

// Action is where an action goes and for which messages it runs, as they are stored, and what is
// wrong with them. A page without an address is our own. connected says that a Twenty is, for
// that kind.
func (r Rules) Action(kind store.StepKind, to, tag string, waitlists []string, connected bool) (target, key string, wrong []Mistake) {
	target, wrong = r.Step(Step{Kind: kind, Target: to, Ours: kind == store.StepPage && sender.Blank(to), Among: waitlists})
	key, noTag := RunFor(tag != "", tag)
	wrong = append(wrong, noTag...)
	if kind == store.StepPage && key != "" {
		wrong = append(wrong, Mistake{"tag", pageForTag})
	}
	if kind == store.StepTwenty && !connected {
		wrong = append(wrong, Mistake{"kind", twentyNotConnected})
	}
	return target, key, wrong
}

// Tried is the block rule that an agent asks to have tried. One for an IP address or a network is
// not: what it would catch tells who wrote from where.
func Tried(ruleType, value string) (screen.Rule, []Mistake) {
	if ruleType == screen.TypeIP || ruleType == screen.TypeCIDR {
		return screen.Rule{}, []Mistake{{"type", noIPRule}}
	}
	normal, err := screen.NewRule(screen.KindBlock, ruleType, value)
	if err != nil {
		return screen.Rule{}, []Mistake{{"value", err.Error()}}
	}
	return screen.Rule{ID: "tried", Kind: screen.KindBlock, Type: ruleType, Value: normal}, nil
}

// Unread is what of an action's address and fields nothing would read.
func Unread(kind store.StepKind, to string, hasFields bool) []Mistake {
	switch {
	case kind == store.StepTwenty && to != "":
		return []Mistake{{"to", toNotRead}}
	case kind != store.StepTwenty && hasFields:
		return []Mistake{{"fields", fieldsNotRead}}
	}
	return nil
}
