package hosted_test

import (
	"fmt"
	"net/http"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/barancezayirli/formward/internal/stripepay"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// What only the payment itself tells (T67 of phase 6, LCH-AC14): the news of it never came, and Stripe's list of
// subscriptions says the same as before, for what was bought is undone there. Whoever paid waits for it, so it is told
// the next night all the same, and not when their turn comes in the week. The other tests are in paid_differs_test.go.

// ofSmall is what is told of one that paid for Big and has Small.
const ofSmall = "paid Big, has Small"

// isUndone is a purchase of Big that was undone at Stripe, whose money stays there. Nobody is told of either.
func (s *shop) isUndone(subscription string, pays func()) {
	s.t.Helper()
	pays()
	if got := s.pricesThere(subscription); got != s.price["big"] {
		s.t.Fatalf("Stripe has %s after the purchase, so this tests nothing", got)
	}
	s.isMovedByHand(subscription, "small")
	s.unheard()
}

// pricesThere is the first price of a subscription at Stripe.
func (s *shop) pricesThere(subscription string) string {
	s.t.Helper()
	items := s.stripe.Does("GET", "subscriptions/"+subscription)["items"].(map[string]any)["data"].([]any)
	return items[0].(map[string]any)["price"].(map[string]any)["id"].(string)
}

// waysToPay are how Big is paid. asks is done on the evening before, and gives the page on which it is paid then.
var waysToPay = map[string]struct {
	asks func(s *shop, customer, subscription string) (page string)
	pays func(s *shop, customer, subscription, page string)
}{
	"at once": {pays: func(s *shop, _, subscription, _ string) { s.changesTo(subscription, "big") }},
	"with a credit": {pays: func(s *shop, customer, subscription, _ string) {
		s.stripe.Does("POST", "customers/"+customer, "balance", "-9000")
		s.changesTo(subscription, "big")
	}},
	"confirmed on the day after it was asked for": {
		asks: func(s *shop, customer, subscription string) string {
			s.paysWith(customer, stripetest.Asks)
			made, err := s.client.Change(s.t.Context(), "zz-"+subscription, subscription, s.priced("big"), s.now())
			s.must(err)
			if made.Page == "" {
				s.t.Fatal("nothing waits for the bank, so this tests nothing")
			}
			return made.Page
		},
		pays: func(s *shop, _, _, page string) { s.must(s.stripe.Pays(page, stripetest.Good)) },
	},
}

// nightsMissed are what became of the nights since, until the one in which it is to be told.
var nightsMissed = map[string]func(s *shop, r *running) *running{
	"no night was missed": func(_ *shop, r *running) *running { return r },
	"the program was off for three nights": func(s *shop, r *running) *running {
		r.stops()
		s.at(s.now().Add(3 * day))
		return s.opens()
	},
	"Stripe was away for a night": func(s *shop, r *running) *running {
		mended := s.stripe.Breaks(all, stripetest.Away)
		s.sleeps(r)
		mended()
		return r
	},
	"Stripe failed for one of them alone": func(s *shop, r *running) *running {
		mended := s.stripe.Breaks("GET /v1/subscriptions/"+s.standing(1).Subscription, stripetest.Fails)
		s.sleeps(r)
		mended()
		return r
	},
	"a night was stopped": func(s *shop, r *running) *running {
		r.stops()
		way := &between{to: s.stripe.Transport()}
		r = s.starts(setup{till: s.clientBy(way)})
		way.from(func(n int) (cut, lost bool) {
			if n == 3 {
				r.work.Stop()
			}
			return n >= 3, false
		})
		s.sleeps(r)
		if len(way.requests()) < 3 {
			s.t.Fatal("the night was never stopped, so this tests nothing")
		}
		r.stops()
		return s.opens()
	},
}

// clientBy is Stripe, asked on this way.
func (s *shop) clientBy(way http.RoundTripper) *stripepay.Client {
	s.t.Helper()
	client, err := stripepay.New(stripepay.Options{Key: stripetest.Key, Secret: stripetest.Secret, URL: "https://stripe.invalid", Direct: way, Now: s.now})
	s.must(err)
	return client
}

// TestWhatOnlyThePaymentTellsIsToldTheNextNight, or in the first one that is whole again. Three have it, so that none
// is found by its turn in the week alone, and a fourth has nothing.
func TestWhatOnlyThePaymentTellsIsToldTheNextNight(t *testing.T) { // LCH-AC14, LCH-R15, design E19
	t.Parallel()
	for how, way := range waysToPay {
		for what, misses := range nightsMissed {
			t.Run(how+", "+what, func(t *testing.T) {
				t.Parallel()
				s, r, all := manyPay(t, 4)
				s.goesOnTo(r, marchThe(24, 20, 0)) // nights that were whole, long after they began to pay
				customers, pages := make([]string, 3), make([]string, 3)
				for n := range customers {
					customers[n] = s.standing(n).Customer
					if way.asks != nil {
						pages[n] = way.asks(s, customers[n], all[n])
					}
				}
				s.unheard()
				s.sleeps(r)
				s.at(s.now().Add(6 * time.Hour))
				for n, customer := range customers {
					s.isUndone(all[n], func() { way.pays(s, customer, all[n], pages[n]) })
				}
				r = misses(s, r)
				s.sleeps(r)
				for n := range customers {
					s.isNamed("LCH-AC14 the next night", n, ofSmall)
				}
				s.isNamed("LCH-R15 of the one that has what it paid", 3)
				s.sleeps(r)
				s.sleeps(r)
				for n := range customers {
					s.isNamed("LCH-AC14 two nights later", n, ofSmall)
				}
			})
		}
	}
}

// TestThoseThatTheListShowsComeFirst, where many have paid that day and a night comes to two or three alone. The
// others come in the nights after it.
func TestThoseThatTheListShowsComeFirst(t *testing.T) { // LCH-R15, design E19
	t.Parallel()
	for _, inList := range [][]int{{1, 4}, {3, 6}, {0, 7}} { // whichever comes first by itself, these aren't all of them
		t.Run(fmt.Sprint(inList), func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				s, r, all := manyPay(t, 8)
				s.at(s.now().Add(time.Hour))
				for n, one := range all {
					if slices.Contains(inList, n) {
						s.isMovedByHand(one, "big")
					} else {
						s.isUndone(one, func() { s.changesTo(one, "big") })
					}
				}
				s.unheard()
				r.stops()
				r = s.starts(setup{till: slowToSay{s.client}})
				s.sleeps(r)
				for _, n := range inList {
					s.isNamed("LCH-R15 in the first night", n, ofBig)
				}
				for range 5 {
					s.sleeps(r)
				}
				for n := range all {
					told := ofSmall
					if slices.Contains(inList, n) {
						told = ofBig
					}
					s.isNamed("LCH-R15 after six nights", n, told)
				}
				r.stops()
			})
		})
	}
}

// ---- and what is right all the same ----

// TestALostPurchaseThatLandsByItselfIsRight: nothing is noted over it, so they have what they paid for.
func TestALostPurchaseThatLandsByItselfIsRight(t *testing.T) { // LCH-R15, LCH-AC14
	t.Parallel()
	for _, news := range []bool{true, false} {
		t.Run(fmt.Sprintf("with news %v", news), func(t *testing.T) {
			t.Parallel()
			whoPays(t, "small mail", func(t *testing.T, b *buyer) {
				_, other := b.buys(1, "small")
				b.hearsAll()
				b.itIs(marchThe(24, 16, 0))
				before := b.paid()
				lands := lostOnItsWay(b, "big", nil)
				b.itIs(marchThe(24, 18, 0))
				lands()
				b.isMovedByHand(other, "big")
				if !news {
					b.unheard()
				}
				b.itIs(b.nextNight())
				b.r.round()
				if b.paid() == before {
					t.Fatal("nothing was paid, so this tests nothing")
				}
				for range 3 {
					b.is("LCH-R15 it landed, and it has", b.gets(0), has([]string{"big", "mail"}))
					b.isNamed("LCH-R15 it landed, and", 0)
					b.isNamed("LCH-AC14 of the one that differs", 1, ofBig)
					b.itIs(b.nextNight())
					b.r.round()
				}
			})
		})
	}
}

// TestAPurchaseDuringTheNightIsRight, before whichever of its requests it is paid: what was read of the plan is then
// older than what was read of the payments.
func TestAPurchaseDuringTheNightIsRight(t *testing.T) { // LCH-R15, LCH-AC14
	t.Parallel()
	for at := 1; at <= 16; at++ { // two are asked about in full. Where the night has fewer, it is paid right after it
		t.Run(fmt.Sprintf("before request %d", at), func(t *testing.T) {
			t.Parallel()
			s, r, subscriptions := manyPay(t, 2)
			s.at(s.now().Add(time.Hour))
			s.isMovedByHand(subscriptions[1], "big")
			s.unheard()
			r.stops()
			way := &between{to: s.stripe.Transport()}
			r = s.starts(setup{till: s.clientBy(way)})
			paid := false
			pays := func() { paid = true; s.changesTo(subscriptions[0], "big") }
			way.from(func(n int) (cut, lost bool) {
				if n == at {
					pays()
				}
				return false, false
			})
			s.sleeps(r)
			if !paid {
				pays()
			}
			s.unheard()
			for range 3 {
				s.isNamed("LCH-R15 paid while the night asks,", 0)
				s.isNamed("LCH-AC14 of the one that differs", 1, ofBig)
				s.sleeps(r)
			}
			s.is("LCH-R15 it has", s.gets(0), onBig)
		})
	}
}
