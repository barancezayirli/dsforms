package main

import (
	"strings"
	"testing"
	"time"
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
