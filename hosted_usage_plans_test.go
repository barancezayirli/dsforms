package main

import (
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// The steps of a plan (T69 of phase 6; LCH-R6, E15): when one begins, becomes another or ends, with its name and nothing of what
// it costs. The news comes from Stripe, twice and in any order, and the service looks for itself too: it is one step.

const (
	startedSmall = "plan_started Small"
	changedBig   = "plan_changed Big"
	changedSmall = "plan_changed Small"
	endedSmall   = "plan_ended Small"
)

func TestThePlansOfAnAccountAreToldAsTheyHold(t *testing.T) { // LCH-R6, LCH-AC7, E15
	t.Parallel()
	c := thatCounts(t)
	v := c.comesIn(c.someone(), olive)
	want := []string{signedUp}
	is := func(when string, more ...string) {
		t.Helper()
		want = append(want, more...)
		c.areTold("E15", when, want...)
	}
	c.opensPay(v, "small")
	is("with the page before a payment open")
	c.buys(v, "small")
	is("once it pays", startedSmall)
	c.adds(v, "mail")
	is("with an extra")
	c.goesTo(utc(time.April, 5, 12, 0))
	is("a month later")
	c.upgrades(v, "big")
	is("with a bigger one", changedBig)
	c.goesDown(v, "small")
	c.keeps(v)
	is("with a smaller one that was chosen and taken back")
	c.goesDown(v, "small")
	is("with a smaller one chosen for the 1st")
	c.goesTo(utc(time.May, 5, 12, 0))
	is("once that holds", changedSmall)
	c.cancels(v)
	is("cancelled, while it still holds")
	must(t, v.lands(toStay(v)), http.StatusOK)
	is("kept after all")
	c.cancels(v)
	c.goesTo(utc(time.June, 5, 12, 0))
	is("once it is over", endedSmall)
	c.goesTo(utc(time.July, 5, 12, 0))
	is("a month after that")
	c.buys(v, "small")
	is("with a new one", startedSmall)
	haveOneNumber(t, "E15", c.steps(), "")
	c.mayAllBeSent()
}

// TestNewsOfAPlanThatComesTwiceIsOneStep, in any order, before and after whoever paid is back, with a start in between.
func TestNewsOfAPlanThatComesTwiceIsOneStep(t *testing.T) { // LCH-R6, E15
	t.Parallel()
	c := thatCounts(t)
	v := c.comesIn(c.someone(), olive)
	p := c.ofStripe("buying Small", c.goesOn(v, "small"))
	c.pays(p)
	news := c.stripe.News()
	hears := func() {
		t.Helper()
		for _, one := range news {
			c.hears(one)
		}
		c.behind.LookAtStripe(t.Context())
	}
	hears()
	c.comes(v, p.Back)
	c.comes(v, p.Back)
	slices.Reverse(news)
	hears()
	c.startsAgain(c.asBefore)
	hears()
	c.behind.Round(t.Context())
	c.areTold("LCH-R6", "with all the news twice", signedUp, startedSmall)

	// Several at one moment.
	began := len(c.stripe.News())
	c.upgrades(v, "big")
	later := c.stripe.News()[min(began, len(c.stripe.News())):]
	done := make(chan int, 2*len(later))
	for _, one := range append(slices.Clone(later), later...) {
		go func() {
			done <- c.hearsOf(one.Body, stripetest.Proof(one.Body, stripetest.Secret, c.now()), nil).status
		}()
	}
	for range cap(done) {
		if status := <-done; status != http.StatusOK && status != http.StatusServiceUnavailable { // and then Stripe sends it again
			t.Errorf("genuine news is answered %d", status)
		}
	}
	for _, one := range later {
		c.hears(one)
	}
	c.takesOver()
	c.areTold("LCH-R6", "with the news of a change at one moment", signedUp, startedSmall, changedBig)
}

// TestAPlanThatStripeEndsIsToldOnce, also where no news of it comes and the night finds it.
func TestAPlanThatStripeEndsIsToldOnce(t *testing.T) { // LCH-R6, E15
	t.Parallel()
	for _, hears := range []bool{true, false} {
		c := thatCounts(t)
		v := c.comesIn(c.someone(), olive)
		c.buys(v, "small")
		c.areTold("E15", "once it pays", signedUp, startedSmall)
		c.inStripe("DELETE", "subscriptions/"+c.subscription()["id"].(string))
		if hears {
			c.takesOver()
		}
		c.passes(24 * time.Hour)
		c.behind.Round(t.Context())
		c.behind.LookAtStripe(t.Context())
		c.takesOver()
		c.is("PAY-R7 it has", c.has(c.acme), onStart)
		c.areTold("LCH-R6", "once Stripe has ended it", signedUp, startedSmall, endedSmall)
	}
}

// TestAnOrganizationThatIsDeletedEndsItsPlanOnce: it is cancelled and still holds, and nothing that Stripe says later, and no
// night, ends it once more. One that pays nothing has nothing to end.
func TestAnOrganizationThatIsDeletedEndsItsPlanOnce(t *testing.T) { // LCH-R6, E15
	t.Parallel()
	c := thatCounts(t)
	v := c.comesIn(c.someone(), olive)
	c.buys(v, "small")
	c.cancels(v)
	want := []string{signedUp, startedSmall}
	c.areTold("E15", "cancelled, while it still holds", want...)
	v.removesIt("Of olive")
	c.isLeft(t, "deleted by its owner", c.acme, false)
	want = append(want, endedSmall)
	c.areTold("E15", "once it is deleted", want...)
	hears := func() {
		t.Helper()
		for _, one := range c.stripe.News() {
			c.hears(one)
		}
		c.behind.LookAtStripe(t.Context())
	}
	hears()
	c.goesTo(utc(time.April, 5, 12, 0))
	hears()
	c.startsAgain(c.asBefore)
	c.goesTo(utc(time.May, 5, 12, 0))
	haveOneNumber(t, "E15", c.areTold("LCH-R6", "with all that Stripe says later", want...), "")

	c.panelForgets()
	free := c.comesIn(c.someone(), percy)
	free.removesIt("Of percy")
	c.isLeft(t, "deleted by its owner", c.acme, false)
	c.areTold("E15", "of one that paid nothing", signedUp)

	c.panelForgets()
	was := c.comesIn(c.someone(), "quin@people.example")
	c.buys(was, "small")
	c.cancels(was)
	c.goesTo(utc(time.July, 5, 12, 0))
	c.areTold("E15", "of one whose plan is over", signedUp, startedSmall, endedSmall)
	was.removesIt("Of quin")
	c.isLeft(t, "deleted by its owner", c.acme, false)
	c.areTold("E15", "of one whose plan was over before", signedUp, startedSmall, endedSmall)
}

// TestAPlanEndsOnceWithADeletionThatWasAskedFor: whoever runs the service says yes to it. It was cancelled and still holds, or
// is suspended and goes on. The account of somebody who pays nothing by it ends none.
func TestAPlanEndsOnceWithADeletionThatWasAskedFor(t *testing.T) { // LCH-R6, LCH-R12, E15
	t.Parallel()
	for how, begins := range map[string]func(c *counting, v *visitor){
		"cancelled": func(c *counting, v *visitor) { c.cancels(v) },
		"suspended": func(c *counting, _ *visitor) { c.suspends(c.acme) },
	} {
		t.Run(how, func(t *testing.T) {
			t.Parallel()
			c := thatCounts(t, withOwner)
			v := c.comesIn(c.someone(), olive)
			c.buys(v, "small")
			c.takesOver()
			begins(c, v)
			want := []string{signedUp, startedSmall}
			c.areTold("E15", how+", while it still holds", want...)
			ben := c.as(c.ben, c.box)
			ben.saysYes(ben.opensIt(c.asker().asksFor(anOrganization, c.acme, theyAsked)), theirPassphrase).saysAll(t, "service.delete.done", " is deleted")
			c.settled()
			c.isLeft(t, "deleted by whoever runs the service,", c.acme, false)
			want = append(want, endedSmall)
			c.areTold("E15", "once it is deleted", want...)
			ben.saysYes(ben.opensIt(c.asker().asksFor(anAccount, c.ada.ID, theyAsked)), theirPassphrase).saysAll(t, "service.delete.done", " is deleted")
			c.takesOver()
			c.goesTo(utc(time.April, 5, 12, 0))
			c.takesOver()
			c.startsAgain(func(d *hostedDeps) { c.asBefore(d); withOwner(d) })
			c.goesTo(utc(time.May, 5, 12, 0))
			haveOneNumber(t, "E15", c.areTold("LCH-R6", "with all that Stripe says later", want...), "")
		})
	}
}
