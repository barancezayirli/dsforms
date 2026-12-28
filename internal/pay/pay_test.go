package pay

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

// TestTheSmallestSumsAreStripes. They are from https://docs.stripe.com/currencies, 24 December
// 2026, in the smallest part of each currency.
func TestTheSmallestSumsAreStripes(t *testing.T) { // PAY-R16, design E27, review M1
	t.Parallel()
	for currency, want := range map[string]int64{
		"usd": 50, "eur": 50, "cad": 50, "aud": 50, "chf": 50, "nzd": 50, "sgd": 50, "gbp": 30, "sek": 300, "nok": 300, "dkk": 250,
		"pln": 200, "ron": 200, "aed": 200, "myr": 200, "hkd": 400, "czk": 1500, "huf": 17500, "jpy": 50,
	} {
		if got, known := Smallest(currency); got != want || !known {
			t.Errorf("of %s it is %d, known: %v, want %d", currency, got, known, want)
		}
	}
	for _, currency := range []string{"", "xyz", "us", "usd ", "50"} { // nothing is sold in what we don't know
		if got, known := Smallest(currency); got != 0 || known {
			t.Errorf("of %q it is %d, known: %v, want that it isn't known", currency, got, known)
		}
	}
}

// TestPaidAlreadyNamesItsSubscriptionToTheCallerAlone: the error reaches log lines, where no id
// of Stripe belongs, and whoever opened the page still learns which subscription it is.
func TestPaidAlreadyNamesItsSubscriptionToTheCallerAlone(t *testing.T) { // PAY-AC10, PAY-R15
	t.Parallel()
	const id = "sub_1MadeUp00000000000000001"
	err := fmt.Errorf("opening the page: %w", fmt.Errorf("stripepay: %w", PaidAlready{Subscription: id}))
	var already PaidAlready
	if !errors.As(err, &already) || already.Subscription != id {
		t.Errorf("found through a wrap is %q, want %q", already.Subscription, id)
	}
	for _, said := range []string{already.Error(), err.Error(), fmt.Sprintf("%v %+v %s %q", already, already, already, already)} {
		if strings.Contains(said, "sub_") || strings.Contains(said, "MadeUp") {
			t.Errorf("it says %q, which holds an id of Stripe", said)
		}
	}
	if !strings.Contains(err.Error(), "paid already") {
		t.Errorf("it says %q, want that it is paid already", err)
	}
}

// TestHowLongStripeSaysToWait is known to whoever asks again, through every wrap. Where Stripe says nothing, or something
// else went wrong, it is nothing.
func TestHowLongStripeSaysToWait(t *testing.T) { // PAY-R14, design E7, E24
	t.Parallel()
	wrapped := func(err error) error {
		return fmt.Errorf("reading the list: %w", errors.Join(ErrAway, fmt.Errorf("stripepay: %w", err)))
	}
	for what, tc := range map[string]struct {
		err  error
		busy bool
		wait time.Duration
	}{
		"it says seven seconds":  {wrapped(Busy(7 * time.Second)), true, 7 * time.Second},
		"it says no time":        {wrapped(Busy(0)), true, 0},
		"it is busy, by us":      {wrapped(ErrBusy), true, 0},
		"it is away":             {wrapped(ErrAway), false, 0},
		"it doesn't have it":     {wrapped(ErrMissing), false, 0},
		"nothing has gone wrong": {nil, false, 0},
	} {
		if is, wait := errors.Is(tc.err, ErrBusy), Wait(tc.err); is != tc.busy || wait != tc.wait {
			t.Errorf("design E7 %s: too many questions is %v, and to wait are %v; want %v and %v", what, is, wait, tc.busy, tc.wait)
		}
	}
	if err := Busy(time.Second); errors.Is(err, ErrAway) || errors.Is(err, ErrMissing) || err.Error() != ErrBusy.Error() {
		t.Errorf("design E7 too many questions is %q, and counts as something else too", err)
	}
}
