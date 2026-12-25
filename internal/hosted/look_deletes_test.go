package hosted_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/barancezayirli/formward/internal/hosted"
	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// What a night deletes for good while it isn't known how an organization stands at Stripe
// (second review of T21, C1). Here the plan at first has no messages, so all wait; their last day
// is over, and with what was paid at Stripe there is room for all of them.

const (
	bothIn   = "m1 in, m2 in"
	bothWait = "m1 waits, m2 waits"
)

// slowly is a Stripe that answers right, each page of a list after a while.
type slowly struct {
	hosted.Till
	list time.Duration
}

func (w slowly) Subscriptions(ctx context.Context, customer, after string) ([]pay.Subscription, string, error) {
	select {
	case <-time.After(w.list):
	case <-ctx.Done():
		return nil, "", ctx.Err()
	}
	return w.Till.Subscriptions(ctx, customer, after)
}

// lastDayIsOver is so many organizations whose two messages would go in the next night. The night
// before was a good one, and Stripe was compared in it: that says nothing of the next.
func lastDayIsOver(t *testing.T, organizations int) (*shop, *running) {
	t.Helper()
	s := newShop(t, organizations)
	s.by(func(m *service.Main) error { // the plan that each is on
		_, err := m.SetPlan("theirs", service.PlanChange{Change: hosted.AllOn(20, 20, 0, theirDays)})
		return err
	})
	s.at(march)
	r := s.opens()
	r.catchesUp()
	s.sleeps(r)
	for n := range organizations {
		s.comes(n, 0, s.now().AddDate(0, 0, -40), "m1", "m2")
	}
	return s, r
}

// paysUnnoticed has organization n pay for the big plan, and nobody looks at it. Its customer is
// kept, as it is before a payment page opens. With news it is told, and waits to be looked at.
func (s *shop) paysUnnoticed(r *running, n int, news bool) (subscription string) {
	s.t.Helper()
	customer, subscription := s.buys(n, "big")
	s.customerIs(n, customer)
	if news {
		s.hears(r)
	} else {
		s.unheard()
	}
	s.is("before the night there is", s.where(n), bothWait)
	return subscription
}

// TestNothingIsDeletedForGoodOnAGuess: a bigger plan is paid, and the night hears of it late.
func TestNothingIsDeletedForGoodOnAGuess(t *testing.T) { // PAY-R7, PAY-R16, PAY-AC14, second review C1
	t.Parallel()
	for _, news := range []bool{false, true} {
		for _, takes := range []time.Duration{time.Second, 4 * time.Second} {
			t.Run(fmt.Sprintf("the list takes %v, with news %v", takes, news), func(t *testing.T) {
				t.Parallel()
				synctest.Test(t, func(t *testing.T) {
					s, r := lastDayIsOver(t, 1)
					r.stops()
					r = s.starts(setup{till: slowly{s.client, takes}})
					s.paysUnnoticed(r, 0, news)
					s.sleeps(r)
					s.is("PAY-R7 paid, and after the night there is", s.where(0), bothIn)
					r.stops()
				})
			})
		}
		t.Run(fmt.Sprintf("too many questions for a night, with news %v", news), func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				s, r := lastDayIsOver(t, 1)
				s.paysUnnoticed(r, 0, news)
				mended := s.stripe.Breaks("GET /v1/subscriptions*", stripetest.Busy)
				s.sleeps(r)
				s.is("PAY-R16 paid, and Stripe has too much to do, so there is", s.where(0), bothWait)
				mended()
				s.sleeps(r)
				s.is("PAY-R7 paid, and after a good night there is", s.where(0), bothIn)
				r.stops()
			})
		})
		t.Run(fmt.Sprintf("the program is stopped meanwhile, with news %v", news), func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				s, r := lastDayIsOver(t, 1)
				r.stops()
				r = s.starts(setup{till: slowly{s.client, 6 * time.Second}})
				s.paysUnnoticed(r, 0, news)
				s.nightfall()
				night := make(chan struct{})
				go func() {
					defer close(night)
					r.Round(t.Context())
				}()
				support.Passes(4 * time.Second) // the night goes on beside Stripe, which isn't done
				r.stops()
				<-night
				s.is("PAY-R7 paid, and stopped in the night there is", s.where(0), bothWait)
				r = s.opens()
				s.sleeps(r)
				s.is("PAY-R7 paid, and after the next night there is", s.where(0), bothIn)
				r.stops()
			})
		})
	}
}

// TestOnlyWhatAPaymentCouldKeepWaitsForStripe: nothing else of a night is held up by a Stripe that
// is away. Whoever never was on a payment page can't have paid. A held message has the days that
// were written down when it came, and no plan makes them more.
func TestOnlyWhatAPaymentCouldKeepWaitsForStripe(t *testing.T) { // PAY-R16, ORG-AC23, second review C1
	t.Parallel()
	t.Run("others", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			s, r := lastDayIsOver(t, 2)
			s.paysUnnoticed(r, 1, false)
			long := s.now().AddDate(0, 0, -40)
			for n := range 2 {
				s.holds(n, long, store.Allow(long, 9, 9, theirDays), "h1")
			}
			mended := s.stripe.Breaks("* *", stripetest.Away)
			s.sleeps(r)
			s.is("ORG-AC23 with Stripe away, one that never paid has", s.where(0), "")
			s.is("PAY-R16 with Stripe away, one that may have paid has", s.where(1), bothWait)
			mended()
			s.sleeps(r)
			s.is("PAY-R7 with Stripe there again the one that paid has", s.where(1), bothIn)
			r.stops()
		})
	})
	t.Run("one whose subscription alone can't be read", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			s, r := lastDayIsOver(t, 2)
			s.customerIs(0, "cus_zz") // was on the payment page, and went away
			one := s.paysUnnoticed(r, 1, false)
			mended := s.stripe.Breaks("GET /v1/subscriptions/"+one, stripetest.Fails)
			s.sleeps(r)
			s.is("ORG-AC23 one that has paid for nothing, as Stripe's list says, has", s.where(0), "")
			s.is("PAY-R16 one that can't be read has", s.where(1), bothWait)
			mended()
			s.sleeps(r)
			s.is("PAY-R7 read again it has", s.where(1), bothIn)
			r.stops()
		})
	})
	t.Run("a service without Stripe", func(t *testing.T) {
		t.Parallel()
		s, r := lastDayIsOver(t, 1)
		r.stops()
		r = s.starts(setup{})
		s.sleeps(r)
		s.is("ORG-AC23 without Stripe there is", s.where(0), "")
	})
	t.Run("a good night", func(t *testing.T) {
		t.Parallel()
		s, r := lastDayIsOver(t, 1)
		customer, subscription := s.buys(0, "small")
		s.sets("small", "submissions=1")
		s.customerIs(0, customer)
		s.sleeps(r)
		s.is("ORG-AC23 the plan that is paid has room for one, so there is", s.where(0), "m1 in")
		s.is("and the subscription is", s.status(subscription), "active")
	})
}

// TestHoweverLongStripeIsAwayNothingIsDeletedOnAGuess, and whoever runs the service is told of it
// once, after a week of such nights. The program is started anew within the week.
func TestHoweverLongStripeIsAwayNothingIsDeletedOnAGuess(t *testing.T) { // PAY-R16, PAY-AC3, second review C1
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		s, r := lastDayIsOver(t, 1)
		s.paysUnnoticed(r, 0, false)
		mended := s.stripe.Breaks("* *", stripetest.Away)
		was := len(s.written()) // that Stripe is away may be told in another email, which is not this one
		var sixth int
		for n := 1; n <= 14; n++ {
			s.sleeps(r)
			s.is(fmt.Sprintf("PAY-R16 after %d nights there is", n), s.where(0), bothWait)
			switch n {
			case 3:
				r.stops()
				r = s.opens()
			case 6:
				if sixth = len(s.written()); sixth != was {
					t.Errorf("second review C1 after six nights there are already %d emails: %q", sixth-was, s.written()[was:])
				}
			case 7:
				if all := s.written(); len(all) != sixth+1 {
					t.Errorf("second review C1 in the seventh night there came %d emails, want one", len(all)-sixth)
				} else if last := all[sixth]; !strings.Contains(last, "Stripe") || !strings.Contains(last, "deleted") {
					t.Errorf("second review C1 the email doesn't say that Stripe is away and that nothing is deleted meanwhile:\n%s", last)
				}
			}
		}
		if all := s.written(); len(all) != sixth+1 {
			t.Errorf("second review C1 after fourteen nights there came %d emails, want one", len(all)-sixth)
		}
		mended()
		s.sleeps(r)
		s.is("PAY-R7 with Stripe there again there is", s.where(0), bothIn)
		r.stops()
	})
}
