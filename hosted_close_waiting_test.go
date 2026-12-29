package main

import (
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// The bigger plan that was given up can't be closed at first: no page leads to the bank's
// confirmation meanwhile, and the next look closes it.
func TestWhatWasGivenUpIsClosedByTheNextLook(t *testing.T) { // PAY-AC25, design E30, E33, Q7
	t.Parallel()
	c := aPayerWithMail(t, midMarch(), "big", "mail")
	c.sellsHuge()
	c.picks(stripetest.Asks)
	ada := c.owner()
	page := up("huge")(c, ada).to
	c.settled()
	c.picksUnseen(stripetest.Good)
	refused := c.stripe.Breaks("POST /v1/subscription_schedules/*", stripetest.Names)
	closes := c.stripe.Breaks("POST /v1/invoices/*/void", stripetest.Away)
	down("small")(c, ada)
	c.settled()
	if c.subscription()["pending_update"] == nil {
		t.Fatal("the bigger plan was closed, so this tests nothing")
	}
	mainOf(plainly(c.owner().at("/plan"))).saysNone(t, "design E33 while it can't be closed", "Confirm the payment")
	closes()
	for range 3 { // well within the day after which Stripe drops it by itself
		c.passes(time.Hour)
		c.takesOver()
		c.behind.LookAtStripe(t.Context())
		c.behind.Round(t.Context())
		c.settled()
	}
	refused()
	c.is("design E30 what was noted before holds:", c.saidThere(), "Big, Email")
	if err := c.stripe.Pays(page, stripetest.Good); err == nil || c.subscription()["pending_update"] != nil || len(c.owed()) > 0 {
		t.Errorf("design E30 the bigger plan that was given up can still be paid: %v", err)
	}
}
