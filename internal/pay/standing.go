package pay

import "time"

// Standing is what an organization has by its subscription, as Stripe said when it was asked.
type Standing struct {
	Subscription, Customer string
	State                  State
	// Prices are those of the plan and the extras that count at Asked. There are none where the
	// subscription gives nothing.
	Prices []Price
	// NextAt is when something else begins that is noted already, and Next what counts from
	// then on: nothing where the subscription ends then. NextAt is zero where all goes on.
	Next   []Price
	NextAt time.Time
	// PaidUntil is Stripe's. What was paid goes on after it, until Stripe says otherwise.
	PaidUntil time.Time
	Failed    time.Time // since when a payment is missing, zero where none is
	Card      Card
	Asked     time.Time // when Stripe was asked: of two, the one that was asked later counts
}

// Over says that what was paid ends with nothing after it, and that this is so by now: the plan
// is over here, though Stripe may not have ended the subscription yet.
func (s Standing) Over(now time.Time) bool {
	return (s.State == Active || s.State == Late) && !s.NextAt.IsZero() && len(s.Next) == 0 && !now.Before(s.NextAt)
}

// Stands says what a subscription gives, when Stripe was asked about it at a moment.
//
// Stripe turns a month at 10:00 UTC of the 1st, and here it turns at 00:00: what is noted for
// the 1st begins ten hours before Stripe itself says so. Anything that is noted for another day
// begins at its own time. Once an end has come the State is Ended, whatever Stripe says.
//
// Late counts like Active. A change that waits for the bank counts for nothing. With a State
// that is Unsure nothing is known, neither that something counts nor that nothing does.
func Stands(s Subscription, asked time.Time) Standing {
	out := Standing{Subscription: s.ID, Customer: s.Customer, State: s.State, PaidUntil: s.PaidUntil, Card: s.Card, Asked: asked}
	if s.State != Active && s.State != Late {
		return out
	}
	out.Prices = s.Prices
	if s.State == Late {
		out.Failed = asked
		if s.Open != nil {
			out.Failed = s.Open.At
		}
	}
	end, next := turned(s.EndsAt), turned(s.NextAt)
	// Stripe lets something be noted over an end, and ends it all the same.
	if !next.IsZero() && (end.IsZero() || next.Before(end)) {
		if asked.Before(next) {
			out.Next, out.NextAt = s.Next, next
			return out
		}
		out.Prices = s.Next
	}
	switch {
	case end.IsZero():
	case asked.Before(end):
		out.NextAt = end
	default:
		out.State, out.Prices, out.Failed = Ended, nil, time.Time{}
	}
	return out
}

// At is the standing as it is at now: what was noted has begun once its time has come, with
// nobody who wrote anything since.
func (s Standing) At(now time.Time) Standing {
	if !s.NextAt.IsZero() && !now.Before(s.NextAt) {
		s.Prices, s.Next, s.NextAt = s.Next, nil, time.Time{}
	}
	return s
}

// Turn is the turn of a month that a choice made at now is for: the end of what is paid, or,
// where that is past because the news of the last payment was lost, the next one there is.
func (s Standing) Turn(now time.Time) time.Time {
	if s.PaidUntil.After(now) {
		return s.PaidUntil
	}
	return NextPayment(now)
}

// Turning says that the month of turn has begun here, and not yet at Stripe.
func Turning(turn, now time.Time) bool { return !now.Before(MonthBegins(turn)) && now.Before(turn) }

// MonthBegins is when the month of the day of t begins here: at 00:00 UTC of its 1st, ten hours
// before Stripe turns it.
func MonthBegins(t time.Time) time.Time {
	u := t.UTC()
	return time.Date(u.Year(), u.Month(), 1, 0, 0, 0, 0, time.UTC)
}

// turned is the moment at which what is noted for t begins: with the day for a 1st, which is
// when the counts turn, and else at its own time.
func turned(t time.Time) time.Time {
	if !t.IsZero() && t.UTC().Day() == 1 {
		return MonthBegins(t)
	}
	return t
}
