package service_test

import (
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/pay"
)

// TestWhatWasRefusedCountsAsTried: by Stripe's id of the way of paying, so that another is tried
// at once, also one that looks the same. Where nothing says what was refused, none counts.
func TestWhatWasRefusedCountsAsTried(t *testing.T) { // T27 H6, H9
	t.Parallel()
	visa, other := pay.Card{Kind: "card", Brand: "visa", Last4: "0341"}, pay.Card{Kind: "card", Brand: "visa", Last4: "7726"}
	for name, tc := range map[string]struct {
		refused pay.Card
		method  string
		confirm bool
		tried   string
	}{
		"Stripe's id of it":                 {refused: visa, method: "pm_old", tried: "pm_old"},
		"the one that is there":             {refused: visa, method: "pm_new", tried: "pm_new"},
		"the card that is there, by looks":  {refused: visa, tried: "pm_new"},
		"another than the one there":        {refused: other, tried: "card/visa/7726"},
		"none is known":                     {tried: ""},
		"none, and the bank asks about one": {confirm: true, tried: "pm_new"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w, id := soldWorld(t)
			s := w.paid("small")
			s.State, s.Failed, s.Invoice, s.Confirm = pay.Late, w.now, "in_1", tc.confirm
			s.Card, s.Method, s.Refused, s.RefusedMethod = visa, "pm_new", tc.refused, tc.method
			w.standsAs(id, s)
			if tc.method != "" { // a later look, to which the bank's answer isn't known, forgets none of it
				s.Refused, s.RefusedMethod = pay.Card{}, ""
				w.now = w.now.Add(time.Hour)
				s.Asked = w.now
				w.standsAs(id, s)
			}
			kept, err := w.Missing(id)
			w.must(err)
			if kept.Tried != tc.tried || kept.Refused != tc.refused {
				t.Errorf("tried is %q and refused %+v, want %q and %+v", kept.Tried, kept.Refused, tc.tried, tc.refused)
			}
		})
	}
}
