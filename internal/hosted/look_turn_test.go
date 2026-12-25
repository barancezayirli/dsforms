package hosted_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// A second subscription that is noted on the last evening of a month and isn't ended before the next
// one, since the service or Stripe was away: it is paid once more meanwhile. What is owed of it is
// worked out once it has ended, so the new month is in it (review S2 of T21).

// TestAMonthThatTurnsBeforeASecondOneIsEnded: each month of it goes back, once.
func TestAMonthThatTurnsBeforeASecondOneIsEnded(t *testing.T) { // PAY-AC32, PAY-R14, design E6
	t.Parallel()
	evening := time.Date(2027, time.March, 31, 22, 0, 0, 0, time.UTC)
	for what, one := range map[string]struct {
		where string
		at    time.Time
		money string
	}{
		"Stripe can't end it":                 {"DELETE /v1/subscriptions/*", inApril(1, 13), "4 taken, 2 back"},
		"Stripe can't end it for two months":  {"DELETE /v1/subscriptions/*", time.Date(2027, time.May, 3, 12, 0, 0, 0, time.UTC), "6 taken, 3 back"},
		"all of Stripe is away":               {"* *", inApril(1, 13), "4 taken, 2 back"},
		"it is ended, and nothing comes back": {"POST /v1/refunds", inApril(1, 13), "3 taken, 1 back"},
	} {
		for _, starts := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, started again %v", what, starts), func(t *testing.T) {
				t.Parallel()
				s, r := opensAt(t, 1, march)
				customer, first := s.buys(0, "small")
				s.hears(r)
				r.catchesUp()
				s.at(evening)
				second := s.buysAgain(0, customer, "big")
				s.hears(r)
				mended := s.stripe.Breaks(one.where, stripetest.Away)
				r.catchesUp()
				if starts {
					r.stops()
				}
				s.at(one.at)
				mended()
				if starts {
					r = s.opens()
				}
				for range 2 {
					r.catchesUp()
					s.sleeps(r)
				}
				s.is("PAY-AC32 the earlier one is", s.status(first), "active")
				s.is("PAY-AC32 the later one is", s.status(second), "canceled")
				s.is("PAY-AC32 it has", s.gets(0), onSmall)
				s.is("PAY-R14 there are", s.money(customer), one.money)
				s.hasWritten("with a second subscription", 1)
			})
		}
	}
}

// TestKilledAtEachStepOfASecondOneWhileTheMonthTurns: the next start is on the 1st. Where it was
// ended before, there is no new month of it.
func TestKilledAtEachStepOfASecondOneWhileTheMonthTurns(t *testing.T) { // PAY-AC32, PAY-R14, design E6
	t.Parallel()
	killedAnywhere(t, func(t *testing.T) *shop {
		s, r := opensAt(t, 1, march)
		customer, _ := s.buys(0, "small")
		s.hears(r)
		r.catchesUp()
		s.at(time.Date(2027, time.March, 31, 22, 0, 0, 0, time.UTC))
		s.buysAgain(0, customer, "big")
		s.hears(r)
		r.stops()
		return s
	}, func(r *running) { r.LookAtStripe(context.Background()) }, func(t *testing.T, s *shop, unsure bool) {
		first := s.standing(0)
		s.at(inApril(1, 13))
		r := s.opens()
		r.catchesUp()
		s.sleeps(r)
		r.catchesUp()
		s.is("PAY-AC32 it has", s.gets(0), onSmall)
		got := s.money(first.Customer)
		if got != "4 taken, 2 back" && got != "3 taken, 1 back" {
			t.Errorf("PAY-R14 there are %s, want each month of the second one back", got)
		}
		if n := len(s.written()); n != 1 && !(unsure && n == 2) {
			t.Errorf("PAY-AC32 whoever runs the service was told %d times, want once", n)
		}
	})
}

// TestTheOneThatEndsWithTheMonthWhileStripeIsAway: the new one stands, and its new month stays.
func TestTheOneThatEndsWithTheMonthWhileStripeIsAway(t *testing.T) { // PAY-AC32, design E6
	t.Parallel()
	s, r := opensAt(t, 1, march)
	customer, first := s.buys(0, "small")
	s.hears(r)
	r.catchesUp()
	s.cancels(first)
	s.at(time.Date(2027, time.March, 28, 10, 0, 0, 0, time.UTC))
	second := s.buysAgain(0, customer, "big")
	s.hears(r)
	mended := s.stripe.Breaks("DELETE /v1/subscriptions/*", stripetest.Away)
	r.catchesUp()
	s.at(inApril(1, 13))
	mended()
	for range 2 {
		r.catchesUp()
		s.sleeps(r)
	}
	s.is("PAY-AC32 it has", s.gets(0), onBig)
	s.is("PAY-AC32 the new one is", s.status(second), "active")
	// 423 were paid for the 286 hours from March 20 on, and the last 96 of them were paid twice.
	s.is("PAY-AC32 of each payment there came back", s.back(customer), "142 0 0")
	s.hasWritten("with a second subscription", 1)
}
