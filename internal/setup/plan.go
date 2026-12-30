package setup

import (
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/sender"
	"strings"
)

// Refusal is what a plan has no room for or has not, in the words of the box on the pages, without
// whom to ask for more: that depends on who asks.
type Refusal struct{ Title, Text string }

// Said is a refusal as one text, for who is told it without the box.
func (r Refusal) Said() string { return strings.TrimRight(r.Title+". "+r.Text, " ") }

// lacking has the words for each feature that setting up a form can need.
var lacking = map[plan.Feature]Refusal{
	plan.Twenty:  {"Twenty is not in your plan", "With Twenty in your plan you can send the people who write to you to Twenty."},
	plan.Freebie: {"A freebie is not in your plan", "With a freebie in your plan you can give something to whoever signs up."},
}

// Words is what is said of a plan that has not a feature that setting up a form can need.
func Words(f plan.Feature) Refusal { return lacking[f] }

// Lacks says that the plan has a feature not, and in which words. An install has each. An error is a
// plan that can't be read, which is neither yes nor no, and says nothing.
func (r Rules) Lacks(f plan.Feature) (why Refusal, lacks bool, err error) {
	if r.Plan == nil {
		return Refusal{}, false, nil
	}
	may, err := r.Plan.InForce()
	if err != nil || may.Has(f) {
		return Refusal{}, false, err
	}
	why, known := lacking[f]
	if !known {
		why.Title = "Not available" // never a refusal without words
	}
	return why, true, nil
}

// FormsUsedUp is the refusal of one more form than the plan has room for. whose is the name of the
// organization as it stands in a sentence, and "" where whoever asks may change the plan.
func FormsUsedUp(room plan.Room, whose string) Refusal {
	uses := "You use "
	if whose != "" {
		uses = whose + " uses "
	}
	why := Refusal{Title: uses + sender.Count(room.Used) + " of " + sender.Counted(room.Of, "form", "forms")}
	if room.Used > 0 {
		why.Text = "The forms you have keep working."
	}
	return why
}
