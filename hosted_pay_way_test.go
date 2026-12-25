package main

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	ofservice "github.com/barancezayirli/formward/internal/hosted"
	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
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
	isConfirmed = "being confirmed"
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

// tillBefore is a Stripe at which something happens before each question that it names below
// or in hosted_billing_test.go. An error of it is the answer, and without before nothing happens.
type tillBefore struct {
	ofservice.Till
	before func(ctx context.Context, call string) error
}

func (b tillBefore) asks(ctx context.Context, call string) error {
	if b.before == nil {
		return nil
	}
	return b.before(ctx, call)
}

func (b tillBefore) Subscription(ctx context.Context, id string) (pay.Subscription, error) {
	if err := b.asks(ctx, "Subscription"); err != nil {
		return pay.Subscription{}, err
	}
	return b.Till.Subscription(ctx, id)
}

func (b tillBefore) Subscriptions(ctx context.Context, customer, after string) ([]pay.Subscription, string, error) {
	if err := b.asks(ctx, "Subscriptions"); err != nil {
		return nil, "", err
	}
	return b.Till.Subscriptions(ctx, customer, after)
}

func (b tillBefore) ReadCheckout(ctx context.Context, page string) (pay.PageEnd, error) {
	if err := b.asks(ctx, "ReadCheckout"); err != nil {
		return pay.PageEnd{}, err
	}
	return b.Till.ReadCheckout(ctx, page)
}

func (b tillBefore) EndCheckout(ctx context.Context, page string) (pay.PageEnd, error) {
	if err := b.asks(ctx, "EndCheckout"); err != nil {
		return pay.PageEnd{}, err
	}
	return b.Till.EndCheckout(ctx, page)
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
		// With its word that nothing was paid, nobody is told of a payment any more. The page or
		// the service itself may ask for it.
		c.must(support.Until("the page of the plan to say nothing of a payment", func() (bool, string, error) {
			says := mainOf(c.comes(ada, p.Back)).words
			return !strings.Contains(says, isConfirmed), says, nil
		}))
		nobodyWaits(c, "Stripe's word")
	})
	t.Run("paid, and what began can't be read yet", func(t *testing.T) {
		t.Parallel()
		var blind atomic.Bool
		blinds := func(d *hostedDeps) {
			d.till = tillBefore{d.till, func(_ context.Context, call string) error {
				if blind.Load() && strings.HasPrefix(call, "Subscription") {
					return pay.ErrAway
				}
				return nil
			}}
		}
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
		c.takesOver()
		plainly(mainOf(mia.at("/plan"))).saysNone(t, "PAY-AC8 with Stripe's word", isConfirmed)
		c.is("PAY-AC8 with Stripe's word it has", c.has(c.acme), onSmall)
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

// again is after how many seconds a page loads itself anew, 0 where it doesn't.
func (a answer) again() (seconds int) {
	if found := regexp.MustCompile(`data-again="(\d+)"`).FindStringSubmatch(a.body); found != nil {
		seconds, _ = strconv.Atoi(found[1])
	}
	return seconds
}

// TestAnHourOfWaitingCostsLittle: three tabs of two owners stay open while Stripe says nothing, and
// load themselves again as the page has it. Stripe is asked for all of them together, and not for
// each load. After the first minute the page comes again less often.
func TestAnHourOfWaitingCostsLittle(t *testing.T) { // PAY-AC8, design E2, E7, finding 4
	t.Parallel()
	const tens = 100
	c := aCounter(t, aMarchDay)
	ada, mia := c.owner(), c.anotherOwner()
	p := c.ofStripe("PAY-AC8", c.goesOn(ada, "small"))
	c.pays(p)
	c.stripe.Breaks("GET *", stripetest.Fails)
	asked := len(c.stripe.Asked())
	link := strings.TrimPrefix(p.Back, c.site)
	type tab struct {
		loads func() answer
		at    time.Time
	}
	back := func(v *visitor) func() answer { return func() answer { return plainly(v.lands(v.get(link))) } }
	tabs := []*tab{{loads: back(ada)}, {loads: back(ada)}, {loads: func() answer { return plainly(mia.at("/plan")) }}}
	first, last, began := 0, 0, c.now()
	for c.now().Sub(began) < time.Hour {
		next := began.Add(time.Hour)
		for _, one := range tabs {
			if !one.at.After(c.now()) {
				a := one.loads()
				if last = a.again(); last == 0 {
					t.Fatalf("plan.pay.waits after %v the page doesn't load itself again: %.300s", c.now().Sub(began), mainOf(a).words)
				}
				if first == 0 {
					first = last
				}
				one.at = c.now().Add(time.Duration(last) * time.Second)
			}
			if one.at.Before(next) {
				next = one.at
			}
		}
		if n := len(c.stripe.Asked()) - asked; n > tens {
			t.Fatalf("design E7 after %v of waiting in three tabs Stripe was asked %d times, want tens in an hour", c.now().Sub(began), n)
		}
		c.itIs(next)
	}
	if first > 10 {
		t.Errorf("design E2 at first the page comes again after %d seconds, want every few", first)
	}
	if last <= first {
		t.Errorf("design E7 after an hour the page comes again every %d seconds, as at first (%d), want less often", last, first)
	}
}

// TestNoPageOfThePlanWaitsLongForStripe: whoever is back from there gets an answer after a short
// moment, whatever Stripe does, and the page of the plan alone asks nothing at all.
func TestNoPageOfThePlanWaitsLongForStripe(t *testing.T) { // PAY-AC10, design E7, finding 4
	t.Parallel()
	const moment = 3 * time.Second
	for name, of := range map[string]func(p page) string{"back": func(p page) string { return p.Back }, "left": func(p page) string { return p.Left }} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var mu sync.Mutex
			calls, notes := 0, false
			c := aCounter(t, aMarchDay, func(d *hostedDeps) {
				d.till = tillBefore{d.till, func(ctx context.Context, call string) error {
					mu.Lock()
					defer mu.Unlock()
					if !notes {
						return nil
					}
					calls++
					if end, is := ctx.Deadline(); !is || time.Until(end) > moment {
						t.Errorf("design E7 by the link %q %s may take until %v (%v), want %v at most", name, call, end, is, moment)
					}
					return nil
				}}
			})
			ada := c.owner()
			p := c.ofStripe("PAY-AC8", c.goesOn(ada, "small"))
			if name == "back" {
				c.pays(p)
			}
			mu.Lock()
			notes = true
			mu.Unlock()
			c.comes(ada, of(p))
			mu.Lock()
			defer mu.Unlock()
			if calls == 0 {
				t.Errorf("PAY-AC9 by the link %q Stripe isn't asked", name)
			}
		})
	}
	t.Run("the page of the plan, while Stripe hangs", func(t *testing.T) {
		t.Parallel()
		var hangs atomic.Bool
		free := make(chan struct{})
		defer close(free)
		c := aCounter(t, aMarchDay, func(d *hostedDeps) {
			d.till = tillBefore{d.till, func(ctx context.Context, _ string) error {
				if hangs.Load() {
					select {
					case <-free:
					case <-ctx.Done():
					}
					return pay.ErrAway
				}
				return nil
			}}
		})
		ada, mia := c.owner(), c.anotherOwner()
		p := c.ofStripe("PAY-AC8", c.goesOn(ada, "small"))
		c.pays(p)
		mended := c.stripe.Breaks("GET *", stripetest.Fails)
		c.comes(ada, p.Back).saysAll(t, "plan.pay.waits", isConfirmed)
		hangs.Store(true)
		mended()
		got := make(chan answer, 1)
		go func() { got <- mia.get(mia.root + "/admin/plan") }()
		// Far more than a page takes on a busy computer, and less than any question to Stripe may.
		support.Within(t, 5*time.Second, got, "the page of the plan while Stripe hangs")
	})
}

// TestTheNumberThatCameInIsSaidWhoeverLetThemIn: the news was faster than she was. All count that
// came in since the page was opened, also what was sent while she paid. It is said once.
func TestTheNumberThatCameInIsSaidWhoeverLetThemIn(t *testing.T) { // PAY-AC7, PAY-AC8, plan.choose.done, finding 6
	t.Parallel()
	for later, want := range map[int]string{0: "Your 3 waiting messages are in the inbox.", 1: "Your 4 waiting messages are in the inbox."} {
		t.Run(fmt.Sprint(later, " more while she paid"), func(t *testing.T) {
			t.Parallel()
			c := aCounter(t, aMarchDay)
			ada := c.owner()
			c.waitsSince(1, "zz-acme-f", "", 3)
			p := c.ofStripe("PAY-AC7", c.goesOn(ada, "small"))
			c.waitsSince(0, "zz-acme-f", "", later)
			c.pays(p)
			c.takesOver()
			c.behind.Round(t.Context()) // lets in what the news left waiting
			c.settled()
			if in := c.cameIn(); len(in) != 3+later {
				t.Fatalf("PAY-AC7 with the news and the night %d came in, so this tests nothing", len(in))
			}
			c.passes(time.Minute)
			c.comes(ada, p.Back).saysAll(t, "plan.choose.done after the news", "Acme zz-acme is on the Small plan now.", want)
			c.comes(ada, p.Back).saysNone(t, "plan.choose.done, a second time", "plan now", "in the inbox")
		})
	}
}

// TestWhereNothingIsPaidNextNoDayOfItIsNamed: it ends with the month, as somebody had it at Stripe.
// What is said then, if anything, is until when it runs.
func TestWhereNothingIsPaidNextNoDayOfItIsNamed(t *testing.T) { // PAY-AC25, PAY-R8, finding 7
	t.Parallel()
	c := aCounter(t, aMarchDay)
	ada := c.owner()
	c.buys(ada, "small").saysAll(t, "plan.choose.done", "Next payment on April 1, 2027.")
	id := fmt.Sprint(c.inStripe("GET", "subscriptions", "limit", "1")["data"].([]any)[0].(map[string]any)["id"])
	c.inStripe("POST", "subscriptions/"+id, "cancel_at_period_end", "true")
	c.takesOver()
	a := plainly(mainOf(ada.at("/plan")))
	a.saysAll(t, "PAY-AC25", "is on the Small plan")
	a.saysNone(t, "PAY-AC25 where the plan ends with the month", "Next payment on", "April 1, 2027")
	c.inStripe("POST", "subscriptions/"+id, "cancel_at_period_end", "false")
	c.takesOver()
	plainly(ada.at("/plan")).saysAll(t, "PAY-R8 taken back", "Next payment on April 1, 2027.")
}
