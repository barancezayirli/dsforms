package pay

import (
	"slices"
	"time"
)

// wentBack says that all of a payment went back. One of nothing is never gone.
func wentBack(p Payment) bool { return p.Sum.Amount > 0 && p.PaidBack.Amount >= p.Sum.Amount }

// ofMonth says that a payment was for days of the month of a moment, in UTC: whenever it was
// paid, and by the day it was paid where the days aren't known.
func ofMonth(p Payment, at time.Time) bool {
	from := p.From
	if from.IsZero() {
		from = p.At
	}
	a, b := from.UTC(), at.UTC()
	return a.Year() == b.Year() && a.Month() == b.Month()
}

// monthPaidBack says that all of what was paid for the running month itself went back: the plan
// is over then. A change in the middle of it, and an earlier month, end nothing.
func monthPaidBack(payments []Payment, asked time.Time) bool {
	return slices.ContainsFunc(payments, func(p Payment) bool { return !p.Change && wentBack(p) && ofMonth(p, asked) })
}

// undone is what counts once each change of the running month that was paid back in full is
// taken out: what it brought is gone, and what it took the place of is there again. The payments
// are the newest first. What a change brought and took is read against the payment before it.
// One that was bought once more since stands.
func undone(has []Price, payments []Payment, asked time.Time) []Price {
	for n, p := range payments {
		if !p.Change || !wentBack(p) || !ofMonth(p, asked) || n+1 == len(payments) {
			continue
		}
		again := slices.ContainsFunc(payments[:n], func(later Payment) bool {
			return !wentBack(later) && samePrices(later.Prices, p.Prices)
		})
		if again {
			continue
		}
		before := payments[n+1].Prices
		kept := slices.DeleteFunc(slices.Clone(has), func(one Price) bool { return holds(p.Prices, one) && !holds(before, one) })
		if len(kept) < len(has) {
			for _, one := range before {
				if !holds(p.Prices, one) && !holds(kept, one) {
					kept = append(kept, one)
				}
			}
		}
		has = kept
	}
	return has
}

func holds(all []Price, one Price) bool {
	return slices.ContainsFunc(all, func(p Price) bool { return p.ID == one.ID })
}

func samePrices(a, b []Price) bool {
	lacks := func(in []Price) func(Price) bool { return func(one Price) bool { return !holds(in, one) } }
	return !slices.ContainsFunc(a, lacks(b)) && !slices.ContainsFunc(b, lacks(a))
}

// disputedSince is since when the oldest dispute that is still open has had money with the
// bank, zero where there is none.
func disputedSince(payments []Payment) time.Time {
	var since time.Time
	for _, p := range payments {
		if p.Disputed && !wentBack(p) && (since.IsZero() || p.DisputedAt.Before(since)) {
			since = p.DisputedAt
		}
	}
	return since
}
