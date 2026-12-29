package letter_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/letter"
)

// What of a typed name may stand in an email to a stranger (T42 of phase 4; ACT-AC37, design E31). The
// names are those of fill_test.go: each reads here as it does in the emails of a waitlist, which are
// made with the same rule. What the email of a freebie says is in freebie_name_test.go of the root.

func TestWhatOfATypedNameMayStandInAnEmail(t *testing.T) { // ACT-AC37, E31
	t.Parallel()
	is := func(typed, want string) {
		t.Helper()
		if got := letter.Name(typed); got != want {
			t.Errorf("ACT-AC37 of the name %q there is %q, want %q", typed, got, want)
		}
		if got := called(t, typed); got != want {
			t.Errorf("ACT-AC37 of the name %q an email of a waitlist has %q, want %q", typed, got, want)
		}
	}
	for _, name := range slices.Concat(leftOut(), []string{"", " ", "\u00a0\u3000", "\u202e\u200b"}) {
		is(name, "")
	}
	for typed, want := range kept {
		is(typed, want)
	}
	for _, name := range asTyped {
		is(name, name)
	}
	is(strings.Repeat("Ayşe ", 12), strings.TrimSpace(strings.Repeat("Ayşe ", 12))) // 59 and a blank
	// What it gives can be given again: the same rule asked twice changes nothing.
	for _, name := range slices.Concat(asTyped, slices.Collect(func(yield func(string) bool) {
		for _, reads := range kept {
			if !yield(reads) {
				return
			}
		}
	})) {
		if len([]rune(name)) <= 60 {
			is(letter.Name(name), name)
		}
	}
}
