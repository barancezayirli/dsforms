package pay

import "time"

// Standing is what an organization has by its subscription, as Stripe said when it was asked.
type Standing struct {
	Subscription, Customer string
	State                  State
	Paused                 bool // as of Subscription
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
	Disputed  bool      // what is missing was paid, and the bank took it back until that is decided
	// Invoice is the open one that is missing, "" for a dispute. Confirm says that the bank
	// wants it confirmed, which only its own signs say: the tries that Stripe counts don't.
	Invoice string
	Confirm bool
	Owed    Money // what that one is over
	Card    Card
	// Method, Refused, RefusedMethod and RefusedAt are those of Subscription and of its open invoice. A
	// Standing that was kept and read again has none of them.
	Method        string
	Refused       Card
	RefusedMethod string
	RefusedAt     time.Time // and when, by Stripe's clock
	Asked         time.Time // when Stripe was asked: of two, the one that was asked later counts
	// GoneBack says that it has ended since its month went back: it was paid, also where nobody
	// here ever saw it so. It is not kept.
	GoneBack bool
	// Chosen is what an owner chose last about going on, while that isn't finished. It is read
	// with what was kept, and never kept with it.
	Chosen Choice
}

// Choice is what was chosen about going on.
type Choice int

const (
	ChoseNothing Choice = iota
	ChoseToEnd
	ChoseToGoOn
)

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
// Late counts like Active, and an open dispute makes it Late. All of the running month paid back
// ends it, and a change of the month that was paid back is undone. A change that waits for the
// bank counts for nothing. With a State
// that is Unsure nothing is known, neither that something counts nor that nothing does.
func Stands(s Subscription, asked time.Time) Standing { return stands(s, asked, Undone) }

// StandsDue is Stands with what there should be (Due), which is what the service writes down.
// There what was noted for a 1st stays noted once it has begun, until Stripe has turned too: in
// the hours between it is how one knows, also with Stripe away, that the new month is just
// beginning.
func StandsDue(s Subscription, asked time.Time) Standing {
	out := stands(s, asked, Due)
	next := turned(s.NextAt)
	if (out.State == Active || out.State == Late) && out.NextAt.IsZero() && !next.IsZero() && !asked.Before(next) && asked.Before(s.PaidUntil) {
		out.Next, out.NextAt = s.Next, next
	}
	return out
}

func stands(s Subscription, asked time.Time, has func(Subscription, time.Time) []Price) Standing {
	out := Standing{Subscription: s.ID, Customer: s.Customer, State: s.State, Paused: s.Paused, PaidUntil: s.PaidUntil, Card: s.Card, Method: s.Method, Asked: asked}
	if s.State != Active && s.State != Late {
		return out
	}
	s = decided(s, asked)
	if MonthPaidBack(s, asked) {
		out.State, out.GoneBack = Ended, true
		return out
	}
	// Where all there was of it has gone back it has ended, also while Stripe still has it.
	if out.Prices = has(s, asked); len(out.Prices) == 0 && len(s.Prices) > 0 {
		out.State, out.GoneBack = Ended, true
		return out
	}
	if s.State == Late {
		out.Failed = asked
		if s.Open != nil {
			out.Failed, out.Invoice, out.Confirm, out.Owed = s.Open.At, s.Open.ID, s.Open.Confirm, s.Open.Sum
			out.Refused, out.RefusedMethod, out.RefusedAt = s.Open.Refused, s.Open.RefusedMethod, s.Open.RefusedAt
			if !s.Open.OpenSince.IsZero() {
				out.Failed = s.Open.OpenSince
			}
		}
	}
	// Money that the bank has taken back is missing too: since the one that is longest.
	// A month that was refused goes before a dispute over a change.
	d := disputeRuns(s, asked)
	if !d.since.IsZero() && (out.Failed.IsZero() || d.since.Before(out.Failed) && !(d.alone && s.Open != nil)) {
		out.State, out.Failed, out.Disputed, out.Invoice, out.Confirm, out.Owed = Late, d.since, true, "", false, Money{}
		out.Refused, out.RefusedMethod, out.RefusedAt = Card{}, "", time.Time{}
	}
	end, next := turned(s.EndsAt), turned(s.NextAt)
	// Stripe lets something be noted over an end, and ends it all the same.
	if !next.IsZero() && (end.IsZero() || next.Before(end)) {
		if asked.Before(next) {
			// What is noted may be what there is anyway, once a change was paid back.
			if !SamePrices(s.Next, out.Prices) {
				out.Next, out.NextAt = s.Next, next
			}
			return out.marked(d)
		}
		out.Prices = s.Next
	}
	switch {
	case end.IsZero():
	case asked.Before(end):
		out.NextAt = end
	default:
		out.State, out.Prices, out.Failed, out.Disputed, out.Invoice, out.Confirm, out.Owed = Ended, nil, time.Time{}, false, "", false, Money{}
	}
	return out.marked(d)
}

// marked is out with what is said of a disputed payment, where that is what is missing.
func (out Standing) marked(d dispute) Standing {
	if out.Disputed {
		out.Prices = marked(out.Prices, d)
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

// LastMoment is the last one here of a month that ends at until. Choices are kept to the full second.
func LastMoment(until time.Time) time.Time { return MonthBegins(until).Add(-time.Second) }

// turned is the moment at which what is noted for t begins: with the day for a 1st, which is
// when the counts turn, and else at its own time.
func turned(t time.Time) time.Time {
	if !t.IsZero() && t.UTC().Day() == 1 {
		return MonthBegins(t)
	}
	return t
}
