package pay

import (
	"slices"
	"time"
)

// Paid is a payment that Stripe lists: whose it was, and when it was paid.
type Paid struct {
	Customer string
	At       time.Time
}

// PaidFor is what was paid for the month that ends at until, as its invoices say: the month's own,
// with each change in it whose money has not gone back. Where the month was charged for something
// else than it should have been, it is what it should have been for: what is beyond that goes
// back, and is told of where it can't. A zero until is the newest month there is. ok is false
// where no invoice of such a month is paid.
func PaidFor(s Subscription, until time.Time, asked time.Time) (prices []Price, ok bool) {
	all, _ := months(s, asked)
	for _, month := range slices.Backward(all) {
		if month.Invoice != "" && !WentBack(month.Payment) && (until.IsZero() || month.Until.Equal(until)) {
			return replayed(month.Should, changesOf(s, month.Until), WentBack), true
		}
	}
	return nil, false
}

// WonTooLate says of a payment that its dispute was won after it had counted as lost.
func WonTooLate(p Payment) bool {
	return !p.WonBack.IsZero() && p.WonBack.After(EndsUnpaid(p.WonTaken))
}
