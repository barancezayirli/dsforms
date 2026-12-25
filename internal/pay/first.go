package pay

import (
	"fmt"
	"math"
	"strconv"
	"time"
)

var signs = map[string]string{"usd": "$", "eur": "€", "gbp": "£"}

// Shown is a sum as a page shows a price: "$1,234.50" and "$0", with the sign of the dollar,
// the euro and the pound, and the code behind any other currency as String has it.
func (m Money) Shown() string {
	sign, known := signs[m.Currency]
	switch {
	case !known || m.Amount < 0:
		return m.String()
	case m.Amount == 0:
		return sign + "0"
	}
	// The commas of sender.Count, which this package may not import (AGENTS.md §3).
	whole := strconv.FormatInt(m.Amount/100, 10)
	for at := len(whole) - 3; at > 0; at -= 3 {
		whole = whole[:at] + "," + whole[at:]
	}
	return fmt.Sprintf("%s%s.%02d", sign, whole, m.Amount%100)
}

// MaybeLater says that a sum that is due today may be taken with the next payment instead:
// what Stripe says of one that is less than twice the Smallest, and more than nothing.
func (m Money) MaybeLater() bool {
	least, known := Smallest(m.Currency)
	return m.Amount > 0 && (!known || m.Amount < 2*least)
}

// NextPayment is the first moment after now at which a month is paid: 10:00 UTC on a 1st, which
// is the 1st for whoever lives between Honolulu and Auckland.
func NextPayment(now time.Time) time.Time {
	now = now.UTC()
	at := time.Date(now.Year(), now.Month(), 1, 10, 0, 0, 0, time.UTC)
	if !at.After(now) {
		at = at.AddDate(0, 1, 0)
	}
	return at
}

// DaysLeft is what a price of so much a month costs at the first payment, from now until
// NextPayment. Stripe counts it as a share of one month that begins now, by the second: of 28
// days for somebody who comes on 31 January. Each price is rounded by itself.
func DaysLeft(monthly Money, now time.Time) Money {
	now = now.UTC().Truncate(time.Second)
	// The same day a month later, or the last one of a month that is too short.
	later := now.AddDate(0, 1, 0)
	if later.Day() != now.Day() {
		later = later.AddDate(0, 0, -later.Day())
	}
	share := float64(NextPayment(now).Sub(now)) / float64(later.Sub(now))
	return Money{Amount: int64(math.Round(float64(monthly.Amount) * share)), Currency: monthly.Currency}
}
