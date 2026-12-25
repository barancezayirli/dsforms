package main

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	ofservice "github.com/barancezayirli/formward/internal/hosted"
	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// One subscription for one organization, whatever is pressed, by whom and when, and a Stripe
// that is away while somebody wants to pay (T22 of phase 3). The driver is in
// hosted_counter_test.go.

// atOnce sends several requests at the same moment, each from its own browser.
func atOnce(all ...func() answer) []answer {
	got, start := make([]answer, len(all)), make(chan struct{})
	var over sync.WaitGroup
	for n, ask := range all {
		over.Go(func() { <-start; got[n] = ask() })
	}
	close(start)
	over.Wait()
	return got
}

// TestTheSameChoiceIsOnePaymentPage: two clicks, two tabs and two owners, at once and one after
// another, also after a restart.
func TestTheSameChoiceIsOnePaymentPage(t *testing.T) { // PAY-AC15, design E5
	t.Parallel()
	c := aCounter(t, aMarchDay)
	ada, mia := c.owner(), c.anotherOwner()
	press := func(v *visitor) func() answer {
		path, form := c.ticks(v, c.opensPay(v, "small"), goOn, "mail")
		return func() answer { return v.post(path, form) }
	}
	var all []func() answer
	for range 4 {
		all = append(all, press(ada), press(mia))
	}
	pages := map[string]bool{}
	for _, a := range atOnce(all...) {
		pages[c.ofStripe("PAY-AC15 pressed at once", a).ID] = true
	}
	c.passes(time.Minute)
	pages[c.ofStripe("PAY-AC15 a minute later", press(mia)()).ID] = true
	c.startsAgain(func(d *hostedDeps) { withContact(d); d.paidAt(t, c.stripe) })
	pages[c.ofStripe("design E5 after a restart", press(ada)()).ID] = true
	if len(pages) != 1 || len(c.opened()) != 1 {
		t.Errorf("PAY-AC15 the same choice led to %d payment pages, and %d were opened, want one", len(pages), len(c.opened()))
	}
	if n := c.customers(); n != 1 {
		t.Errorf("PAY-AC15 the organization is %d customers at Stripe, want one", n)
	}

	p := c.open()[0]
	c.pays(p)
	// It is paid, and nobody here knows yet: a second page would be a second payment.
	for _, a := range atOnce(press(ada), press(mia)) {
		if b := plainly(ada.lands(c.notToStripe("PAY-AC15 paid meanwhile", a))); !strings.HasPrefix(b.path, ada.root+"/admin/plan") {
			t.Errorf("PAY-AC15 paid meanwhile it leads to %s", b.path)
		}
	}
	plainly(ada.at("/plan")).saysAll(t, "PAY-AC15 paid meanwhile", "is on the Small plan")
	c.is("PAY-AC15 it has", c.has(c.acme), "Small with 470 emails")
	c.is("PAY-AC15 paid is", c.paidAll(), "1 with [692]") // of 11 and 7 dollars, for 11 days and 22 hours of 31 days
}

// TestAnOpenPageIsGivenAgainForAnHour, where it asks for the sum that was just named. After that
// it is ended and another one opened: there are never two that can be paid.
func TestAnOpenPageIsGivenAgainForAnHour(t *testing.T) { // PAY-AC15, PAY-R9, design E5, J1
	t.Parallel()
	c := aCounter(t, aMarchDay)
	c.costs("small", 300) // of which a cent is more than two hours
	c.takesOver()
	ada, mia := c.owner(), c.anotherOwner()
	press := func(what string, v *visitor) page {
		t.Helper()
		named, _, _ := strings.Cut(c.opensPay(v, "small").said(t, "Today"), ",") // "$1.15, for the days left this month"
		p := c.ofStripe(what, c.goesOn(v, "small"))
		if dollars(p.Cents) != named {
			t.Errorf("PAY-R9 %s Stripe asks for %s, and the page has just named %s", what, dollars(p.Cents), named)
		}
		if open := c.open(); len(open) != 1 || open[0].ID != p.ID {
			t.Errorf("PAY-AC15 %s there are %+v that can be paid, want the one that it led to", what, open)
		}
		return p
	}
	first := press("the first time", ada)
	c.passes(59 * time.Minute)
	if again := press("within the hour", mia); again.ID != first.ID {
		t.Error("design E5 within the hour the same choice is led to another page")
	}
	c.passes(2 * time.Minute)
	second := press("after the hour", ada)
	if second.ID == first.ID {
		t.Error("PAY-R9 after the hour the old page is given again")
	}
	if err := c.stripe.Pays(first.URL, stripetest.Good); err == nil {
		t.Error("PAY-AC15 the old page can be paid beside the new one")
	}
	c.passes(59 * time.Minute) // counted from the new one, whoever was led to the first
	if again := press("within the hour of the new one", mia); again.ID != second.ID {
		t.Error("design E5 within the hour of the new page the same choice is led to a third one")
	}

	c.costs("small", 1100) // of which a cent is 40 minutes
	c.takesOver()
	third := press("at another price", ada)
	c.passes(45 * time.Minute)
	last := press("a cent later, within the hour", mia)
	if last.ID == third.ID || last.Cents >= third.Cents {
		t.Errorf("PAY-R9 45 minutes later it asks for %d on page %s, and before for %d on %s; want another page that asks for less", last.Cents, last.ID, third.Cents, third.ID)
	}
	c.pays(last)
	c.comes(mia, last.Back)
	c.is("PAY-AC15 it has", c.has(c.acme), onSmall)
	c.is("PAY-AC15 paid is", c.paidAll(), fmt.Sprintf("1 with [%d]", last.Cents))
}

func (c *counter) customers() int {
	c.t.Helper()
	all, _ := c.inStripe("GET", "customers", "limit", "100")["data"].([]any)
	return len(all)
}

// TestTwoOwnersChooseDifferentPlansAtOnce: the page that can be paid is that of one of them.
func TestTwoOwnersChooseDifferentPlansAtOnce(t *testing.T) { // PAY-AC15, design E29
	t.Parallel()
	c := aCounter(t, aMarchDay)
	ada, mia := c.owner(), c.anotherOwner()
	choices := []func() answer{}
	for n, v := range []*visitor{ada, mia, ada, mia} {
		path, form := c.ticks(v, c.opensPay(v, []string{"small", "big"}[n%2]), goOn)
		choices = append(choices, func() answer { return v.post(path, form) })
	}
	led := map[string]bool{}
	for _, a := range atOnce(choices...) {
		if a.status != http.StatusSeeOther {
			t.Errorf("PAY-AC15 pressed at once it is answered %d: %.300s", a.status, a.words)
		}
		led[a.to] = true
	}
	open := c.open()
	if len(open) != 1 || !led[open[0].URL] {
		t.Fatalf("design E29 of the choices made at once open are %+v, want one that somebody was led to", open)
	}

	// The later one ends the earlier one.
	first := c.ofStripe("PAY-AC15", c.goesOn(ada, "small"))
	second := c.ofStripe("PAY-AC15", c.goesOn(mia, "big"))
	if err := c.stripe.Pays(first.URL, stripetest.Good); err == nil {
		t.Error("design E29 the earlier page can be paid beside the later one")
	}
	c.pays(second)
	c.comes(mia, second.Back)
	c.is("PAY-AC15 it has", c.has(c.acme), onBig)
	c.pages(1)
}

// TestTheFirstWasPaidWhileTheSecondChose: she is led to the page of the plan, and no second
// payment page opens.
func TestTheFirstWasPaidWhileTheSecondChose(t *testing.T) { // PAY-AC15, design E29
	t.Parallel()
	c := aCounter(t, aMarchDay)
	ada, mia := c.owner(), c.anotherOwner()
	first := c.ofStripe("PAY-AC15", c.goesOn(ada, "small"))
	path, form := c.ticks(mia, c.opensPay(mia, "big"), goOn)
	c.pays(first)
	a := plainly(mia.lands(c.notToStripe("PAY-AC15 where the first was paid", mia.post(path, form))))
	a.saysAll(t, "PAY-AC15 where the first was paid", "is on the Small plan")
	if len(c.open()) != 0 || len(c.opened()) != 1 {
		t.Errorf("design E29 %d pages were opened, and %d are open; want the first alone, which is paid", len(c.opened()), len(c.open()))
	}
	c.is("PAY-AC15 it has", c.has(c.acme), onSmall)
	c.is("PAY-AC15 paid is", c.paidAll(), "1 with [423]")
}

// TestItIsPaidInTheMomentInWhichAnotherPageIsOpened, before the first can be ended.
func TestItIsPaidInTheMomentInWhichAnotherPageIsOpened(t *testing.T) { // PAY-AC15, design E29
	t.Parallel()
	c := aCounter(t, aMarchDay)
	ada, mia := c.owner(), c.anotherOwner()
	first := c.ofStripe("PAY-AC15", c.goesOn(ada, "small"))
	path, form := c.ticks(mia, c.opensPay(mia, "big"), goOn)
	// Stripe has read the first page as an open one, and its answer is on the way here.
	read, letGo := c.stripe.Holds("GET /v1/checkout/sessions/" + first.ID)
	got := make(chan answer, 1)
	go func() { got <- mia.post(path, form) }()
	c.awaitsIt("the first page to be read", read)
	c.pays(first)
	letGo()
	a := plainly(mia.lands(c.notToStripe("design E29 paid in that moment", <-got)))
	a.claims(t, "design E29 paid in that moment")
	if n := len(c.open()); n != 0 {
		t.Errorf("design E29 %d pages are open beside a plan that is paid", n)
	}
	c.untilItHas(ada, onSmall)
	c.pages(1)
}

// awaitsIt waits for something that a test held back.
func (c *counter) awaitsIt(what string, done <-chan struct{}) {
	c.t.Helper()
	select {
	case <-done:
	case <-time.After(support.Hangs):
		c.t.Fatalf("after %v still waiting for %s", support.Hangs, what)
	}
}

// TestStripeIsAwayWhenSomebodyWantsToPay: nothing is paid, and all else goes on. "Try again" is
// one payment page then, however Stripe failed, and with what was ticked.
func TestStripeIsAwayWhenSomebodyWantsToPay(t *testing.T) { // PAY-AC10, PAY-AC15, design E5, E7, plan.pay.closed
	t.Parallel()
	for what, how := range map[string]stripetest.Trouble{"can't be reached": stripetest.Away, "answers an error, and the same one for a day": stripetest.Fails, "does it, and its answer is lost": stripetest.Lost,
		"has too much to do": stripetest.Busy, "breaks off in its answer": stripetest.Garbled} {
		for _, step := range []string{"POST /v1/customers", "POST /v1/checkout/sessions", "* *"} {
			t.Run(what+", "+strings.NewReplacer("/", " ", "*", "all").Replace(step), func(t *testing.T) {
				t.Parallel()
				c := aCounter(t, aMarchDay)
				ada := c.owner()
				path, form := c.ticks(ada, c.opensPay(ada, "small"), goOn, "mail")
				mended := c.stripe.Breaks(step, how)
				// What was done and got lost on its way may be asked for again at once: that is as good.
				finds := func(a answer) bool {
					if (how != stripetest.Lost && how != stripetest.Garbled) || step == "* *" || !strings.Contains(a.to, "pay.example") {
						return false
					}
					mended()
					c.isPaidOnce(ada, c.ofStripe("PAY-AC10 "+what, a))
					return true
				}
				a := plainly(ada.post(path, form))
				if finds(a) {
					return
				}
				c.notToOther(a)
				a.saysAll(t, "plan.pay.closed", "Upgrade to the Small plan", "The payment page does not open right now. Nothing was paid. Try again in a few minutes.", "$11.00, tax included")
				if a.status != http.StatusServiceUnavailable && a.status != http.StatusBadGateway && a.status != http.StatusOK {
					t.Errorf("plan.pay.closed it answers %d", a.status)
				}
				if to := a.link(t, "Cancel"); to != ada.root+"/admin"+thePlans {
					t.Errorf("plan.pay.closed %q leads to %q", "Cancel", to)
				}
				// What doesn't need Stripe works, here and for whoever writes to them.
				for _, there := range []string{"", "/forms", "/plan", thePlans, c.payFor("big"), "/members"} {
					ada.at(there).saysNone(t, "PAY-AC10", "went wrong")
				}
				if b := c.browser().post("/f/zz-acme-f", url.Values{"message": {"zz-hello"}}); b.status >= 400 {
					t.Errorf("PAY-AC10 a message is answered %d meanwhile", b.status)
				}
				again := plainly(ada.post(c.ticks(ada, a, goAgain)))
				if finds(again) {
					return
				}
				if c.notToOther(again).buttonOf(goAgain) == nil {
					t.Errorf("plan.pay.closed tried again while it is away: %.300s", again.words)
				}
				mended()
				p := c.ofStripe("PAY-AC10 tried again", ada.post(c.ticks(ada, a, goAgain)))
				c.isPaidOnce(ada, p)
			})
		}
	}
}

// isPaidOnce pays on a page for the small plan with the extra, after trouble: it is the one
// that is open, of the one customer, and there is one payment.
func (c *counter) isPaidOnce(v *visitor, p page) {
	c.t.Helper()
	c.is("PAY-AC10 on the page of Stripe is", fmt.Sprint(p.Cents), "692")
	if n := len(c.open()); n != 1 {
		c.t.Errorf("PAY-AC15 %d payment pages are open, want one", n)
	}
	c.pays(p)
	c.comes(v, p.Back)
	c.is("PAY-AC10 it has", c.has(c.acme), "Small with 470 emails")
	c.is("PAY-AC15 paid is", c.paidAll(), "1 with [692]")
	if n := c.customers(); n != 1 {
		c.t.Errorf("PAY-AC15 the organization is %d customers at Stripe, want one", n)
	}
}

// notToOther fails where an answer leads anywhere: the page is the answer itself.
func (c *counter) notToOther(a answer) answer {
	c.t.Helper()
	if a.to != "" {
		c.t.Fatalf("it leads to %q, want a page that says that Stripe is away", a.to)
	}
	return a
}

// TestTheEarlierPageCanNotBeEnded, since Stripe is away: then no second one opens.
func TestTheEarlierPageCanNotBeEnded(t *testing.T) { // PAY-AC10, PAY-AC15, design E29
	t.Parallel()
	c := aCounter(t, aMarchDay)
	ada := c.owner()
	first := c.ofStripe("PAY-AC15", c.goesOn(ada, "small"))
	path, form := c.ticks(ada, c.opensPay(ada, "big"), goOn)
	mended := c.stripe.Breaks("* /v1/checkout/sessions/"+first.ID, stripetest.Fails)
	a := plainly(c.notToOther(ada.post(path, form)))
	a.saysAll(t, "design E29 the earlier one can't be ended", "The payment page does not open right now.", "Upgrade to the Big plan")
	a.claims(t, "design E29 the earlier one may have been paid, and")
	if n := len(c.opened()); n != 1 {
		t.Errorf("design E29 with the earlier one still open there are %d", n)
	}
	mended()
}

// TestNobodyIsToldThatNothingWasPaidWhereAPageWasOpen: the one that was opened before may have
// been paid, and with Stripe away that can't be asked. What is chosen then makes no difference.
func TestNobodyIsToldThatNothingWasPaidWhereAPageWasOpen(t *testing.T) { // PAY-AC8, PAY-AC10, design E2, E29
	t.Parallel()
	for what, one := range map[string]struct{ short, away string }{
		"the same plan again": {"small", "* *"}, "the same one, and only pages can't be asked for": {"small", "* /v1/checkout/sessions"},
		"another one": {"big", "* *"}, "another one, and only pages can't be ended": {"big", "* /v1/checkout/sessions/*"},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			c := aCounter(t, aMarchDay)
			ada, mia := c.owner(), c.anotherOwner()
			first := c.ofStripe("PAY-AC15", c.goesOn(ada, "small"))
			path, form := c.ticks(mia, c.opensPay(mia, one.short), goOn)
			c.pays(first) // and nobody here knows
			mended := c.stripe.Breaks(one.away, stripetest.Fails)
			a := plainly(mia.post(path, form))
			if a.to != "" && a.to != first.URL {
				a = plainly(mia.lands(c.notToStripe("PAY-AC10 while Stripe is away", a)))
			}
			a.claims(t, "PAY-AC10 while Stripe is away and the page may be paid")
			mended()
			b := plainly(mia.lands(c.notToStripe("PAY-AC10 when Stripe is back", mia.post(path, form))))
			b.saysAll(t, "PAY-AC10 when Stripe is back", "is on the Small plan")
			c.is("PAY-AC15 paid is", c.paidAll(), "1 with [423]")
		})
	}
}

// TestOneThatWaitsForStripeHoldsUpNobody: neither her own other pages, nor another organization,
// nor who writes to a form.
func TestOneThatWaitsForStripeHoldsUpNobody(t *testing.T) { // PAY-AC10, design E7
	t.Parallel()
	c := aCounter(t, aMarchDay)
	ada, ben := c.owner(), c.as(c.ben, c.box)
	path, form := c.ticks(ada, c.opensPay(ada, "small"), goOn)
	asked, letGo := c.stripe.Holds("POST /v1/checkout/sessions")
	defer letGo()
	got := make(chan answer, 1)
	go func() { got <- ada.post(path, form) }()
	c.awaitsIt("Stripe to be asked for the page", asked)
	other := make(chan struct{})
	go func() {
		defer close(other)
		beside := c.owner()
		for _, there := range []string{"/plan", "/forms", thePlans} {
			beside.at(there)
		}
		if b := c.browser().post("/f/zz-acme-f", url.Values{"message": {"zz-hello"}}); b.status >= 400 {
			t.Errorf("PAY-AC10 a message is answered %d meanwhile", b.status)
		}
		p := c.ofStripe("PAY-AC10 the other organization", c.goesOn(ben, "big"))
		c.pays(p)
		c.comesTo(ben, p.Back)
	}()
	c.awaitsIt("everybody else, while one waits for Stripe", other)
	c.is("PAY-AC10 the other organization has", c.has(c.box), onBig)
	letGo()
	c.ofStripe("PAY-AC10 the one that waited", <-got)
}

// tillWithAnEnd notes until when each question may take that somebody waits for.
type tillWithAnEnd struct {
	ofservice.Till
	ends func(call string, end time.Time, is bool)
}

func (w tillWithAnEnd) notes(ctx context.Context, call string) {
	end, is := ctx.Deadline()
	w.ends(call, end, is)
}

func (w tillWithAnEnd) Customer(ctx context.Context, key, organization, email string) (string, error) {
	w.notes(ctx, "Customer")
	return w.Till.Customer(ctx, key, organization, email)
}

func (w tillWithAnEnd) Checkout(ctx context.Context, key string, order pay.Order) (pay.Page, error) {
	w.notes(ctx, "Checkout")
	return w.Till.Checkout(ctx, key, order)
}

func (w tillWithAnEnd) EndCheckout(ctx context.Context, page string) (pay.PageEnd, error) {
	w.notes(ctx, "EndCheckout")
	return w.Till.EndCheckout(ctx, page)
}

func (w tillWithAnEnd) ReadCheckout(ctx context.Context, page string) (pay.PageEnd, error) {
	w.notes(ctx, "ReadCheckout")
	return w.Till.ReadCheckout(ctx, page)
}

// TestNobodyWaitsLongerThanTenSeconds for all that is asked of Stripe together, and not for each
// of it: the page before is ended, the customer made and the new page opened.
func TestNobodyWaitsLongerThanTenSeconds(t *testing.T) { // PAY-AC10, design E7
	t.Parallel()
	var mu sync.Mutex
	var ends []time.Time
	c := aCounter(t, aMarchDay, func(d *hostedDeps) {
		d.till = tillWithAnEnd{d.till, func(call string, end time.Time, is bool) {
			mu.Lock()
			defer mu.Unlock()
			if !is {
				t.Errorf("design E7 %s is asked without an end", call)
			}
			ends = append(ends, end)
		}}
	})
	ada := c.owner()
	c.goesOn(ada, "small")
	path, form := c.ticks(ada, c.opensPay(ada, "big"), goOn)
	mu.Lock()
	ends = nil
	mu.Unlock()
	ada.post(path, form)
	over := time.Now()
	mu.Lock()
	defer mu.Unlock()
	if len(ends) < 2 {
		t.Fatalf("Stripe was asked %d things, so this tests nothing", len(ends))
	}
	for _, end := range ends {
		if !end.Equal(ends[0]) {
			t.Errorf("design E7 what is asked of Stripe for one answer ends at %v, so each has a time of its own; want one for all", ends)
			break
		}
	}
	if left := ends[0].Sub(over); left > 10*time.Second {
		t.Errorf("design E7 once it is answered Stripe could still take %v", left)
	}
}
