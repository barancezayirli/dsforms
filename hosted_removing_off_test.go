package main

import (
	"net/http"
	"net/url"
	"testing"

	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// TestWithoutStripeNothingThatIsPaidIsDeleted. The program doesn't start like that (E31, in
// hosted_start_paid_test.go), so there is no page of its own for it. What it does rather than delete is
// to answer with an error: nobody here could end what is paid. What Stripe is asked is in
// hosted_removing_test.go.
func TestWithoutStripeNothingThatIsPaidIsDeleted(t *testing.T) { // PAY-AC36, PAY-R4, design E31
	t.Parallel()
	for what, extra := range map[string]bool{"a plan": false, "an extra alone": true} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			shop, _ := aStripe(t)
			_, price := shop.Sells("Bigger", 1300, map[string]string{"formward": "plan", "place": "3", "forms": "23", "users": "22", "submissions": "270", "held_days": "29", "emails": "0", "agents": "yes"})
			if extra {
				_, price = shop.Sells("Reports", 300, map[string]string{"formward": "extra", "place": "2", "emails": "30"})
			}
			h := theService(t, func(d *hostedDeps) {
				withContact(d)
				d.paidAt(t, shop)
			})
			h.behind.LookAtStripe(t.Context())
			_, paid := shop.Bought(h.acme, stripetest.Good, price)
			for _, n := range shop.News() {
				if a := h.hearsOf(n.Body, stripetest.Proof(n.Body, stripetest.Secret, h.now()), nil); a.status != http.StatusOK {
					t.Fatalf("news of Stripe are answered %d", a.status)
				}
			}
			h.behind.LookAtStripe(t.Context())
			h.settled()
			if stands, err := h.main.Standing(h.acme); err != nil || !stands.GoesOn() {
				t.Fatalf("it stands as %+v, %v; want one that pays", stands, err)
			}
			h.startsAgain(withContact)

			ada := h.as(h.ada, h.acme)
			for how, a := range map[string]answer{
				"the question":         ada.get(ada.root + removePage),
				"with its name typed":  ada.post(ada.root+removePage, url.Values{"name": {acmeName}}),
				"with another one":     ada.post(ada.root+removePage, url.Values{"name": {"zz"}}),
				"with its name, again": ada.post(ada.root+removePage, url.Values{"name": {acmeName}}),
			} {
				if a.status != http.StatusInternalServerError {
					t.Errorf("E31 %s it is answered %d, want an error", how, a.status)
				}
				plainly(a).saysNone(t, "E31 "+how, "It can't be deleted here now", "switched off", acmeName+" is deleted", "This can't be undone.", "Cancel it", "Open payment")
			}
			h.settled()
			h.isLeft(t, "without Stripe", h.acme, true)
			if is := shop.Does("GET", "subscriptions/"+paid)["status"]; is != "active" {
				t.Errorf("PAY-AC36 its subscription is %v", is)
			}
		})
	}
}
