package pay

import (
	"cmp"
	"math/bits"
	"slices"
	"time"
)

// span is some days that were paid for, in seconds.
type span struct{ from, until int64 }

// GoesBack is how much of a payment of a subscription that was ended is to be back, in all: the
// share of its days, by the second and rounded up to the cent, that others really paid for and
// keep, or that come after ended, which is zero while it isn't. Others are the payments of the
// organization's other subscriptions. One that is disputed or was paid back keeps no day, and of
// one that was paid back in part the days of what is kept count, from its first one on.
func GoesBack(p Payment, ended time.Time, others []Payment) Money {
	out := Money{Currency: p.Sum.Currency}
	from, until := p.From.Unix(), p.Until.Unix()
	if p.Sum.Amount <= 0 || until <= from {
		return out
	}
	var back []span
	if !ended.IsZero() {
		back = append(back, span{ended.Unix(), until})
	}
	for _, one := range others {
		kept := one.Sum.Amount - max(one.PaidBack.Amount, 0)
		begins := one.From.Unix()
		long := one.Until.Unix() - begins
		if one.Disputed || kept <= 0 || long <= 0 {
			continue
		}
		days, _ := share(long, kept, one.Sum.Amount)
		back = append(back, span{begins, begins + days})
	}
	slices.SortFunc(back, func(a, b span) int { return cmp.Compare(a.from, b.from) })
	// Each second counts once, however many cover it.
	days, seen := int64(0), from
	for _, one := range back {
		begins, ends := max(one.from, seen), min(one.until, until)
		if ends > begins {
			days, seen = days+ends-begins, ends
		}
	}
	whole, rest := share(p.Sum.Amount, days, until-from)
	if rest {
		whole++
	}
	out.Amount = whole
	return out
}

// share is all * part / whole, rounded down, for a part that is no more than the whole, and
// whether something was left over. It is counted in two words, so that no number is too large
// for the product.
func share(all, part, whole int64) (got int64, rest bool) {
	high, low := bits.Mul64(uint64(all), uint64(part))
	q, r := bits.Div64(high, low, uint64(whole))
	return int64(q), r > 0
}
