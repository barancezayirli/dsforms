package main

import (
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// What was found when the pages of an extra were looked at, and in the strict look (T25 of phase 3; D1
// to D9). One choice after another, D4 and D5, is in hosted_change_after_test.go, and how several
// things that one gives are named, D2, in internal/handler/limits_words_test.go.

// TestTheCardOfThePlanSaysWhatThePlanGives: what an extra gives beside it stands in its own row, and
// what there is in all in "What you use".
func TestTheCardOfThePlanSaysWhatThePlanGives(t *testing.T) { // PAY-AC16, PAY-R3, plan.extra.on; D1
	t.Parallel()
	c := aPayer(t, midMarch(), "small")
	c.sellsRoom()
	ada := c.owner()
	c.adds(ada, "mail")
	c.adds(ada, "room")
	a := mainOf(plainly(ada.at("/plan")))
	a.saysAll(t, "plan.extra.on what there is in all", "of 18", "of 470")
	a.saysAll(t, "plan.extra.on what the plan gives", "13 forms", "40 emails a month")
	a.saysNone(t, "plan.extra.on what the plan doesn't give", "18 forms", "470 emails a month")
	a.rowOf(t, "Email").saysAll(t, "plan.extra.on", "430 emails for $7.00 a month.")

	// With email alone on the first plan, which has none.
	c = aPayer(t, midMarch(), "mail")
	a = mainOf(plainly(c.owner().at("/plan")))
	a.saysAll(t, "plan.extra.on beside the first plan", "of 430", "3 forms")
	a.saysNone(t, "plan.extra.on beside the first plan", "430 emails a month")
}

// theIcon is the icon at the head of a row.
var theIcon = regexp.MustCompile(`href="#(ph-[a-z-]+)"`)

// TestAnEnvelopeStandsBesideEmailAlone, on the page of the plan and that of the plans.
func TestAnEnvelopeStandsBesideEmailAlone(t *testing.T) { // PAY-AC16, plan.extra.off; D3
	t.Parallel()
	c := aPayer(t, midMarch(), "small")
	c.sellsRoom()
	c.product["both"], c.price["both"] = c.stripe.Sells("Both", 900, stripeSettings("formward=extra place=3 forms=5 emails=100"))
	c.takesOver()
	ada := c.owner()
	for _, path := range []string{"/plan", thePlans} {
		a := plainly(ada.at(path))
		for name, mail := range map[string]bool{"Email": true, "Both": true, "Room": false} {
			icon := theIcon.FindStringSubmatch(a.rowOf(t, name).body)
			if icon == nil {
				t.Errorf("plan.extra.off on %s %s has no icon", path, name)
			} else if strings.Contains(icon[1], "envelope") != mail {
				t.Errorf("plan.extra.off on %s %s has the icon %s; that it gives emails is %v", path, name, icon[1], mail)
			}
		}
	}
}

// TestAStoppedExtraIsOverAtMidnightWhileStripeIsAway: Stripe hasn't heard of the stop, and here the
// last day is over all the same.
func TestAStoppedExtraIsOverAtMidnightWhileStripeIsAway(t *testing.T) { // PAY-AC16, PAY-R8, design E22; D6
	t.Parallel()
	for what, one := range map[string]struct {
		paid []string
		has  string
	}{"beside a plan": {[]string{"small", "mail"}, onSmall}, "alone": {[]string{"mail"}, onStart}} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			c := aPayerWithMail(t, theLastEvening(), one.paid...)
			ada, had := c.owner(), c.has(c.acme)
			c.stripe.Breaks("* *", stripetest.Away)
			c.toStopIt(ada, "mail")
			c.looks(at(2027, 3, 31, 23, 59))
			c.is("PAY-R8 in the last minute it has", c.has(c.acme), had)
			plainly(ada.at("/plan")).rowOf(t, "Email").saysAll(t, "plan.extra.ending in the last minute", "until March 31")
			for _, now := range []time.Time{theFirst(0, 0), theFirst(3, 0), theFirst(9, 59)} {
				c.looks(now)
				when := "at " + now.Format("15:04")
				c.is("PAY-R8 "+when+" it has", c.has(c.acme), one.has)
				for _, path := range []string{"/plan", billingAt} {
					a := mainOf(plainly(c.owner().at(path)))
					a.saysNone(t, "design E22 "+when, "March 31", "April 30")
					if a.buttonOf(keepsIt) != nil {
						t.Errorf("design E22 %s it is over, and can be kept on %s", when, path)
					}
				}
			}
		})
	}
}

// TestARefusalIsSaidOnce: on the page that the press leads to, once, and on none after it.
func TestARefusalIsSaidOnce(t *testing.T) { // PAY-AC16, PAY-AC25, PAY-R16, design E7; D7
	t.Parallel()
	for what, one := range map[string]struct {
		notes  []string // nil for nothing
		choice string
	}{
		"an extra is stopped":     {nil, toStopEmail},
		"an extra is kept":        {[]string{"big"}, toKeepEmail},
		"the plan is kept":        {[]string{"small", "mail"}, keepIt},
		"the plan goes on":        {[]string{}, keepIt},
		"the plan is cancelled":   {nil, toCancelIt},
		"a smaller plan is taken": {nil, toGoSmaller},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			c := aPayer(t, midMarch(), "big", "mail")
			if one.notes != nil {
				c.notes(one.notes...)
			}
			w := c.asksBy(&tillThat{})
			w.is(func() { w.notes = fmt.Errorf("zz: %w", pay.ErrRequest) })
			ada, there := c.owner(), c.saidThere()
			var a answer
			if one.choice == toGoSmaller {
				_, _, a = c.wishes(ada, one.choice)
			} else {
				_, _, a = c.choosesBeside(ada, one.choice)
			}
			if n := strings.Count(a.words, couldNotBe); n != 1 {
				t.Errorf("design E7 %s says it %d times, want once: %.600s", a.path, n, a.words)
			}
			for _, path := range []string{"/plan", billingAt, "/plan"} {
				if n := strings.Count(plainly(ada.at(path)).words, couldNotBe); n != 0 {
					t.Errorf("design E7 %s says it %d times more", path, n)
				}
			}
			c.is("design E7 Stripe has", c.saidThere(), there)
		})
	}
}

// TestAnExtraIsCalledEmailWhereThereIsOneOfThem: where two give emails alone, on sale or theirs, each
// is called by its name, and so is any other.
func TestAnExtraIsCalledEmailWhereThereIsOneOfThem(t *testing.T) { // PAY-AC16, PAY-R1, plan.extra.add, plan.extra.stop; D8
	t.Parallel()
	const second = "Lots of email"
	called := func(t *testing.T, c *counter, short, name, called string) {
		t.Helper()
		ada := c.owner()
		c.opensExtra(ada, short).saysAll(t, "plan.extra.add", "Add "+called)
		c.adds(ada, short)
		f := plainly(ada.at("/plan")).formTo(c.extraAt(short) + "/stop")
		if f == nil {
			t.Fatalf("plan.extra.stop there is nothing to stop %s with", name)
		}
		if title, no := plainWords(f.attr("data-confirm-title")), plainWords(f.attr("data-confirm-no")); title != "Stop "+called+"?" || no != "Keep "+called {
			t.Errorf("plan.extra.stop of %s it asks %q, with %q; want %q and %q", name, title, no, "Stop "+called+"?", "Keep "+called)
		}
		mainOf(c.asksToStop(ada, name)).saysAll(t, "plan.extra.stop", "Stop "+called+"?")
	}
	sellsMore := func(c *counter) {
		c.product["more"], c.price["more"] = c.stripe.Sells(second, 1500, stripeSettings("formward=extra place=2 emails=5000"))
		c.takesOver()
	}
	t.Run("one, and one of another kind", func(t *testing.T) {
		t.Parallel()
		c := aPayer(t, midMarch(), "small")
		c.sellsRoom()
		called(t, c, "mail", "Email", "email")
		called(t, c, "room", "Room", "“Room”")
	})
	t.Run("two on sale", func(t *testing.T) {
		t.Parallel()
		c := aPayer(t, midMarch(), "small")
		sellsMore(c)
		called(t, c, "mail", "Email", "“Email”")
		called(t, c, "more", second, "“"+second+"”")
	})
	t.Run("one is theirs and isn't sold any more", func(t *testing.T) {
		t.Parallel()
		c := aPayer(t, midMarch(), "small", "mail")
		c.inStripe("POST", "products/"+c.product["mail"], "active", "false")
		sellsMore(c)
		called(t, c, "more", second, "“"+second+"”")
	})
	t.Run("one is neither sold nor theirs", func(t *testing.T) {
		t.Parallel()
		c := aPayer(t, midMarch(), "small")
		c.inStripe("POST", "products/"+c.product["mail"], "active", "false")
		sellsMore(c)
		called(t, c, "more", second, "email")
	})
}

// TestTheFirstHoursAreThoseOfTheClock: also where the news of the last payment never came, so that what
// is known here is of a month long over. April isn't charged yet, and what is stopped or cancelled then
// ends at once.
func TestTheFirstHoursAreThoseOfTheClock(t *testing.T) { // PAY-AC16, PAY-AC25, PAY-R9, design E22; D9
	t.Parallel()
	ofNow := regexp.MustCompile(`(?i)\b(at once|now|today)\b`)
	for what, lost := range map[string]bool{"with the news of March": false, "without it": true} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			c := aCounter(t, at(2027, 2, 20, 12, 0))
			c.paysFor(stripetest.Good, "small", "mail")
			if !lost {
				c.itIs(midMarch())
				c.takesOver()
			}
			questions := func(now time.Time) map[string]string {
				c.itIs(now)
				c.stripe.News() // which nobody tells
				ada := c.owner()
				stop, cancel := plainly(ada.at("/plan")).formTo(c.extraAt("mail")+"/stop"), mainOf(plainly(ada.at(billingAt))).formTo("/admin"+cancelAt)
				if stop == nil || cancel == nil {
					t.Fatalf("on %v there is no way to stop (%v) or to cancel (%v)", now, stop != nil, cancel != nil)
				}
				return map[string]string{"to stop": plainWords(stop.attr("data-confirm")), "to cancel": plainWords(cancel.attr("data-confirm"))}
			}
			for about, says := range questions(at(2027, 3, 31, 23, 0)) {
				if !strings.Contains(says, "until March 31") {
					t.Errorf("PAY-R9 on March 31 the question %s is %q", about, says)
				}
			}
			for about, says := range questions(theFirst(5, 0)) {
				if !ofNow.MatchString(says) || strings.Contains(says, "until") {
					t.Errorf("PAY-R9 on April 1 at 05:00 the question %s is %q, want that it ends at once", about, says)
				}
			}
		})
	}
}
