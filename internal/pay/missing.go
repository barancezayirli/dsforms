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

// WentBack says that all of a payment went back, or counts as gone since it lapsed. One of
// nothing is never gone.
func WentBack(p Payment) bool { return p.Lapsed || p.Undone || allBack(p) }

// Gone says of a change that nothing of it is to be taken for bought: it was undone, or all of
// its money is back. A part paid back changes nothing.
func Gone(p Payment) bool { return p.Undone || allBack(p) }

// allBack says that the money itself has gone back, all of it.
func allBack(p Payment) bool { return p.Sum.Amount > 0 && p.PaidBack.Amount >= p.Sum.Amount }

// oursStill says of a change that lapsed that its money hasn't gone back.
func oursStill(p Payment) bool { return p.Lapsed && !allBack(p) }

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

// MonthGone is the month of which all went back before it was over, since which the plan is over,
// however long ago that was. A change in the middle of a month ends nothing.
func MonthGone(subscription Subscription, asked time.Time) (Payment, bool) {
	all, _ := months(subscription, asked)
	if i := slices.IndexFunc(all, func(m Month) bool { return gone(m.Payment, asked) }); i >= 0 {
		return all[i].Payment, true
	}
	return Payment{}, false
}

// MonthPaidBack says that there is such a month.
func MonthPaidBack(subscription Subscription, asked time.Time) bool {
	_, is := MonthGone(subscription, asked)
	return is
}

// gone says that all of a month went back while it ran.
func gone(p Payment, asked time.Time) bool { return wentOtherwise(p) && wentInTime(p, asked) }

// What somebody has and pays goes by when something happened at Stripe, never by when anybody
// looked. A change that went back before its month was over is as if it had never been, in that
// month and in those after it. So each month is what the one before it really ended with, seen
// through what was charged for it: a smaller plan, a stop or nothing may have been noted.

// Month is one of the months that are known, oldest first, with what it should have been for.
type Month struct {
	Payment // the zero one but for Prices and Until where it isn't charged yet, or not paid
	Should  []Price
}

// months is the one walk over them, and what is asked about them is asked of it. over says that
// one of them went back whole in its time: from that one on there should have been nothing.
func months(s Subscription, asked time.Time) (all []Month, over bool) {
	s = decided(s, asked)
	for _, p := range slices.Backward(s.Payments) {
		if !p.Change {
			all = append(all, Month{Payment: p, Should: p.Prices})
		}
	}
	if n := len(all); n > 0 && all[n-1].Until.Before(s.PaidUntil) {
		// The running one, of which nothing is known yet but what Stripe has for it.
		all = append(all, Month{Payment: Payment{Prices: s.Prices, From: all[n-1].Until, Until: s.PaidUntil}, Should: s.Prices})
	}
	for n := range all {
		this := &all[n]
		if over = over || gone(this.Payment, asked); over {
			this.Should = nil
			continue
		}
		// Only the month straight before says anything: between others there is a gap.
		if n == 0 || this.From.Sub(all[n-1].Until).Abs() > 36*time.Hour {
			continue
		}
		// What it ended with as it was billed, and what it should have ended with.
		before := all[n-1]
		changes := changesOf(s, before.Until)
		ended, should := replayed(before.Prices, changes, nil), replayed(before.Should, changes, goneBy(asked))
		if samePrices(ended, should) {
			continue
		}
		if this.Should = wishWithout(this.Prices, ended, should, s.Payments); this.Should == nil {
			this.Should = should
		}
	}
	return all, over
}

// running is the month that Stripe has now, where anything is known of it.
func running(s Subscription, all []Month) (Month, bool) {
	if n := len(all); n > 0 && all[n-1].Until.Equal(s.PaidUntil) {
		return all[n-1], true
	}
	return Month{}, false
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

// Undone is what there is by the running month alone, once each change of it that was paid back
// in full is taken out.
func Undone(subscription Subscription, asked time.Time) []Price {
	subscription = decided(subscription, asked)
	all, _ := months(subscription, asked)
	month, is := running(subscription, all)
	if !is {
		return subscription.Prices
	}
	return mended(subscription, month.Payment, month.Prices, asked)
}

// Due is what there should be now, also where a change of an earlier month went back in its time
// and nobody could take it out before Stripe turned the month.
func Due(subscription Subscription, asked time.Time) []Price {
	subscription = decided(subscription, asked)
	all, over := months(subscription, asked)
	month, is := running(subscription, all)
	switch {
	case over:
		return nil
	case !is:
		return subscription.Prices
	}
	return mended(subscription, month.Payment, month.Should, asked)
}

// DueSince is when the month began that runs now, where it was charged for something else than it
// should have been, and zero where it wasn't.
func DueSince(subscription Subscription, asked time.Time) time.Time {
	all, _ := months(subscription, asked)
	if month, is := running(subscription, all); is && !samePrices(month.Prices, month.Should) {
		return month.From
	}
	return time.Time{}
}

// mended is what there should be in a month that was billed for its prices and should have been
// for these. Where Stripe has nothing of what was billed beyond that, any more or at all, it is
// what Stripe has: the month is mended there, perhaps to what was noted for it.
func mended(s Subscription, month Payment, should []Price, asked time.Time) []Price {
	changes := changesOf(s, month.Until)
	billed, is := replayed(month.Prices, changes, nil), replayed(should, changes, goneBy(asked))
	// Also what a change brought that went back and had given way to another since: Stripe can
	// have it again once that one was taken out.
	came := func(one Price) bool {
		return holds(billed, one) || slices.ContainsFunc(changes, func(p Payment) bool { return wentInTime(p, asked) && holds(p.Prices, one) })
	}
	beyond := func(one Price) bool { return came(one) && !holds(is, one) }
	if !slices.ContainsFunc(s.Prices, beyond) {
		return s.Prices
	}
	return is
}

// Beyond is how much of a month is to be back in all, these being what it should have been for,
// and whether some of that is still to go. It is what its invoice asked for beyond them, rounded
// to the cent, whether money or a credit paid it. Nothing is to go of one that is disputed, or of
// a month that went back otherwise. So is what lines of our own putting back added to a month
// (Carried). Of a change that went back all is to be back, also what a
// credit paid of it.
func Beyond(p Payment, should []Price) (inAll Money, still bool) {
	cost := func(all []Price) (n int64) {
		for _, one := range all {
			n += one.Sum.Amount
		}
		return n
	}
	inAll.Currency = p.Sum.Currency
	// A change that went back should have asked for nothing at all. Of one that lapsed and whose
	// money is still ours, what was paid for it stays.
	if oursStill(p) || p.Undone {
		return inAll, false
	}
	if p.Change {
		inAll.Amount = p.Sum.Amount + p.ByCredit
		return inAll, !p.Disputed && inAll.Amount > p.PaidBack.Amount+p.ToBalance
	}
	was := cost(p.Prices)
	more := was - cost(should)
	added := max(p.Carried, 0)
	if p.Invoice == "" || p.Disputed || wentOtherwise(p) || more <= 0 && added == 0 {
		return inAll, false
	}
	charged := p.Charged
	if charged == 0 {
		charged = was
	}
	inAll.Amount = added
	if more > 0 {
		inAll.Amount += (charged*more + was/2) / was
	}
	return inAll, inAll.Amount > p.PaidBack.Amount+p.ToBalance
}

// Months are what was paid of a subscription, each with what it should have been for: the months,
// and the changes that went back and that a credit had paid a part of.
func Months(subscription Subscription, asked time.Time) []Month {
	subscription = decided(subscription, asked)
	all, _ := months(subscription, asked)
	all = slices.DeleteFunc(all, func(m Month) bool { return m.Invoice == "" })
	for _, p := range subscription.Payments {
		if p.Change && !oursStill(p) && !p.Undone && p.ByCredit > 0 && wentInTime(p, asked) {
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
