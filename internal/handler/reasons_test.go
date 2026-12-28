package handler

import (
	"errors"
	"net/http/httptest"
	"testing"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/auth"
	"github.com/barancezayirli/formward/internal/screen"
	"github.com/barancezayirli/formward/internal/store"
)

// marked is a store whose every message was marked by an agent of ada.
type marked struct{ broken error }

func (m marked) SubmissionSignals(id string) ([]store.SpamSignal, error) {
	return []store.SpamSignal{{Check: screen.CheckManual, Match: store.MarkedBy("ada", "of "+id)}}, m.broken
}

// TestTheReasonsOfAMessageAreReadAsWhoeverAsks: whose the marks are is asked once for them all.
// Where that can't be read no reason is given, for it might name a token of somebody else.
func TestTheReasonsOfAMessageAreReadAsWhoeverAsks(t *testing.T) { // ORG-AC12, ORG-AC15
	t.Parallel()
	r := httptest.NewRequest("GET", "/", nil)
	r = r.WithContext(auth.WithUser(r.Context(), access.User{ID: "mia"}))
	var asked []string
	says := func(broken error) *Base {
		return &Base{Marks: func(userID string) (store.Marks, error) {
			asked = append(asked, userID)
			return func(person string) (string, bool) { return person + "@people.example", false }, broken
		}}
	}
	reasons := says(nil).reasonsOf(r, marked{})
	for _, id := range []string{"m1", "m2"} {
		if got, err := reasons(id); err != nil || len(got) != 1 || got[0].Match != "marked by an agent of ada@people.example" {
			t.Errorf("ORG-AC12 mia reads of %s %+v, %v", id, got, err)
		}
	}
	if len(asked) != 1 || asked[0] != "mia" {
		t.Errorf("ORG-AC12 whose marks they are was asked for %q, want once, for mia", asked)
	}
	unread := errors.New("zz")
	if got, err := says(unread).reasonsOf(r, marked{})("m1"); !errors.Is(err, unread) || got != nil {
		t.Errorf("ORG-AC12 where it can't be read whose they are, she reads %+v, %v", got, err)
	}
	if _, err := says(nil).reasonsOf(r, marked{unread})("m1"); !errors.Is(err, unread) {
		t.Errorf("T15-AC2 reasons that can't be read are %v", err)
	}
	if got, err := (&Base{}).reasonsOf(r, marked{})("m1"); err != nil || got[0].Match != store.MarkedBy("ada", "of m1") {
		t.Errorf("ORG-AC29 on an install a mark reads %+v, %v, want it as it was written", got, err)
	}
}
