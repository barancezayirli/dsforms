package pay

import "testing"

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
