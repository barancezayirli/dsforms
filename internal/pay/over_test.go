package pay_test

import (
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/pay"
)

// TestOverIsAnEndThatIsThereWithNothingAfterIt, from that moment on and while the subscription
// still counts as paid.
func TestOverIsAnEndThatIsThereWithNothingAfterIt(t *testing.T) { // PAY-AC7, PAY-R14
	t.Parallel()
	first := time.Date(2027, time.April, 1, 0, 0, 0, 0, time.UTC)
	ends := pay.Standing{State: pay.Active, NextAt: first}
	late, changes, ended, runs := ends, ends, ends, ends
	late.State, changes.Next, ended.State, runs.NextAt = pay.Late, []pay.Price{{ID: "price_1"}}, pay.Ended, time.Time{}
	for what, tc := range map[string]struct {
		s    pay.Standing
		at   time.Time
		over bool
	}{
		"a second before":   {ends, first.Add(-time.Second), false},
		"as it comes":       {ends, first, true},
		"later":             {ends, first.Add(time.Hour), true},
		"late with a month": {late, first, true},
		"another one comes": {changes, first, false},
		"nothing is noted":  {runs, first, false},
		"it has ended":      {ended, first, false},
	} {
		if got := tc.s.Over(tc.at); got != tc.over {
			t.Errorf("%s: over is %v, want %v", what, got, tc.over)
		}
	}
}

// TestAStandingTurnsByTheClockAlone: what was noted begins at its moment, with nobody who wrote anything since.
func TestAStandingTurnsByTheClockAlone(t *testing.T) { // PAY-R14, design E9, E22
	t.Parallel()
	first := at("2027-04-01 00:00:00")
	paid := pay.Standing{State: pay.Active, Prices: []pay.Price{big, mail}}
	less, ends := paid, paid
	less.Next, less.NextAt, ends.NextAt = []pay.Price{small}, first, first
	for what, tc := range map[string]struct {
		s             pay.Standing
		before, after string
	}{
		"nothing is noted":        {paid, "big mail", "big mail"},
		"a smaller plan is noted": {less, "big mail, from 2027-04-01 00:00:00 small", "small"},
		"the end is noted":        {ends, "big mail, from 2027-04-01 00:00:00 ", ""},
	} {
		for now, want := range map[time.Time]string{first.Add(-time.Second): tc.before, first: tc.after, first.AddDate(0, 1, 0): tc.after} {
			if got := gives(tc.s.At(now)); got != want {
				t.Errorf("design E22 where %s it has %q at %v, want %q", what, got, now, want)
			}
		}
	}
}
