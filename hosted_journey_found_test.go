package main

import (
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// What the journeys by chance found (hosted_journey_test.go), each by itself, with the task that it
// belongs to. A number is that of a journey only until a step is added or changed: those that found
// these are in planning/progress/phase-3/T31-tests.md. The one of T22 about whoever buys before
// Stripe has ended the old one is in hosted_buys_anew_test.go.

// TestWhoeverBuysAnewAfterAnEndIsLedToThePaymentPage at the first press, though nobody ever came
// back from the page that was paid before.
func TestWhoeverBuysAnewAfterAnEndIsLedToThePaymentPage(t *testing.T) { // PAY-AC7, PAY-R14, design E25; T22
	t.Parallel()
	for _, short := range []string{"small", "big"} {
		t.Run(short, func(t *testing.T) {
			t.Parallel()
			inJourneys(t, aMarchDay, func(c *counter) {
				p := c.ofStripe("the first time", c.goesOn(c.owner(), "small"))
				c.pays(p)
				c.takesOver()
				c.is("PAY-R7 paid it has", c.has(c.acme), onSmall)
				c.inStripe("DELETE", "subscriptions/"+c.inStripe("GET", "checkout/sessions/"+p.ID)["subscription"].(string))
				c.takesOver()
				c.is("PAY-R14 ended it has", c.has(c.acme), onStart)
				c.itIs(c.now().Add(25 * time.Hour))
				c.ofStripe("PAY-AC7 a day later, buying "+short+" anew", c.goesOn(c.owner(), short))
			})
		})
	}
}

// TestADayThatIsOverIsNoNextPayment: the month turned and was paid, and the news of it was lost.
// After the night the page names the 1st that comes.
func TestADayThatIsOverIsNoNextPayment(t *testing.T) { // PAY-D7, PAY-R14, design E24; T21
	t.Parallel()
	inJourneys(t, aMarchDay, func(c *counter) {
		c.pays(c.ofStripe("buying", c.goesOn(c.owner(), "small")))
		c.takesOver()
		// Each organization is looked at in full once a week in any case, so each day of a week.
		for day := range 7 {
			c.itIs(time.Date(2027, time.April, 2+day, 3, 30, 0, 0, time.UTC))
			c.behind.Round(c.t.Context())
			v := c.owner()
			said := plainly(mainOf(v.at("/plan"))).words
			if strings.Contains(said, "April 1, 2027") || !strings.Contains(said, "Next payment on May 1, 2027") {
				c.t.Errorf("PAY-D7 on April %d the page of the plan says %.120q, want that the next payment is on May 1", 2+day, said)
			}
		}
	})
}

// TestAPlanThatHasJustEndedOwesNothing: it was ended at Stripe, and the word of it hasn't come. The
// page of a plan or an extra asks Stripe as it is opened, so it knows, and offers to buy as to anybody
// who pays for nothing. No payment is missing.
func TestAPlanThatHasJustEndedOwesNothing(t *testing.T) { // PAY-AC7, PAY-AC30, design E25; T24
	t.Parallel()
	for _, short := range []string{"small", "big", "mail"} {
		t.Run(short, func(t *testing.T) {
			t.Parallel()
			inJourneys(t, aMarchDay, func(c *counter) {
				at := c.payFor(short)
				if short == "mail" {
					at = c.extraAt(short)
				}
				_, subscription := c.beginsToPay(stripetest.Good, "small")
				c.is("PAY-R7 paid it has", c.has(c.acme), onSmall)
				c.inStripe("DELETE", "subscriptions/"+subscription)
				page := mainOf(plainly(c.owner().at(at)))
				c.is("design E25 once the page is open it has", c.has(c.acme), onStart)
				page.saysNone(c.t, "PAY-AC30 nothing is owed, and the page of "+short, "payment is missing")
				if page.buttonOf(goOn) == nil {
					c.t.Errorf("PAY-AC7 whoever pays for nothing can't buy %s: %.400s", short, page.words)
				}
			})
		})
	}
}

// TestWhatStripeTookIsNotShownAsUndone: Stripe did what was chosen, and fails when it is read again
// after that. The page after the press shows it as chosen, or says that it is being confirmed. It is
// never the page of before without a word, on which one would press again.
func TestWhatStripeTookIsNotShownAsUndone(t *testing.T) { // PAY-AC25, PAY-AC16, PAY-AC14, PAY-R16, design E5, E7; T24, T25
	t.Parallel()
	stop := func(c *counter, v *visitor) (string, url.Values) { return c.saysYes(v, c.asksToStop(v, "Email")) }
	for name, one := range map[string]struct {
		before func(c *counter, v *visitor)
		press  func(c *counter, v *visitor) (path string, form url.Values)
		writes string // the request with which Stripe takes it
		offers string // the button of a page that shows it as chosen
	}{
		"email is stopped": {press: stop, writes: "POST /v1/subscription_schedules/*", offers: keepsIt},
		"email is kept": {
			before: func(c *counter, v *visitor) { c.stops(v, "Email") },
			press: func(c *counter, v *visitor) (string, url.Values) {
				return v.fills(plainly(v.at("/plan")).rowOf(c.t, "Email"), keepsIt, nil)
			},
			writes: "POST /v1/subscription_schedules/*/release", offers: stopsIt,
		},
		"the plan is cancelled": {
			press: func(c *counter, v *visitor) (string, url.Values) { return v.root + "/admin" + cancelAt, nil }, writes: "POST /v1/subscriptions/*", offers: keepPlan,
		},
		"the plan is kept": {
			before: func(c *counter, v *visitor) { c.cancels(v) },
			press:  func(c *counter, v *visitor) (string, url.Values) { return v.root + "/admin" + stayAt, nil }, writes: "POST /v1/subscriptions/*", offers: stopsIt,
		},
		"a smaller plan is chosen": {
			press:  func(c *counter, v *visitor) (string, url.Values) { return c.downOn(v, c.opensPay(v, "small")) },
			writes: "POST /v1/subscription_schedules/*", offers: keepMine,
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c := aPayingOne(t, aMarchDay, "big", "mail")
			ada := c.owner()
			if one.before != nil {
				one.before(c, ada)
			}
			path, form := one.press(c, ada)
			was := c.saidThere()
			taken, letGo := c.stripe.Holds(one.writes)
			got := make(chan answer, 1)
			go func() { got <- ada.post(path, form) }()
			c.awaitsIt("it to come to Stripe", taken)
			mended := c.stripe.Breaks("GET /v1/subscriptions", stripetest.Fails) // with which a look begins
			letGo()
			a := c.lands(ada, <-got)
			mended()
			if c.saidThere() == was {
				t.Fatalf("this tests nothing: Stripe has %s as before", was)
			}
			if !strings.Contains(a.words, beingAsked) && a.buttonOf(one.offers) == nil {
				t.Errorf("PAY-R16 Stripe has %s, and the page after the press says nothing of it. It has the buttons %q, want %q: %.400s", c.saidThere(), buttonsOf(a), one.offers, a.words)
			}
			// The word of it comes, and Stripe can be read again.
			c.takesOver()
			at, _, _ := strings.Cut(strings.TrimPrefix(a.path, ada.root+"/admin"), ",")
			if later := plainly(mainOf(ada.at(at))); later.buttonOf(one.offers) == nil {
				t.Errorf("PAY-R14 Stripe has %s, and once it can be read again the page has the buttons %q, want %q", c.saidThere(), buttonsOf(later), one.offers)
			}
		})
	}
}

// TestThePaymentPageAsksForWhatThePageBeforeItSaid, also where somebody goes on with the choice of
// the day before, whose payment page is still open.
func TestThePaymentPageAsksForWhatThePageBeforeItSaid(t *testing.T) { // PAY-R9, PAY-AC7; T22
	t.Parallel()
	inJourneys(t, aMarchDay, func(c *counter) {
		for _, later := range []time.Duration{0, 20 * time.Hour} {
			c.itIs(c.now().Add(later))
			v := c.owner()
			before := c.opensPay(v, "big")
			today, _, _ := strings.Cut(before.said(c.t, "Today"), ",")
			p := c.ofStripe("going on", c.goesOn(v, "big"))
			if want := centsIn(c.t, strings.TrimPrefix(today, "$")); p.Cents != want {
				c.t.Errorf("PAY-R9 %v after the first time the page says %s today, and the payment page asks for %d", later, today, p.Cents)
			}
		}
	})
}
