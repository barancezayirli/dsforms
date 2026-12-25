package main

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// An organization that pays is to be deleted, and payments were switched off meanwhile (T29 of
// phase 3). What Stripe is asked where they are on is in hosted_removing_test.go.

// TestWithPaymentsOffWhoeverPaysIsToldWhatToDo: nobody here could end the plan, so the question
// says whom to write to, and so does the answer to a form that is sent without it. It leads to no
// page for payments, for there is none.
func TestWithPaymentsOffWhoeverPaysIsToldWhatToDo(t *testing.T) { // PAY-AC36, PAY-R4, PAY-AC5
	t.Parallel()
	for what, tc := range map[string]struct {
		extra bool
		asks  func(*hostedDeps)
		says  string
	}{
		"a plan":             {asks: withContact, says: " has a paid plan, and payments are switched off here at the moment. Write to " + contact + " to have it deleted."},
		"an extra alone":     {extra: true, asks: withContact, says: " has a paid extra, and payments are switched off here at the moment. Write to " + contact + " to have it deleted."},
		"nobody to write to": {asks: func(*hostedDeps) {}, says: " has a paid plan, and payments are switched off here at the moment."},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			shop, _ := aStripe(t)
			_, price := shop.Sells("Bigger", 1300, map[string]string{"formward": "plan", "place": "3", "forms": "23", "users": "22", "submissions": "270", "held_days": "29", "emails": "0", "agents": "yes"})
			if tc.extra {
				_, price = shop.Sells("Reports", 300, map[string]string{"formward": "extra", "place": "2", "emails": "30"})
			}
			h := theService(t, func(d *hostedDeps) {
				tc.asks(d)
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
			h.startsAgain(tc.asks)

			ada := h.as(h.ada, h.acme)
			refused := func(how string, page answer) {
				t.Helper()
				all := page.reads()
				if !strings.Contains(all, acmeName+tc.says) {
					t.Errorf("PAY-AC36 %s it doesn't say %q, but %.600q", how, acmeName+tc.says, all)
				}
				page.saysAll(t, "PAY-AC36 "+how, "It can't be deleted here now")
				page.saysNone(t, "PAY-AC36 "+how, "This can't be undone.", notItsName, "Cancel it", "Open payment", acmeName+" is deleted")
				if !strings.Contains(tc.says, "Write to") {
					page.saysNone(t, "PAY-AC36 "+how, "Write to")
				}
				if page.buttonOf(removeAll) != nil {
					t.Errorf("PAY-AC36 %s it can be deleted", how)
				}
				if to := page.link(t, "Close"); to != ada.root+dataPage {
					t.Errorf("PAY-AC36 %s \"Close\" leads to %q", how, to)
				}
			}
			refused("the question", ada.asksToRemove())
			refused("with its name typed", plainly(ada.lands(ada.post(ada.root+removePage, url.Values{"name": {acmeName}}))))
			h.settled()
			h.isLeft(t, "with payments off", h.acme, true)
			if is := shop.Does("GET", "subscriptions/"+paid)["status"]; is != "active" {
				t.Errorf("PAY-AC36 refused, its subscription is %v", is)
			}
		})
	}
}
