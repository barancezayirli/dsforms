package main

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// theirCard has the customer choose a card, and the plan lose its own: Stripe charges theirs from then on.
func (c *counter) theirCard(with stripetest.Card, shorts ...string) (customer string) {
	c.t.Helper()
	customer, subscription := c.beginsToPay(stripetest.Good, shorts...)
	c.stripe.Chooses(customer, with)
	c.stripe.RemovesOwn(subscription)
	c.takesOver()
	c.settled()
	return customer
}

// TestTheCustomersCardIsNamedAndPays, on each page that says that there is no card for a plan where
// there is none: the plan has none of its own, and its customer has chosen one. The email about a
// failed month is in internal/hosted/failed_mail_test.go. The driver is in hosted_counter_test.go.
func TestTheCustomersCardIsNamedAndPays(t *testing.T) { // T31, PAY-AC13, PAY-AC16, PAY-AC23, PAY-AC24, PAY-AC26, PAY-AC28, design E8, E11
	t.Parallel()
	const theirs = "Visa ending in 7726"
	pays := func(t *testing.T, c *counter, at, button string) {
		t.Helper()
		ada := c.owner()
		a := plainly(ada.at(at))
		mainOf(a).saysAll(t, "PAY-AC24", theirs)
		mainOf(a).saysNone(t, "PAY-AC24", noCardAny)
		for _, one := range buttonsOf(mainOf(a)) {
			if strings.HasPrefix(one, button) {
				c.notToStripe("PAY-AC13", ada.press(a, one, nil))
				return
			}
		}
		t.Fatalf("design E8 %s has the buttons %q, want one that begins with %q", a.path, buttonsOf(mainOf(a)), button)
	}
	for what, does := range map[string]func(t *testing.T, c *counter) (cards []string){
		"a bigger plan": func(t *testing.T, c *counter) []string {
			c.theirCard(stripetest.Slow, "small")
			pays(t, c, c.payFor("big"), upgradeFor)
			c.is("PAY-AC13 it has", c.has(c.acme), onBig)
			return []string{"4242", "7726"}
		},
		"an extra": func(t *testing.T, c *counter) []string {
			c.theirCard(stripetest.Slow, "small")
			pays(t, c, c.extraAt("mail"), addFor)
			c.is("PAY-AC16 it has", c.has(c.acme), "Small with 470 emails")
			return []string{"4242", "7726"}
		},
		"a month that failed": func(t *testing.T, c *counter) []string {
			customer := c.theirCard(stripetest.Refused, "small", "mail")
			c.turnsTo(utc(time.April, 1, 12, 0))
			ada := c.forYears(c.ada)
			a := c.fix(ada)
			a.saysAll(t, "PAY-AC26", "The bank said no to Visa ending in 0341 on April 1.", "We try again.")
			a.saysNone(t, "PAY-AC26", noCardAny)
			c.is("PAY-AC24 the card is", a.said(t, "Card"), "Visa ending in 0341")
			if got := buttonsOf(a); !slices.Equal(got, []string{anotherCard, sameCard}) {
				t.Fatalf("design E11 the buttons are %q, want %q and %q", got, anotherCard, sameCard)
			}
			c.stripe.Chooses(customer, stripetest.Slow)
			notice(t, plainly(ada.lands(ada.press(a, sameCard, nil))), itWasReceived)
			c.is("PAY-AC28 it has", c.has(c.acme), "Small with 470 emails")
			return []string{"4242", "0341 no", "7726"}
		},
		"payment and invoices": func(t *testing.T, c *counter) []string {
			c.theirCard(stripetest.Slow, "small")
			ada := c.forYears(c.ada)
			c.is("PAY-AC24 the card is", c.bill(ada).said(t, "Card"), theirs)
			c.turnsTo(utc(time.April, 1, 12, 0))
			a := c.bill(ada)
			c.is("PAY-AC24 in April the card is", a.said(t, "Card"), theirs)
			if rows := a.invoiceRows(); len(rows) == 0 || rows[0].says != "April 1, 2027 $11.00 paid" {
				t.Errorf("PAY-AC23 the invoices are %q, want April paid", saidOf(rows))
			}
			return []string{"4242", "7726"}
		},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			c := aCounter(t, aMarchDay)
			cards := does(t, c)
			if got := c.chargedTo(); !slices.Equal(got, cards) {
				t.Errorf("PAY-R14 the cards were asked %q, want %q", got, cards)
			}
		})
	}
}
