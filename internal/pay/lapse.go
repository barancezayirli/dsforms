package pay

import (
	"slices"
	"time"
)

// A dispute over a change (owner, 2026-12-27): where the bank hasn't decided when the two
// weeks are over, the change counts as lost for good, and what was there before it stays.
// All of it goes by when it happened at Stripe: a later "won" brings nothing back, and neither
// does a month that is disputed later. One that was disputed before the two weeks were over
// goes first, and all goes by the month while it is.

// MonthDisputed says that the payment for a month is with the bank, undecided.
func MonthDisputed(s Subscription) bool {
	return slices.ContainsFunc(s.Payments, func(p Payment) bool { return openMonth(p) })
}

func openMonth(p Payment) bool { return !p.Change && p.Disputed && !WentBack(p) }

// ranOut says that the two weeks of a dispute over this change are over at asked without a
// decision in time, and since when the bank had the money then.
func ranOut(p Payment, asked time.Time) (taken time.Time, is bool) {
	switch {
	case !p.Change:
	case !p.WonBack.IsZero() && !p.WonBack.Before(EndsUnpaid(p.WonTaken)):
		return p.WonTaken, true
	case p.Disputed && !asked.Before(EndsUnpaid(p.DisputedAt)):
		return p.DisputedAt, true
	}
	return time.Time{}, false
}

// decided is s as it counts at asked: each change whose dispute has run out is lost.
func decided(s Subscription, asked time.Time) Subscription {
	for i, p := range s.Payments {
		taken, is := ranOut(p, asked)
		before := func(m Payment) bool { return openMonth(m) && m.DisputedAt.Before(EndsUnpaid(taken)) }
		if is && !slices.ContainsFunc(s.Payments, before) {
			s = lost(s, i, taken)
		}
	}
	return s
}

// lost is s with the dispute of this payment lost, as of when the bank took the money.
func lost(s Subscription, i int, taken time.Time) Subscription {
	s.Payments = slices.Clone(s.Payments)
	p := &s.Payments[i]
	p.Disputed, p.PaidBack, p.WentBack, p.WonTaken, p.WonBack = false, p.Sum, taken, time.Time{}, time.Time{}
	return s
}

// running is the dispute whose two weeks run, the zero one where there is none.
type dispute struct {
	since time.Time // since when the bank has had the money
	paid  time.Time // when that was paid
	// alone says that it is of a change, and then without is what there is once its day is over.
	alone   bool
	without []Price
}

// disputeRuns is that dispute. One of a month goes before one of a change. Of the changes it is
// the first day on which something goes, with all that goes on it: a dispute that would take
// nothing, as where its plan has given way to another since, is no payment that is missing.
func disputeRuns(s Subscription, asked time.Time) (out dispute) {
	if MonthDisputed(s) {
		for _, p := range s.Payments {
			if openMonth(p) && (out.since.IsZero() || p.DisputedAt.Before(out.since)) {
				out.since, out.paid = p.DisputedAt, p.At
			}
		}
		return out
	}
	var open []int
	for i, p := range s.Payments {
		if p.Change && p.Disputed && !WentBack(p) {
			open = append(open, i)
		}
	}
	// The one that runs out first is first.
	slices.SortStableFunc(open, func(a, b int) int { return s.Payments[a].DisputedAt.Compare(s.Payments[b].DisputedAt) })
	day := func(i int) time.Time { return EndsUnpaid(s.Payments[i].DisputedAt).UTC().Truncate(24 * time.Hour) }
	has, then, first := Due(s, asked), s, -1
	for n, i := range open {
		then = lost(then, i, s.Payments[i].DisputedAt)
		if first < 0 {
			first = i
		}
		if n+1 < len(open) && day(open[n+1]).Equal(day(i)) {
			continue // the rest of the day
		}
		if after := Due(then, asked); !samePrices(has, after) {
			// The clock is that of the last of the day, so that nothing is told anew as the
			// others run out; the payment that is named is that of the first.
			return dispute{since: s.Payments[i].DisputedAt, paid: s.Payments[first].At, alone: true, without: after}
		}
		first = -1
	}
	return out
}

// marked is these prices with what is said of the dispute that runs: when its payment was
// made, and, of one over a change, which of them aren't there once its day is over and the
// product that takes the place of one.
func marked(prices []Price, d dispute) []Price {
	out := slices.Clone(prices)
	comes := ""
	if i := slices.IndexFunc(d.without, func(p Price) bool { return !holds(prices, p) }); i >= 0 {
		comes = d.without[i].Product
	}
	for i := range out {
		out[i].DisputedPaid = d.paid.Unix()
		if d.alone && !holds(d.without, out[i]) {
			out[i].Lapses, out[i].For = true, comes
		}
	}
	return out
}
