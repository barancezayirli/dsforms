package pay

import (
	"math/bits"
	"time"
)

// PaidTwice is how much of a payment is to be back, in all, where another subscription is paid
// for from a moment on: the share of its days that the two have in common, by the second, and
// rounded up to the cent. That is the whole sum where the other one was there from its first day
// on, and nothing where its days were over before.
func PaidTwice(p Payment, other time.Time) Money {
	out := Money{Currency: p.Sum.Currency}
	from, until := p.From.Unix(), p.Until.Unix()
	if other.IsZero() || p.Sum.Amount <= 0 || until <= from {
		return out
	}
	start := max(from, other.Unix())
	if start >= until {
		return out
	}
	// In two words, so that no sum is too large for the product.
	days := uint64(until - from)
	high, low := bits.Mul64(uint64(p.Sum.Amount), uint64(until-start))
	whole, rest := bits.Div64(high, low, days)
	if rest > 0 {
		whole++
	}
	out.Amount = int64(whole)
	return out
}

// GoesBack is how much of a payment of a subscription that was ended is to be back, in all: the
// share of its days that others really paid for and keep, or that come after ended.
func GoesBack(p Payment, ended time.Time, others []Payment) Money { panic("todo") }
