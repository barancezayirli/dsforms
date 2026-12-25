package main

import (
	"slices"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// TestABiggerPlanWhereTheCardWasRemoved: nothing is taken and nothing changes, and the page says why
// and what helps. To say that it can't be done right now would be so for good. With a card chosen
// on Stripe's page it goes on where it was.
func TestABiggerPlanWhereTheCardWasRemoved(t *testing.T) { // T27 of phase 3, PAY-AC13, PAY-R9, design E8
	t.Parallel()
	const (
		noCard  = "There is no card for this plan any more."
		another = "Use another card"
		upgrade = "Upgrade and pay "
	)
	for when, removes := range map[string]func(c *counter, customer string){
		"still named":               func(c *counter, customer string) { c.stripe.Detaches(customer) },
		"removed":                   func(c *counter, customer string) { c.stripe.Removes(customer) },
		"removed, and it was heard": func(c *counter, customer string) { c.stripe.Removes(customer); c.takesOver(); c.settled() },
	} {
		t.Run(when, func(t *testing.T) {
			t.Parallel()
			c := aCounter(t, utc(3, 16, 22, 0))
			customer, _ := c.beginsToPay(stripetest.Good, "small")
			removes(c, customer)
			ada := c.owner()
			begins := func(a answer) string {
				for _, one := range buttonsOf(a) {
					if strings.HasPrefix(one, upgrade) {
						return one
					}
				}
				return ""
			}
			a := c.opensPay(ada, "big")
			mainOf(a).saysNone(t, "PAY-AC24 of a card that was removed", "ending in", "4242")
			had := c.chargedTo()
			if button := begins(a); button != "" { // or it is said before anybody presses
				a = plainly(ada.lands(c.notToStripe("design E8 without a card", ada.press(a, button, nil))))
			}
			mainOf(a).saysAll(t, "design E8 without a card", "Upgrade to the Big plan", noCard)
			mainOf(a).saysNone(t, "design E8 without a card", "Try again in a few minutes", "right now", "The bank said no", "went wrong", "resource_missing")
			c.is("PAY-AC13 without a card it has", c.has(c.acme), onSmall)
			if got := c.chargedTo(); !slices.Equal(got, had) {
				t.Errorf("PAY-AC13 without a card the cards were asked %q, want %q", got, had)
			}

			to := ada.press(a, another, nil)
			if !strings.HasPrefix(to.to, "https://card.example/p/") {
				t.Fatalf("design E8 %q is answered %d, to %q, want to Stripe's page of the card", another, to.status, to.to)
			}
			back := c.cardLeadsTo()
			if want := c.site + rootOf(c.acme) + "/admin" + c.payFor("big"); !strings.HasPrefix(back, want) {
				t.Fatalf("design E8 Stripe's page leads back to %q, want to %q", back, want)
			}
			c.stripe.Picks(to.to, stripetest.Slow)
			b := c.comes(ada, back)
			mainOf(b).saysNone(t, "design E8 back with a card", noCard)
			button := begins(b)
			if button == "" {
				t.Fatalf("design E8 back with a card %s has no button to upgrade, but %q", b.path, buttonsOf(b))
			}
			c.notToStripe("design E8 with a card", ada.press(b, button, nil))
			c.is("PAY-AC13 with a card it has", c.has(c.acme), onBig)
			if got, want := c.chargedTo(), append(slices.Clone(had), "7726"); !slices.Equal(got, want) {
				t.Errorf("PAY-AC13 with a card the cards were asked %q, want %q", got, want)
			}
		})
	}
}
