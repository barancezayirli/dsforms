package main

import (
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

// What the journeys by chance found (hosted_journey_test.go), each by itself, with the task that it
// belongs to. A number is that of a journey only until a step is added or changed: those that found
// these are in planning/progress/phase-3/T31-tests.md.

// inJourneys is a counter whose time passes only as the test says, from a day on.
func inJourneys(t *testing.T, day time.Time, do func(c *counter)) {
	t.Helper()
	aFolderOfTwo(t, t.TempDir()) // what every test shares is made by the real clock
	shippedTemplates(t)
	now := time.Now()
	synctest.Test(t, func(t *testing.T) {
		time.Sleep(time.Until(now))
		do(aCounter(t, day))
	})
}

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

// TestWhoeverIsOnNoPaidPlanAnyMoreCanBuy: for the service a plan that ends with the month is over
// as the 1st begins, and Stripe ends it ten hours later. Whoever comes in between, or before the
// night when the news of it was lost, isn't sent away, and keeps what they pay for then.
func TestWhoeverIsOnNoPaidPlanAnyMoreCanBuy(t *testing.T) { // PAY-AC7, PAY-R14, design E25; T22
	t.Parallel()
	turn := time.Date(2027, time.April, 1, 0, 0, 0, 0, time.UTC)
	for what, into := range map[string]time.Duration{"as the 1st begins": time.Second, "before Stripe ends it": 9 * time.Hour, "after the news was lost": 16 * time.Hour} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			inJourneys(t, aMarchDay, func(c *counter) {
				p := c.ofStripe("the first time", c.goesOn(c.owner(), "small"))
				c.pays(p)
				c.inStripe("POST", "subscriptions/"+c.inStripe("GET", "checkout/sessions/"+p.ID)["subscription"].(string), "cancel_at_period_end", "true")
				c.takesOver()
				c.is("PAY-R7 until the month ends it has", c.has(c.acme), onSmall)
				c.itIs(turn.Add(into))
				c.is("PAY-R14 "+what+" it has", c.has(c.acme), onStart)
				v := c.owner()
				if a := plainly(v.get(v.root + "/admin" + c.payFor("big"))); a.status != http.StatusOK || a.buttonOf(goOn) == nil {
					c.t.Fatalf("PAY-AC7 %s it is on no paid plan, and whoever wants Big is answered %d, to %q", what, a.status, a.to)
				}
				c.pays(c.ofStripe("PAY-AC7 "+what, c.goesOn(c.owner(), "big")))
				c.takesOver()
				c.itIs(turn.Add(27*time.Hour + 30*time.Minute))
				c.behind.Round(c.t.Context())
				c.is("PAY-R14 a day later it has", c.has(c.acme), onBig)
			})
		})
	}
}
