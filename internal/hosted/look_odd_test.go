package hosted_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/hosted"
	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/stripepay"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// What is at Stripe twice, or no more, or for an organization that is gone (T21 of phase 3).
// Money is given back and plans are taken away here, so it is done once, or not at all where it
// isn't sure. The driver is in look_test.go and till_test.go.

// buysAgain is a second payment on a page, though there is a subscription already.
func (s *shop) buysAgain(n int, customer string, products ...string) (subscription string) {
	s.t.Helper()
	page := s.page(n, customer, products...)
	s.must(s.stripe.Pays(page.URL, stripetest.Good))
	return fmt.Sprint(s.stripe.Does("GET", "checkout/sessions/"+page.ID)["subscription"])
}

// TestASecondSubscriptionIsEndedAndPaidBack: the earlier one stands, whichever is bigger and
// whichever was known here first. Whoever runs the service is told once.
func TestASecondSubscriptionIsEndedAndPaidBack(t *testing.T) { // PAY-AC32, design E6
	t.Parallel()
	for what, tc := range map[string]struct {
		first, second []string
		has           string
		told          int  // of the two, how many the news told of when the first look was
		other         bool // as another customer
	}{
		"a bigger one":           {[]string{"small"}, []string{"big", "mail"}, onSmall, 1, false},
		"a smaller one":          {[]string{"big"}, []string{"small"}, onBig, 1, false},
		"the same again":         {[]string{"small"}, []string{"small"}, onSmall, 1, false},
		"both unknown until now": {[]string{"small"}, []string{"big"}, onSmall, 0, false},
		"as another customer":    {[]string{"small"}, []string{"big"}, onSmall, 1, true},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			s, r := opensAt(t, 2, march)
			s.buys(1, "big") // of another organization, which has no part in it
			s.hears(r)
			customer, first := s.buys(0, tc.first...)
			if tc.told == 1 {
				s.hears(r)
				r.catchesUp()
			}
			s.at(march.Add(time.Hour))
			payer, second := customer, ""
			if tc.other {
				payer, second = s.buys(0, tc.second...)
			} else {
				second = s.buysAgain(0, customer, tc.second...)
			}
			s.unheard()
			for range 3 {
				s.sleeps(r)
				_ = s.lookedAt(r, 0)
			}
			r.stops()
			r = s.opens()
			s.sleeps(r)
			s.is("PAY-AC32 it has", s.gets(0), tc.has)
			s.is("PAY-AC32 the earlier one is", s.status(first), "active")
			s.is("PAY-AC32 the later one is", s.status(second), "canceled")
			if tc.other {
				s.is("PAY-AC32 of the earlier customer there are", s.money(customer), "1 taken, 0 back")
				s.is("PAY-AC32 of the later customer there are", s.money(payer), "1 taken, 1 back")
			} else {
				s.is("PAY-AC32 there are", s.money(customer), "2 taken, 1 back")
			}
			s.is("PAY-AC32 the other organization has", s.gets(1), onBig)
			s.hasWritten("with a second subscription", 1)
			if is := s.standing(0); is.Subscription != first {
				t.Errorf("PAY-AC32 kept is not the earlier one")
			}
		})
	}
}

// TestTheSecondOneIsFoundByItsNews, within a minute and not only at night.
func TestTheSecondOneIsFoundByItsNews(t *testing.T) { // PAY-AC32, design E6
	t.Parallel()
	s, r := opensAt(t, 1, march)
	customer, _ := s.buys(0, "small")
	s.hears(r)
	r.catchesUp()
	s.at(march.Add(time.Hour))
	second := s.buysAgain(0, customer, "big")
	s.hears(r)
	r.catchesUp()
	s.is("PAY-AC32 at once there are", s.money(customer), "2 taken, 1 back")
	s.hears(r) // that it ended, and that money came back
	r.catchesUp()
	s.is("PAY-AC32 it has", s.gets(0), onSmall)
	s.is("PAY-AC32 the later one is", s.status(second), "canceled")
	s.is("PAY-AC32 there are", s.money(customer), "2 taken, 1 back")
	s.hasWritten("with a second subscription", 1)
}

// TestWhoeverPaysAgainAfterAnEndKeepsIt: that is no second one, and nothing is paid back, neither
// of the one that ended nor of the new one.
func TestWhoeverPaysAgainAfterAnEndKeepsIt(t *testing.T) { // PAY-AC32, PAY-R14, design E6, E25
	t.Parallel()
	s, r := opensAt(t, 1, march)
	customer, first := s.buys(0, "small")
	s.hears(r)
	r.catchesUp()
	s.at(march.Add(time.Hour))
	s.must(s.client.EndNow(context.Background(), "", first))
	s.at(march.Add(2 * time.Hour)) // and nobody has looked since
	second := s.buysAgain(0, customer, "big")
	s.unheard()
	for range 3 {
		s.sleeps(r)
	}
	s.is("PAY-R14 paid again after an end it has", s.gets(0), onBig)
	s.is("PAY-R14 the new one is", s.status(second), "active")
	s.is("PAY-R14 there are", s.money(customer), "2 taken, 0 back")
	s.hasWritten("after an end", 0)
}

// TestWhoeverRunsTheServiceIsToldLater where the mail server refuses, and then once.
func TestWhoeverRunsTheServiceIsToldLater(t *testing.T) { // PAY-AC32, design E6
	t.Parallel()
	s, r := opensAt(t, 1, march)
	customer, _ := s.buys(0, "small")
	s.hears(r)
	r.catchesUp()
	s.at(march.Add(time.Hour))
	s.buysAgain(0, customer, "big")
	s.answers(func(string) error { return fmt.Errorf("zz the mail server is away") })
	s.hears(r)
	r.catchesUp()
	s.is("PAY-AC32 while the mail server refuses there are", s.money(customer), "2 taken, 1 back")
	r.stops()
	s.answers(nil)
	r = s.opens()
	for range 2 {
		r.catchesUp()
		s.sleeps(r)
	}
	s.hasWritten("when the mail server is back", 1)
	s.is("PAY-AC32 then there are", s.money(customer), "2 taken, 1 back")
}

// TestOneAnswerThatItIsGoneIsNotBelieved. It takes a second one, asked at least an hour later.
func TestOneAnswerThatItIsGoneIsNotBelieved(t *testing.T) { // PAY-AC30, design E25
	t.Parallel()
	s, r := opensAt(t, 2, march)
	customer, subscription := s.buys(0, "small", "mail")
	s.buys(1, "big")
	s.hears(r)
	r.catchesUp()
	const has = "Small with 470 emails"
	s.stripe.Forgets(subscription, customer)
	for _, tc := range []struct {
		after time.Duration
		has   string
	}{{0, has}, {time.Minute, has}, {59 * time.Minute, has}, {61 * time.Minute, onStart}, {day, onStart}} {
		s.at(march.Add(tc.after))
		_ = s.lookedAt(r, 0)
		s.is(fmt.Sprintf("design E25 gone at Stripe, %v after the first answer, it has", tc.after), s.gets(0), tc.has)
		if err := s.lookedAt(r, 1); err != nil {
			t.Errorf("design E25 the other one: %v", err)
		}
	}
	s.is("design E25 the other one has", s.gets(1), onBig)
	s.hasWritten("with one that is gone", 0)
}

// TestItIsAskedTwiceAlsoAfterARestart, and by the nights alone.
func TestItIsAskedTwiceAlsoAfterARestart(t *testing.T) { // PAY-AC30, design E25
	t.Parallel()
	s, r := opensAt(t, 2, march)
	_, subscription := s.buys(0, "small")
	s.buys(1, "big")
	s.hears(r)
	r.catchesUp()
	s.stripe.Forgets(subscription)
	s.sleeps(r)
	s.is("design E25 after one night it has", s.gets(0), onSmall)
	r.stops()
	for range 2 { // a program that forgets with a restart that it asked is slower by a night
		r = s.opens()
		s.sleeps(r)
	}
	s.sleeps(r)
	s.is("design E25 after more nights it has", s.gets(0), onStart)
	s.is("design E25 the other one has", s.gets(1), onBig)
}

// gone is a Stripe that has no such thing as one customer with a subscription, and all others.
type gone struct {
	hosted.Till
	elsewhere              hosted.Till // says what Stripe says where there is no such thing
	subscription, customer string
}

func (g gone) Subscription(ctx context.Context, id string) (pay.Subscription, error) {
	if id == g.subscription {
		return g.elsewhere.Subscription(ctx, id)
	}
	return g.Till.Subscription(ctx, id)
}

func (g gone) Subscriptions(ctx context.Context, customer, after string) ([]pay.Subscription, string, error) {
	if customer == g.customer {
		return g.elsewhere.Subscriptions(ctx, customer, after)
	}
	all, next, err := g.Till.Subscriptions(ctx, customer, after)
	return slices.DeleteFunc(all, func(one pay.Subscription) bool { return one.ID == g.subscription }), next, err
}

// TestOneThatIsThereAgainCountsAnew: Stripe was wrong for a moment, twice, and days apart.
func TestOneThatIsThereAgainCountsAnew(t *testing.T) { // PAY-AC30, design E25
	t.Parallel()
	s, r := opensAt(t, 2, march)
	s.buys(0, "small")
	s.buys(1, "big")
	s.hears(r)
	r.catchesUp()
	r.stops()
	empty := s.otherAccount()
	for n := range 3 {
		s.at(march.Add(time.Duration(n+1) * day))
		r := s.starts(setup{till: gone{s.client, empty, s.standing(0).Subscription, s.standing(0).Customer}})
		_ = s.lookedAt(r, 0)
		s.is("design E25 gone for a moment it has", s.gets(0), onSmall)
		r.stops()
		r = s.opens()
		s.must(s.lookedAt(r, 0))
		r.stops()
	}
	s.is("design E25 three times gone for a moment it has", s.gets(0), onSmall)
}

// otherAccount is a client of another account at Stripe, where nothing of ours is.
func (s *shop) otherAccount() *stripepay.Client {
	s.t.Helper()
	other := stripetest.New(s.t)
	other.Sells("Of another shop", 900, nil)
	client, err := stripepay.New(stripepay.Options{Key: stripetest.Key, Secret: stripetest.Secret, URL: "https://stripe.invalid", Direct: other.Transport(), Now: s.now})
	s.must(err)
	return client
}

// TestTheKeyOfAnotherAccountTakesNothingFromAnybody: Stripe says of each one that there is no
// such thing, night after night. Nothing is written, and whoever runs the service is told once.
func TestTheKeyOfAnotherAccountTakesNothingFromAnybody(t *testing.T) { // PAY-AC30, PAY-R16, design E25
	t.Parallel()
	for what, tc := range map[string]struct {
		pay  int // how many do
		look func(s *shop, r *running)
	}{
		"by the nights":                 {3, func(s *shop, r *running) { s.sleeps(r) }},
		"by the nights, where one pays": {1, func(s *shop, r *running) { s.sleeps(r) }},
		"one by one": {3, func(s *shop, r *running) {
			s.at(s.now().Add(2 * time.Hour))
			for n := range s.ids {
				_ = s.lookedAt(r, n)
			}
			r.catchesUp()
		}},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			s, r := opensAt(t, 3, march)
			for n := range tc.pay {
				s.buys(n, "small", "mail")
			}
			s.hears(r)
			r.catchesUp()
			r.stops()
			var before []string
			for n := range s.ids {
				before = append(before, s.gets(n))
			}
			right, wrong := s.client, s.otherAccount()
			s.client = wrong
			for range 2 { // started again too
				r = s.opens()
				for range 3 {
					tc.look(s, r)
				}
				r.stops()
			}
			for n := range s.ids {
				s.is(fmt.Sprintf("PAY-AC30 with the key of another account number %d has", n), s.gets(n), before[n])
			}
			about := 0
			for _, one := range s.written() {
				if !strings.Contains(one, "The plans and extras that are set up") { // that nothing is sold there is another email
					about++
				}
			}
			if about > 1 || about == 0 && tc.pay > 1 {
				t.Errorf("PAY-AC30 with the key of another account whoever runs the service has %d emails about who pays, want one:\n%s", about, strings.Join(s.written(), "\n---\n"))
			}

			s.client = right
			r = s.opens()
			s.sleeps(r)
			for n := range s.ids {
				s.is(fmt.Sprintf("PAY-AC30 with the right key again number %d has", n), s.gets(n), before[n])
			}
		})
	}
}

// TestOneThatWasGoneAlreadyDoesNotFallWithTheOthers: the night before Stripe had no such thing
// for the one, and tonight it has none for anybody.
func TestOneThatWasGoneAlreadyDoesNotFallWithTheOthers(t *testing.T) { // PAY-AC30, design E25
	t.Parallel()
	for first := range 3 { // whichever of them is looked at first
		t.Run(fmt.Sprint("number ", first), func(t *testing.T) {
			t.Parallel()
			s, r := opensAt(t, 3, march)
			for n := range 3 {
				s.buys(n, "small")
			}
			s.hears(r)
			r.catchesUp()
			r.stops()
			r = s.starts(setup{till: gone{s.client, s.otherAccount(), s.standing(first).Subscription, s.standing(first).Customer}})
			s.sleeps(r)
			r.stops()
			s.client = s.otherAccount()
			r = s.opens()
			s.sleeps(r)
			for n := range 3 {
				s.is(fmt.Sprintf("PAY-AC30 with nothing for anybody number %d has", n), s.gets(n), onSmall)
			}
		})
	}
}

// TestSeveralThatAreGoneAtOnceAllStay, though Stripe knows the others of ours: that is no
// customer who has left. Whoever runs the service is told once.
func TestSeveralThatAreGoneAtOnceAllStay(t *testing.T) { // PAY-AC30, design E25
	t.Parallel()
	s, r := opensAt(t, 4, march)
	var all []string
	for n := range 4 {
		_, one := s.buys(n, "small")
		all = append(all, one)
	}
	s.hears(r)
	r.catchesUp()
	s.stripe.Forgets(all[0], all[2])
	for range 3 {
		s.sleeps(r)
		for n := range 4 {
			_ = s.lookedAt(r, n)
		}
	}
	r.stops()
	r = s.opens()
	s.sleeps(r)
	for n := range 4 {
		s.is(fmt.Sprintf("PAY-AC30 with two of four gone number %d has", n), s.gets(n), onSmall)
	}
	s.hasWritten("with two of four gone", 1)
}

// TestAKeyThatStripeRefusesTakesNothingFromAnybody.
func TestAKeyThatStripeRefusesTakesNothingFromAnybody(t *testing.T) { // PAY-R16
	t.Parallel()
	s, r := opensAt(t, 2, march)
	s.buys(0, "small")
	s.buys(1, "big")
	s.hears(r)
	r.catchesUp()
	r.stops()
	client, err := stripepay.New(stripepay.Options{Key: stripetest.Key + "x", Secret: stripetest.Secret, URL: "https://stripe.invalid", Direct: s.stripe.Transport(), Now: s.now})
	s.must(err)
	r = s.starts(setup{till: client})
	for range 3 {
		s.sleeps(r)
		if s.lookedAt(r, 0) == nil {
			t.Error("PAY-R16 with a key that Stripe refuses a look says that it knows how it stands")
		}
	}
	s.is("PAY-R16 with a key that Stripe refuses the first one has", s.gets(0), onSmall)
	s.is("PAY-R16 with a key that Stripe refuses the other one has", s.gets(1), onBig)
}

// isGone takes an organization away, as T29 will.
func (s *shop) isGone(n int) {
	s.t.Helper()
	s.sql(-1, "DELETE FROM organizations WHERE id = '"+s.ids[n]+"'")
}

// TestASubscriptionOfAnOrganizationThatIsGoneIsEnded, by its news or in the night.
func TestASubscriptionOfAnOrganizationThatIsGoneIsEnded(t *testing.T) { // PAY-AC30, design E23
	t.Parallel()
	for _, news := range []bool{true, false} {
		t.Run(fmt.Sprint("with news ", news), func(t *testing.T) {
			t.Parallel()
			s, r := opensAt(t, 3, march)
			_, one := s.buys(0, "small")
			_, other := s.buys(1, "small")
			s.hears(r)
			r.catchesUp()
			s.isGone(0)
			if news {
				s.changesTo(one, "big") // anything
				s.hears(r)
				r.catchesUp()
			} else {
				s.sleeps(r)
			}
			s.is("design E23 the one of the organization that is gone is", s.status(one), "canceled")
			s.is("design E23 the other one is", s.status(other), "active")
			if n := s.waits(pay.ACustomer); n != 0 {
				t.Errorf("design E23 %d news still wait", n)
			}
			s.sleeps(r)
			s.is("design E23 the other one has", s.gets(1), onSmall)
		})
	}
}

// TestADatabaseThatKnowsNobodyEndsNothing: the program was started on an empty or an old folder,
// with the right key. Everybody who pays would be gone at once.
func TestADatabaseThatKnowsNobodyEndsNothing(t *testing.T) { // PAY-AC30, design E23
	t.Parallel()
	for _, left := range []int{0, 1} {
		t.Run(fmt.Sprint(left, " left"), func(t *testing.T) {
			t.Parallel()
			s, r := opensAt(t, 4, march)
			var all []string
			for n := range 4 {
				_, one := s.buys(n, "small")
				all = append(all, one)
			}
			s.hears(r)
			r.catchesUp()
			for n := left; n < 4; n++ {
				s.isGone(n)
			}
			s.changesTo(all[3], "big") // anything that Stripe tells of
			s.hears(r)
			r.catchesUp()
			for range 3 {
				s.sleeps(r)
			}
			r.stops()
			r = s.opens()
			s.sleeps(r)
			for n, one := range all {
				s.is(fmt.Sprintf("design E23 with many gone at once the subscription of number %d is", n), s.status(one), "active")
			}
			s.hasWritten("with many gone at once", 1)
			s.by(func(m *service.Main) error {
				orgs, err := m.Organizations()
				s.is("design E23 left are", fmt.Sprint(len(orgs)), fmt.Sprint(left))
				return err
			})
		})
	}
}
