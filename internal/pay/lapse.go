package pay

import (
	"slices"
	"time"
)

// A dispute over a change alone (owner, 2026-12-27): where the bank hasn't decided when the two
// weeks are over, the change counts as lost from then on, and what was there before it stays.
// While a month is disputed all goes by the month.

// MonthDisputed says that the payment for a month is with the bank, undecided.
func MonthDisputed(s Subscription) bool {
	return slices.ContainsFunc(s.Payments, func(p Payment) bool { return !p.Change && p.Disputed && !WentBack(p) })
}

// decided is s as it counts at asked: each change whose dispute has run out is lost.
func decided(s Subscription, asked time.Time) Subscription {
	if MonthDisputed(s) {
		return s
	}
	for i, p := range s.Payments {
		if p.Change && p.Disputed && !asked.Before(EndsUnpaid(p.DisputedAt)) {
			s = lost(s, i)
		}
	}
	return s
}

// lost is s with the dispute of this payment lost, as of when the bank took the money.
func lost(s Subscription, i int) Subscription {
	s.Payments = slices.Clone(s.Payments)
	p := &s.Payments[i]
	p.Disputed, p.PaidBack, p.WentBack = false, p.Sum, p.DisputedAt
	return s
}

// disputeRuns is since when the dispute whose two weeks run has had the money with the bank,
// zero where there is none. That of a month goes before that of a change. alone says that it is
// of a change, and then without is what there is once it has run out. One that would take
// nothing with it, as where its plan has given way to another since, is no payment that is
// missing.
func disputeRuns(s Subscription, asked time.Time) (since time.Time, without []Price, alone bool) {
	if MonthDisputed(s) {
		return disputedSince(slices.DeleteFunc(slices.Clone(s.Payments), func(p Payment) bool { return p.Change })), nil, false
	}
	has := Due(s, asked)
	// The newest is first, and the oldest runs out first.
	for i, p := range slices.Backward(s.Payments) {
		if !p.Disputed || WentBack(p) {
			continue
		}
		if after := Due(lost(s, i), asked); !samePrices(has, after) {
			return p.DisputedAt, after, true
		}
	}
	return time.Time{}, nil, false
}

// lapsing is these prices with a mark on each that isn't there without the disputed change, and
// with it the product that takes its place, where one does.
func lapsing(prices, without []Price) []Price {
	out := slices.Clone(prices)
	comes := ""
	if i := slices.IndexFunc(without, func(p Price) bool { return !holds(prices, p) }); i >= 0 {
		comes = without[i].Product
	}
	for i := range out {
		if !holds(without, out[i]) {
			out[i].Lapses, out[i].For = true, comes
		}
	}
	return out
}
