package screen

import (
	"slices"
	"strings"

	"github.com/barancezayirli/formward/internal/screen/internal/rules"
	"github.com/barancezayirli/formward/internal/screen/internal/score"
	"github.com/barancezayirli/formward/internal/sender"
)

// Pieces is a kept value as a rule is tried on it later: the whole, and what stands between sender.Between in it, as a
// field that was sent several values keeps them so (fields.Joined). A value may have a ", " of its own, so
// that a rule finds a little more in the pieces than it did when the message came.
func Pieces(kept string) []string {
	if !strings.Contains(kept, sender.Between) {
		return []string{kept}
	}
	return append([]string{kept}, strings.Split(kept, sender.Between)...)
}

// Caught says whether a block rule would have held a message that is kept with these fields.
// Whoever an allow rule lets in is not caught: sender is the field with the address of whoever
// wrote, where it is not "email", and ip where it came from. score and line are the ones that the
// message was judged by. A word holds where it lifts the score to the line, beside the words that are
// among the rules already; any other rule holds what it matches, in a field or in a piece of one.
func Caught(r Rule, there []Rule, fields map[string]string, sender, ip string, scored, line int) bool {
	lets := slices.DeleteFunc(slices.Clone(there), func(a Rule) bool { return a.Kind != KindAllow })
	if _, is := rules.MatchFrom(lets, fields, sender, nil, ip); is {
		return false
	}
	if r.Type == TypeKeyword {
		more := adds(r, there, fields)
		return more > 0 && scored+more >= ClampThreshold(line)
	}
	var apart []string
	for _, v := range fields {
		apart = append(apart, Pieces(v)...)
	}
	_, hit := rules.MatchFrom([]Rule{r}, fields, "", apart, "")
	return hit
}

// CountsAlready says whether a rule is for a word that the filter counts by itself, so that the rule changes nothing.
func CountsAlready(r Rule) bool { return r.Type == TypeKeyword && score.CountsAlready(r.Value) }

// ThereAlready is the block rule among these that catches whatever this one would, so that this one changes nothing.
func ThereAlready(r Rule, all []Rule) (there Rule, is bool) {
	itself := map[string]string{"": r.Value} // whoever catches this catches all that r does
	if r.Type == TypeDomain {
		itself[""] = "x@" + r.Value
	}
	for _, one := range all {
		switch {
		case one.Kind != KindBlock || (one.Type == TypeKeyword) != (r.Type == TypeKeyword):
		case r.Type == TypeKeyword:
			is = adds(one, nil, itself) > 0 && adds(r, []Rule{one}, itself) == 0
		case r.Type == TypeEmail || one.Type == TypeDomain:
			_, is = rules.MatchFrom([]Rule{one}, itself, "", nil, "")
		}
		if is {
			return one, true
		}
	}
	return Rule{}, false
}

// adds is how much a rule for a word adds to the score of a message beside the rules that are there.
func adds(r Rule, there []Rule, fields map[string]string) int {
	own := rules.Keywords(there)
	with, _ := score.DetailFields(fields, nil, append(rules.Keywords([]Rule{r}), own...))
	without, _ := score.DetailFields(fields, nil, own)
	return with - without
}
