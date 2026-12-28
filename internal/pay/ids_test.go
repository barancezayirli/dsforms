package pay_test

import (
	"slices"
	"testing"

	"github.com/barancezayirli/formward/internal/pay"
)

// TestSameIDs: as often each, in whatever order; none is none, however it is written.
func TestSameIDs(t *testing.T) { // D4
	t.Parallel()
	for name, tc := range map[string]struct {
		a, b []string
		same bool
	}{
		"none and empty": {nil, []string{}, true},
		"another order":  {[]string{"a", "b"}, []string{"b", "a"}, true},
		"one twice":      {[]string{"a", "a"}, []string{"a"}, false},
		"twice in both":  {[]string{"a", "b", "a"}, []string{"a", "a", "b"}, true},
		"another one":    {[]string{"a"}, []string{"b"}, false},
	} {
		was := slices.Clone(tc.a)
		if pay.SameIDs(tc.a, tc.b) != tc.same || !slices.Equal(was, tc.a) {
			t.Errorf("D4 %s: %v and %v are the same: %v, or the list was reordered", name, was, tc.b, !tc.same)
		}
	}
	if got := pay.IDs(nil); got != nil {
		t.Errorf("D4 no prices have %v", got)
	}
	if got := pay.IDs([]pay.Price{{ID: "b"}, {ID: "a"}}); !slices.Equal(got, []string{"b", "a"}) {
		t.Errorf("D4 the ids are %v, want them in their order", got)
	}
}
