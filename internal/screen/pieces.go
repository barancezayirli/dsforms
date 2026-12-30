package screen

import (
	"slices"
	"strings"

	"github.com/barancezayirli/formward/internal/screen/internal/rules"
	"github.com/barancezayirli/formward/internal/screen/internal/score"
)

// Pieces is a kept value as a rule is tried on it later: the whole, and what stands between ", " in it, as a
// field that was sent several values keeps them so (fields.Joined). A value may have a ", " of its own, so
// that a rule finds a little more in the pieces than it did when the message came.
func Pieces(kept string) []string {
	if !strings.Contains(kept, ", ") {
		return []string{kept}
	}
	return append([]string{kept}, strings.Split(kept, ", ")...)
}

// Caught says whether a block rule would have held a message that is kept with these fields.
// Whoever an allow rule lets in is not caught: sender is the field with the address of whoever
// wrote, where it is not "email", and ip where it came from. score and line are the ones that the
// message was judged by. A word holds where it lifts the score to the line; any other rule holds
// what it matches, in a field or in a piece of one.
func Caught(r Rule, allow []Rule, fields map[string]string, sender, ip string, scored, line int) bool {
	lets := slices.DeleteFunc(slices.Clone(allow), func(a Rule) bool { return a.Kind != KindAllow })
	if _, is := rules.MatchFrom(lets, fields, sender, nil, ip); is {
		return false
	}
	if r.Type == TypeKeyword {
		with, _ := score.DetailFields(fields, nil, rules.Keywords([]Rule{r}))
		without, _ := score.DetailFields(fields, nil, nil)
		return with > without && scored+with-without >= ClampThreshold(line)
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
