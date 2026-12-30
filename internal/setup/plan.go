package setup

import "github.com/barancezayirli/formward/internal/plan"

// Refusal is what a plan has no room for or has not, in the words of the box on the pages, without
// whom to ask for more: that depends on who asks.
type Refusal struct{ Title, Text string }

// lacking has the words for each feature that setting up a form can need.
var lacking = map[plan.Feature]Refusal{}

// Lacks says that the plan has a feature not, and in which words. An install has each. An error is a
// plan that can't be read, which is neither yes nor no, and says nothing.
func (r Rules) Lacks(f plan.Feature) (why Refusal, lacks bool, err error) {
	return lacking[f], false, errNotBuilt
}

// FormsUsedUp is the refusal of one more form than the plan has room for. whose is the name of the
// organization as it stands in a sentence, and "" where whoever asks may change the plan.
func FormsUsedUp(room plan.Room, whose string) Refusal { return Refusal{notBuilt, notBuilt} }
