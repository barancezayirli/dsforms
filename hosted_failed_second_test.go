package main

import (
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// What the second look at T27 found on the pages of a payment that is missing (phase 3): what is
// said once a plan is over, without a card, and where nothing failed. What is expected was decided
// on 2026-12-25. The driver is in hosted_failed_test.go, and what is done at Stripe is in
// internal/hosted/failed_second_test.go.

const (
	itHasEnded  = "Your plan has ended."
	noCardAny   = "There is no card for this plan any more."
	isDisputed  = "Your payment is disputed"
	seesWhat    = "See what happens"
	bankAsksYou = "The bank asks you to confirm the payment. Everything still works."
)

// TestNothingIsReceivedForAPlanThatIsOver: the button is pressed on a page from before, at the end
// of the two weeks and after it, and once the month went back. The answer says that the plan has
// ended. Where the last try is paid it goes on, and is received.
func TestNothingIsReceivedForAPlanThatIsOver(t *testing.T) { // PAY-AC27, PAY-AC28, PAY-AC29, T27 H2
	t.Parallel()
	ends := utc(time.February, 15, 11, 0)
	for name, tc := range map[string]struct {
		meanwhile func(c *counter)
		goesOn    bool
	}{
		"on the minute the two weeks end": {func(c *counter) { c.itIs(ends) }, false},
		"an hour later":                   {func(c *counter) { c.itIs(ends.Add(time.Hour)) }, false},
		"a day later, once it was ended":  {func(c *counter) { c.goesTo(ends.Add(24 * time.Hour)) }, false},
		"the month was paid and went back": {func(c *counter) {
			c.picksUnseen(stripetest.Good)
			c.must(c.stripe.Pays(c.inStripe("GET", "invoices", "status", "open")["data"].([]any)[0].(map[string]any)["hosted_invoice_url"].(string), stripetest.Good))
			c.paysBack(c.lastInvoice(), 0)
		}, false},
		"an hour later, with a card that pays": {func(c *counter) { c.picksUnseen(stripetest.Good); c.itIs(ends.Add(time.Hour)) }, true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c, ada := aFailedOne(t, stripetest.Refused, "small", "mail")
			c.goesTo(utc(time.February, 10, 12, 0))
			path, form := ada.fills(c.fix(ada), sameCard, nil)
			tc.meanwhile(c)
			a := plainly(ada.lands(ada.post(path, form)))
			if tc.goesOn {
				notice(t, a, itWasReceived)
				c.is("PAY-AC28 it has", c.has(c.acme), "Small with 470 emails")
				return
			}
			notice(t, a, itHasEnded)
			a.saysNone(t, "T27 H2", itWasReceived)
			c.settled()
			c.is("PAY-AC27 it has", c.has(c.acme), onStart)
		})
	}
}

// TestThePageWithoutACard says that there is none, and not that a bank said no to one or that it is
// tried again: the month found none, or the refused one was removed since.
func TestThePageWithoutACard(t *testing.T) { // PAY-AC26, PAY-AC27, T27 H8
	t.Parallel()
	for name, makes := range map[string]func(t *testing.T) (*counter, *visitor){
		"the month found none": func(t *testing.T) (*counter, *visitor) {
			c := aCounter(t, utc(time.January, 22, 12, 0))
			customer, _ := c.beginsToPay(stripetest.Good, "small", "mail")
			c.stripe.Removes(customer)
			c.turnsTo(utc(time.February, 1, 12, 0))
			return c, c.forYears(c.ada)
		},
		"it was refused, and removed since": func(t *testing.T) (*counter, *visitor) {
			c, ada := aFailedOne(t, stripetest.Refused, "small", "mail")
			standing, err := c.main.Standing(c.acme)
			c.must(err)
			c.stripe.Removes(standing.Customer)
			c.takesOver()
			c.settled()
			return c, ada
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c, ada := makes(t)
			a := c.fix(ada)
			a.saysAll(t, "T27 H8", "Fix your payment", noCardAny, "$18.00", "February 15")
			a.saysNone(t, "T27 H8", "said no", "try again", "ending in", sameCard)
			if got := buttonsOf(a); !slices.Equal(got, []string{anotherCard}) {
				t.Errorf("T27 H8 the page has the buttons %q", got)
			}
			page, back := c.toAnotherCard(ada)
			c.stripe.Picks(page, stripetest.Good)
			notice(t, c.comes(ada, back), itWasReceived)
		})
	}
}

// TestThePageNamesTheCardOfThePayment, though another one is there since before anybody looked, and
// Stripe takes no try of it.
func TestThePageNamesTheCardOfThePayment(t *testing.T) { // PAY-AC26, T27 H6
	t.Parallel()
	c := aCounter(t, utc(time.January, 22, 12, 0))
	c.beginsToPay(stripetest.Good, "small")
	c.paysNextWith(stripetest.Refused)
	c.itIs(utc(time.February, 1, 12, 0))
	c.picksUnseen(stripetest.Slow)
	mended := c.stripe.Breaks("POST /v1/invoices/*/pay", stripetest.Away)
	c.takesOver()
	c.settled()
	a := c.fix(c.forYears(c.ada))
	a.saysAll(t, "T27 H6", "The bank said no to Visa ending in 0341 on February 1.")
	c.is("T27 H6 the card there now is", a.said(t, "Card"), "Visa ending in 7726")
	mended()
}

// TestADisputeIsNothingToFix: the title, the heading and the notice that leads there say what it is.
func TestADisputeIsNothingToFix(t *testing.T) { // PAY-R13, design E32, T27 G1
	t.Parallel()
	c, ada := aFailedOne(t, stripetest.Disputed, "small")
	whole := plainly(ada.at(fixAt))
	a := mainOf(whole)
	if title := regexp.MustCompile(`(?s)<title>(.*?)</title>`).FindString(whole.body); !strings.Contains(title, isDisputed) {
		t.Errorf("T27 G1 the title of the page is %q", title)
	}
	if head := regexp.MustCompile(`(?s)<h1\b.*?</h1>`).FindString(whole.body); !strings.Contains(head, isDisputed) {
		t.Errorf("T27 G1 the heading of the page is %q", head)
	}
	a.saysNone(t, "T27 G1", "Fix your payment", fixIt)
	forms := plainly(ada.at("/forms"))
	forms.saysNone(t, "T27 G1 on every page", fixIt, "Fix your payment")
	if one := notice(t, forms, "disputed"); !strings.Contains(one.reads(), seesWhat) {
		t.Errorf("T27 G1 the notice reads %q, want %q in it", one.reads(), seesWhat)
	}
	c.is("PAY-D10 it has", c.has(c.acme), onSmall)
}

// TestWhatTheBankAsksIsNoFailure: the first of what happens next says that it is asked.
func TestWhatTheBankAsksIsNoFailure(t *testing.T) { // PAY-AC26, design E33, T27 G2
	t.Parallel()
	c, ada := aFailedOne(t, stripetest.Asks, "small")
	says := next(t, c.fix(ada))
	if !strings.HasPrefix(strings.TrimSpace(says), "February 1 "+bankAsksYou) || strings.Contains(says, "The payment failed") {
		t.Errorf("T27 G2 what happens next is %q, want first %q", says, bankAsksYou)
	}
}

// TestAnInquiryIsOnNoPage: no notice, and nothing to put right.
func TestAnInquiryIsOnNoPage(t *testing.T) { // PAY-R13, PAY-AC26, T27 H7
	t.Parallel()
	c := aCounter(t, utc(time.January, 22, 12, 0))
	customer, _ := c.beginsToPay(stripetest.Disputed, "small")
	c.stripe.Decides(customer, "warning_needs_response")
	c.takesOver()
	c.settled()
	ada := c.forYears(c.ada)
	if says := notices(plainly(ada.at("/forms"))); strings.Contains(strings.ToLower(says), "disput") {
		t.Errorf("T27 H7 of an inquiry every page says %q", says)
	}
	if a := ada.get(ada.root + "/admin" + fixAt); !strings.HasSuffix(a.to, "/admin/plan/payment") {
		t.Errorf("T27 H7 the page to put it right is answered %d, to %q, want on to the payments", a.status, a.to)
	}
}

// TestAnotherLinkIsTriedByWhoeverComesBack: it has no digits, as the one before it, and is another
// way to pay all the same. No id of Stripe is on the page.
func TestAnotherLinkIsTriedByWhoeverComesBack(t *testing.T) { // PAY-AC28, T27 H9
	t.Parallel()
	c, ada := aFailedOne(t, stripetest.PoorLink, "small", "mail")
	for _, with := range []stripetest.Card{stripetest.PoorLink, stripetest.ByLink} {
		a := ada.at(fixAt)
		if ids := regexp.MustCompile(`\b(pm|cus|sub|in|pi|ch|cs|si)_[0-9A-Za-z]{6,}`).FindAllString(a.body, -1); len(ids) != 0 {
			t.Errorf("T27 H9 the page has %q in it", ids)
		}
		page, back := c.toAnotherCard(ada)
		c.stripe.Picks(page, with)
		if a := c.comes(ada, back); with == stripetest.ByLink {
			notice(t, a, itWasReceived)
		} else {
			a.saysNone(t, "T27 H9 the second Link", itWasReceived)
		}
	}
	c.is("PAY-AC28 it has", c.has(c.acme), "Small with 470 emails")
}
