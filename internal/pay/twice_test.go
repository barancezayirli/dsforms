package pay_test

import (
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/pay"
)

// TestOnlyDaysThatWerePaidTwiceComeBack. The sums are counted by hand: April has 30 days, so a day
// of 3000 is 100.
func TestOnlyDaysThatWerePaidTwiceComeBack(t *testing.T) { // PAY-AC32, design E6, review S1
	t.Parallel()
	april := func(day, hour int) time.Time { return time.Date(2027, time.April, day, hour, 0, 0, 0, time.UTC) }
	may := time.Date(2027, time.May, 1, 10, 0, 0, 0, time.UTC)
	for what, tc := range map[string]struct {
		from, until, other time.Time
		sum, back          int64
	}{
		"there from its first day on":       {april(1, 10), may, april(1, 10), 3000, 3000},
		"there before it":                   {april(12, 0), may, april(1, 10), 1900, 1900},
		"there months before it":            {april(1, 10), may, april(1, 10).AddDate(0, -7, 0), 3000, 3000},
		"three days before the end":         {april(1, 10), may, april(28, 10), 3000, 300},
		"in the middle":                     {april(1, 10), may, april(16, 10), 3000, 1500},
		"an hour after it":                  {april(1, 10), may, april(1, 11), 3000, 2996}, // 2995.83
		"a second before the end":           {april(1, 10), may, may.Add(-time.Second), 3000, 1},
		"as it ends":                        {april(1, 10), may, may, 3000, 0},
		"after it":                          {april(1, 10), may, may.AddDate(0, 2, 0), 3000, 0},
		"a change in the middle of a month": {april(16, 10), may, april(28, 10), 1500, 300},
		"a third of a cent":                 {april(1, 10), may, april(21, 10), 100, 34},
		"nothing was paid":                  {april(1, 10), may, april(16, 10), 0, 0},
		"money came back to the customer":   {april(1, 10), may, april(16, 10), -500, 0},
		"a large sum":                       {april(1, 10), may, april(16, 10), 99_999_999_999, 50_000_000_000},
		"no days are known":                 {time.Time{}, time.Time{}, april(16, 10), 3000, 0},
		"its days end before they begin":    {may, april(1, 10), april(16, 10), 3000, 0},
		"it isn't known since when":         {april(1, 10), may, time.Time{}, 3000, 0},
	} {
		// What came back already changes nothing of how much it is in all.
		for _, already := range []int64{0, 100, 3000} {
			p := pay.Payment{From: tc.from, Until: tc.until, At: tc.from.Add(9 * 24 * time.Hour), Sum: pay.Money{Amount: tc.sum, Currency: "usd"}, PaidBack: pay.Money{Amount: already, Currency: "usd"}}
			if got := pay.PaidTwice(p, tc.other); got != (pay.Money{Amount: tc.back, Currency: "usd"}) {
				t.Errorf("PAY-AC32 the other one %s: of %d there are %+v to be back, want %d", what, tc.sum, got, tc.back)
			}
		}
	}
}
