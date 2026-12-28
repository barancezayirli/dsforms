package main

import (
	"fmt"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/stripepay"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// What only the whole of phase 3 shows (T31): two organizations of one owner that pay at the same
// moment, and a service that is put back from an older copy. The same by chance is in
// hosted_journey_test.go.

// customer is whom an organization's subscriptions are of at Stripe, the newest one's.
func (c *counter) customer(id string) string {
	c.t.Helper()
	kept, err := c.main.Standing(id)
	c.must(err)
	return kept.Customer
}

// charged are the sums that Stripe took of a customer, the newest first.
func (c *counter) charged(customer string) (all []string) {
	c.t.Helper()
	for _, one := range c.inStripe("GET", "charges", "customer", customer, "limit", "100")["data"].([]any) {
		if p := one.(map[string]any); p["paid"] == true && p["amount_refunded"].(float64) == 0 {
			all = append(all, fmt.Sprint(p["amount"]))
		}
	}
	return all
}

// inBoth does the same for both organizations in the same moment, and gives what each was answered.
func (c *counter) inBoth(do func(id string) answer) map[string]answer {
	c.t.Helper()
	all := atOnce(func() answer { return do(c.acme) }, func() answer { return do(c.box) })
	return map[string]answer{c.acme: all[0], c.box: all[1]}
}

// TestTwoOrganizationsOfOneOwnerAreTwoCustomers: one owner, one card, both at the same moment. One
// buys Small and the other Big; then the card of one is refused at the turn of the month, while
// the other cancels. Neither ever has what the other paid for.
func TestTwoOrganizationsOfOneOwnerAreTwoCustomers(t *testing.T) { // PAY-R14, PAY-R7, PAY-AC7
	t.Parallel()
	inJourneys(t, aMarchDay, func(c *counter) {
		t := c.t
		c.becomes(c.mia, c.acme, "owner")
		c.becomes(c.mia, c.box, "owner")
		wants := map[string]string{c.acme: "small", c.box: "big"}
		mia := map[string]*visitor{c.acme: c.as(c.mia, c.acme), c.box: c.as(c.mia, c.box)}
		type sending struct {
			path string
			form url.Values
		}
		sends := map[string]sending{}
		for id, v := range mia {
			path, form := c.ticks(v, c.opensPay(v, wants[id]), goOn)
			sends[id] = sending{path, form}
		}
		pages := c.inBoth(func(id string) answer { return mia[id].post(sends[id].path, sends[id].form) })
		at := map[string]page{}
		for id, a := range pages {
			at[id] = c.ofStripe("PAY-AC7 going on for "+wants[id], a)
		}
		c.inBoth(func(id string) answer {
			if err := c.stripe.Pays(at[id].URL, stripetest.Good); err != nil {
				t.Error(err)
			}
			return mia[id].get(strings.TrimPrefix(at[id].Back, c.site))
		})
		c.takesOver()
		c.is("PAY-R14 with Small paid Acme has", c.has(c.acme), onSmall)
		c.is("PAY-R14 with Big paid Boxworks has", c.has(c.box), onBig)
		one, other := c.customer(c.acme), c.customer(c.box)
		if one == other || one == "" || other == "" {
			t.Fatalf("PAY-R14 the two are the customers %q and %q, want two", one, other)
		}
		for id, customer := range map[string]string{c.acme: one, c.box: other} {
			if got := c.charged(customer); len(got) != 1 || got[0] != fmt.Sprint(at[id].Cents) {
				t.Errorf("PAY-R14 for %s there was taken %v, want %d once", wants[id], got, at[id].Cents)
			}
		}

		// The card is another one for Acme alone, and Boxworks is over with the month.
		beside, err := stripepay.New(stripepay.Options{Key: stripetest.Key, Secret: stripetest.Secret, URL: "https://stripe.invalid", Direct: c.stripe.Transport(), Now: c.now})
		c.must(err)
		card, err := beside.CardPage(t.Context(), one, c.site+"/back")
		c.must(err)
		c.stripe.Picks(card, stripetest.Refused)
		kept, err := c.main.Standing(c.box)
		c.must(err)
		c.inStripe("POST", "subscriptions/"+kept.Subscription, "cancel_at_period_end", "true")
		c.takesOver()
		c.itIs(time.Date(2027, time.April, 1, 11, 5, 0, 0, time.UTC))
		c.takesOver()
		c.itIs(time.Date(2027, time.April, 2, 3, 30, 0, 0, time.UTC))
		c.behind.Round(t.Context())
		c.is("PAY-R14 whose card was refused has, a day later,", c.has(c.acme), onSmall)
		c.is("PAY-R14 whose plan ended with the month has", c.has(c.box), onStart)
		plainly(mainOf(mia[c.acme].at("/plan"))).saysAll(t, "PAY-R14 of Acme", "is on the Small plan")
		plainly(mainOf(mia[c.box].at("/plan"))).saysAll(t, "PAY-R14 of Boxworks", "is on the Start plan")
		if a, b := c.charged(one), c.charged(other); len(a) != 1 || len(b) != 1 {
			t.Errorf("PAY-R14 after a refused card and an end there were taken %v and %v, want no more than before", a, b)
		}
	})
}

// TestAServiceThatIsPutBackSaysWhatStripeSaysADayLater: the whole of it goes back to a copy from
// before one organization paid and another one ended its plan. Nobody pays again for it.
func TestAServiceThatIsPutBackSaysWhatStripeSaysADayLater(t *testing.T) { // PAY-R14, PAY-AC30, design §2, E24
	t.Parallel()
	inJourneys(t, aMarchDay, func(c *counter) {
		t := c.t
		c.becomes(c.mia, c.acme, "owner")
		c.becomes(c.mia, c.box, "owner")
		v := c.as(c.mia, c.box)
		path, form := c.ticks(v, c.opensPay(v, "small"), goOn)
		c.pays(c.ofStripe("before the copy", v.post(path, form)))
		c.takesOver()
		c.is("PAY-R7 before the copy Boxworks has", c.has(c.box), onSmall)
		old := &counter{hosted: c.onAFolderLike(c.dir, func(d *hostedDeps) { withContact(d); d.paidAt(t, c.stripe) }), stripe: c.stripe, product: c.product, price: c.price}

		c.passes(time.Hour)
		p := c.ofStripe("after the copy", c.goesOn(c.owner(), "big"))
		c.pays(p)
		ended, err := c.main.Standing(c.box)
		c.must(err)
		c.inStripe("DELETE", "subscriptions/"+ended.Subscription)
		c.takesOver()
		c.is("PAY-R7 paid Acme has", c.has(c.acme), onBig)
		c.is("PAY-R14 ended Boxworks has", c.has(c.box), onStart)
		payer, left := c.customer(c.acme), ended.Customer
		took, kept := fmt.Sprint(c.charged(payer)), fmt.Sprint(c.charged(left))

		old.itIs(c.now())
		old.is("with the copy Acme has", old.has(old.acme), onStart)
		old.is("with the copy Boxworks has", old.has(old.box), onSmall)
		old.itIs(time.Date(2027, time.March, 21, 3, 30, 0, 0, time.UTC))
		old.behind.Round(t.Context())
		old.is("design E24 a day later Acme has", old.has(old.acme), onBig)
		old.is("design E24 a day later Boxworks has", old.has(old.box), onStart)
		mainOf(plainly(old.owner().at("/plan"))).saysAll(t, "design E24", "is on the Big plan", "Next payment on April 1, 2027")
		old.is("PAY-R14 of Acme there was taken", fmt.Sprint(old.charged(payer)), took)
		old.is("PAY-R14 of Boxworks there was taken", fmt.Sprint(old.charged(left)), kept)
	})
}
