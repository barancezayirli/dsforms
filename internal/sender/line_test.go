package sender_test

import (
	"testing"

	"github.com/barancezayirli/formward/internal/sender"
)

func TestOneLineOfWhatSomebodyElseTyped(t *testing.T) { // T20
	t.Parallel()
	const typed = " a\r\nb\x1b[2J\u2028c\u202ed "
	for name, tc := range map[string]struct {
		away func(rune) bool
		want string
	}{
		"for the head of an email": {sender.Breaks, "a  b [2J c\u202ed"},
		"for a terminal":           {sender.BreaksOrTurns, "a  b [2J c d"},
	} {
		if got := sender.OneLine(typed, tc.away); got != tc.want {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
	}
}
