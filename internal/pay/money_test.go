package pay_test

import (
	"testing"

	"github.com/barancezayirli/formward/internal/pay"
)

func TestASumAsAPersonReadsIt(t *testing.T) { // T20
	t.Parallel()
	for sum, want := range map[pay.Money]string{
		{Amount: 1250, Currency: "usd"}: "12.50 USD",
		{Amount: 5, Currency: "eur"}:    "0.05 EUR",
		{Amount: -49, Currency: "usd"}:  "-0.49 USD",
		{Amount: 1100, Currency: "jpy"}: "1100 JPY",
	} {
		if got := sum.String(); got != want {
			t.Errorf("%d %s is %q, want %q", sum.Amount, sum.Currency, got, want)
		}
	}
}
