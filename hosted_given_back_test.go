package main

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// The pages of a change of plan while a change that went back isn't put back at Stripe yet (the
// second look at T27 of phase 3, H4 and H5). What is done at Stripe is in
// internal/hosted/given_back_test.go. What is expected comes from planning/specs/payments.md
// (PAY-R9, PAY-R13, PAY-AC29), the design's E28 and planning/research/phase-3-stripe.md.

// lastInvoice is the newest one at Stripe.
func (c *counter) lastInvoice() string {
	c.t.Helper()
	return c.inStripe("GET", "invoices", "limit", "100")["data"].([]any)[0].(map[string]any)["id"].(string)
}

// previews is how often Stripe was asked for a sum.
func (c *counter) previews() (n int) {
	for _, one := range c.stripe.Asked() {
		if strings.HasSuffix(one.Path, "/invoices/create_preview") {
			n++
		}
	}
	return n
}

// aChangeGoesBack is Acme with Small, on which Ada has the page of Huge open. Then Big is bought,
// and after a minute that went back whole, which the service hears of.
func aChangeGoesBack(t *testing.T, before func(c *counter)) (c *counter, ada *visitor, open namedSum) {
	t.Helper()
	c = aPayer(t, utc(time.March, 5, 12, 0), "small")
	c.sellsHuge()
	ada = c.owner()
	open = c.offers(ada, "huge")
	at, sub := c.there()
	_, err := at.Change(t.Context(), "zz-big", sub, c.priced("big"), c.now())
	c.must(err)
	c.takesOver()
	c.settled()
	c.passes(time.Minute)
	c.paysBack(c.lastInvoice(), 0)
	before(c)
	c.takesOver()
	c.settled()
	c.is("design E28 it has", c.has(c.acme), onSmall)
	return c, ada, open
}

// TestNoSumIsNamedWhileAChangeIsPutBack: Stripe is away in the middle of it. Whatever it would
// name until then is wrong, so nothing is asked of it, the page says so, and a page from before
// buys nothing. A minute after it is back all is as ever, for the sum that anybody else pays.
func TestNoSumIsNamedWhileAChangeIsPutBack(t *testing.T) { // PAY-R9, PAY-AC13, PAY-AC29, T27 H4
	t.Parallel()
	for name, asked := range map[string]string{"before anything was put back": "POST /v1/subscriptions/*", "with the lines still waiting": "DELETE /v1/invoiceitems/*"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			mended := func() {}
			c, ada, open := aChangeGoesBack(t, func(c *counter) { mended = c.stripe.Breaks(asked, stripetest.Away) })
			named, paid := c.previews(), c.paidAll()
			for _, short := range []string{"big", "huge", "start"} {
				a := plainly(must(t, c.notToStripe("T27 H4", ada.get(ada.root+"/admin"+c.payFor(short))), http.StatusOK))
				notice(t, a, "in a few minutes")
				a.saysNone(t, "phase 3 end P4 nothing was pressed, and", "could not be done")
				for _, one := range buttonsOf(a) {
					if strings.HasPrefix(one, upgradeFor) || strings.HasPrefix(one, goDown) {
						t.Errorf("T27 H4 the page of %s has the button %q", short, one)
					}
				}
			}
			a := plainly(ada.lands(c.notToStripe("T27 H4", ada.post(open.path, open.form))))
			notice(t, a, "That could not be done.")
			if n := c.previews() - named; n != 0 {
				t.Errorf("T27 H4 Stripe was asked %d times for a sum that is wrong now", n)
			}
			c.is("PAY-R9 paid is", c.paidAll(), paid)
			c.is("design E28 it has", c.has(c.acme), onSmall)

			mended()
			c.passes(time.Minute)
			c.behind.LookAtStripe(t.Context())
			c.settled()
			c.is("T27 H4 Stripe has", c.saidThere(), "Small")
			_, sub := c.stripe.Bought("zz-other", stripetest.Good, c.priced("small")...)
			at, _ := c.there()
			want, err := at.Preview(t.Context(), sub, c.priced("big"))
			c.must(err)
			if o := c.offers(ada, "big"); o.today < want.Today.Amount-2 || o.today > want.Today.Amount+2 { // they came on another day, so by a cent or two
				t.Errorf("T27 H4 Big costs %d cents today, want %d as for anybody", o.today, want.Today.Amount)
			}
		})
	}
}

// TestUntilThe1stNothingIsChosenWhereTheFormerPriceIsOffSale: Stripe takes it only for the 1st and
// has the dearer one until then, so a sum of today would be wrong. The page says from when on.
func TestUntilThe1stNothingIsChosenWhereTheFormerPriceIsOffSale(t *testing.T) { // PAY-R9, PAY-AC4, PAY-AC29, T27 H5
	t.Parallel()
	const again = "You can change the plan again from April 1."
	c, ada, open := aChangeGoesBack(t, func(c *counter) { c.inStripe("POST", "products/"+c.product["small"], "active", "false") })
	c.is("T27 H5 Stripe has", c.saidThere(), "Big; then Small")
	named, paid, writes := c.previews(), c.paidAll(), c.writes()
	for _, day := range []time.Time{utc(time.March, 5, 12, 5), utc(time.March, 31, 22, 0)} {
		c.itIs(day)
		ada = c.owner()
		for _, short := range []string{"big", "huge", "start"} {
			a := plainly(ada.lands(c.notToStripe("T27 H5", ada.get(ada.root+"/admin"+c.payFor(short)))))
			mainOf(a).saysAll(t, "T27 H5 the page of "+short, again)
			for _, one := range buttonsOf(a) {
				if strings.HasPrefix(one, upgradeFor) || strings.HasPrefix(one, goDown) {
					t.Errorf("T27 H5 the page of %s has the button %q", short, one)
				}
			}
		}
		if day.Day() == 5 {
			mainOf(plainly(ada.lands(c.notToStripe("T27 H5", ada.post(open.path, open.form))))).saysAll(t, "T27 H5 pressed on an old page", again)
		}
	}
	if n := c.previews() - named; n != 0 {
		t.Errorf("T27 H5 Stripe was asked %d times for a sum that is wrong now", n)
	}
	if n := c.writes() - writes; n != 0 {
		t.Errorf("T27 H5 something was asked to change at Stripe %d times", n)
	}
	c.is("PAY-R9 paid is", c.paidAll(), paid)

	c.itIs(utc(time.April, 1, 12, 0))
	c.takesOver()
	c.settled()
	c.is("T27 H5 in April Stripe has", c.saidThere(), "Small")
	c.is("T27 H5 in April it has", c.has(c.acme), onSmall)
	ada = c.owner()
	if o := c.offers(ada, "big"); o.today <= 0 {
		t.Errorf("T27 H5 in April Big costs %d cents today", o.today)
	}
}
