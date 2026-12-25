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
// looks by itself, often in the first minute, and then more and more seldom while the page has time. What is expected comes from the design's E2 and E7, and the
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

// TestWhoIsBackFromThePaymentPageHasItWithinSeconds of Stripe being able to say so: no news ever
// comes, and nobody opens a page.
func TestWhoIsBackFromThePaymentPageHasItWithinSeconds(t *testing.T) { // PAY-AC8, design E2
	t.Parallel()
	for what, after := range map[string]time.Duration{"at once": 0, "20 seconds later": 20 * time.Second, "50 seconds later": 50 * time.Second} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			awaits(t, func(s *shop, r *running, page string) {
				before := s.gets(0)
				s.must(s.stripe.Pays(page, stripetest.Good))
				s.unheard()
				if after > 0 {
					mended := s.stripe.Breaks("GET *", stripetest.Fails)
					r.AwaitPayment(s.ids[0])
					s.goes(after)
					s.is("PAY-AC8 before Stripe says that it is paid it has", s.gets(0), before)
					mended()
				} else {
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

// TestItIsAskedForMoreAndMoreSeldom while Stripe says nothing: every few seconds in the first
// minute, however often somebody opens the page meanwhile, then tens of times in all, and never
// once the page has had its time.
func TestItIsAskedForMoreAndMoreSeldom(t *testing.T) { // PAY-AC8, design E2, strict review of T22, 4
	t.Parallel()
	awaits(t, func(s *shop, r *running, page string) {
		before := s.gets(0)
		s.must(s.stripe.Pays(page, stripetest.Good))
		s.unheard()
		mended := s.stripe.Breaks("GET *", stripetest.Fails)
		// asks is how often Stripe is asked while that much time goes by, with two owners who
		// come back or have a tab open.
		asks := func(d, each time.Duration) int {
			asked := len(s.stripe.Asked())
			for end := s.now().Add(d); s.now().Before(end); {
				r.AwaitPayment(s.ids[0])
				r.AwaitPayment(s.ids[0])
				s.goes(each)
			}
			return len(s.stripe.Asked()) - asked
		}
		minute := asks(time.Minute, time.Second)
		if minute < 6 || minute > 120 {
			t.Errorf("design E2 in the first minute Stripe is asked %d times, want it every few seconds", minute)
		}
		hour := asks(time.Hour-time.Minute, 10*time.Second)
		if hour == 0 || hour > 100 {
			t.Errorf("design E2 in the hour after it Stripe is asked %d times, want tens", hour)
		}
		third := asks(2*time.Hour, 10*time.Second)
		if third > hour {
			t.Errorf("design E2 in the two hours after that Stripe is asked %d times, and in the one before %d, want it more seldom", third, hour)
		}
		if rest := asks(20*time.Hour, time.Minute); rest > 100 {
			t.Errorf("design E2 in the rest of the page's time Stripe is asked %d times, want tens", rest)
		}
		s.goes(2 * time.Hour) // the page has had its 24
		if n := asks(48*time.Hour, 10*time.Minute); n != 0 {
			t.Errorf("design E2 after the page's time Stripe is asked %d times", n)
		}
		s.is("PAY-AC8 while Stripe says nothing it has", s.gets(0), before)
		mended()
	})
}

// TestAfterAnHourItIsStillFound, by nobody but the service itself.
func TestAfterAnHourItIsStillFound(t *testing.T) { // PAY-AC8, design E2, strict review of T22, 4
	t.Parallel()
	awaits(t, func(s *shop, r *running, page string) {
		before := s.gets(0)
		s.must(s.stripe.Pays(page, stripetest.Good))
		s.unheard()
		mended := s.stripe.Breaks("GET *", stripetest.Fails)
		r.AwaitPayment(s.ids[0])
		s.goes(time.Hour)
		s.is("PAY-AC8 while Stripe says nothing it has", s.gets(0), before)
		mended()
		s.goes(2 * time.Hour)
		s.is("PAY-AC8 two hours after Stripe can say it again it has", s.gets(0), "Small with 470 emails")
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
