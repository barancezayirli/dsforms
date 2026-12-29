package letter_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/letter"
)

const leaves = "https://forms.example.com/w/w1/leave/k3yOfHannah-_0123456789"

// TestAnEmailToAWaitlistEndsWithTheWayOut, in both versions, after everything else.
func TestAnEmailToAWaitlistEndsWithTheWayOut(t *testing.T) { // ACT-AC42, ACT-R20, email.waitlist
	t.Parallel()
	_, l := letter.ForWaitlist("Workshop places", "We open", "See https://boxworks.example/places", letter.Person{Name: "Hannah", Email: "hannah@example.com", Position: 3})
	without := render(t, l)
	without.NeverSays(t, "Leave the list")
	l.Leave = leaves
	e := render(t, l)
	e.Says(t, "We open", "You get this because you joined Workshop places", "Leave the list")
	if got, want := e.Page.Links(), []string{"https://boxworks.example/places", leaves}; !slices.Equal(got, want) {
		t.Errorf("ACT-R20 the styled version leads to %q, want %q", got, want)
	}
	if n := strings.Count(e.Text, leaves); n != 1 || !strings.Contains(e.Text, "Leave the list: "+leaves+"\n") {
		t.Errorf("ACT-R20 the plain version has the address %d times, and doesn't say what it is for:\n%s", n, e.Text)
	}
	if strings.Contains(e.Page.Text(), leaves) {
		t.Errorf("ACT-AC42 the styled version shows the address itself:\n%s", e.Page.Text())
	}
	e.LoadsNothing(t, "https://boxworks.example/places", leaves)
	// No email says at which website somebody joined.
	e.NeverSays(t, "joined Workshop places at")
}

// TestNoOwnerWritesOverTheWayOut: a name and a text that look like it are words beside it.
func TestNoOwnerWritesOverTheWayOut(t *testing.T) { // ACT-R20
	t.Parallel()
	for name, typed := range hostile {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, l := letter.ForWaitlist(typed, "We open", "Hello", letter.Person{Position: 3})
			l.Leave = leaves
			e := render(t, l)
			if got := e.Page.Links(); !slices.Equal(got, []string{leaves}) {
				t.Errorf("ACT-R20 in a list with this name the email leads to %q", got)
			}
			if name != "control characters" {
				e.Says(t, "Leave the list")
			}
		})
	}
}
