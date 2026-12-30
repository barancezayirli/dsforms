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

// Bought are the payments by which something was bought for the month that ends at until, the oldest
// first: each change whose money has not gone back, and the first payment of all.
func Bought(s Subscription, until time.Time) (all []Payment) {
	for _, p := range slices.Backward(s.Payments) {
		if p.Until.Equal(until) && !WentBack(p) && (p.Change || !p.From.After(s.Began)) {
			all = append(all, p)
		}
	}
	return all
}

// BeganWith is what the month after the one that ends at until was billed for, or should have been
// where a change went back. ok is false where no such bill is paid.
func BeganWith(s Subscription, until, asked time.Time) (prices []Price, ok bool) {
	for _, m := range Months(s, asked) {
		if m.Change || !m.Until.After(until) || m.From.Sub(until).Abs() > gap {
			continue
		}
		if len(m.Should) == 0 { // it went back since, and says all the same what it was for
			return m.Prices, true
		}
		return m.Should, true
	}
	return nil, false
}

// Before is what there was as the month ended that ends at until, by what there is now: without what was
// bought for a later one.
func Before(has []Price, s Subscription, until time.Time) []Price {
	return without(has, slices.DeleteFunc(slices.Clone(s.Payments), func(p Payment) bool { return !p.Change || !p.Until.After(until) }))
}

// without is what there was before these changes, the newest first, as far as what they brought is there.
func without(has []Price, changes []Payment) []Price {
	has = slices.Clone(has)
	for _, p := range changes {
		if !slices.ContainsFunc(p.Prices, func(one Price) bool { return holds(has, one) }) {
			continue
		}
		has = slices.DeleteFunc(has, func(one Price) bool { return holds(p.Prices, one) })
		for _, one := range p.Left {
			if !holds(has, one) {
				has = append(has, one)
			}
		}
	}
	return has
}

// LeftFor says that so much of the month's own payment went back that what is left of it is for these,
// which there are as it ends, and that it had paid for more.
func LeftFor(s Subscription, until time.Time, has []Price) bool {
	changes := changesOf(s, until)
	slices.Reverse(changes)
	began := without(has, changes)
	return slices.ContainsFunc(s.Payments, func(p Payment) bool {
		if p.Change || !p.Until.Equal(until) {
			return false
		}
		inAll, still := Beyond(p, began)
		carried, _ := Beyond(p, p.Prices)
		return !still && inAll.Amount > carried.Amount
	})
}
