package main

import (
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// One extra and one payment, whatever is pressed, by whom and when, with a Stripe that is away
// and a program that stops in between (T25 of phase 3). The driver is in hosted_extras_test.go.

// TestAnExtraThatIsPressedAtOnce by two owners in several tabs is added once and paid once, and so
// is one that comes later, or after a restart. The same for "Stop" and for "Keep it".
func TestAnExtraThatIsPressedAtOnce(t *testing.T) { // PAY-AC16, PAY-AC15, design E4, E5
	t.Parallel()
	for what, one := range map[string]struct {
		paid, notes []string
		press       func(c *counter, v *visitor) func() answer
		sums, has   string
	}{
		"added": {[]string{"small"}, nil, func(c *counter, v *visitor) func() answer {
			o := c.offersExtra(v, "mail")
			return func() answer { return v.post(o.path, o.form) }
		}, "1 with [350 1100 350]", "Email, Small"},
		"stopped": {[]string{"small", "mail"}, nil, func(c *counter, v *visitor) func() answer {
			path, form := c.saysYes(v, c.asksToStop(v, "Email"))
			return func() answer { return v.post(path, form) }
		}, "1 with [573 1800]", "Email, Small; then Small"},
		"kept": {[]string{"small", "mail"}, []string{"small"}, func(c *counter, v *visitor) func() answer {
			path, form := v.fills(plainly(v.at("/plan")).rowOf(c.t, "Email"), keepsIt, nil)
			return func() answer { return v.post(path, form) }
		}, "1 with [573 1800]", "Email, Small"},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			c := aPayer(t, midMarch(), one.paid...)
			if one.notes != nil {
				c.notes(one.notes...)
			}
			ada, mia := c.owner(), c.anotherOwner()
			var all []func() answer
			for range 2 {
				all = append(all, one.press(c, ada), one.press(c, mia))
			}
			all = append(all, all...) // and each of them twice
			for n, a := range atOnce(all...) {
				b := plainly([]*visitor{ada, mia}[n%2].lands(c.notToStripe("PAY-AC15 pressed at once", a)))
				if b.status != http.StatusOK {
					t.Errorf("PAY-AC15 pressed at once it ends with %d at %s", b.status, b.path)
				}
				b.claims(t, "PAY-AC15 pressed at once")
			}
			c.passes(10 * time.Minute)
			ada.lands(c.notToStripe("PAY-AC15 ten minutes later", all[0]()))
			c.startsAgain(func(d *hostedDeps) { withContact(d); d.paidAt(t, c.stripe) })
			ada.lands(c.notToStripe("design E5 after a restart", all[2]()))
			c.is("PAY-AC15 paid is", c.paidAll(), one.sums)
			c.is("PAY-AC15 Stripe has", c.saidThere(), one.has)
			c.allAgrees("PAY-AC15", ada)
		})
	}
}

// TestTheFirstPaymentOfAnExtraIsPressedAtOnce: by two owners on the first plan there is one
// payment page, one customer and one subscription.
func TestTheFirstPaymentOfAnExtraIsPressedAtOnce(t *testing.T) { // PAY-AC16, PAY-AC15, PAY-D6, design E5, E6
	t.Parallel()
	c := aCounter(t, aMarchDay)
	ada, mia := c.owner(), c.anotherOwner()
	var all []func() answer
	for _, v := range []*visitor{ada, mia, ada, mia} {
		path, form := v.fills(c.opensExtra(v, "mail"), goOn, nil)
		all = append(all, func() answer { return v.post(path, form) })
	}
	var last page
	for _, a := range atOnce(all...) {
		last = c.ofStripe("PAY-AC15 pressed at once", a)
	}
	open := c.open()
	if len(open) != 1 || c.customers() != 1 {
		t.Fatalf("PAY-AC15 %d payment pages are open, of %d customers, want one of one", len(open), c.customers())
	}
	c.pays(open[0])
	c.comes(ada, last.Back)
	b := plainly(mia.lands(c.notToStripe("PAY-AC15 the other owner, when it is paid", all[1]())))
	b.claims(t, "PAY-AC15 the other owner")
	c.is("PAY-AC15 paid is", c.paidAll(), "1 with [269]")
	c.is("PAY-AC15 Stripe has", c.saidThere(), "Email")
	c.allAgrees("PAY-AC15 for the other owner", mia)
}

// TestAnExtraWhileThePlanChanges: one owner adds email and the other chooses a plan, in the same
// moment and one right after the other. What was done was paid as it was named, once, and what
// was not is done when it is asked for again. In the end both are there.
func TestAnExtraWhileThePlanChanges(t *testing.T) { // PAY-AC16, PAY-AC15, PAY-R9, design E4, E30
	t.Parallel()
	for how, together := range map[string]bool{"in the same moment": true, "the plan first": false} {
		for what, more := range map[string]bool{"a bigger one": true, "a smaller one": false} {
			t.Run(what+", "+how, func(t *testing.T) {
				t.Parallel()
				c := aPayer(t, midMarch(), map[bool]string{true: "small", false: "big"}[more])
				ada, mia := c.owner(), c.anotherOwner()
				extra := c.offersExtra(ada, "mail")
				var other namedSum
				if more {
					other = c.offers(mia, "big")
				} else {
					other.path, other.form = c.downOn(mia, c.opensPay(mia, "small"))
				}
				had := c.billed()
				adds := func() answer { return ada.post(extra.path, extra.form) }
				changes := func() answer { return mia.post(other.path, other.form) }
				var got []answer
				if together {
					got = atOnce(adds, changes)
				} else {
					got = []answer{mia.lands(c.notToStripe("PAY-AC15", changes())), adds()}
					slices.Reverse(got)
				}
				for n, a := range got {
					b := plainly([]*visitor{ada, mia}[n].lands(c.notToStripe("PAY-AC15 at once", a)))
					b.claims(t, "PAY-AC15 at once")
				}
				now, next, _ := c.stands()
				var want []int64
				for name, one := range map[string]namedSum{"Email": extra, "Big": other} {
					if slices.Contains(now, name) && one.today > 0 {
						want = append(want, one.today)
					}
				}
				taken := c.billed()[len(had):]
				slices.Sort(taken)
				slices.Sort(want)
				if len(taken) == 0 && next == nil || !slices.Equal(taken, want) {
					t.Errorf("PAY-AC15 Stripe has %s, and taken is %v, want %v", c.saidThere(), taken, want)
				}
				c.allAgrees("PAY-AC15", ada)
				if !slices.Contains(now, "Email") {
					c.adds(ada, "mail")
				}
				switch {
				case more && !slices.Contains(now, "Big"):
					c.upgrades(mia, "big")
				case !more && next == nil:
					c.goesDown(mia, "small")
				}
				c.is("PAY-AC16 in the end Stripe has", c.saidThere(), map[bool]string{true: "Big, Email", false: "Big, Email; then Email, Small"}[more])
				c.allAgrees("PAY-AC16 in the end", mia)
			})
		}
	}
}

// TestStripeIsAwayInTheMiddleOfAnExtra: nobody is told that nothing was paid where it was, all
// else works, and pressed again there is one payment in the end, one stop, or one that is kept.
func TestStripeIsAwayInTheMiddleOfAnExtra(t *testing.T) { // PAY-AC16, PAY-AC10, PAY-R16, design E5, E7
	t.Parallel()
	for how, trouble := range map[string]stripetest.Trouble{"can't be reached": stripetest.Away, "does it, and its answer is lost": stripetest.Lost} {
		for what, one := range map[string]struct {
			paid, notes []string
			page        func(c *counter, v *visitor) (path string, form url.Values)
			sums, has   string
		}{
			"added": {[]string{"small"}, nil, func(c *counter, v *visitor) (string, url.Values) {
				o := c.offersExtra(v, "mail")
				return o.path, o.form
			}, "1 with [350 1100 350]", "Email, Small"},
			"added, with a smaller plan noted": {[]string{"big"}, []string{"small"}, func(c *counter, v *visitor) (string, url.Values) {
				o := c.offersExtra(v, "mail")
				return o.path, o.form
			}, "1 with [1051 3300 350]", "Big, Email; then Email, Small"},
			"stopped": {[]string{"small", "mail"}, nil, func(c *counter, v *visitor) (string, url.Values) {
				return c.saysYes(v, c.asksToStop(v, "Email"))
			}, "1 with [573 1800]", "Email, Small; then Small"},
			"kept": {[]string{"small", "mail"}, []string{"small"}, func(c *counter, v *visitor) (string, url.Values) {
				return v.fills(plainly(v.at("/plan")).rowOf(c.t, "Email"), keepsIt, nil)
			}, "1 with [573 1800]", "Email, Small"},
		} {
			t.Run(what+", "+how, func(t *testing.T) {
				t.Parallel()
				c := aPayer(t, midMarch(), one.paid...)
				if one.notes != nil {
					c.notes(one.notes...)
				}
				ada := c.owner()
				path, form := one.page(c, ada)
				had := c.saidThere()
				mended := c.stripe.Breaks("POST *", trouble)
				a := plainly(ada.lands(ada.post(path, form)))
				if c.saidThere() != had {
					a.claims(t, "PAY-AC10 the answer never came, and")
				}
				if strings.Contains(a.words, "nothing changed") && trouble == stripetest.Lost {
					t.Errorf("PAY-AC10 the answer never came, and it says that nothing changed: %.400s", mainOf(a).words)
				}
				for _, there := range []string{"/plan", "/forms", thePlans} {
					ada.at(there).saysNone(t, "PAY-AC10", "went wrong")
				}
				mended()
				c.passes(time.Minute)
				c.takesOver()
				ada.lands(c.notToStripe("PAY-AC10 pressed again", ada.post(path, form))) // whether or not it is done by now
				if c.saidThere() != one.has {                                            // it asked for the sum again
					path, form = one.page(c, ada)
					ada.lands(c.notToStripe("PAY-AC10 and on the page that comes", ada.post(path, form)))
				}
				c.is("PAY-AC10 in the end Stripe has", c.saidThere(), one.has)
				c.is("PAY-AC15 in the end paid is", c.paidAll(), one.sums)
				c.untilItSays(ada, "PAY-AC10 in the end")
				c.allAgrees("PAY-AC10 in the end", ada)
			})
		}
	}
}

// TestStripeCanNotSayWhatAnExtraCosts: the page says so, names no sum and has no button to pay.
func TestStripeCanNotSayWhatAnExtraCosts(t *testing.T) { // PAY-AC16, PAY-AC10, PAY-R9, design E7
	t.Parallel()
	c := aPayer(t, midMarch(), "small")
	ada := c.owner()
	mended := c.stripe.Breaks("* *", stripetest.Fails)
	a := plainly(ada.get(ada.root + "/admin" + c.extraAt("mail")))
	a.saysAll(t, "design E7", "Add email", "right now", "Try again in a few minutes.")
	a.saysNone(t, "design E7", "went wrong", "for the days left", "$0")
	if got := buttonsOf(a); slices.ContainsFunc(got, func(one string) bool { return strings.HasPrefix(one, strings.TrimSpace(addFor)) }) {
		t.Errorf("PAY-R9 it names no sum, and has %q", got)
	}
	if to := a.link(t, "Cancel"); to != ada.root+"/admin/plan" {
		t.Errorf("design E7 %q leads to %q", "Cancel", to)
	}
	mended()
	c.adds(ada, "mail")
	c.allAgrees("design E7 when it can be asked", ada)
}

// TestAnExtraIsPaidAndThenStripeIsAway: the page says that it is being confirmed, on both plans,
// and it counts as soon as Stripe says so, with nobody pressing anything.
func TestAnExtraIsPaidAndThenStripeIsAway(t *testing.T) { // PAY-AC16, PAY-AC8, PAY-R7, design E2, plan.pay.waits
	t.Parallel()
	t.Run("beside a plan", func(t *testing.T) {
		t.Parallel()
		c := aPayer(t, midMarch(), "small")
		ada := c.owner()
		o := c.offersExtra(ada, "mail")
		paid, letGo := c.stripe.Holds("POST /v1/subscriptions/*")
		got := make(chan answer, 1)
		go func() { got <- ada.post(o.path, o.form) }()
		c.awaitsIt("the extra to be paid", paid)
		mended := c.stripe.Breaks("GET *", stripetest.Fails)
		letGo()
		var a answer
		select {
		case a = <-got:
		case <-time.After(20 * time.Second):
			t.Fatal("design E7 after 20 seconds it is not answered")
		}
		waitsForIt(t, c, ada, plainly(ada.lands(c.notToStripe("design E2", a))), mended, mailOnMid)
	})
	t.Run("on the first plan", func(t *testing.T) {
		t.Parallel()
		c := aCounter(t, aMarchDay)
		ada := c.owner()
		p := c.ofStripe("design E2", ada.press(c.opensExtra(ada, "mail"), goOn, nil))
		c.pays(p)
		mended := c.stripe.Breaks("GET *", stripetest.Fails)
		waitsForIt(t, c, ada, c.comes(ada, p.Back), mended, mailOnMain)
	})
}

func waitsForIt(t *testing.T, c *counter, ada *visitor, a answer, mended func(), has string) {
	t.Helper()
	a.saysAll(t, "plan.pay.waits", beingAsked)
	a.claims(t, "design E2")
	mainOf(a).saysNone(t, "design E2", emailIsOn)
	mended()
	c.untilItHas(ada, has)
	mainOf(c.allAgrees("design E2 with Stripe back", ada)).saysNone(t, "design E2 with Stripe back", beingAsked)
}

// TestAnExtraTakesTenSecondsAtMost: for all that is asked of Stripe while one answer is waited
// for, together, by the page and by each button. The page of the plan asks nothing at all.
func TestAnExtraTakesTenSecondsAtMost(t *testing.T) { // PAY-AC16, PAY-AC10, design E7
	t.Parallel()
	ends := &endsOfQuestions{t: t}
	c := aCounter(t, time.Date(2027, 2, 20, 12, 0, 0, 0, time.UTC), func(d *hostedDeps) { d.till = tillWithAnEnd{d.till, ends.note} })
	c.paysFor(stripetest.Good, "big")
	c.itIs(midMarch())
	c.takesOver()
	c.notes("small") // so that a change has something to note again
	ada := c.owner()
	var o namedSum
	ends.within("the page", func() { o = c.offersExtra(ada, "mail") })
	ends.within("the extra", func() { c.presses("more", ada, o) })
	path, form := c.saysYes(ada, c.asksToStop(ada, "Email"))
	ends.within("stopping it", func() { ada.post(path, form) })
	path, form = ada.fills(plainly(ada.at("/plan")).rowOf(t, "Email"), keepsIt, nil)
	ends.within("keeping it", func() { ada.post(path, form) })
	ends.asked("Preview", "Change", "ChangeLater")
	asked := len(c.stripe.Asked())
	for _, path := range []string{"/plan", thePlans, "/forms/zz-acme-f/edit"} {
		ada.at(path)
	}
	if n := len(c.stripe.Asked()) - asked; n != 0 {
		t.Errorf("PAY-R16 for pages that only show it Stripe is asked %d times", n)
	}
}

// TestKilledAtEachStepOfAnExtra: with the next start, and nobody pressing anything, what was asked
// for is there whole or not at all, what was noted beside it is still noted, and our side says
// what Stripe has.
func TestKilledAtEachStepOfAnExtra(t *testing.T) { // PAY-AC16, PAY-AC32, design E30, E34
	t.Parallel()
	killedWhileItIs(t, "added")
}

func TestKilledAtEachStepOfAnExtraThatStopsOrStays(t *testing.T) { // PAY-AC16, PAY-AC32, design E30, E34
	t.Parallel()
	killedWhileItIs(t, "stopped", "kept")
}

func killedWhileItIs(t *testing.T, which ...string) {
	t.Helper()
	ran := 0
	for what, one := range map[string]struct {
		paid, notes []string
		do          func(c *counter, v *visitor)
		ends        []string // what Stripe may have at the end
	}{
		"added, with a smaller plan noted": {[]string{"big"}, []string{"small"}, func(c *counter, v *visitor) {
			page := plainly(v.get(v.root + "/admin" + c.extraAt("mail")))
			for _, one := range buttonsOf(page) {
				if strings.HasPrefix(one, addFor) {
					_ = v.post(v.fills(page, one, nil))
				}
			}
		}, []string{"Big; then Small", "Big, Email; then Email, Small"}},
		"stopped, with a smaller plan noted": {[]string{"big", "mail"}, []string{"small", "mail"}, func(c *counter, v *visitor) {
			v.post(v.root+"/admin"+c.extraAt("mail")+"/stop", nil)
		}, []string{"Big, Email; then Email, Small", "Big, Email; then Small"}},
		"kept, on the first plan": {[]string{"mail"}, []string{}, func(c *counter, v *visitor) {
			v.post(v.root+"/admin"+c.extraAt("mail")+"/keep", nil)
		}, []string{"Email; then nothing", "Email"}},
	} {
		if first, _, _ := strings.Cut(what, ","); !slices.Contains(which, first) {
			continue
		}
		ran++
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			killedAtEach(t, func(t *testing.T) *counter {
				c := aPayer(t, midMarch(), one.paid...)
				c.notes(one.notes...)
				return c
			}, func(c *counter) { one.do(c, c.owner()) }, func(c *counter) {
				had := 2 // the days of February, and March
				c.passes(time.Minute)
				c.takesOver()
				c.passes(time.Hour)
				c.behind.Round(c.t.Context())
				c.settled()
				got := c.saidThere()
				if !slices.Contains(one.ends, got) {
					c.t.Errorf("PAY-AC32 after the next start Stripe has %q, want one of %q", got, one.ends)
				}
				if strings.HasPrefix(got, "Big, Email") && !slices.Contains(one.paid, "mail") {
					had++
				}
				if n := len(c.billed()); n != had || len(c.owed()) > 0 {
					c.t.Errorf("PAY-AC32 Stripe has %s, and paid are %v, and owed %v", got, c.billed(), c.owed())
				}
				ada := c.owner()
				mainOf(c.allAgrees("PAY-AC32 after the next start", ada)).saysNone(c.t, "PAY-AC32 after the next start", beingAsked)
			})
		})
	}
	if ran != len(which) {
		t.Errorf("%d of %v were tried", ran, which)
	}
}

// TestAnExtraThatWaitsForStripeHoldsUpNobody: neither her own other pages, nor another
// organization that adds one.
func TestAnExtraThatWaitsForStripeHoldsUpNobody(t *testing.T) { // PAY-AC16, PAY-AC10, design E4, E7
	t.Parallel()
	c := aPayer(t, midMarch(), "small")
	c.stripe.Bought(c.box, stripetest.Good, c.price["small"])
	c.takesOver()
	ada, ben := c.owner(), c.as(c.ben, c.box)
	o, theirs := c.offersExtra(ada, "mail"), c.offersExtra(ben, "mail")
	asked, letGo := c.stripe.Holds("POST /v1/subscriptions/*")
	defer letGo()
	got := make(chan answer, 1)
	go func() { got <- ada.post(o.path, o.form) }()
	c.awaitsIt("Stripe to be asked for the extra", asked)
	other := make(chan struct{})
	go func() {
		defer close(other)
		plainly(c.owner().at("/plan")).claims(t, "PAY-AC16 while it is under way")
		ben.lands(ben.post(theirs.path, theirs.form))
	}()
	c.awaitsIt("everybody else, while one waits for Stripe", other)
	c.is("PAY-AC10 the other organization has", c.has(c.box), mailOnMid)
	letGo()
	ada.lands(c.notToStripe("PAY-AC10 the one that waited", <-got))
	c.is("PAY-AC10 the one that waited has", fmt.Sprint(c.has(c.acme)), mailOnMid)
	c.allAgrees("PAY-AC10", ada)
}
