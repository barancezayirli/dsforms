package pay

import (
	"errors"
	"fmt"
	"strings"
	"testing"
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
