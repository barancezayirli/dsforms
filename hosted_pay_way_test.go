package main

import (
	"context"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	ofservice "github.com/barancezayirli/formward/internal/hosted"
	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// The way to a payment page: which page a link is of, what ends one, and when the way is over
// (T22 of phase 3, after its strict review). Leaving a page only reads how it stands. It is ended
// by another choice and by its time, and with the organization, which is T29's. What is expected
// was decided with the findings, whose numbers stand beside the tests. The driver is in
// hosted_counter_test.go.

// way is what is kept of the way to the payment page of Acme.
func (c *counter) way() service.Checkout {
	c.t.Helper()
	is, err := c.main.Checkout(c.acme)
	c.must(err)
	return is
}

func (c *counter) wayIsOver(what string) {
	c.t.Helper()
	if is := c.way(); is.Key != "" {
		c.t.Errorf("design E5 %s the way to the payment page is still kept: %+v", what, is)
	}
}

const (
	nothingPaid = "Nothing was paid, and nothing changed."
	isConfirmed = "Your payment is being confirmed."
)

// staysOpen fails unless this page is the one that can be paid.
func (c *counter) staysOpen(what string, p page) {
	c.t.Helper()
	if open := c.open(); len(open) != 1 || open[0].ID != p.ID {
		c.t.Errorf("PAY-AC15 %s these pages can be paid: %+v, want %s alone", what, open, p.ID)
	}
}

// TestWhoLeavesEndsNoPage: somebody else may be paying on it, or they themselves in another tab.
func TestWhoLeavesEndsNoPage(t *testing.T) { // PAY-AC9, PAY-AC15, finding 2
	t.Parallel()
	for what, alone := range map[string]bool{"two owners": false, "one in two tabs": true} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			c := aCounter(t, aMarchDay)
			ada := c.owner()
			other := ada
			if !alone {
				other = c.anotherOwner()
			}
			p := c.ofStripe("PAY-AC15 "+what, c.goesOn(ada, "small"))
			if q := c.ofStripe("PAY-AC15 "+what, c.goesOn(other, "small")); q.ID != p.ID {
				t.Fatalf("PAY-AC15 the same choice opens %s beside %s", q.ID, p.ID)
			}
			for range 2 { // once more, as with "Back" of the browser
				c.comes(ada, p.Left).saysAll(t, "PAY-AC9 where one leaves", nothingPaid, "Choose a plan")
				c.staysOpen("where one leaves", p)
			}
			if again := c.ofStripe("PAY-AC9 who left", c.goesOn(ada, "small")); again.ID != p.ID {
				t.Errorf("PAY-AC9 who left and chooses the same again is led to %s, want the page that is open, %s", again.ID, p.ID)
			}
			c.comes(ada, p.Left)
			if err := c.stripe.Pays(p.URL, stripetest.Good); err != nil {
				t.Fatalf("PAY-AC15 one left, and the other can't pay on the same page any more: %v", err)
			}
			// Nobody here knows yet that it was paid.
			c.comes(ada, p.Left).saysNone(t, "PAY-AC9 left once more after the other paid", nothingPaid)
			c.comes(other, p.Back).saysAll(t, "PAY-AC15 the one who paid", "is on the Small plan")
			c.is("PAY-AC15 it has", c.has(c.acme), onSmall)
			c.is("PAY-AC15 paid is", c.paidAll(), "1 with [423]")
		})
	}
}

// TestAnOldLinkDoesNothingToANewerPage, of the same choice or of another one: that stays open, and
// what is said is so of it. "Nothing was paid" is, until somebody has paid on it.
func TestAnOldLinkDoesNothingToANewerPage(t *testing.T) { // PAY-AC9, PAY-AC15, design E29, finding 1
	t.Parallel()
	for what, over := range map[string]func(c *counter, first page){
		"the first has run out":           func(c *counter, _ page) { c.passes(25 * time.Hour) },
		"the first was ended at Stripe":   func(c *counter, p page) { c.inStripe("POST", "checkout/sessions/"+p.ID+"/expire") },
		"the first was left":              func(c *counter, p page) { c.comes(c.owner(), p.Left) },
		"something else was chosen since": func(c *counter, _ page) { c.ofStripe("the choice between", c.goesOn(c.owner(), "big")) },
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			c := aCounter(t, aMarchDay)
			first := c.ofStripe("PAY-AC9", c.goesOn(c.owner(), "small"))
			over(c, first)
			ada, mia := c.owner(), c.anotherOwner()
			second := c.ofStripe("PAY-AC9 the page after it", c.goesOn(mia, "small"))
			for range 2 {
				c.comes(ada, first.Left).saysAll(t, "PAY-AC9 the old link, "+what, nothingPaid)
				c.staysOpen("after the old link, where "+what, second)
			}
			c.comes(ada, first.Back).saysNone(t, "PAY-AC8 the other old link, "+what, isConfirmed, "Small plan")
			c.staysOpen("after the other old link, where "+what, second)
			if err := c.stripe.Pays(second.URL, stripetest.Good); err != nil {
				t.Fatalf("PAY-AC15 after an old link the newer page can't be paid: %v", err)
			}
			c.comes(ada, first.Left).saysNone(t, "PAY-AC9 the old link once the newer page is paid", nothingPaid)
			c.comes(mia, second.Back).saysAll(t, "PAY-AC15", "is on the Small plan")
			c.is("PAY-AC15 it has", c.has(c.acme), onSmall)
			c.pages(1)
		})
	}
}

// TestAWayThatWasPaidIsOver as soon as the plan is there, also where nobody comes back. After that
// plan has ended the same one can be bought anew, at the first press, and on the same day.
func TestAWayThatWasPaidIsOver(t *testing.T) { // PAY-AC15, PAY-AC30, design E5, E25, finding 3
	t.Parallel()
	for what, heard := range map[string]bool{"it is known that it was paid and that it ended": true, "nobody here knows of either": false} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			c := aCounter(t, aMarchDay)
			ada := c.owner()
			first := c.ofStripe("PAY-AC15", c.goesOn(ada, "small"))
			c.pays(first) // and she never comes back
			if heard {
				c.takesOver()
				c.is("PAY-AC8 with the news it has", c.has(c.acme), onSmall)
				c.wayIsOver("paid and taken over")
			}
			c.passes(time.Hour)
			c.inStripe("DELETE", "subscriptions/"+fmt.Sprint(c.inStripe("GET", "checkout/sessions/"+first.ID)["subscription"]))
			if heard {
				c.takesOver()
				c.is("PAY-AC30 ended at Stripe it has", c.has(c.acme), onStart)
			}
			second := c.ofStripe("PAY-AC15 bought anew, "+what, c.goesOn(ada, "small"))
			c.staysOpen("bought anew, where "+what, second)
			c.pays(second)
			c.comes(ada, second.Back).saysAll(t, "PAY-AC15 bought anew", "is on the Small plan")
			c.is("PAY-AC15 bought anew it has", c.has(c.acme), onSmall)
			c.wayIsOver("bought anew and back")
		})
	}
}

// blindTill is a Stripe that says nothing of subscriptions while it is blind, and all else.
type blindTill struct {
	ofservice.Till
	blind *atomic.Bool
}

func (b blindTill) Subscription(ctx context.Context, id string) (pay.Subscription, error) {
	if b.blind.Load() {
		return pay.Subscription{}, pay.ErrAway
	}
	return b.Till.Subscription(ctx, id)
}

func (b blindTill) Subscriptions(ctx context.Context, customer, after string) ([]pay.Subscription, string, error) {
	if b.blind.Load() {
		return nil, "", pay.ErrAway
	}
	return b.Till.Subscriptions(ctx, customer, after)
}

// TestThatSomebodyIsBackIsAskedOfStripe: the address alone, typed by hand or loaded again, says
// nothing of a payment, on that page, on the plain one, to another owner or later.
func TestThatSomebodyIsBackIsAskedOfStripe(t *testing.T) { // PAY-AC8, PAY-R7, finding 3
	t.Parallel()
	// nobodyWaits fails where any owner is told of a payment now, or two hours from now.
	nobodyWaits := func(c *counter, what string) {
		c.t.Helper()
		for _, later := range []time.Duration{0, 2 * time.Hour} {
			c.passes(later)
			for _, v := range []*visitor{c.owner(), c.anotherOwner()} {
				plainly(mainOf(v.at("/plan"))).saysNone(c.t, fmt.Sprint("PAY-AC8 ", later, " after ", what), isConfirmed, "plan now")
			}
		}
	}
	t.Run("with a page that is open", func(t *testing.T) {
		t.Parallel()
		c := aCounter(t, aMarchDay)
		ada := c.owner()
		p := c.ofStripe("PAY-AC8", c.goesOn(ada, "small"))
		a := c.comes(ada, p.Back)
		a.saysNone(t, "PAY-AC8 with nothing paid", isConfirmed)
		a.claims(t, "PAY-AC8 by the way back of a payment")
		if back := c.way().Back; !back.IsZero() {
			t.Errorf("PAY-AC8 with nothing paid it is kept that somebody came back at %v", back)
		}
		nobodyWaits(c, "a page that is open")
		c.comes(ada, p.Left).saysAll(t, "PAY-AC9 left then", nothingPaid)
		nobodyWaits(c, "it was left")
		c.staysOpen("after both links", p)
	})
	t.Run("with a page that has ended unpaid", func(t *testing.T) {
		t.Parallel()
		for link, of := range map[string]func(p page) string{"back": func(p page) string { return p.Back }, "left": func(p page) string { return p.Left }} {
			t.Run(link, func(t *testing.T) {
				t.Parallel()
				c := aCounter(t, aMarchDay)
				ada := c.owner()
				p := c.ofStripe("PAY-AC8", c.goesOn(ada, "small"))
				c.inStripe("POST", "checkout/sessions/"+p.ID+"/expire")
				a := c.comes(ada, of(p))
				a.saysNone(t, "PAY-AC8 with a page that has ended", isConfirmed)
				c.wayIsOver("ended unpaid, by the link " + link)
				nobodyWaits(c, "a page that has ended")
			})
		}
	})
	t.Run("while Stripe is away", func(t *testing.T) {
		t.Parallel()
		c := aCounter(t, aMarchDay)
		ada := c.owner()
		p := c.ofStripe("PAY-AC8", c.goesOn(ada, "small"))
		mended := c.stripe.Breaks("* *", stripetest.Fails)
		c.comes(ada, p.Back).claims(t, "PAY-AC8 while Stripe is away")
		mended()
		// With its word that nothing was paid, nobody is told of a payment any more.
		c.comes(ada, p.Back).saysNone(t, "PAY-AC8 with Stripe's word", isConfirmed)
		nobodyWaits(c, "Stripe's word")
	})
	t.Run("paid, and what began can't be read yet", func(t *testing.T) {
		t.Parallel()
		var blind atomic.Bool
		blinds := func(d *hostedDeps) { d.till = blindTill{d.till, &blind} }
		c := aCounter(t, aMarchDay, blinds)
		ada, mia := c.owner(), c.anotherOwner()
		p := c.ofStripe("PAY-AC8", c.goesOn(ada, "small"))
		c.pays(p)
		blind.Store(true)
		c.comes(ada, p.Back).saysAll(t, "plan.pay.waits", isConfirmed)
		plainly(mia.at("/plan")).saysAll(t, "PAY-AC8 the other owner", isConfirmed)
		c.startsAgain(func(d *hostedDeps) { withContact(d); d.paidAt(t, c.stripe); blinds(d) })
		plainly(mia.at("/plan")).saysAll(t, "PAY-AC8 after a restart", isConfirmed)
		blind.Store(false)
		c.untilItHas(ada, onSmall)
		c.pages(1)
	})
}

// TestNothingThatWasReadBeforeIsWrittenBack, where two are at it: what Stripe answers comes when
// the way has long gone on.
func TestNothingThatWasReadBeforeIsWrittenBack(t *testing.T) { // PAY-AC15, design E5, E29, finding 5
	t.Parallel()
	// between has one ask, and does the rest while the first answer of Stripe is held back.
	between := func(c *counter, asks func() answer, does func()) answer {
		c.t.Helper()
		asked, letGo := c.stripe.Holds("GET *")
		got := make(chan answer, 1)
		go func() { got <- asks() }()
		c.awaitsIt("Stripe to be asked", asked)
		does()
		letGo()
		return <-got
	}
	t.Run("paid and taken over while the same is pressed again", func(t *testing.T) {
		t.Parallel()
		c := aCounter(t, aMarchDay)
		ada, mia := c.owner(), c.anotherOwner()
		p := c.ofStripe("PAY-AC15", c.goesOn(ada, "small"))
		path, form := c.ticks(mia, c.opensPay(mia, "small"), goOn)
		between(c, func() answer { return mia.post(path, form) }, func() {
			c.pays(p)
			c.takesOver()
		})
		c.wayIsOver("paid while the same was pressed again")
		c.is("PAY-AC15 it has", c.has(c.acme), onSmall)
		c.nothingIsOpen("beside a plan that is paid")
		c.pages(1)
	})
	t.Run("another choice while somebody comes back", func(t *testing.T) {
		t.Parallel()
		c := aCounter(t, aMarchDay)
		ada, mia := c.owner(), c.anotherOwner()
		first := c.ofStripe("PAY-AC15", c.goesOn(ada, "small"))
		path, form := c.ticks(mia, c.opensPay(mia, "big"), goOn)
		var second page
		between(c, func() answer { return ada.get(strings.TrimPrefix(first.Back, c.site)) }, func() {
			second = c.ofStripe("PAY-AC15 the other choice", mia.post(path, form))
		})
		if is := c.way(); is.Plan != c.product["big"] || is.Page != second.ID || !is.Back.IsZero() {
			t.Errorf("design E29 after another choice what is kept is %+v, want the page %s of it, and that nobody came back", is, second.ID)
		}
		c.staysOpen("after another choice", second)
		if again := c.ofStripe("PAY-AC15 pressed once more", mia.post(path, form)); again.ID != second.ID {
			t.Errorf("PAY-AC15 the other choice once more opens %s, want %s", again.ID, second.ID)
		}
		c.pays(second)
		c.comes(mia, second.Back)
		c.is("PAY-AC15 it has", c.has(c.acme), onBig)
		c.pages(1)
	})
}

func (c *counter) nothingIsOpen(what string) {
	c.t.Helper()
	if open := c.open(); len(open) != 0 {
		c.t.Errorf("PAY-AC15 %s these pages can be paid: %+v", what, open)
	}
}
