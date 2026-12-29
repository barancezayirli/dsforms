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

// TestSamePrices: two lists are the same where they have the same prices, each as often. What a price is by its id
// alone: what it came to, and whose it is, may be read at another time.
func TestSamePrices(t *testing.T) { // D7
	t.Parallel()
	plan, extra := pay.Price{ID: "plan", Product: "p1", Sum: pay.Money{Amount: 1, Currency: "usd"}}, pay.Price{ID: "extra", Product: "p2"}
	for name, tc := range map[string]struct {
		a, b []pay.Price
		same bool
	}{
		"none and none":                {nil, nil, true},
		"none and an empty one":        {nil, []pay.Price{}, true},
		"none and one":                 {nil, []pay.Price{plan}, false},
		"the same":                     {[]pay.Price{plan, extra}, []pay.Price{plan, extra}, true},
		"another order":                {[]pay.Price{plan, extra}, []pay.Price{extra, plan}, true},
		"one more":                     {[]pay.Price{plan}, []pay.Price{plan, extra}, false},
		"another one":                  {[]pay.Price{plan}, []pay.Price{extra}, false},
		"one twice":                    {[]pay.Price{plan, extra, extra}, []pay.Price{plan, extra}, false},
		"as many, and another twice":   {[]pay.Price{plan, extra, extra}, []pay.Price{plan, plan, extra}, false},
		"twice in both":                {[]pay.Price{extra, plan, extra}, []pay.Price{plan, extra, extra}, true},
		"the same id, read otherwise":  {[]pay.Price{plan}, []pay.Price{{ID: "plan"}}, true},
		"another id, and the same sum": {[]pay.Price{plan}, []pay.Price{{ID: "other", Product: plan.Product, Sum: plan.Sum}}, false},
	} {
		was, wasB := slices.Clone(tc.a), slices.Clone(tc.b)
		if got, back := pay.SamePrices(tc.a, tc.b), pay.SamePrices(tc.b, tc.a); got != tc.same || back != tc.same {
			t.Errorf("D7 %s: the same is %v, and the other way round %v, want %v", name, got, back, tc.same)
		}
		if !slices.Equal(was, tc.a) || !slices.Equal(wasB, tc.b) {
			t.Errorf("D7 %s: the lists were changed to %v and %v", name, tc.a, tc.b)
		}
	}
}
