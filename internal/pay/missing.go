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

// wentInTime says that all of a payment went back while its days were still running: by when the money
// went back, and not by when somebody looks. Where Stripe says not when, it is by then.
func wentInTime(p Payment, asked time.Time) bool {
	back := p.WentBack
	if back.IsZero() {
		back = asked
	}
	return WentBack(p) && (p.Until.IsZero() || back.Before(p.Until))
}

// wentOtherwise says that all of a payment went back, and not just since it was beyond what
// should have been charged: by hand, or by the bank.
func wentOtherwise(p Payment) bool { return WentBack(p) && p.Ours < p.Sum.Amount }

// MonthGone is the month of which all went back before it was over, for which the plan is over:
// the running one, as Stripe has it, or the one before, where Stripe turned the month before
// anybody looked. A change in the middle of it, and an earlier month, end nothing.
func MonthGone(subscription Subscription, asked time.Time) (Payment, bool) {
	// A day short of a month before the running one's end: where the one before it ends.
	from := subscription.PaidUntil.AddDate(0, -1, -1)
	for _, p := range slices.Backward(subscription.Payments) {
		if !p.Change && wentOtherwise(p) && wentInTime(p, asked) && (subscription.PaidUntil.IsZero() || p.Until.IsZero() || !p.Until.Before(from)) {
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

// What somebody has and pays goes by when something happened at Stripe, never by when anybody
// looked. A change that went back before its month was over is as if it had never been, in that
// month and in those after it. So each month is what the one before it really ended with, seen
// through what was charged for it: a smaller plan, a stop or nothing may have been noted.

// Month is one of the months that are known, oldest first, with what it should have been for.
type Month struct {
	Payment // the zero one but for Prices and Until where it isn't charged yet, or not paid
	Should  []Price
}

// months walks them. gone are the prices of the changes of the months before the running one that
// went back.
func months(s Subscription, asked time.Time) (all []Month, gone []Price) {
	for _, p := range slices.Backward(s.Payments) {
		if !p.Change {
			all = append(all, Month{Payment: p, Should: p.Prices})
		}
	}
	if n := len(all); n > 0 && all[n-1].Until.Before(s.PaidUntil) {
		// The running one, of which nothing is known yet but what Stripe has for it.
		all = append(all, Month{Payment: Payment{Prices: s.Prices, From: all[n-1].Until, Until: s.PaidUntil}, Should: s.Prices})
	}
	for n := 1; n < len(all); n++ {
		before, this := all[n-1], &all[n]
		// Only the month straight before says anything: between others there is a gap.
		if this.From.Sub(before.Until).Abs() > 36*time.Hour {
			continue
		}
		// What it ended with as it was billed, and what it should have ended with.
		changes := changesOf(s, before.Until)
		ended, should := replayed(before.Prices, changes, nil), replayed(before.Should, changes, goneBy(asked))
		if samePrices(ended, should) {
			continue
		}
		if this.Should = wishWithout(this.Prices, ended, should, s.Payments); this.Should == nil {
			this.Should = should
		}
	}
	for _, before := range all[:max(len(all)-1, 0)] {
		for _, p := range changesOf(s, before.Until) {
			if goneBy(asked)(p) {
				gone = append(gone, p.Prices...)
			}
		}
	}
	return all, gone
}

func goneBy(asked time.Time) func(Payment) bool {
	return func(p Payment) bool { return wentInTime(p, asked) }
}

// changesOf are the changes of the month that ends then, the oldest first.
func changesOf(s Subscription, until time.Time) (all []Payment) {
	for _, p := range slices.Backward(s.Payments) {
		if p.Change && p.Until.Equal(until) {
			all = append(all, p)
		}
	}
	return all
}

// wishWithout is what is wished for a month without a change that went back: has is with it, and
// want without. It is nil where that is want. changes say what took the place of something: only
// where that goes is what it replaced wished again. An extra that goes brings nothing back.
func wishWithout(wish, has, want []Price, changes []Payment) []Price {
	without := func(all, those []Price) []Price {
		return slices.DeleteFunc(slices.Clone(all), func(one Price) bool { return holds(those, one) })
	}
	gone := without(has, want)
	kept := append([]Price{}, without(wish, gone)...)
	replaced := func(one Price) bool {
		return holds(gone, one) && slices.ContainsFunc(changes, func(p Payment) bool { return p.Change && len(p.Left) > 0 && holds(p.Prices, one) })
	}
	if slices.ContainsFunc(wish, replaced) { // what it had taken the place of is wished again
		kept = append(kept, without(without(want, has), kept)...)
	}
	if samePrices(kept, want) {
		return nil
	}
	return kept
}

// WishWithout is wishWithout for what is noted for a month to come, where nil says that nothing
// is noted.
func WishWithout(wish, has, want []Price, changes []Payment) []Price {
	if wish == nil {
		return nil
	}
	return wishWithout(wish, has, want, changes)
}

// replayed is what there is once the changes of a month are made, one after another, to what it
// began with. The invoice of a change names only what changed: a plan takes the place of the
// plan, an extra is one more or one less, and one that is left out is as if it had never been.
func replayed(began []Price, changes []Payment, left func(Payment) bool) []Price {
	has := slices.Clone(began)
	// stood is what there still is in the place of what a change that is left out brought.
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
	for _, p := range changes {
		if left != nil && left(p) {
			for _, one := range p.Prices {
				stood[one.ID] = p.Left
			}
			continue
		}
		for _, one := range p.Left {
			leaves(one)
		}
		for _, one := range p.Prices {
			if !holds(has, one) {
				has = append(has, one)
			}
		}
	}
	return has
}

// Undone is what there is once each change of the running month that was paid back in full is
// taken out. Where Stripe has none of what they brought, it is what Stripe has.
func Undone(subscription Subscription, asked time.Time) []Price {
	n := slices.IndexFunc(subscription.Payments, func(p Payment) bool { return !p.Change && p.Until.Equal(subscription.PaidUntil) })
	if n < 0 {
		return subscription.Prices
	}
	return without(subscription, subscription.Payments[n].Prices, changesOf(subscription, subscription.PaidUntil), nil, asked)
}

// Due is what there should be now, also where a change of the month before went back in its time
// and nobody could take it out before Stripe turned the month.
func Due(subscription Subscription, asked time.Time) []Price {
	all, gone := months(subscription, asked)
	n := len(all) - 1
	if n < 0 || !all[n].Until.Equal(subscription.PaidUntil) {
		return subscription.Prices
	}
	return without(subscription, all[n].Should, changesOf(subscription, all[n].Until), gone, asked)
}

// DueSince is when the month began that Due is wrong for since a change of the month before it,
// and zero where it is as the running month alone says.
func DueSince(subscription Subscription, asked time.Time) time.Time {
	all, gone := months(subscription, asked)
	if n := len(all) - 1; n > 0 && all[n].Until.Equal(subscription.PaidUntil) &&
		slices.ContainsFunc(subscription.Prices, func(one Price) bool { return holds(gone, one) }) {
		return all[n-1].Until
	}
	return time.Time{}
}

// without is what a month began with and these changes of it, but those that went back, where
// Stripe still has something of what went back, then or in gone. Else it is what Stripe has.
func without(s Subscription, began []Price, changes []Payment, gone []Price, asked time.Time) []Price {
	for _, p := range changes {
		if wentInTime(p, asked) {
			gone = append(gone, p.Prices...)
		}
	}
	if !slices.ContainsFunc(s.Prices, func(one Price) bool { return holds(gone, one) }) {
		return s.Prices
	}
	return replayed(began, changes, goneBy(asked))
}

// Beyond is how much of a month is to be back in all, these being what it should have been for,
// and whether some of that is still to go. It is what its invoice asked for beyond them, rounded
// to the cent, whether money or a credit paid it. Nothing is to go of one that is disputed, or of
// a month that went back otherwise. Of a change that went back all is to be back, also what a
// credit paid of it.
func Beyond(p Payment, should []Price) (inAll Money, still bool) {
	cost := func(all []Price) (n int64) {
		for _, one := range all {
			n += one.Sum.Amount
		}
		return n
	}
	inAll.Currency = p.Sum.Currency
	// A change that went back should have asked for nothing at all.
	if p.Change {
		inAll.Amount = p.Sum.Amount + p.ByCredit
		return inAll, !p.Disputed && inAll.Amount > p.PaidBack.Amount+p.ToBalance
	}
	was := cost(p.Prices)
	more := was - cost(should)
	if p.Invoice == "" || p.Disputed || wentOtherwise(p) || more <= 0 {
		return inAll, false
	}
	charged := p.Charged
	if charged == 0 {
		charged = was
	}
	inAll.Amount = (charged*more + was/2) / was
	return inAll, inAll.Amount > p.PaidBack.Amount+p.ToBalance
}

// Months are what was paid of a subscription, each with what it should have been for: the months,
// and the changes that went back and that a credit had paid a part of.
func Months(subscription Subscription, asked time.Time) []Month {
	all, _ := months(subscription, asked)
	all = slices.DeleteFunc(all, func(m Month) bool { return m.Invoice == "" })
	for _, p := range subscription.Payments {
		if p.Change && p.ByCredit > 0 && wentInTime(p, asked) {
			all = append(all, Month{Payment: p})
		}
	}
	return all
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
