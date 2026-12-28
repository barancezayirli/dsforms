package pay_test

import (
	"testing"

	"github.com/barancezayirli/formward/internal/pay"
)

// TestSumOfPrices: in the currency of the last one, and in the given one where there is none.
func TestSumOfPrices(t *testing.T) { // D3
	t.Parallel()
	of := func(cents int64, in string) pay.Price { return pay.Price{Sum: pay.Money{Amount: cents, Currency: in}} }
	for name, tc := range map[string]struct {
		prices []pay.Price
		want   pay.Money
	}{
		"none":        {nil, pay.Money{Currency: "usd"}},
		"one":         {[]pay.Price{of(3, "eur")}, pay.Money{Amount: 3, Currency: "eur"}},
		"one twice":   {[]pay.Price{of(3, "eur"), of(3, "eur")}, pay.Money{Amount: 6, Currency: "eur"}},
		"another one": {[]pay.Price{of(3, "eur"), of(4, "gbp")}, pay.Money{Amount: 7, Currency: "gbp"}},
	} {
		if got := pay.Sum("usd", tc.prices); got != tc.want {
			t.Errorf("D3 %s comes to %v, want %v", name, got, tc.want)
		}
	}
}
