package main

import (
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// What had a bigger plan closed gets no word of how things stand after that, and the plan was paid right before. A later
// look has only what is written down and what Stripe says, as after a stop: what was paid holds, now and on the 1st.
func TestAPaidPlanHoldsWhereNothingWasReadAfterTheClosing(t *testing.T) { // PAY-AC13, PAY-AC14, PAY-R8, design E30, Q7
	t.Parallel()
	keeps := presses(pressing(keepAt))
	for name, one := range map[string]besideOne{
		"a purchase went back":                       {note: "nothing", waits: afterAPurchase("nothing"), does: itsMoneyGoesBack},
		"a purchase went back, it was to end":        {note: "the end", waits: afterAPurchase("the end"), does: itsMoneyGoesBack},
		"a purchase went back, an extra was to stop": {note: "a stopped extra", waits: afterAPurchase("a stopped extra"), does: itsMoneyGoesBack},
		"the plan is kept, a smaller one was noted":  {note: "a smaller plan", does: keeps},
		"its time is over, a smaller plan was noted": {note: "a smaller plan", waits: atTheEnd("a smaller plan"), does: itsTimeIsOver},
	} {
		if one.waits == nil {
			one.waits = besideUnknown(one.note)
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c, page := one.waits(t)
			had := len(c.billed())
			w := &crossesOnce{RoundTripper: c.stripe.Transport(), at: aClosing,
				before: func() { c.must(c.stripe.Pays(page, stripetest.Good)) },
				after:  func() { c.stripe.Meets("GET /v1/subscriptions/*", stripetest.Away) }}
			c.asksThrough(w)
			one.does(c)
			c.settled()
			if !w.isMet() {
				t.Fatal("nothing was closed, so this tests nothing")
			}
			for _, after := range []time.Duration{time.Minute, time.Hour, 25 * time.Hour} {
				c.passes(after)
				c.takesOver()
				c.behind.Round(c.t.Context())
				c.settled()
			}
			c.is("PAY-AC13 Stripe has", c.saidThere(), one.theBiggerOne().then)
			if got := len(c.billed()) - had; got != 1 {
				c.t.Errorf("PAY-AC13 they paid %d invoices since, want 1", got)
			}
		})
	}
}
