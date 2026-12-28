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

// TestASecondSubscriptionIsEndedAndPaidBack: of two that are both paid and go on the earlier one
// stands, whichever is bigger and whichever was known here first. Whoever runs the service is told
// once. Two that aren't alike are in TestTheOneThatIsPaidAndGoesOnStands.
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
			s.names("the email about it:", s.hasWritten("with a second subscription", 1), "A second subscription was ended", "days that another one has paid for too", "days after its end")
			if is := s.standing(0); is.Subscription != first {
				t.Errorf("PAY-AC32 kept is not the earlier one")
			}
		})
	}
}

// TestTheOneThatIsPaidAndGoesOnStands, though it began later: whoever pays anew because the first
// one is unpaid or was cancelled wants the new one. The other is ended, and the days that both were
// paid for are given back (look_share_test.go).
func TestTheOneThatIsPaidAndGoesOnStands(t *testing.T) { // PAY-AC32, PAY-R14, design E6, review I3
	t.Parallel()
	april := time.Date(2027, 4, 2, 12, 0, 0, 0, time.UTC)
	for what, tc := range map[string]struct {
		first func(s *shop, customer, subscription string)
		at    time.Time // when the second one is paid
		back  string    // of each payment, in cents
	}{
		"the first is unpaid": {func(s *shop, customer, _ string) { s.paysWith(customer, stripetest.Refused) }, april, "0 0"},
		"the first was cancelled for the 1st": {func(s *shop, _, subscription string) {
			s.must(s.client.CancelAtEnd(context.Background(), "zz", subscription))
		}, march.Add(time.Hour), "422 0"}, // 285 of 286 hours of 423
		"the first was cancelled, after months": {func(s *shop, _, subscription string) {
			s.at(april.AddDate(0, 1, 0))
			s.must(s.client.CancelAtEnd(context.Background(), "zz", subscription))
		}, april.AddDate(0, 1, 1), "0 0 1027 0"}, // 694 of 744 hours of 1100,
	} {
		for _, news := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s, by news %v", what, news), func(t *testing.T) {
				t.Parallel()
				s, r := opensAt(t, 1, march)
				customer, first := s.buys(0, "small")
				s.hears(r)
				r.catchesUp()
				tc.first(s, customer, first)
				s.at(tc.at)
				s.hears(r)
				r.catchesUp()
				second := s.buysAgain(0, customer, "big")
				if news {
					s.hears(r)
					r.catchesUp()
				} else {
					s.unheard()
					s.sleeps(r)
				}
				check := func(when string) {
					t.Helper()
					s.is("PAY-AC32 "+when+" it has", s.gets(0), onBig)
					s.is("PAY-AC32 "+when+" the one that is paid and goes on is", s.status(second), "active")
					s.is("PAY-AC32 "+when+" the other one is", s.status(first), "canceled")
					s.is("PAY-AC32 "+when+" there came back", s.back(customer), tc.back)
					s.hasWritten("with a second subscription, "+when, 1)
				}
				check("at once")
				for range 2 {
					s.sleeps(r)
					_ = s.lookedAt(r, 0)
				}
				check("two nights later")
			})
		}
	}
}

// TestOneThatIsNotOursStandsForNothing: it names the organization, and is for a product that was
// never sold here. It says nothing of the plan, and it isn't ours to end.
func TestOneThatIsNotOursStandsForNothing(t *testing.T) { // PAY-AC30, PAY-AC31, design E23, review I3, C1
	t.Parallel()
	for _, earlier := range []bool{true, false} {
		t.Run(fmt.Sprint("the earlier one ", earlier), func(t *testing.T) {
			t.Parallel()
			s, r := opensAt(t, 1, march)
			_, price := s.stripe.Sells("Of another shop", 900, nil)
			var foreign, other, customer, ours string
			buys := []func(){
				func() { other, foreign = s.stripe.Bought(s.ids[0], stripetest.Good, price) },
				func() { customer, ours = s.buys(0, "big") },
			}
			if !earlier {
				slices.Reverse(buys)
			}
			for n, one := range buys {
				s.at(march.Add(time.Duration(n) * time.Hour))
				one()
			}
			s.hears(r)
			for range 3 {
				r.catchesUp()
				s.sleeps(r)
			}
			s.is("PAY-AC30 beside one that isn't ours it has", s.gets(0), onBig)
			s.is("PAY-AC30 ours is", s.status(ours), "active")
			s.is("PAY-AC30 of ours there are", s.money(customer), "1 taken, 0 back")
			s.is("design E23 the one that isn't ours is", s.status(foreign), "active")
			s.is("design E23 of the one that isn't ours there are", s.money(other), "1 taken, 0 back")
			s.hasWritten("with one that isn't ours", 0)
		})
	}
}

// TestNothingIsEndedBeforeTheOtherIsWrittenDown: else a database that is full would have the
// organization with neither of the two.
func TestNothingIsEndedBeforeTheOtherIsWrittenDown(t *testing.T) { // PAY-AC32, PAY-R16, review I3
	t.Parallel()
	s, r := opensAt(t, 1, march)
	customer, first := s.buys(0, "small")
	s.at(march.Add(time.Hour))
	second := s.buysAgain(0, customer, "big")
	s.sql(-1, "CREATE TRIGGER zz BEFORE INSERT ON subscriptions BEGIN SELECT RAISE(ABORT, 'zz'); END")
	s.hears(r)
	r.catchesUp()
	for _, one := range []string{first, second} {
		s.is("PAY-AC32 with nothing written down one of the two is", s.status(one), "active")
	}
	s.is("PAY-AC32 with nothing written down there are", s.money(customer), "2 taken, 0 back")
	s.sql(-1, "DROP TRIGGER zz")
	r.catchesUp()
	s.sleeps(r)
	s.is("PAY-AC32 then it has", s.gets(0), onSmall)
	s.is("PAY-AC32 then the later one is", s.status(second), "canceled")
	s.is("PAY-AC32 then there are", s.money(customer), "2 taken, 1 back")
}

// TestTheOneThatBeganEarlierStands by Stripe's own start of it, also where its first payment is
// named later or not at all.
func TestTheOneThatBeganEarlierStands(t *testing.T) { // PAY-AC32, design E6, review M3
	t.Parallel()
	s, r := opensAt(t, 1, march)
	r.stops()
	customer, first := s.buys(0, "small")
	s.at(march.Add(time.Hour))
	second := s.buysAgain(0, customer, "big")
	r = s.starts(setup{till: bent{s.client, func(one *pay.Subscription) {
		if one.ID == first {
			one.Payments = nil
		}
	}}})
	s.hears(r)
	r.catchesUp()
	s.is("PAY-AC32 it has", s.gets(0), onSmall)
	s.is("PAY-AC32 the one that began earlier is", s.status(first), "active")
	s.is("PAY-AC32 the other one is", s.status(second), "canceled")
	s.is("PAY-AC32 there are", s.money(customer), "2 taken, 1 back")
}

// TestASecondOneThatIsAloneMeanwhileStands: it couldn't be ended at once, and then the other one
// ended. One that is ended already is only paid back.
func TestASecondOneThatIsAloneMeanwhileStands(t *testing.T) { // PAY-AC32, PAY-R14, design E6, review M1
	t.Parallel()
	for what, tc := range map[string]struct{ fails, has, second, money string }{
		"it isn't ended yet":       {"DELETE /v1/subscriptions/*", onBig, "active", "2 taken, 0 back"},
		"it is only not paid back": {"POST /v1/refunds", onStart, "canceled", "2 taken, 1 back"},
	} {
		for _, starts := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, started again %v", what, starts), func(t *testing.T) {
				t.Parallel()
				s, r := opensAt(t, 1, march)
				customer, first := s.buys(0, "small")
				s.hears(r)
				r.catchesUp()
				s.at(march.Add(time.Hour))
				second := s.buysAgain(0, customer, "big")
				mended := s.stripe.Breaks(tc.fails, stripetest.Fails)
				s.hears(r)
				r.catchesUp()
				s.is("design E6 before the other one ends there are", s.money(customer), "2 taken, 0 back")
				mended()
				s.stripe.Does("DELETE", "subscriptions/"+first)
				s.unheard()
				if starts {
					r.stops()
					r = s.opens()
				}
				for range 2 {
					r.catchesUp()
					s.sleeps(r)
				}
				s.is("PAY-R14 "+what+", and the other one has ended: it has", s.gets(0), tc.has)
				s.is("PAY-AC32 "+what+", and the other one has ended: it is", s.status(second), tc.second)
				s.is("PAY-AC32 "+what+", and the other one has ended: there are", s.money(customer), tc.money)
				if tc.second == "active" {
					s.hasWritten("where none was ended", 0)
				}
			})
		}
	}
}

// TestAMailServerThatRefusesAsksNothingOfStripe: that the email is still to go out is no reason to
// ask again whether the money is back.
func TestAMailServerThatRefusesAsksNothingOfStripe(t *testing.T) { // PAY-AC32, PAY-R16, review M2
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
	s.unheard()
	for _, starts := range []bool{false, false, true} {
		if starts { // the first turn of a program reads what is sold
			r.stops()
			r = s.opens()
		}
		before := s.asks("/v1/subscriptions") + s.asks("/v1/invoices") + s.asks("/v1/refunds")
		r.catchesUp()
		if n := s.asks("/v1/subscriptions") + s.asks("/v1/invoices") + s.asks("/v1/refunds") - before; n != 0 {
			t.Errorf("PAY-AC32 a turn that only has an email to send, after a start %v, asks Stripe %d times", starts, n)
		}
	}
	s.answers(nil)
	r.catchesUp()
	s.hasWritten("when the mail server is back", 1)
}

// TestOnlyStripesNewsIsKeptAsNews: a copy has none of it, so nothing that has to outlive a
// restore may stand there.
func TestOnlyStripesNewsIsKeptAsNews(t *testing.T) { // PAY-AC32, review M4
	t.Parallel()
	s, r := opensAt(t, 3, march)
	customer, _ := s.buys(0, "small")
	s.buys(1, "small")
	s.buys(2, "small")
	s.hears(r)
	r.catchesUp()
	s.at(march.Add(time.Hour))
	s.buysAgain(0, customer, "big")
	mended := s.stripe.Breaks("POST /v1/refunds", stripetest.Fails)
	s.isGone(1) // and nobody noted why
	s.hears(r)
	r.catchesUp()
	s.sleeps(r)
	known := map[string]bool{}
	for _, one := range s.stripe.News() {
		known[one.Kind] = true
	}
	for _, kind := range strings.Split(s.list(-1, "SELECT DISTINCT kind FROM stripe_news ORDER BY 1"), ", ") {
		if !known[kind] {
			t.Errorf("PAY-AC32 among the news of Stripe there is %q, which Stripe never told", kind)
		}
	}
	mended()
	r.catchesUp()
	s.sleeps(r)
	s.is("PAY-AC32 then there are", s.money(customer), "2 taken, 1 back")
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

// TestOneAnswerThatItIsGoneIsNotBelieved, nor are several to looks by themselves. It takes the
// round of a night, at least an hour later, which sees that the account has others of ours.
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
	}{{0, has}, {time.Minute, has}, {59 * time.Minute, has}, {61 * time.Minute, has}, {day, has}} {
		s.at(march.Add(tc.after))
		_ = s.lookedAt(r, 0)
		s.is(fmt.Sprintf("design E25 gone at Stripe, %v after the first answer, it has", tc.after), s.gets(0), tc.has)
		if err := s.lookedAt(r, 1); err != nil {
			t.Errorf("design E25 the other one: %v", err)
		}
	}
	s.sleeps(r)
	s.is("design E25 gone at Stripe, after the night it has", s.gets(0), onStart)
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

// TestAMarkIsOfOneNightAlone: that one was gone before says nothing of another one that is gone
// now, neither when that organization went too nor when it was there again.
func TestAMarkIsOfOneNightAlone(t *testing.T) { // PAY-AC30, design E25, review I2
	t.Parallel()
	for _, again := range []bool{false, true} {
		t.Run(fmt.Sprint("there again ", again), func(t *testing.T) {
			t.Parallel()
			s, r := opensAt(t, 3, march)
			c0, a := s.buys(0, "small")
			c1, b := s.buys(1, "small")
			s.buys(2, "small")
			s.hears(r)
			r.catchesUp()
			r.stops()
			away := true
			r = s.starts(setup{till: goneWhile{gone{s.client, s.otherAccount(), a, c0}, &away}})
			s.sleeps(r)
			s.is("design E25 gone for one night it has", s.gets(0), onSmall)
			away = !again
			if !again {
				s.isGone(0)
			}
			s.stripe.Forgets(b, c1)
			s.sleeps(r)
			s.is("design E25 the other one, gone for one night, has", s.gets(1), onSmall)
			s.sleeps(r)
			s.is("design E25 the other one, gone for two nights, has", s.gets(1), onStart)
			s.is("design E25 a third one has", s.gets(2), onSmall)
			if again {
				away = true
				s.sleeps(r)
				s.is("design E25 gone for a night, and days later for another, it has", s.gets(0), onSmall)
			}
		})
	}
}

// goneWhile is gone, and only while away says so.
type goneWhile struct {
	gone
	away *bool
}

func (g goneWhile) Subscription(ctx context.Context, id string) (pay.Subscription, error) {
	if !*g.away {
		return g.Till.Subscription(ctx, id)
	}
	return g.gone.Subscription(ctx, id)
}

func (g goneWhile) Subscriptions(ctx context.Context, customer, after string) ([]pay.Subscription, string, error) {
	if !*g.away {
		return g.Till.Subscriptions(ctx, customer, after)
	}
	return g.gone.Subscriptions(ctx, customer, after)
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
// such thing, night after night. Nothing is written, and whoever runs the service is told once,
// also where one alone pays: it is the account that has nothing of ours, however many there are.
func TestTheKeyOfAnotherAccountTakesNothingFromAnybody(t *testing.T) { // PAY-AC30, PAY-R16, design E25
	t.Parallel()
	for what, tc := range map[string]struct {
		pay  int // how many do
		look func(s *shop, r *running)
	}{
		"by the nights":                 {3, func(s *shop, r *running) { s.sleeps(r) }},
		"by the nights, where one pays": {1, func(s *shop, r *running) { s.sleeps(r) }},
		"by looks, where one pays": {1, func(s *shop, r *running) {
			for range 3 {
				s.at(s.now().Add(2 * time.Hour))
				_ = s.lookedAt(r, 0)
				s.is("PAY-AC30 with the key of another account, after a look by itself it has", s.gets(0), "Small with 470 emails")
			}
			s.sleeps(r)
		}},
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
			if about != 1 {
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
	s.names("the email about it:", s.hasWritten("with two of four gone", 1), "Stripe says that it has no such subscription", "Nothing was changed", "STRIPE_KEY")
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

// isDeleted is an organization that its owner deleted, as T29 will have it: noted in the write.
func (s *shop) isDeleted(n int) {
	s.t.Helper()
	s.at(s.now().Add(time.Minute)) // what was paid until now was paid before it
	s.by(func(m *service.Main) error { return m.NoteDeleted(s.ids[n]) })
	s.isGone(n)
}

// isGone is a database that doesn't have an organization, and nobody noted why.
func (s *shop) isGone(n int) {
	s.t.Helper()
	s.sql(-1, "DELETE FROM organizations WHERE id = '"+s.ids[n]+"'")
}

// TestWhatADeletedOrganizationPaidForIsEnded, by its news or in the night, once, and however many
// there are, and whoever runs the service is told of each once. What was taken after the deletion goes
// back by itself, and nothing else does.
func TestWhatADeletedOrganizationPaidForIsEnded(t *testing.T) { // PAY-AC30, PAY-AC36, design E23, review C1
	t.Parallel()
	for _, news := range []bool{true, false} {
		for _, many := range []int{1, 3} {
			t.Run(fmt.Sprintf("%d of four, with news %v", many, news), func(t *testing.T) {
				t.Parallel()
				s, r := opensAt(t, 4, march)
				var customers, all []string
				for n := range 4 {
					customer, one := s.buys(n, "small")
					customers, all = append(customers, customer), append(all, one)
				}
				s.hears(r)
				r.catchesUp()
				for n := range many {
					s.isDeleted(n)
				}
				s.at(s.now().Add(time.Hour))
				if news {
					for n := range many {
						s.changesTo(all[n], "big") // anything
					}
					s.hears(r)
					r.catchesUp()
				} else {
					s.sleeps(r)
				}
				check := func(when string) {
					t.Helper()
					for n, one := range all {
						want, money := "active", "1 taken, 0 back"
						if n < many && news {
							money = "2 taken, 1 back"
						}
						if n < many {
							want = "canceled"
							if asked := s.asks("DELETE /v1/subscriptions/" + one); asked != 1 {
								t.Errorf("design E23 %s Stripe was asked to end number %d %d times, want once", when, n, asked)
							}
						} else {
							s.is(fmt.Sprintf("design E23 %s number %d has", when, n), s.gets(n), onSmall)
						}
						s.is(fmt.Sprintf("design E23 %s the subscription of number %d is", when, n), s.status(one), want)
						s.is(fmt.Sprintf("design E23 %s of number %d there are", when, n), s.money(customers[n]), money)
					}
					// Each once, so that whoever runs the service can give the rest back.
					s.hasWritten("with "+fmt.Sprint(many)+" deleted, "+when, many)
					for n, one := range all {
						if told := strings.Count(strings.Join(s.written(), "\n"), one); told != 0 && n >= many || told == 0 && n < many {
							t.Errorf("design E23 %s whoever runs the service was told %d times of number %d", when, told, n)
						}
					}
					if n := s.waits(pay.ACustomer); n != 0 {
						t.Errorf("design E23 %s %d news still wait", when, n)
					}
				}
				check("at once")
				s.hears(r) // that they ended
				r.catchesUp()
				r.stops()
				r = s.opens()
				for range 2 {
					s.sleeps(r)
				}
				check("nights later")
			})
		}
	}
}

// TestADatabaseThatNeverHadThemEndsNothing: the program was started on an empty or an older
// folder, with the right key, and somebody has signed up and paid since. That it is only one, and
// that others were deleted by their owners, makes no difference. Whoever runs the service is told
// once, which organization it is about and what to do.
func TestADatabaseThatNeverHadThemEndsNothing(t *testing.T) { // PAY-AC30, design E23, E24, review C1
	t.Parallel()
	for what, tc := range map[string]struct{ unknown, deleted []int }{
		"none of them is there":     {[]int{0, 1, 2, 3}, nil},
		"one of them is there":      {[]int{1, 2, 3}, nil},
		"one of them is not":        {[]int{3}, nil},
		"one, and two were deleted": {[]int{3}, []int{0, 1}},
	} {
		for _, news := range []bool{true, false} {
			if news && len(tc.unknown) > 1 {
				continue
			}
			t.Run(fmt.Sprintf("%s, with news %v", what, news), func(t *testing.T) {
				t.Parallel()
				s, r := opensAt(t, 4, march)
				var customers, all []string
				for n := range 4 {
					customer, one := s.buys(n, "small")
					customers, all = append(customers, customer), append(all, one)
				}
				s.hears(r)
				r.catchesUp()
				for _, n := range tc.unknown {
					s.isGone(n)
				}
				for _, n := range tc.deleted {
					s.isDeleted(n)
				}
				if news {
					s.changesTo(all[3], "big") // anything that Stripe tells of
					s.hears(r)
					r.catchesUp()
				}
				for range 2 {
					s.sleeps(r)
				}
				r.stops()
				r = s.opens()
				s.sleeps(r)
				for n, one := range all {
					want := "active"
					if slices.Contains(tc.deleted, n) {
						want = "canceled"
					}
					s.is(fmt.Sprintf("design E23 the subscription of number %d is", n), s.status(one), want)
					if is := s.money(customers[n]); !strings.HasSuffix(is, " 0 back") {
						t.Errorf("design E23 of number %d there are %s", n, is)
					}
				}
				s.hasWritten("with some that it doesn't have", 1+len(tc.deleted))
				var mail string
				for _, one := range s.written() {
					if strings.Contains(one, s.ids[3]) {
						mail += one
					}
				}
				if !strings.Contains(mail, "data folder") || !strings.Contains(mail, s.ids[3]) {
					t.Errorf("PAY-AC30 the email doesn't say that the data folder may be an old one, or not which organization it is about:\n%s", mail)
				}
				if n := s.waits(pay.ACustomer); n != 0 {
					t.Errorf("design E23 %d news still wait", n)
				}
				s.by(func(m *service.Main) error {
					orgs, err := m.Organizations()
					s.is("design E23 left are", fmt.Sprint(len(orgs)), fmt.Sprint(4-len(tc.unknown)-len(tc.deleted)))
					return err
				})
			})
		}
	}
}

// TestEachThatIsUnknownIsToldOfOnce: one that is told of already and stays hides no other one that
// is gone later, as with an older data folder that was put back (second review of T21, M1).
func TestEachThatIsUnknownIsToldOfOnce(t *testing.T) { // PAY-AC30, PAY-R16, design E23, E24, second review M1
	t.Parallel()
	for _, starts := range []bool{false, true} {
		t.Run(fmt.Sprint("started again ", starts), func(t *testing.T) {
			t.Parallel()
			s, r := opensAt(t, 5, march)
			for n := range 5 {
				s.buys(n, "small")
			}
			s.hears(r)
			r.catchesUp()
			s.isGone(0)
			for range 2 {
				s.sleeps(r)
			}
			first := s.hasWritten("with one that is unknown", 1)
			if !strings.Contains(first, s.ids[0]) {
				t.Errorf("design E23 the email doesn't name the one that is unknown:\n%s", first)
			}
			if starts {
				r.stops()
				r = s.opens()
			}
			for n := 1; n < 4; n++ {
				s.isGone(n)
			}
			for range 3 {
				s.sleeps(r)
			}
			second := s.hasWritten("with three more that are unknown", 2)
			for n, id := range s.ids {
				if want := n >= 1 && n < 4; strings.Contains(second, id) != want {
					t.Errorf("design E23 that the second email names number %d is %v, want %v:\n%s", n, !want, want, second)
				}
			}
		})
	}
}

// TestAnotherBusinessOnTheSameAccountIsLeftAlone: its own program writes an "organization" at its
// subscriptions too. Nothing is ended, and nobody is told, night after night.
func TestAnotherBusinessOnTheSameAccountIsLeftAlone(t *testing.T) { // PAY-AC31, design E23, review C1
	t.Parallel()
	for _, many := range []int{1, 3} {
		t.Run(fmt.Sprint(many), func(t *testing.T) {
			t.Parallel()
			s, r := opensAt(t, 1, march)
			_, price := s.stripe.Sells("Of another shop", 900, nil)
			var customers, all []string
			for n := range many {
				customer, one := s.stripe.Bought(fmt.Sprint("zz-acme-", n), stripetest.Good, price)
				customers, all = append(customers, customer), append(all, one)
			}
			s.hears(r)
			for range 3 {
				r.catchesUp()
				s.sleeps(r)
			}
			for n, one := range all {
				s.is("design E23 another business's subscription is", s.status(one), "active")
				s.is("design E23 for another business there are", s.money(customers[n]), "1 taken, 0 back")
			}
			s.hasWritten("beside another business", 0)
			if n := s.waits(pay.ACustomer); n != 0 {
				t.Errorf("design E23 %d news still wait", n)
			}
		})
	}
}

// TestOneThatHasEndedForSomebodyUnknownIsNoTrouble.
func TestOneThatHasEndedForSomebodyUnknownIsNoTrouble(t *testing.T) { // PAY-AC30, design E23, review C1
	t.Parallel()
	s, r := opensAt(t, 1, march)
	_, one := s.stripe.Bought("zz-long-gone", stripetest.Good, s.price["small"])
	s.stripe.Does("DELETE", "subscriptions/"+one)
	s.hears(r)
	r.catchesUp()
	s.sleeps(r)
	s.hasWritten("with one that has ended", 0)
}

// TestACustomerOfAnotherAccountIsNoTrouble: the one that is kept is of the test account, or was
// deleted at Stripe, and then the organization pays. It has its plan after one turn.
func TestACustomerOfAnotherAccountIsNoTrouble(t *testing.T) { // PAY-AC30, PAY-R14, design E1, review I5
	t.Parallel()
	for _, deleted := range []bool{false, true} {
		t.Run(fmt.Sprint("deleted ", deleted), func(t *testing.T) {
			t.Parallel()
			s, r := opensAt(t, 1, march)
			before, old := s.gets(0), "cus_ofthesandbox"
			if deleted {
				var err error
				old, err = s.client.Customer(context.Background(), "", s.ids[0], "zz-0@people.example")
				s.must(err)
				s.stripe.Deletes(old)
			}
			s.customerIs(0, old)
			if err := s.lookedAt(r, 0); err != nil {
				t.Errorf("PAY-AC30 with a customer that has nothing a look ends with %v", err)
			}
			s.is("PAY-AC30 with a customer that has nothing it has", s.gets(0), before)
			customer, one := s.buys(0, "big")
			s.hears(r)
			r.catchesUp()
			s.is("PAY-AC30 paid, after one turn it has", s.gets(0), onBig)
			s.is("PAY-AC30 kept is the customer", s.standing(0).Customer, customer)
			if n := s.waits(pay.ACustomer); n != 0 {
				t.Errorf("PAY-AC30 after one turn %d news still wait", n)
			}
			s.sleeps(r)
			s.is("PAY-AC30 after the night it has", s.gets(0), onBig)
			s.is("PAY-AC30 after the night it is", s.status(one), "active")
			s.hasWritten("with a customer that has nothing", 0)
		})
	}
}
