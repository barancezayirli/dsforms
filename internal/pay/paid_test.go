package pay_test

import (
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/pay"
)

// TestWhatTheMonthAfterOneBeganWith is by the bill of that very month. That of a later one says nothing of it, as after a month
// that was free, and one whose money went back says all the same what it was for. The driver is in months_test.go.
func TestWhatTheMonthAfterOneBeganWith(t *testing.T) { // LCH-R15, design E19, E32
	t.Parallel()
	small, both := []pay.Price{small}, []pay.Price{small, mail}
	wentBack := ofMonth(1, both...)
	wentBack.PaidBack = usd(costs(both))
	for what, tc := range map[string]struct {
		s    pay.Subscription
		want string
		ok   bool
	}{
		"billed":                           {until(1, small, ofMonth(0, small...), ofMonth(1, both...)), called(both), true},
		"billed, and the one after it too": {until(2, small, ofMonth(0, small...), ofMonth(1, both...), ofMonth(2, small...)), called(both), true},
		"billed, and its money went back":  {until(1, both, ofMonth(0, small...), wentBack), called(both), true},
		"not billed":                       {until(0, small, ofMonth(0, small...)), "", false},
		"not billed, the one after it is":  {until(2, both, ofMonth(0, small...), ofMonth(2, both...)), "", false},
	} {
		got, ok := pay.BeganWith(tc.s, ofMonth(0).Until, tc.s.PaidUntil.Add(-24*time.Hour))
		if called(got) != tc.want || ok != tc.ok {
			t.Errorf("LCH-R15 where April is %s it began with %q, %v, want %q, %v", what, called(got), ok, tc.want, tc.ok)
		}
	}
}

// TestWhatThereWasBeforeALaterMonthBrought anything: what was bought in April is taken out of what there is, with what it
// took the place of put back, and what was bought in March stays.
func TestWhatThereWasBeforeALaterMonthBrought(t *testing.T) { // LCH-R15, design E19
	t.Parallel()
	inMarch := changed(9, 1500, []pay.Price{small}, big)
	for what, tc := range map[string]struct {
		has   []pay.Price
		later []pay.Payment
		want  string
	}{
		"nothing":      {[]pay.Price{big}, nil, called([]pay.Price{big})},
		"Email":        {[]pay.Price{big, mail}, []pay.Payment{inMonth(1, changed(9, 400, []pay.Price{big}, mail))}, called([]pay.Price{big})},
		"another plan": {[]pay.Price{small}, []pay.Payment{inMonth(1, changed(9, 400, []pay.Price{big}, small))}, called([]pay.Price{big})},
	} {
		s := until(1, tc.has, append([]pay.Payment{ofMonth(0, small), inMarch}, tc.later...)...)
		if got := called(pay.Before(tc.has, s, ofMonth(0).Until)); got != tc.want {
			t.Errorf("LCH-R15 where April brought %s there was %q before it, want %q", what, got, tc.want)
		}
	}
}
