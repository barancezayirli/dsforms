package main

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// The table of hosted_change_sweep_test.go for the choices beside a bigger or a smaller plan: to
// cancel and to keep it (T26 of phase 3), and to stop, keep and add an extra (T25). What is expected
// is worked out below from what was decided, for each cell, as sets of what is paid:
//
//   - Here the month turns at 00:00 and at Stripe at 10:00, and what was noted has come at 00:00.
//   - To cancel always works, and in the first ten hours it is done at once. So is to stop an extra.
//   - To keep the plan leaves an extra that was stopped alone, and to keep an extra leaves the plan
//     alone. Neither brings back what is over.
//   - An extra costs something today, so it needs Stripe. It isn't added to a plan that ends, nor in
//     the first ten hours where something was noted; whoever has nothing any more can buy it.
//   - What Stripe hears of too late is noted for the next 1st where it only takes something away, and
//     is lost where it was to bring something back. Both are told once.

// aSideCell is one of the table: Big and Email are paid for March.
type aSideCell struct {
	wish, noted string
	atTheTurn
}

const (
	toCancelIt, toStopEmail, toKeepEmail, toAddHall = "cancel", "stop email", "keep email", "add hall"
	aSmallerPlan, emailStops                        = "a smaller plan", "the stop of email"
)

var (
	sideWishes = []string{toCancelIt, keepIt, toStopEmail, toKeepEmail, toAddHall}
	sideNoted  = []string{nothingNoted, anEnd, aSmallerPlan, emailStops}
	// sideNotes is what holds from April 1 on by what is noted: nil where nothing is.
	sideNotes = map[string][]string{nothingNoted: nil, anEnd: {}, aSmallerPlan: {"small", "mail"}, emailStops: {"big"}}
	sidePaid  = []string{"big", "mail"}
	sideCosts = map[string]int64{"big": 3300, "small": 1100, "mail": 700, "hall": 60000}
	sideNames = map[string]string{"big": "Big", "small": "Small", "mail": "Email", "hall": "Hall"}
)

func isAPlan(short string) bool { return short == "big" || short == "small" }

// sideNamesOf are the names of what is paid, in the order of the alphabet.
func sideNamesOf(shorts []string) (all []string) {
	for _, one := range shorts {
		all = append(all, sideNames[one])
	}
	slices.Sort(all)
	return all
}

func costOf(shorts []string) (sum int64) {
	for _, one := range shorts {
		sum += sideCosts[one]
	}
	return sum
}

func andAlso(all []string, one string) []string { return append(slices.Clone(all), one) }

func allBut(all []string, one string) []string {
	return slices.DeleteFunc(slices.Clone(all), func(is string) bool { return is == one })
}

// began is what begins on April 1 where nobody chooses anything.
func (w aSideCell) began() []string {
	if note := sideNotes[w.noted]; note != nil {
		return note
	}
	return sidePaid
}

// chosen is what they have at that moment, what they have once it is chosen, what is to hold from
// the next 1st on, and whether it can be chosen at all.
func (w aSideCell) chosen() (has, now, then []string, taken bool) {
	has, note := sidePaid, sideNotes[w.noted]
	if w.come() {
		has, note = w.began(), nil
	}
	then = has
	if note != nil {
		then = note
	}
	switch w.wish {
	case toCancelIt:
		return has, has, []string{}, len(then) > 0
	case keepIt:
		return has, has, has, note != nil && slices.ContainsFunc(has, isAPlan) && !slices.Equal(slices.DeleteFunc(slices.Clone(then), func(one string) bool { return !isAPlan(one) }), []string{"big"})
	case toStopEmail:
		return has, has, allBut(then, "mail"), slices.Contains(then, "mail")
	case toKeepEmail:
		return has, has, andAlso(then, "mail"), slices.Contains(has, "mail") && !slices.Contains(then, "mail")
	}
	ends := len(has) > 0 && len(then) == 0
	beginning := w.come() && !w.turned() && w.noted != nothingNoted && len(has) > 0
	return has, andAlso(has, "hall"), andAlso(then, "hall"), !w.away() && !ends && !beginning
}

// ends is what becomes of it, with what a page named for today where it was taken.
func (w aSideCell) ends(taken bool, today int64) anOutcome {
	began := w.began()
	_, now, then, _ := w.chosen()
	later := func() string {
		if len(then) == 0 {
			return "nothing"
		}
		return strings.Join(sideNamesOf(then), ", ")
	}
	is := strings.Join(sideNamesOf(began), ", ")
	switch {
	case !taken:
		return anOutcome{is, costOf(began), 0}
	case w.heard().Before(theFirst(10, 0)):
		return anOutcome{strings.Join(sideNamesOf(then), ", "), costOf(then) + today, 0}
	case w.turned() && w.wish == toAddHall:
		return anOutcome{strings.Join(sideNamesOf(now), ", "), costOf(began) + today, 0}
	case w.turned():
		return anOutcome{is + "; then " + later(), costOf(began), 0}
	case slices.ContainsFunc(then, func(one string) bool { return !slices.Contains(began, one) }): // it is over
		return anOutcome{is, costOf(began), 1}
	}
	return anOutcome{is + "; then " + later(), costOf(began), 1}
}

// hasEnded is what a page says of a plan that was to be kept and is over.
const hasEnded = "has ended"

// choosesBeside opens the page for it and presses its button, or sends what it would send where
// there is none, as a page of before does.
func (c *counter) choosesBeside(v *visitor, wish string) (taken bool, today int64, last answer) {
	c.t.Helper()
	sends := func(offered bool, path string) (bool, int64, answer) {
		last := plainly(v.lands(c.notToStripe("to "+wish, v.post(v.root+"/admin"+path, nil))))
		no := slices.ContainsFunc([]string{couldNotBe, justBeginning, hasBegun, hasEnded}, func(one string) bool { return strings.Contains(last.words, one) })
		return offered && !no, 0, last
	}
	plan := func() answer { return mainOf(plainly(v.at("/plan"))) }
	switch wish {
	case toCancelIt:
		return sends(mainOf(c.bill(v)).buttonOf(cancelPlan) != nil, cancelAt)
	case keepIt:
		return sends(plan().buttonOf(keepMine) != nil || mainOf(c.bill(v)).buttonOf(keepPlan) != nil, keepAt)
	case toStopEmail:
		return sends(plan().rowOf(c.t, "Email").buttonOf(stopsIt) != nil, c.extraAt("mail")+"/stop")
	case toKeepEmail:
		return sends(plan().rowOf(c.t, "Email").buttonOf(keepsIt) != nil, c.extraAt("mail")+"/keep")
	}
	page := v.get(v.root + "/admin" + c.extraAt("hall"))
	if page.to != "" {
		return false, 0, plainly(v.lands(page))
	}
	return c.goesOnWith(v, plainly(page), goOn, addFor)
}

// ofTheOldMonth is said of a month that runs until March 31, and of nothing after it.
var ofTheOldMonth = regexp.MustCompile(`[^.]*\bMarch 31\b[^.]*\.`)

// namesNothingOver fails where a page still speaks of the month that is over, or has a button that
// brings back what has ended with it.
func (c *counter) namesNothingOver(what string, v *visitor) {
	c.t.Helper()
	plan, bill := mainOf(plainly(v.at("/plan"))), mainOf(c.bill(v))
	for where, a := range map[string]answer{"the page of the plan": plan, "the page of payment": bill} {
		if found := ofTheOldMonth.FindString(a.words); found != "" {
			c.t.Errorf("design E22 %s %s says %q", what, where, found)
		}
		for _, no := range []string{keepMine, keepPlan, keepsIt} {
			if a.buttonOf(no) != nil {
				c.t.Errorf("design E9 %s %s has %q, and what was noted has come", what, where, no)
			}
		}
	}
}

func (w aSideCell) run(t *testing.T) {
	c := aPayerWithMail(t, theLastEvening(), sidePaid...)
	c.sellsHuge()
	c.alsoSells("hall", "Hall", int(sideCosts["hall"]), "formward=extra place=3 forms=5")
	if notes := sideNotes[w.noted]; notes != nil {
		c.notes(notes...)
	}
	had := len(c.billed())
	taken, today := false, int64(0)
	c.overTheTurn(w.back, func(now time.Time, when string) {
		if !now.Before(theFirst(0, 0)) && !w.at.Before(now) { // nothing was chosen yet
			c.namesNothingOver(when, c.owner())
		}
		if !now.Equal(w.at) {
			return
		}
		_, has, then, want := w.chosen()
		var last answer
		taken, today, last = c.choosesBeside(c.owner(), w.wish)
		if taken != want {
			t.Errorf("PAY-AC25 PAY-AC16 %s it is taken %v, want %v: %s says %.500s", when, taken, want, last.path, mainOf(last).words)
		}
		if late := w.come() && !w.turned() && (w.noted == anEnd || w.noted == aSmallerPlan); late && w.wish == keepIt &&
			!strings.Contains(last.words, hasBegun) && !strings.Contains(last.words, hasEnded) {
			t.Errorf("design E9 %s it is too late to keep the plan, and nothing says so: %.300s", when, mainOf(last).words)
		}
		mia := c.anotherOwner()
		page := mainOf(plainly(mia.at("/plan")))
		page.saysNone(t, "design E7 for the other owner "+when, couldNotBe)
		if !taken {
			page.saysNone(t, "design E7 nothing was chosen "+when, beingAsked)
			return
		}
		if w.away() {
			page.saysAll(t, "design E2 until Stripe has heard of it "+when, beingAsked)
			mainOf(c.bill(mia)).saysAll(t, "design E2 on the page of payment "+when, beingAsked)
			return
		}
		if w.come() && !w.turned() { // the month that begins is not paid yet, so it is so at once
			has = then
		}
		plan, emails := c.gives(sideNamesOf(has))
		c.is("design E22 "+when+" they have", c.has(c.acme), fmt.Sprintf("%s with %d emails", plan, emails))
	})
	c.cameOutAs("in April", had, w.ends(taken, today))
	ada := c.owner()
	mainOf(c.allAgrees("PAY-AC16 in April", ada)).saysNone(t, "PAY-AC16 in April", beingAsked, couldNotBe)
	c.saysTheSame("in April", ada).saysNone(t, "PAY-AC25 in April", beingAsked, couldNotBe)
}

// sideCells is a part of the table. The thin one has each wish at each moment, and any two of the four sides meet in it.
func sideCells(thin bool) (its []aSideCell) {
	for i, wish := range sideWishes {
		for j, moment := range sweepMoments {
			for k, noted := range sideNoted {
				for l, back := range sweepBack {
					if thin == (k == (i+j)%5%4 && l == (i+2*j)%5%3) {
						its = append(its, aSideCell{wish, noted, atTheTurn{moment, back}})
					}
				}
			}
		}
	}
	return its
}

func sideTable(t *testing.T, cells []aSideCell) {
	t.Helper()
	for _, one := range cells {
		t.Run(one.called(one.wish, one.noted), func(t *testing.T) {
			t.Parallel()
			one.run(t)
		})
	}
}

// TestWhatIsChosenBesideThePlanHoldsAroundTheTurn is a twelfth of the table.
func TestWhatIsChosenBesideThePlanHoldsAroundTheTurn(t *testing.T) { // PAY-AC16, PAY-AC25, PAY-R8, PAY-R16, design E7, E9, E22, E30
	t.Parallel()
	few := sideCells(true)
	if len(few) != 25 {
		t.Errorf("%d cells run, want 25", len(few))
	}
	sideTable(t, few)
}

// The rest of it, in even shares: each has a part of its own on GitHub (.github/workflows/test.yml).

func TestSlow_WhatIsChosenBesideThePlanHoldsAroundTheTurn_1(t *testing.T) { // PAY-AC16, PAY-AC25, PAY-R8, PAY-R16, design E7, E9, E22, E30
	t.Parallel()
	sideTable(t, support.Share(sideCells(false), 1, 2))
}

func TestSlow_WhatIsChosenBesideThePlanHoldsAroundTheTurn_2(t *testing.T) { // PAY-AC16, PAY-AC25, PAY-R8, PAY-R16, design E7, E9, E22, E30
	t.Parallel()
	sideTable(t, support.Share(sideCells(false), 2, 2))
}
