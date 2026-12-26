package hosted_test

import (
	"fmt"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// A choice that waits for Stripe while its plan ends, and an owner who buys anew before it is looked at
// again (T31, M3 and M8): it was of the old plan, and the new one has no part in it. What is expected
// comes from planning/specs/payments.md (PAY-R12, PAY-R13, PAY-AC14, PAY-AC29, PAY-AC32) and the design's
// E9, E25 and E28. The drivers are in changer_test.go, turn_waits_test.go and turn_anew_test.go.

// waitingChoice is one that Stripe doesn't hear of, and what is bought once the plan is over.
type waitingChoice struct {
	has    string
	before func(b *buyer) // what Stripe has heard of
	does   func(b *buyer, open url.Values)
	plan   string // whose page is open for it
	bought string
	byHand bool // it is ended at Stripe by whoever runs the service, as nothing here ends it
}

var waitingChoices = map[string]waitingChoice{
	"the end, and then a smaller one":    {has: "big", does: func(b *buyer, _ url.Values) { theyCancel(b) }, bought: "small"},
	"the end, and then the same one":     {has: "small", does: func(b *buyer, _ url.Values) { theyCancel(b) }, bought: "small"},
	"the end, and then Email alone":      {has: "small", does: func(b *buyer, _ url.Values) { theyCancel(b) }, bought: "mail"},
	"to keep it, and then another one":   {has: "big", before: theyCancel, does: func(b *buyer, _ url.Values) { theyKeep(b) }, bought: "small", byHand: true},
	"a smaller one, and then the same":   {has: "big", does: func(b *buyer, open url.Values) { b.sends(ada, "small", open) }, plan: "small", bought: "big", byHand: true},
	"that Email stops, and then with it": {has: "big mail", does: func(b *buyer, _ url.Values) { theyStopMail(b) }, bought: "big mail", byHand: true},
}

// TestWhatIsBoughtAnewHasNoPartInAChoiceThatWaited: it is made on the last day of March with Stripe away,
// and Stripe is back on April 1 at 03:00. They pay for the new one before anything has looked.
func TestWhatIsBoughtAnewHasNoPartInAChoiceThatWaited(t *testing.T) { // PAY-AC14, PAY-AC29, PAY-AC32, PAY-R13, design E25, E28, T31 M3
	t.Parallel()
	for name, tc := range waitingChoices {
		for _, killed := range []bool{false, true} {
			what := name
			if killed {
				what += ", killed"
			}
			t.Run(what, func(t *testing.T) {
				t.Parallel()
				whoPays(t, tc.has, func(t *testing.T, b *buyer) {
					b.startHasRoom()
					is := b.standing(0)
					x := ready{shop: b.shop, r: b.r, customer: is.Customer, subscription: is.Subscription}
					b.itIs(marchThe(30, 12, 0))
					if tc.before != nil {
						tc.before(b)
						b.hearsAll()
					}
					b.itIs(marchThe(31, 21, 0))
					var open url.Values
					if tc.plan != "" {
						_, open, _ = b.offered(ada, tc.plan)
					}
					where := all
					if tc.plan != "" {
						where = "POST *" // a plan can only be chosen while Stripe can be read
					}
					mended := b.stripe.Breaks(where, stripetest.Away)
					tc.does(b, open)
					b.lastsUntilDone()
					if b.changing().Kind == "" {
						t.Fatalf("nothing waits, so this tests nothing: %s", b.opens(ada, thePlan).words)
					}
					b.goes(time.Until(aprilThe(1, 3, 0)))
					if tc.byHand {
						b.stripe.Does("DELETE", "subscriptions/"+x.subscription)
					} else {
						b.is("PAY-AC14 once it is over it has", b.gets(0), has(nil))
					}
					mended()
					at := b.now()
					b.buysAgain(0, x.customer, strings.Fields(tc.bought)...)
					if killed {
						b.startsAgainAt(at.Add(time.Hour))
						x.r = b.r
					}
					b.hearsAll()
					b.lastsUntilDone()
					x.standsAsBoughtAt3(b, "at 03:00", tc.bought)
					b.itIs(aprilThe(1, 12, 0))
					b.lastsUntilDone()
					x.standsAsBoughtAt3(b, "at noon", tc.bought)
					b.itIs(aprilThe(5, 12, 0))
					b.lastsUntilDone()
					x.standsAsBoughtAt3(b, "on April 5", tc.bought)
					b.itIs(mayBegins.Add(36 * time.Hour))
					b.lastsUntilDone()
					x.standsAsBoughtAt3(b, "on May 2", tc.bought)
					if kept, times := x.paidFor(mayBegins, juneBegins); kept != costOf(of(tc.bought)) || times != 1 {
						t.Errorf("T31 M3 %d is paid for May with %d payments, want %d with 1", kept, times, costOf(of(tc.bought)))
					}
				})
			})
		}
	}
}

// standsAsBoughtAt3 fails unless the plan that was bought on April 1 at 03:00 stands as it was bought,
// and April is paid once, for that alone: the seven hours until the month turns at Stripe are asked for
// together with it, and are less than a hundredth of it.
func (x ready) standsAsBoughtAt3(b *buyer, when, bought string) {
	b.t.Helper()
	b.is("PAY-R13 "+when+" it has", b.gets(0), has(of(bought)))
	b.is("T31 M3 "+when+" Stripe has", b.stripeHas(), bought)
	is := b.standing(0)
	if is.Subscription == x.subscription || !is.NextAt.IsZero() {
		b.t.Errorf("T31 M3 %s it stands with %s and %v from %v, want the new one with nothing noted", when, is.Subscription, is.Next, is.NextAt)
	}
	b.reads("T31 M3 "+when, b.opens(ada, thePlan), "not: ends on", "not: again from", "not: could not be done", "not: being confirmed")
	kept, times := x.paidFor(aprilBegins, mayBegins)
	if b.now().Before(aprilThe(1, 11, 0)) {
		if kept != 0 {
			b.t.Errorf("T31 M3 %s %d is taken for April, want nothing yet", when, kept)
		}
		return
	}
	b.is("PAY-AC14 "+when+" the old one is", b.status(x.subscription), "canceled")
	if month := costOf(of(bought)); times != 1 || kept < month || kept > month+month/50 {
		b.t.Errorf("PAY-AC14 %s %d is kept for April of %d payments, want one of %d and seven hours", when, kept, times, month)
	}
	for _, one := range b.written() {
		if strings.Contains(one, "second subscription") {
			b.t.Errorf("PAY-AC32 %s whoever runs the service reads of two at once: %s", when, one)
		}
	}
}

// TestWhoeverBuysIsLookedAtFirstWhereAChoiceWaits: the end that they chose is brought to Stripe before
// they are sent to pay, so that the old one is never charged beside the new one.
func TestWhoeverBuysIsLookedAtFirstWhereAChoiceWaits(t *testing.T) { // PAY-AC14, PAY-AC32, PAY-R14, design E25, T31 M3
	t.Parallel()
	for _, short := range []string{"small", "big"} {
		t.Run(short, func(t *testing.T) {
			t.Parallel()
			whoPays(t, "big", func(t *testing.T, b *buyer) {
				b.startHasRoom()
				is := b.standing(0)
				x := ready{shop: b.shop, r: b.r, customer: is.Customer, subscription: is.Subscription}
				b.itIs(marchThe(31, 21, 0))
				mended := b.stripe.Breaks(all, stripetest.Away)
				theyCancel(b)
				b.lastsUntilDone()
				b.goes(time.Until(aprilThe(1, 3, 0)))
				if b.changing().Kind == "" {
					t.Fatal("nothing waits, so this tests nothing")
				}
				mended()
				p := b.ofStripe("PAY-AC7", b.goesOn(ada, short))
				if old := b.stripe.Does("GET", "subscriptions/"+x.subscription); old["status"] != "canceled" && old["cancel_at_period_end"] != true {
					t.Errorf("T31 M3 as they are sent to pay, the old one is %v and goes on", old["status"])
				}
				b.is("T31 M3 as they are sent to pay, there waits", b.changing().Kind, "")
				b.paysOn(p)
				b.follows(ada, p.back)
				b.hearsAll()
				b.lastsUntilDone()
				x.standsAsBoughtAt3(b, "at 03:00", short)
				b.itIs(aprilThe(1, 12, 0))
				b.lastsUntilDone()
				x.standsAsBoughtAt3(b, "at noon", short)
			})
		})
	}
}

// TestWhatTheOldPlanOwesOutlivesANewChoice: the old plan is over since April 30, and they have bought anew
// and chosen something for the new one, or something bigger at once, before the old one is done. What was
// taken for May goes back by itself once Stripe can give it back. Where May was only a draft as the old
// one ended nothing is owed, and whoever runs the service has nothing to do by hand.
func TestWhatTheOldPlanOwesOutlivesANewChoice(t *testing.T) { // PAY-AC14, PAY-AC29, PAY-R12, PAY-R13, design E9, E28, T31 M8
	t.Parallel()
	for name, tc := range map[string]struct {
		bought    string
		does      func(b *buyer)
		may, june string
	}{
		"the end":          {"small", theyCancel, "small", ""},
		"a smaller one":    {"big", func(b *buyer) { b.chooses(ada, "small") }, "big", "small"},
		"a bigger one":     {"small", func(b *buyer) { b.chooses(ada, "big") }, "big", "big"},
		"that Email stops": {"small mail", theyStopMail, "small mail", "small"},
	} {
		for _, kind := range []string{service.ChangeBack, service.ChangeLess} {
			for _, charged := range []bool{true, false} {
				if charged && name == "a bigger one" {
					continue // it can't be chosen until Stripe gives back, so that nothing is lost there
				}
				t.Run(fmt.Sprintf("%s, noted was %q, May was charged %v", name, kind, charged), func(t *testing.T) {
					t.Parallel()
					whoPaysOtherwise(t, "small", func(t *testing.T, b *buyer, o *otherwise) {
						is := b.standing(0)
						x := ready{shop: b.shop, r: b.r, customer: is.Customer, subscription: is.Subscription}
						over, mended := endedWith[kind](b, o)
						given := func() {}
						if charged {
							b.itIs(mayBegins.Add(9 * time.Hour))
							reached := b.stripe.Breaks(all, stripetest.Away)
							b.itIs(mayBegins.Add(11*time.Hour + 30*time.Minute))
							given = b.stripe.Breaks("POST /v1/refunds", stripetest.Away)
							reached()
						} else {
							b.itIs(over)
						}
						b.hearsAll()
						b.lastsUntilDone()
						mended()
						b.goes(2 * time.Minute)
						bills := b.now()
						if kept, _ := x.paidFor(mayBegins, bills); kept != 0 != charged || b.changing().Kind != kind {
							t.Fatalf("%d is kept for May and noted is %q, so this tests nothing", kept, b.changing().Kind)
						}
						b.buysAnew(x.customer, strings.Fields(tc.bought)...)
						b.hearsAll()
						b.lastsUntilDone()
						b.goes(10 * time.Minute)
						tc.does(b)
						b.hearsAll()
						b.lastsUntilDone()
						b.itIs(mayBegins.Add(36 * time.Hour))
						given()
						for _, one := range []struct {
							at  time.Time
							has string
						}{{mayBegins.AddDate(0, 0, 2), tc.may}, {mayBegins.AddDate(0, 0, 6), tc.may}, {juneBegins.AddDate(0, 0, 1), tc.june}} {
							b.itIs(one.at.Add(12 * time.Hour))
							b.lastsUntilDone()
							on := "on " + one.at.Format("January 2")
							if kept, _ := x.paidFor(mayBegins, bills); kept != 0 {
								t.Errorf("PAY-R13 %s %d is kept of what the old plan took for May, want nothing", on, kept)
							}
							b.is("PAY-AC14 "+on+" it has", b.gets(0), has(of(one.has)))
							b.is("PAY-AC14 "+on+" the old one is", b.status(x.subscription), "canceled")
							for _, said := range b.written() {
								if strings.Contains(said, "not all given back") {
									t.Errorf("T31 M8 %s whoever runs the service is to do something by hand: %s", on, said)
								}
							}
						}
						if kept, _ := x.paidFor(juneBegins, juneBegins.AddDate(0, 1, 0)); kept != costOf(of(tc.june)) {
							t.Errorf("PAY-AC14 %d is kept for June, want %d", kept, costOf(of(tc.june)))
						}
					})
				})
			}
		}
	}
}
