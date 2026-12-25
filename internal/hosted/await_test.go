package hosted_test

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// Somebody is back from the payment page before Stripe told of it (T22 of phase 3): the service
// looks by itself for a minute. What is expected comes from the design's E2 and E7, and the
// epic's T22. The page that says so meanwhile is tested with the whole program.

// awaits is a service whose clock goes on by itself, with a payment page that is open for the
// first organization. do pays on it or doesn't; r began no other work of its own.
func awaits(t *testing.T, do func(s *shop, r *running, page string)) {
	synctest.Test(t, func(t *testing.T) {
		s := newShop(t, 1)
		s.from(march)
		s.goes(0)
		r := s.starts(setup{till: s.client, polls: day, clock: time.Now})
		r.LookAtStripe(context.Background())
		s.goes(time.Second)
		customer, err := s.client.Customer(context.Background(), "", s.ids[0], "zz-ada@people.example")
		s.must(err)
		page := s.page(0, customer, "small", "mail")
		s.by(func(m *service.Main) error {
			if err := m.KeepCustomer(s.ids[0], customer); err != nil {
				return err
			}
			return m.KeepCheckout(s.ids[0], service.Checkout{Key: "zz-key", By: "zz-ada", Plan: s.product["small"], Extras: []string{s.product["mail"]},
				Prices: s.priced("small", "mail"), Page: page.ID, URL: page.URL, Until: page.Until, Since: s.now(), Back: s.now()})
		})
		s.goes(2 * time.Second)
		do(s, r, page.URL)
		s.goes(time.Second)
		r.stops()
	})
}

// TestWhoIsBackFromThePaymentPageHasItWithinSeconds: no news ever comes, and nobody opens a page.
func TestWhoIsBackFromThePaymentPageHasItWithinSeconds(t *testing.T) { // PAY-AC8, design E2
	t.Parallel()
	for what, after := range map[string]time.Duration{"at once": 0, "20 seconds later": 20 * time.Second, "50 seconds later": 50 * time.Second} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			awaits(t, func(s *shop, r *running, page string) {
				before := s.gets(0)
				if after > 0 {
					r.AwaitPayment(s.ids[0])
					s.goes(after)
					s.is("PAY-AC8 before Stripe has it paid it has", s.gets(0), before)
				}
				s.must(s.stripe.Pays(page, stripetest.Good))
				s.unheard()
				if after == 0 {
					r.AwaitPayment(s.ids[0])
				}
				s.goes(8 * time.Second)
				s.is("design E2 seconds after it was paid it has", s.gets(0), "Small with 470 emails")
				asked := len(s.stripe.Asked())
				s.goes(time.Hour)
				if n := len(s.stripe.Asked()) - asked; n != 0 {
					t.Errorf("design E2 when it counts Stripe is asked %d times more", n)
				}
			})
		})
	}
}

// TestAfterAMinuteNobodyLooksAnyMore, and however often somebody opens the page or comes back
// meanwhile, Stripe is asked every few seconds and not for each of them.
func TestAfterAMinuteNobodyLooksAnyMore(t *testing.T) { // PAY-AC8, design E2
	t.Parallel()
	awaits(t, func(s *shop, r *running, page string) {
		before, asked := s.gets(0), len(s.stripe.Asked())
		for range 60 {
			r.AwaitPayment(s.ids[0])
			r.AwaitPayment(s.ids[0])
			s.goes(time.Second)
		}
		s.goes(time.Minute)
		in := len(s.stripe.Asked()) - asked
		if in < 6 || in > 120 {
			t.Errorf("design E2 in the minute that two owners kept coming back in Stripe is asked %d times, want it every few seconds", in)
		}
		asked += in
		s.goes(time.Hour)
		if n := len(s.stripe.Asked()) - asked; n != 0 {
			t.Errorf("design E2 after the minute Stripe is asked %d times more", n)
		}
		s.is("PAY-AC8 with nothing paid it has", s.gets(0), before)

		// Whoever comes back once more, much later, is looked at anew.
		s.must(s.stripe.Pays(page, stripetest.Good))
		s.unheard()
		r.AwaitPayment(s.ids[0])
		s.goes(8 * time.Second)
		s.is("PAY-AC8 an hour later, paid and back, it has", s.gets(0), "Small with 470 emails")
	})
}

// TestStripeIsBackWithinTheMinute: that it couldn't be asked ends nothing.
func TestStripeIsBackWithinTheMinute(t *testing.T) { // PAY-AC8, PAY-AC10, design E2, E7
	t.Parallel()
	awaits(t, func(s *shop, r *running, page string) {
		before := s.gets(0)
		s.must(s.stripe.Pays(page, stripetest.Good))
		s.unheard()
		mended := s.stripe.Breaks("GET *", stripetest.Fails)
		r.AwaitPayment(s.ids[0])
		s.goes(30 * time.Second)
		s.is("PAY-AC10 while Stripe answers errors it has", s.gets(0), before)
		mended()
		s.goes(10 * time.Second)
		s.is("PAY-AC8 once Stripe answers again it has", s.gets(0), "Small with 470 emails")
	})
}

// TestAStopDoesNotWaitForAPayment that may never come.
func TestAStopDoesNotWaitForAPayment(t *testing.T) { // design E2
	t.Parallel()
	awaits(t, func(s *shop, r *running, page string) {
		r.AwaitPayment(s.ids[0])
		s.goes(10 * time.Second)
		r.work.Stop()
		s.goes(time.Second)
		if !r.work.Idle() {
			t.Error("design E2 a second after the stop it still waits for the payment")
		}
		asked := len(s.stripe.Asked())
		s.goes(time.Minute)
		if n := len(s.stripe.Asked()) - asked; n != 0 {
			t.Errorf("design E2 after the stop Stripe is asked %d times", n)
		}
	})
}

// TestWithoutStripeNobodyAwaitsAnything.
func TestWithoutStripeNobodyAwaitsAnything(t *testing.T) { // PAY-AC5
	t.Parallel()
	f := newFolder(t, 1)
	r := f.starts(setup{})
	r.AwaitPayment(f.ids[0])
	r.settled()
}
