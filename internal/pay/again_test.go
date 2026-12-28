package pay

import (
	"slices"
	"testing"
)

// TestALatePurchaseAndTheWayBackFromItAreNoPurchases: of the three only the newer one is one. A late
// one that took money, or one whose way back isn't paid, is there as before.
func TestALatePurchaseAndTheWayBackFromItAreNoPurchases(t *testing.T) { // PAY-R8, Q7
	t.Parallel()
	change := func(wish string, sum int64) Payment {
		return Payment{Change: true, Wish: wish, Sum: Money{Amount: sum, Currency: "USD"}}
	}
	for what, one := range map[string]struct {
		has, want []string
		sums      map[string]int64
	}{
		"had again":               {[]string{Again("huge", "big"), "big", "huge", "older"}, []string{"huge", "older"}, map[string]int64{"huge": 100}},
		"not had again":           {[]string{"big", "huge"}, []string{"big", "huge"}, map[string]int64{"huge": 100}},
		"the late one took money": {[]string{Again("huge", "big"), "big", "huge"}, []string{Again("huge", "big"), "big", "huge"}, map[string]int64{"big": 5}},
	} {
		var has []Payment
		for _, wish := range one.has {
			has = append(has, change(wish, one.sums[wish]))
		}
		var got []string
		for _, p := range Purchases(has) {
			got = append(got, p.Wish)
		}
		if !slices.Equal(got, one.want) || len(has) != len(one.has) || has[0].Wish != one.has[0] {
			t.Errorf("%s: of %v there are %v, want %v", what, one.has, got, one.want)
		}
	}
}
