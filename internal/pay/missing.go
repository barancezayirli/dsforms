package pay

import (
	"slices"
	"time"
)

// TriesAgain is when a payment that is missing since then is tried once more, on the seventh
// day, and EndsUnpaid when the two weeks are over in which all goes on (design E11).
func TriesAgain(since time.Time) time.Time { return since.Add(7 * 24 * time.Hour) }

// EndsUnpaid is described with TriesAgain.
func EndsUnpaid(since time.Time) time.Time { return since.Add(14 * 24 * time.Hour) }

// WentBack says that all of a payment went back. One of nothing is never gone.
func WentBack(p Payment) bool { return p.Sum.Amount > 0 && p.PaidBack.Amount >= p.Sum.Amount }

// gone says that all of a payment went back while its days were still running: by when the money
// went back, and not by when somebody looks. Where Stripe says not when, it is by then.
func gone(p Payment, asked time.Time) bool {
	back := p.WentBack
	if back.IsZero() {
		back = asked
	}
	return WentBack(p) && (p.Until.IsZero() || back.Before(p.Until))
}

// MonthGone is the month of which all went back before it was over, for which the plan is over:
// the running one, as Stripe has it, or the one before, where Stripe turned the month before
// anybody looked. A change in the middle of it, and an earlier month, end nothing.
func MonthGone(subscription Subscription, asked time.Time) (Payment, bool) {
	// A day short of a month before the running one's end: where the one before it ends.
	from := subscription.PaidUntil.AddDate(0, -1, -1)
	for _, p := range slices.Backward(subscription.Payments) {
		if !p.Change && gone(p, asked) && (subscription.PaidUntil.IsZero() || p.Until.IsZero() || !p.Until.Before(from)) {
			return p, true
		}
	}
	return Payment{}, false
}

// MonthPaidBack says that there is such a month.
func MonthPaidBack(subscription Subscription, asked time.Time) bool {
	_, is := MonthGone(subscription, asked)
	return is
}

// Undone is what there is once each change of the running month that was paid back in full is
// taken out. The invoice of a change names only what changed, so it goes from the month's own
// payment forward through the changes: a plan takes the place of the plan, an extra is one more
// or one less, and one that went back is as if it had never been. Where none went back, it is
// what Stripe has. The payments are the newest first.
func Undone(subscription Subscription, asked time.Time) []Price {
	payments := subscription.Payments
	month := slices.IndexFunc(payments, func(p Payment) bool { return !p.Change && p.Until.Equal(subscription.PaidUntil) })
	if month < 0 || !slices.ContainsFunc(payments[:month], func(p Payment) bool { return p.Change && WentBack(p) }) {
		return subscription.Prices
	}
	has := slices.Clone(payments[month].Prices)
	// stood is what there still is in the place of what a change that went back brought.
	stood := map[string][]Price{}
	var leaves func(one Price)
	leaves = func(one Price) {
		has = slices.DeleteFunc(has, func(p Price) bool { return p.ID == one.ID })
		instead := stood[one.ID]
		delete(stood, one.ID)
		for _, p := range instead {
			leaves(p)
		}
	}
	for _, p := range slices.Backward(payments[:month]) {
		switch {
		case !p.Change:
		case WentBack(p):
			for _, one := range p.Prices {
				stood[one.ID] = p.Left
			}
		default:
			for _, one := range p.Left {
				leaves(one)
			}
			for _, one := range p.Prices {
				if !holds(has, one) {
					has = append(has, one)
				}
			}
		}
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
		if p.Disputed && !WentBack(p) && (since.IsZero() || p.DisputedAt.Before(since)) {
			since = p.DisputedAt
		}
	}
	return since
}
