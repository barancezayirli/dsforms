package main

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// What the answers of Stripe to a bigger plan come to for the owner (T24 of phase 3, the strict
// review's M1 and M3). tillThat is in hosted_change_said_test.go.

// TestTheSumIsNamedAnewWhereThingsChanged between the page and the click, at Stripe: it did answer,
// so nobody is told to try again later.
func TestTheSumIsNamedAnewWhereThingsChanged(t *testing.T) { // PAY-AC13, PAY-R9, design E7, E26
	t.Parallel()
	for name, no := range map[string]error{"something else is paid": pay.ErrChanged, "it isn't active": pay.ErrNotActive} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c := aPayer(t, midMarch(), "small")
			w := c.asksBy(&tillThat{})
			ada := c.owner()
			o := c.offers(ada, "big")
			w.is(func() { w.changes = no })
			done, a := c.presses("PAY-AC13", ada, o)
			if done {
				t.Fatal("PAY-AC13 it was done, so this tests nothing")
			}
			mainOf(a).saysNone(t, "PAY-R9", "right now", "Try again in a few minutes", bankSaidNo, couldNotBe)
			a.claims(t, "PAY-R9")
			if done, a = c.presses("PAY-AC13 the sum that is named anew", ada, c.offerOn(ada, a, upgradeFor)); !done {
				t.Errorf("PAY-AC13 pressed again nothing is done: %.500s", mainOf(a).words)
			}
			c.agrees("PAY-AC13", ada)
		})
	}
}

// TestTheNoOfTheBankIsThereUntilItIsRead: Stripe can't be reached right after it, so the answer to
// the press can't say how things stand. It is said once, on the next page of the plan.
func TestTheNoOfTheBankIsThereUntilItIsRead(t *testing.T) { // PAY-AC13, design E2, E8
	t.Parallel()
	for name, stops := range map[string]bool{"with the next look": false, "after a stop": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c := aPayer(t, midMarch(), "small")
			c.picks(stripetest.Refused)
			w := c.asksBy(&tillThat{leaves: true})
			ada := c.owner()
			o := c.offers(ada, "big")
			const says = "The bank said no to Visa ending in 0341. You keep the Small plan."
			told := []bool{strings.Contains(plainly(ada.lands(c.notToStripe("design E8", ada.post(o.path, o.form)))).words, says)}
			w.is(func() { w.leaves, w.away = false, false })
			if stops {
				c.startsAgain(c.asBefore)
			}
			c.passes(time.Minute)
			c.takesOver()
			for range 2 {
				a := plainly(ada.at("/plan"))
				mainOf(a).saysNone(t, "design E8 with Stripe back", beingAsked)
				told = append(told, strings.Contains(a.words, says))
			}
			if n := len(slices.DeleteFunc(slices.Clone(told), func(is bool) bool { return !is })); n != 1 || told[2] {
				t.Errorf("design E8 the press, the next page of the plan and the one after it say %q: %v, want one of the first two", says, told)
			}
			c.is("PAY-AC13 it has", c.saidThere(), "Small")
			c.agrees("PAY-AC13", ada)
		})
	}
}
