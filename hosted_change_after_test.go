package main

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// One choice after another (T24 and T25 of phase 3, decided as D4 and D5 after the strict look): each
// goes on from what was chosen before it, whether Stripe has heard of that or not. What is wanted is
// worked out below from what was decided, choice by choice:
//
//   - An extra that was stopped stays stopped until its own "Keep it", or until it is added again,
//     whatever is chosen for the plan meanwhile.
//   - To cancel ends all of it. To keep the plan, or to choose another one, takes that back, for the
//     extras that weren't stopped by themselves too. To keep an extra then keeps it alone.
//   - Where Stripe hears of them only once the month has turned there, the last wish is held against
//     what has begun: what it takes away is noted for the next 1st, what it would bring back is lost,
//     and all that differs is told in one email.

// aWish is what is wanted from the 1st on, with Email paid beside a plan: ends is that nothing is,
// and stopped that email was stopped by itself.
type aWish struct {
	has, plan     string // the plan that is paid now, and the one from the 1st on, "" for the first one
	stopped, ends bool
}

const toGoSmaller, toGoBigger = "small", "huge"

// can says that a page offers it.
func (w aWish) can(choice string) bool {
	switch choice {
	case toCancelIt:
		return !w.ends
	case keepIt:
		return w.ends || w.plan != w.has
	case toStopEmail:
		return !w.ends && !w.stopped
	case toKeepEmail:
		return w.ends || w.stopped
	case toGoSmaller:
		return w.ends || w.plan != toGoSmaller
	}
	return w.has != toGoBigger
}

// after is what is wanted once it is chosen.
func (w aWish) after(choice string) aWish {
	switch choice {
	case toCancelIt:
		w.ends = true
	case keepIt:
		w.plan, w.ends = w.has, false
	case toStopEmail:
		w.stopped = true
	case toKeepEmail:
		if w.ends {
			w.plan = ""
		}
		w.stopped, w.ends = false, false
	case toGoSmaller:
		w.plan, w.ends = toGoSmaller, false
	case toGoBigger:
		w.has, w.plan, w.ends = toGoBigger, toGoBigger, false
	}
	return w
}

// then are the names of what is wanted from the 1st on.
func (w aWish) then() []string {
	all := []string{}
	if w.ends {
		return all
	}
	if !w.stopped {
		all = append(all, "Email")
	}
	if w.plan != "" {
		all = append(all, sweepNames[w.plan])
	}
	slices.Sort(all)
	return all
}

// inWords is what Stripe has, as saidThere puts it.
func inWords(now, then []string) string {
	switch {
	case slices.Equal(now, then):
		return strings.Join(now, ", ")
	case len(then) == 0:
		return strings.Join(now, ", ") + "; then nothing"
	}
	return strings.Join(now, ", ") + "; then " + strings.Join(then, ", ")
}

// afterNotes is what is wanted by what is noted before anybody chooses, by the names of the notes.
var afterNotes = map[string]aWish{
	nothingNoted: {has: "big", plan: "big"}, anEnd: {has: "big", plan: "big", ends: true},
	aSmallerPlan: {has: "big", plan: "small"}, emailStops: {has: "big", plan: "big", stopped: true},
}

// chooses does one of them on its page, and fails where that isn't taken.
func (c *counter) chooses(v *visitor, choice string) {
	c.t.Helper()
	var taken bool
	var last answer
	if choice == toGoSmaller || choice == toGoBigger {
		taken, _, last = c.wishes(v, choice)
	} else {
		taken, _, last = c.choosesBeside(v, choice)
	}
	if !taken {
		c.t.Errorf("design E30 %q isn't taken: %s says %.400s", choice, last.path, mainOf(last).words)
	}
	c.settledButForStripe()
}

// settledButForStripe is settled where no choice waits for Stripe. One that does is asked about for a
// whole minute, which nothing here is to wait for.
func (c *counter) settledButForStripe() {
	c.t.Helper()
	kept, err := c.main.PaidChange(c.acme)
	c.must(err)
	if kept.Key == "" {
		c.settled()
	}
}

// settledButForOne is settled, but for the one that asks about the only choice that waits for Stripe: it does so for a whole
// minute of the real clock, in which that of the test stands still, and nothing here is to wait for it.
func (c *counter) settledButForOne() {
	c.t.Helper()
	now, done := context.WithCancel(context.Background())
	done()
	if err := support.Until("nothing to be under way but who asks Stripe", func() (bool, string, error) {
		left := c.work.Wait(now)
		// Read after that: a choice that still waits has one who asks, who has no name among those.
		kept, err := c.main.PaidChange(c.acme)
		if kept.Key != "" && left[""] == 1 {
			delete(left, "")
		}
		return len(left) == 0, fmt.Sprint(left), err
	}); err != nil {
		c.t.Fatal(err)
	}
}

// ---- an extra that was stopped ----

// saysItStops fails where a page that says what goes on leaves out that email doesn't.
func (c *counter) saysItStops(what string, v *visitor) {
	c.t.Helper()
	pages := map[string]answer{"the page of payment": mainOf(c.bill(v))}
	for _, short := range []string{toGoSmaller, "big", toGoBigger} {
		if a := v.get(v.root + "/admin" + c.payFor(short)); a.to == "" {
			pages["the page of the "+sweepNames[short]+" plan"] = mainOf(plainly(a))
		}
	}
	for where, a := range pages {
		a.saysAll(c.t, "PAY-AC16 "+what+", "+where, "Email until March 31")
	}
}

// TestAnExtraThatWasStoppedStaysStopped, whatever two things are chosen after it.
func TestAnExtraThatWasStoppedStaysStopped(t *testing.T) { // PAY-AC16, PAY-AC14, PAY-AC25, PAY-R8, design E30; D4
	t.Parallel()
	all := []string{toCancelIt, keepIt, toKeepEmail, toGoSmaller, toGoBigger}
	ran := 0
	for _, first := range all {
		for _, second := range all {
			wish := aWish{has: "big", plan: "big", stopped: true}
			if !wish.can(first) || !wish.after(first).can(second) {
				continue
			}
			ran++
			t.Run("stopped, "+first+", "+second, func(t *testing.T) {
				t.Parallel()
				c := aPayer(t, midMarch(), "big", "mail")
				c.sellsHuge()
				ada := c.owner()
				c.stops(ada, "Email")
				for _, choice := range []string{first, second} {
					c.chooses(ada, choice)
					wish = wish.after(choice)
					now := []string{"Email", sweepNames[wish.has]}
					slices.Sort(now)
					what := "stopped, and then " + choice
					c.is("PAY-AC16 "+what+": Stripe has", c.saidThere(), inWords(now, wish.then()))
					c.allAgrees("PAY-AC16 "+what, ada)
					if wish.stopped && !wish.ends {
						c.saysItStops(what, ada)
					}
				}
				paid := len(c.billed())
				c.itIs(theFirst(13, 0))
				c.takesOver()
				c.is("PAY-AC16 in April Stripe has", c.saidThere(), strings.Join(wish.then(), ", "))
				var want []int64
				if sum := costOfNames(wish.then()); sum > 0 {
					want = []int64{sum}
				}
				if got := c.billed()[paid:]; !slices.Equal(got, want) {
					t.Errorf("PAY-R8 for April paid is %v, want %v", got, want)
				}
			})
		}
	}
	if ran != 14 {
		t.Errorf("%d rows of choices ran, want 14", ran)
	}
}

func costOfNames(names []string) (sum int64) {
	for short, name := range sweepNames {
		if name != "" && slices.Contains(names, name) {
			sum += sweepCosts[short]
		}
	}
	if slices.Contains(names, "Email") {
		sum += sideCosts["mail"]
	}
	return sum
}

// TestAnExtraAloneThatWasStoppedStaysStopped, once a plan is bought beside it: all that was paid was
// to end, and only the plan goes on.
func TestAnExtraAloneThatWasStoppedStaysStopped(t *testing.T) { // PAY-AC16, PAY-D6, PAY-R8, design E30; D4
	t.Parallel()
	for what, one := range map[string]struct {
		paid, stops []string
		now, then   string
		april       int64
	}{
		"email alone":               {[]string{"mail"}, []string{"Email"}, "Email, Small", "Small", 1100},
		"two, and both are stopped": {[]string{"mail", "room"}, []string{"Email", "Room"}, "Email, Room, Small", "Small", 1100},
		"two, and one is stopped":   {[]string{"mail", "room"}, []string{"Email"}, "Email, Room, Small", "Room, Small", 1400},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			c := aCounter(t, at(2027, 2, 20, 12, 0))
			c.sellsRoom()
			c.paysFor(stripetest.Good, one.paid...)
			c.itIs(midMarch())
			c.takesOver()
			ada := c.owner()
			for _, name := range one.stops {
				c.stops(ada, name)
			}
			page := c.opensPay(ada, "small")
			mainOf(page).saysAll(t, "PAY-AC16 "+what+", the page of the plan", "Email until March 31")
			c.upgrades(ada, "small")
			c.is("PAY-AC16 "+what+", and a plan is bought: Stripe has", c.saidThere(), one.now+"; then "+one.then)
			c.allAgrees("PAY-AC16 "+what+", and a plan is bought", ada)
			paid := len(c.billed())
			c.itIs(theFirst(13, 0))
			c.takesOver()
			c.is("PAY-AC16 in April Stripe has", c.saidThere(), one.then)
			if got := c.billed()[paid:]; !slices.Equal(got, []int64{one.april}) {
				t.Errorf("PAY-R8 for April paid is %v, want %d", got, one.april)
			}
		})
	}
}

// ---- a second press while the first still waits for Stripe ----

// aWaitingCell is one of the table: Big and Email are paid for March, and in the last minutes two
// things are chosen one after the other while Stripe is away until back.
type aWaitingCell struct {
	noted, first, second string
	back                 time.Time
}

// becomes is what there is in April, and what of the last wish differs from it: the plan, or email.
func (w aWaitingCell) becomes() (there string, paid int64, plan, email bool) {
	begins := afterNotes[w.noted]
	wish := begins.after(w.first).after(w.second)
	now, want := begins.then(), wish.then()
	if w.back.Before(theFirst(10, 0)) {
		return strings.Join(want, ", "), costOfNames(want), false, false
	}
	planOf := func(all []string) string {
		for _, one := range all {
			if one != "Email" {
				return one
			}
		}
		return ""
	}
	then := slices.Clone(now)
	if has, wants := planOf(now), planOf(want); has != wants {
		plan = true
		if costOfNames([]string{wants}) < costOfNames([]string{has}) {
			then = slices.DeleteFunc(then, func(one string) bool { return one == has })
			if wants != "" {
				then = append(then, wants)
			}
		}
	}
	if has, wants := slices.Contains(now, "Email"), slices.Contains(want, "Email"); has != wants {
		email = true
		then = slices.DeleteFunc(then, func(one string) bool { return one == "Email" })
	}
	slices.Sort(then)
	return inWords(now, then), costOfNames(now), plan, email
}

var (
	ofEmail = regexp.MustCompile(`\bEmail\b`)
	ofAPlan = regexp.MustCompile(`\b(Big|Small|Start)\b`)
)

func (w aWaitingCell) run(t *testing.T) {
	c := aPayerWithMail(t, theLastEvening(), "big", "mail")
	c.sellsHuge()
	if notes := sideNotes[w.noted]; notes != nil {
		c.notes(notes...)
	}
	had := len(c.billed())
	c.overTheTurn(w.back, func(now time.Time, _ string) {
		if now.Equal(sweepMoments[0]) {
			c.chooses(c.owner(), w.first)
			c.chooses(c.owner(), w.second)
			c.showsTheWish(afterNotes[w.noted].after(w.first).after(w.second))
		}
	})
	there, paid, plan, email := w.becomes()
	told := 0
	if plan || email {
		told = 1
	}
	c.cameOutAs("in April", had, anOutcome{there, paid, told})
	ada := c.owner()
	mainOf(c.allAgrees("PAY-AC16 in April", ada)).saysNone(t, "PAY-AC16 in April", beingAsked, couldNotBe)
	if told == 0 {
		return
	}
	all := afterNotes[w.noted].after(w.first).after(w.second).ends // then "Start" says it of both
	for _, who := range []string{c.ada.Username, c.mia.Username} {
		for _, one := range lettersTo(c.letters, who) {
			says := one.Open(t).Subject + " " + strings.Join(strings.Fields(one.Open(t).Text), " ")
			if email && !all && !ofEmail.MatchString(says) {
				t.Errorf("PAY-R16 %s isn't told of the extra: %q", who, says)
			}
			if plan && !ofAPlan.MatchString(says) {
				t.Errorf("PAY-R16 %s isn't told of the plan: %q", who, says)
			}
		}
	}
}

// showsTheWish fails where a page goes by what Stripe has noted still, and not by what was chosen since:
// what can be chosen next is what the last wish leaves.
func (c *counter) showsTheWish(w aWish) {
	c.t.Helper()
	plan, bill := mainOf(plainly(c.owner().at("/plan"))), mainOf(c.bill(c.owner()))
	row := plan.rowOf(c.t, "Email")
	for what, one := range map[string]struct{ is, want bool }{
		"to cancel on the page of payment":         {bill.buttonOf(cancelPlan) != nil, w.can(toCancelIt)},
		"to keep a plan that ends, on that page":   {bill.buttonOf(keepPlan) != nil, w.ends},
		"to keep the plan on the page of the plan": {plan.buttonOf(keepMine) != nil, w.can(keepIt)},
		"to stop email": {row.buttonOf(stopsIt) != nil, w.can(toStopEmail)},
		"to keep email": {row.buttonOf(keepsIt) != nil, w.can(toKeepEmail)},
		"that the plan ends on the page of payment": {strings.Contains(bill.words, "Your plan ends on"), w.ends},
	} {
		if one.is != one.want {
			c.t.Errorf("design E30 while it waits for Stripe a page has %q: %v, want %v", what, one.is, one.want)
		}
	}
}

// waitingTable runs a part of the table, and says how many cells there were. The thin one has each
// two choices once, over the turn at Stripe, with what is noted going round.
func waitingTable(t *testing.T, thin bool) (ran int) {
	t.Helper()
	all := []string{toCancelIt, keepIt, toStopEmail, toKeepEmail, toGoSmaller}
	for i, first := range all {
		for j, second := range all {
			once := false
			for n := range sideNoted {
				noted := sideNoted[(n+i+j)%len(sideNoted)]
				wish := afterNotes[noted]
				if !wish.can(first) || !wish.after(first).can(second) {
					continue
				}
				for _, back := range []time.Time{theFirst(13, 0), theFirst(4, 0)} {
					if thin == (once || back.Before(theFirst(10, 0))) {
						continue
					}
					ran++
					one := aWaitingCell{noted, first, second, back}
					t.Run(fmt.Sprintf("%s, then %s, noted is %s, Stripe is back at %s", first, second, noted, back.Format("15:04")), func(t *testing.T) {
						t.Parallel()
						one.run(t)
					})
				}
				once = true
			}
		}
	}
	return ran
}

// TestTwoChoicesWhileStripeIsAwayOverTheTurn has each two of them once.
func TestTwoChoicesWhileStripeIsAwayOverTheTurn(t *testing.T) { // PAY-AC14, PAY-AC16, PAY-AC25, PAY-R8, PAY-R16, design E7, E22, E30; D5
	t.Parallel()
	if ran := waitingTable(t, true); ran != 18 {
		t.Errorf("%d cells ran, want 18", ran)
	}
}

// TestSlow_TwoChoicesWhileStripeIsAwayOverTheTurn is the rest of it.
func TestSlow_TwoChoicesWhileStripeIsAwayOverTheTurn(t *testing.T) { // PAY-AC14, PAY-AC16, PAY-AC25, PAY-R8, PAY-R16, design E7, E22, E30; D5
	t.Parallel()
	if ran := waitingTable(t, false); ran != 56 {
		t.Errorf("%d cells ran, want 56", ran)
	}
}
