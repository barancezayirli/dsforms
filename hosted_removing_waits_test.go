package main

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// What was chosen last while Stripe is away, where another page speaks of it (T31 of phase 3): the page
// that asks whether to delete the organization, and the pages of the plan in the first hours of a month.
// hosted_all_grid_test.go has the same over all that stands; here is what is wanted, by its name.

// paidForMarch is an organization that has paid for March, and the last look at Stripe before now.
func paidForMarch(t *testing.T, paid string, notes bool, now time.Time) (*aWitness, *visitor) {
	t.Helper()
	base, ada := aMissingOne(t, utc(time.February, 20, 12, 0))
	c := &aWitness{counter: base, who: ada, dearest: map[string]int64{}}
	var shorts []string
	if whatIsPaid[paid].plan != "" {
		shorts = append(shorts, whatIsPaid[paid].plan)
	}
	if whatIsPaid[paid].mail {
		shorts = append(shorts, "mail")
	}
	c.beginsToPay(stripetest.Good, shorts...)
	c.goesTo(utc(time.March, 1, 12, 0))
	if notes {
		c.notes()
	}
	c.itIs(now.Add(-time.Minute))
	c.takesOver()
	c.settled()
	return c, ada
}

var allPaid = []string{aPlanAlone, aPlanWithEmail, emailAlone}

// TestACancelThatWaitsForStripeLetsItBeDeleted: the page that asks and the press go by the last wish.
// Once Stripe answers nothing goes on there, nothing more is taken, and nobody is written to.
func TestACancelThatWaitsForStripeLetsItBeDeleted(t *testing.T) { // PAY-AC36, PAY-AC37, PAY-R21, design E7, E18
	t.Parallel()
	for _, paid := range allPaid {
		for _, now := range []time.Time{utc(time.March, 10, 10, 0), utc(time.March, 31, 23, 59), theFirst(0, 1)} {
			t.Run(paid+", on "+now.Format("January 2 at 15:04"), func(t *testing.T) {
				t.Parallel()
				c, ada := paidForMarch(t, paid, false, now)
				net, told := c.net(), len(c.letters.Got())
				mended := c.nobodyAnswers()
				c.itIs(now)
				c.cancels(ada)
				question := mainOf(ada.asksToRemove())
				question.saysNone(t, "PAY-AC36 it is cancelled", payFirst, "Cancel it, then")
				if question.buttonOf(removeAll) == nil {
					t.Fatalf("PAY-AC36 it is cancelled, and can't be deleted: %.300s", question.words)
				}
				ada.removesIt(acmeName).saysAll(t, "PAY-AC36 it is cancelled", acmeName+" is deleted")
				c.settledButForStripe()
				c.isLeft(t, "with Stripe away", c.acme, false)

				c.itIs(now.Add(3 * time.Hour)) // before the month turns at Stripe
				mended()
				for _, day := range []time.Time{now.Add(3 * time.Hour), utc(time.April, 2, 12, 0), utc(time.May, 2, 12, 0)} {
					c.itIs(day)
					c.takesOver()
					c.behind.Round(t.Context())
					c.settled()
					when := "on " + day.Format("January 2")
					if n := len(c.subscriptions()); n != 0 {
						t.Errorf("PAY-AC37 %s Stripe goes on with %d subscriptions of it", when, n)
					}
					if is := c.net(); is != net {
						t.Errorf("PAY-AC37 %s %d was taken after the deletion", when, is-net)
					}
				}
				if n := len(c.letters.Got()); n != told {
					t.Errorf("PAY-AC37 %d emails went out about what is deleted", n-told)
				}
			})
		}
	}
}

// TestAKeepThatWaitsForStripeLetsItNotBeDeleted, neither on the page that asks nor by a press from a
// page that was open before. Once Stripe answers all goes on.
func TestAKeepThatWaitsForStripeLetsItNotBeDeleted(t *testing.T) { // PAY-AC36, PAY-R21, design E7, E9
	t.Parallel()
	for _, paid := range allPaid {
		for _, now := range []time.Time{utc(time.March, 10, 10, 0), utc(time.March, 31, 23, 59)} {
			t.Run(paid+", on "+now.Format("January 2 at 15:04"), func(t *testing.T) {
				t.Parallel()
				c, ada := paidForMarch(t, paid, true, now)
				path, form := ada.typesName(ada.asksToRemove(), acmeName) // while it ends
				mended := c.nobodyAnswers()
				c.itIs(now)
				button, at := keepMine, keepAt
				if mainOf(plainly(ada.at("/plan"))).buttonOf(keepMine) == nil {
					button, at = keepPlan, stayAt
				}
				if taken, _, last := c.pressesThe(button, at); !taken {
					t.Fatalf("design E9 it can't be kept: %.300s", mainOf(last).words)
				}
				for what, page := range map[string]answer{"the page that asks": ada.asksToRemove(), "a press from before": plainly(ada.lands(ada.post(path, form)))} {
					page.saysAll(t, "PAY-AC36 it is kept, "+what, payFirst)
					if mainOf(page).buttonOf(removeAll) != nil {
						t.Errorf("PAY-AC36 it is kept, and %s can delete it", what)
					}
				}
				c.settledButForStripe()
				c.isLeft(t, "once it is kept", c.acme, true)

				c.itIs(now.Add(3 * time.Hour)) // before the month turns at Stripe
				mended()
				c.takesOver()
				c.settled()
				c.goesTo(utc(time.April, 2, 12, 0))
				want := whatIsPaid[paid]
				c.is("PAY-AC25 in April Stripe has", c.saidThere(), strings.Join(want.names(), ", "))
				if is := c.netOf()["April"]; is != want.cost() {
					t.Errorf("PAY-AC25 for April %d was taken, want %d", is, want.cost())
				}
			})
		}
	}
}

// TestACancelInTheFirstHoursIsSoOnEveryPage: what is cancelled between the turn of the month here and
// that at Stripe is over at once, the plan and email together, also while Stripe is away. No page goes
// on offering to cancel it, or names what is paid every month.
func TestACancelInTheFirstHoursIsSoOnEveryPage(t *testing.T) { // PAY-AC25, PAY-AC16, design E7, E22, E30
	t.Parallel()
	for _, paid := range allPaid {
		for _, now := range []time.Time{theFirst(0, 1), theFirst(5, 0), theFirst(9, 58)} {
			t.Run(fmt.Sprintf("%s, at %s", paid, now.Format("15:04")), func(t *testing.T) {
				t.Parallel()
				c, ada := paidForMarch(t, paid, false, now)
				mended := c.nobodyAnswers()
				c.itIs(now)
				c.cancels(ada)
				isOver := func(when string) {
					t.Helper()
					c.is("design E22 "+when+" they have", c.has(c.acme), onStart)
					for who, v := range map[string]*visitor{"who cancelled": ada, "the other owner": c.forYears(c.mia)} {
						for _, path := range []string{"/plan", billingAt, thePlans} {
							page := mainOf(plainly(v.at(path)))
							what := fmt.Sprintf("design E30 %s, %s on %s", when, who, path)
							page.saysNone(t, what, "every month")
							if slices.Contains(buttonsOf(page), cancelPlan) {
								t.Errorf("%s can cancel it once more", what)
							}
						}
					}
				}
				isOver("at once")
				c.itIs(now.Add(time.Minute))
				c.behind.LookAtStripe(t.Context())
				c.settledButForStripe()
				isOver("a minute later")
				mended()
				c.takesOver()
				c.settled()
				isOver("once Stripe has heard of it")
				c.goesTo(utc(time.April, 2, 12, 0))
				c.is("PAY-AC25 in April Stripe has", c.saidThere(), "")
				if is := c.netOf()["April"]; is != 0 {
					t.Errorf("PAY-AC25 for April %d was taken", is)
				}
			})
		}
	}
}
