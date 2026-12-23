package store

import (
	"strings"

	"github.com/barancezayirli/formward/internal/screen"
)

// A message that an agent marked as spam keeps who marked it: the person, and in brackets
// the name of their token or app (HoldByHand).

// MarkedBy is how who marked a message is written down. Neither an email nor an id has a
// blank, so what comes before " (" is the person.
func MarkedBy(person, token string) string {
	if token == "" {
		return person
	}
	return person + " (" + token + ")"
}

// Marks says of the person that a mark names what somebody is told: their email of now,
// "" for one who is not in the organization any more, and whether that somebody may see
// the tokens of theirs.
type Marks func(person string) (email string, sees bool)

// MarksFor is the recorded reasons of a message as somebody may read them. On the hosted
// service a mark names its person by their id, so that it stays theirs whatever their email
// is, and the name of their token is for whoever may see it. of is nil on an install, where
// a mark is read as it was written.
func MarksFor(signals []SpamSignal, of Marks) []SpamSignal {
	if of == nil {
		return signals
	}
	for i, one := range signals {
		if one.Check != screen.CheckManual {
			continue
		}
		person, _, _ := strings.Cut(one.Match, " (")
		switch email, sees := of(person); {
		case email == "":
			signals[i].Match = "marked by an agent of someone who has left"
		case sees:
			signals[i].Match = email + strings.TrimPrefix(one.Match, person)
		default:
			signals[i].Match = "marked by an agent of " + email
		}
	}
	return signals
}
