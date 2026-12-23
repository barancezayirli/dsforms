package store

import (
	"strings"

	"github.com/barancezayirli/formward/internal/screen"
)

// A message that an agent marked as spam keeps who marked it: the person, and in brackets
// the name of their token or app (HoldByHand). On the hosted service that name is for
// whoever may see it on the page of the tokens.

// MarkedBy is how who marked a message is written down. An email has no blank, so what
// comes before " (" is the person.
func MarkedBy(person, token string) string {
	if token == "" {
		return person
	}
	return person + " (" + token + ")"
}

// MarksFor is the recorded reasons of a message as somebody may read them: of a mark by the
// agent of a person whose tokens they may not see, only whose it was. sees is nil where
// everybody may, which is an install.
func MarksFor(signals []SpamSignal, sees func(person string) bool) []SpamSignal {
	if sees == nil {
		return signals
	}
	for i, one := range signals {
		if one.Check != screen.CheckManual {
			continue
		}
		if person, _, _ := strings.Cut(one.Match, " ("); !sees(person) {
			signals[i].Match = "marked by an agent of " + person
		}
	}
	return signals
}
