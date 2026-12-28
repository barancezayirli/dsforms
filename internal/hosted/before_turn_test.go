package hosted_test

import (
	"errors"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// What has to be at Stripe before the month turns there, at 10:00 UTC of the 1st, is never put off past it (the
// second look at the end of phase 3, N1): in the twelve hours before that it is tried at least every five
// minutes, and in the last hour at each turn of the service. What is expected comes from
// planning/specs/payments.md (PAY-R8, PAY-R14, PAY-AC14, PAY-AC25), the design's E7 and E30, and what the
// coordinator decided. How rarely all else is asked for is in due_test.go.

// beforeTheTurn are the choices that Stripe has to know of by then.
var beforeTheTurn = []struct {
	name       string
	has, noted string
	does       func(b *buyer)
	by         string // what Stripe has to have before it turns
	april      string // what they have then
	cents      int    // and what is taken for it
	early      bool   // on March 30, since a bigger plan costs less than Stripe takes in the last hour
}{
	{"a cancellation", "small", "", theyCancel, "small; then nothing", onStart, 0, false},
	{"a smaller plan", "big", "", func(b *buyer) { b.chooses(ada, "small") }, "big; then small", onSmall, 1100, false},
	{"an extra that stops", "small mail", "", func(b *buyer) { b.lands(ada, b.stopsMail()) }, "small mail; then small", onSmall, 1100, false},
	{"a cancellation that is taken back", "small", "nothing", theyKeep, "small", smallAndAll, 1100, false},
	{"a smaller plan that is taken back", "big", "small", theyKeep, "big", onBig, 3300, false},
	{"an extra that goes on after all", "small mail", "small", theyKeepMail, "small mail", hadAll, 1800, false},
	{"a bigger plan that takes back an end, and is refused", "small", "nothing", refusedBig, "small; then nothing", onStart, 0, true},
	{"a bigger plan while an extra stops", "small mail", "small", func(b *buyer) { b.chooses(ada, "big") }, "big mail; then big", onBig, 3300, true},
}

// refusedBig chooses Big with a card that the bank refuses. The next charge would be paid.
func refusedBig(b *buyer) {
	b.t.Helper()
	customer := b.standing(0).Customer
	b.paysWith(customer, stripetest.Refused)
	b.says1("PAY-AC10", b.chooses(ada, "big"), "The bank said no to")
	b.paysWith(customer, stripetest.Good)
}

// turnsUntil is the service by itself until a moment, with the night between, and gives when something was to
// be noted. Its turns are the real ones in the last hour before the month turns, and a step apart until then.
func (b *buyer) turnsUntil(at time.Time, step time.Duration, tries func() int) (tried []time.Time) {
	b.t.Helper()
	night := b.nextNight()
	for b.now().Before(at) {
		long := step
		switch {
		case !b.now().Before(aprilThe(1, 9, 0)):
			long = often
		case b.now().Before(marchThe(31, 21, 0)):
			long = 10 * time.Minute
		}
		before := tries() // what a page still does in between counts too
		b.goes(min(long, at.Sub(b.now())))
		if !b.now().Before(night) {
			b.r.round()
			night = night.AddDate(0, 0, 1)
		}
		b.r.catchesUp()
		if tries() > before {
			tried = append(tried, b.now())
		}
	}
	return tried
}

// isTriedUpToTheTurn fails where the tries since a moment are too far apart in the last twelve hours before the turn
// of April 1. The turns of the service were a step apart until 09:00.
func (b *buyer) isTriedUpToTheTurn(since time.Time, tried []time.Time, step time.Duration) {
	b.t.Helper()
	last := aprilThe(1, 10, 0).Add(-12 * time.Hour)
	if since.After(last) {
		last = since
	}
	for _, at := range tried {
		if at.Before(last) {
			continue
		}
		most := 5*time.Minute + step // the turn after it
		if last.After(aprilThe(1, 9, 0)) {
			most = 2 * often
		}
		if at.Sub(last) > most {
			b.t.Errorf("phase 3 N1 between %v and %v it isn't tried, want at least every %v", last, at, most)
			return
		}
		last = at
	}
}

func TestWhatHasToBeThereBeforeTheTurnIsNotPutOffPastIt(t *testing.T) { // PAY-R8, PAY-R14, PAY-AC14, PAY-AC25, design E7, E30, phase 3 N1
	t.Parallel()
	for _, one := range beforeTheTurn {
		for _, when := range []struct {
			name    string
			chosen  time.Time
			how     error         // Stripe's answer to what is to be noted
			answers time.Time     // until then
			step    time.Duration // between the turns of the service until 09:00
		}{
			{"Stripe is back at 09:35", marchThe(31, 23, 0), pay.ErrAway, aprilThe(1, 9, 35), 4 * often},
			{"Stripe is back at 09:58", marchThe(31, 23, 0), pay.ErrAway, aprilThe(1, 9, 58), 10 * time.Minute},
			{"and it was chosen the day before", marchThe(30, 12, 0), pay.ErrAway, aprilThe(1, 9, 58), 4 * often},
			{"Stripe has refused it until 09:35", marchThe(31, 23, 0), pay.ErrRequest, aprilThe(1, 9, 35), 4 * often},
		} {
			if one.early {
				when.chosen = marchThe(30, 12, 0)
			}
			if errors.Is(when.how, pay.ErrRequest) && one.name != "a bigger plan that takes back an end, and is refused" {
				continue // it is said at the press that nothing was done
			}
			if when.name == "and it was chosen the day before" && one.name != "a cancellation" {
				continue // the gaps are the same
			}
			t.Run(one.name+", "+when.name, func(t *testing.T) {
				t.Parallel()
				whoPaysOtherwise(t, one.has, func(t *testing.T, b *buyer, o *otherwise) {
					b.startHasRoom()
					if one.noted != "" {
						b.hasNoted(one.noted)
					}
					b.itIs(when.chosen)
					is := b.standing(0)
					o.is(when.how, false)
					one.does(b)
					b.hearsAll()
					b.lastsUntilDone()
					if kind := b.changing().Kind; kind == "" || o.times() == 0 || b.stripeHas() == one.by {
						t.Fatalf("what waits is %q after %d tries, and Stripe has %q, so this tests nothing", kind, o.times(), b.stripeHas())
					}
					had, since := b.paid(), b.now() // the press and its page have tried it until here
					tried := b.turnsUntil(when.answers, when.step, o.times)
					b.isTriedUpToTheTurn(since, append(tried, when.answers), when.step)
					o.is(nil, false)
					b.turnsUntil(aprilThe(1, 9, 59).Add(55*time.Second), often, o.times)
					b.is("PAY-R8 before the month turns Stripe has", b.stripeHas(), one.by)
					b.itIs(aprilThe(1, 12, 0))
					b.lastsUntilDone()
					b.settles()
					status := "active"
					if one.april == onStart {
						status = "canceled"
					}
					b.is("PAY-R8 on April 1 at Stripe it is", b.status(is.Subscription), status)
					b.is("PAY-R8 on April 1 it has", b.gets(0), one.april)
					if cents := b.kept(is.Customer) - had; cents != one.cents {
						t.Errorf("PAY-R14 for April %d is taken, want %d", cents, one.cents)
					}
					b.is("PAY-R8 left to be done is", b.changing().Kind, "")
				})
			})
		}
	}
}
