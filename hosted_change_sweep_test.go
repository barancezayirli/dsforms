package main

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// Every choice at every moment around the turn of a month, whatever was noted before and however
// long Stripe is away (T24 of phase 3, after the second strict review). What is expected is worked
// out below from what was decided, for each cell: here the month turns at 00:00 and at Stripe at
// 10:00; what was noted has come at 00:00; the last wish holds; one that Stripe hears of too late is
// noted for the next 1st where it costs less than what began, and is lost where it doesn't, and is
// told once in both cases; and what a page turned down changes nothing.

// atTheTurn is when something is chosen around a turn, and when Stripe can be asked again: back is
// zero where it always can.
type atTheTurn struct{ at, back time.Time }

// aCell is one of the table: Big is paid for March.
type aCell struct {
	wish  string // a plan, or "keep" for what is paid
	noted string // "nothing", "an end" or "tiny"
	atTheTurn
}

const keepIt, nothingNoted, anEnd = "keep", "nothing", "an end"

var (
	sweepWishes  = []string{"huge", "small", "start", keepIt, "big"} // big is to buy it anew
	sweepMoments = []time.Time{at(2027, 3, 31, 23, 59), theFirst(0, 1), theFirst(5, 0), theFirst(9, 59), theFirst(10, 1)}
	sweepNoted   = []string{nothingNoted, anEnd, "tiny"}
	sweepBack    = []time.Time{{}, theFirst(4, 0), theFirst(13, 0)} // when Stripe can be asked again
	sweepCosts   = map[string]int64{"start": 0, "tiny": 500, "small": 1100, "big": 3300, "huge": 99000}
	sweepNames   = map[string]string{"start": "", "tiny": "Tiny", "small": "Small", "big": "Big", "huge": "Huge"}
)

// called is the name of a cell.
func (w atTheTurn) called(wish, noted string) string {
	says := "Stripe is there"
	if !w.back.IsZero() {
		says = "Stripe is away until " + w.back.Format("15:04")
	}
	return wish + " at " + w.at.Format("15:04") + ", noted is " + noted + ", " + says
}

func (w atTheTurn) away() bool { return w.at.Before(w.back) }

// heard is when Stripe hears of it.
func (w atTheTurn) heard() time.Time {
	if w.away() {
		return w.back
	}
	return w.at
}

// began is what begins on April 1 where nobody chooses anything.
func (w aCell) began() string {
	return map[string]string{nothingNoted: "big", anEnd: "start", "tiny": "tiny"}[w.noted]
}

// come says that the month has turned here.
func (w atTheTurn) come() bool { return !w.at.Before(theFirst(0, 0)) }

// again is a wish for what is noted already.
func (w aCell) again() bool { return !w.come() && w.wish == w.began() }

func (w atTheTurn) turned() bool { return !w.at.Before(theFirst(10, 0)) }

// taken is whether the wish can be chosen at that moment. sure is false where nothing was decided:
// then what the page says is held against what becomes of it, and nothing else.
func (w aCell) taken() (is, sure bool) {
	has := "big"
	if w.come() {
		has = w.began()
	}
	switch {
	case w.wish == keepIt:
		return !w.come() && w.noted != nothingNoted, true
	case w.wish == has:
		return false, true
	case w.again(): // whatever the page says, it stays as it is
		return false, false
	case sweepCosts[w.wish] > sweepCosts[has] && w.away(): // a sum needs Stripe
		return false, true
	case w.come() && !w.turned() && w.noted == "tiny": // the month is just beginning
		return false, !w.away()
	}
	return true, true
}

// anOutcome is what there is in April.
type anOutcome struct {
	there string // what Stripe has, and what it has noted
	paid  int64  // in all since the last evening
	told  int
}

// ends is what becomes of it, with what a page named for today where it was taken.
func (w aCell) ends(taken bool, today int64) anOutcome {
	began, wants := w.began(), w.wish
	if !taken || w.again() {
		return anOutcome{sweepNames[began], sweepCosts[began], 0}
	}
	if wants == keepIt {
		wants = "big"
	}
	then := func(short string) string {
		if short == "start" {
			return "nothing"
		}
		return sweepNames[short]
	}
	more := sweepCosts[wants] > sweepCosts[began]
	switch {
	case w.heard().Before(theFirst(10, 0)):
		return anOutcome{sweepNames[wants], sweepCosts[wants] + today, 0}
	case w.turned() && more:
		return anOutcome{sweepNames[wants], sweepCosts[began] + today, 0}
	case w.turned():
		return anOutcome{sweepNames[began] + "; then " + then(wants), sweepCosts[began], 0}
	case more: // too late, and nothing costs more that nobody confirmed
		return anOutcome{sweepNames[began], sweepCosts[began], 1}
	}
	return anOutcome{sweepNames[began] + "; then " + then(wants), sweepCosts[began], 1}
}

// wishes opens the page for it and presses its button, and says whether that was taken, what it
// named for today, and what the last page said.
func (c *counter) wishes(v *visitor, wish string) (taken bool, today int64, last answer) {
	c.t.Helper()
	if wish == keepIt {
		page := plainly(v.at("/plan"))
		offered := mainOf(page).buttonOf(keepMine) != nil
		last = plainly(v.lands(c.notToStripe("design E9", v.post(v.root+"/admin"+keepAt, nil))))
		return offered && !last.saysNo(), 0, last
	}
	page := v.get(v.root + "/admin" + c.payFor(wish))
	if page.to != "" { // it is the one they have
		return false, 0, plainly(v.lands(page))
	}
	return c.goesOnWith(v, plainly(page), goOn, upgradeFor, "Go down")
}

// saysNo is a page that turns something down.
func (a answer) saysNo() bool {
	return slices.ContainsFunc([]string{couldNotBe, justBeginning, hasBegun, "right now", "Try again in a few minutes"}, func(one string) bool { return strings.Contains(a.words, one) })
}

// goesOnWith presses the button of a page that begins with one of these words, and pays where that leads
// to the payment page.
func (c *counter) goesOnWith(v *visitor, page answer, begin ...string) (taken bool, today int64, last answer) {
	c.t.Helper()
	button := ""
	for _, one := range buttonsOf(mainOf(page)) {
		if slices.ContainsFunc(begin, func(words string) bool { return strings.HasPrefix(one, words) }) {
			button = one
		}
	}
	if button == "" {
		return false, 0, page
	}
	if !strings.HasPrefix(button, "Go down") {
		today = centsOf(c.t, strings.Fields(strings.ReplaceAll(page.said(c.t, "Today"), ", ", " "))[0])
	}
	path, form := v.fills(page, button, nil)
	a := v.post(path, form)
	if strings.HasPrefix(a.to, "https://") {
		c.pays(c.ofStripe("PAY-AC7", a))
		c.takesOver()
		return true, today, plainly(v.at("/plan"))
	}
	last = plainly(v.lands(a))
	return !last.saysNo(), today, last
}

// overTheTurn goes from 23:58 to 13:00 with a look at each of the moments, and Stripe away until
// back, and does each at each of them.
func (c *counter) overTheTurn(back time.Time, each func(now time.Time, when string)) {
	c.t.Helper()
	c.itIs(at(2027, 3, 31, 23, 58))
	c.takesOver()
	mended := func() {}
	if !back.IsZero() {
		mended = c.stripe.Breaks("* *", stripetest.Away)
		plainly(c.owner().at(c.payFor("huge"))).saysAll(c.t, "design E2 nobody can say the sum", "right now")
	}
	for _, now := range append(slices.Clone(sweepMoments[:2]), theFirst(4, 0), theFirst(5, 0), theFirst(9, 59), theFirst(10, 1), theFirst(13, 0)) {
		c.itIs(now)
		if now.Equal(back) {
			mended()
		}
		c.behind.LookAtStripe(c.t.Context())
		each(now, "at "+now.Format("15:04"))
	}
	for range 2 {
		c.takesOver()
		c.behind.Round(c.t.Context())
		c.settled()
		c.startsAgain(c.asBefore) // nobody is told again, or does it again
		c.passes(24 * time.Hour)
	}
}

// cameOutAs fails unless Stripe has what is wanted, what was paid since the first had invoices is
// what is wanted, and each who has to know was told as often.
func (c *counter) cameOutAs(what string, had int, want anOutcome) {
	c.t.Helper()
	c.is("PAY-AC14 "+what+" Stripe has", c.saidThere(), want.there)
	var paid int64
	for _, one := range c.billed()[had:] {
		paid += one
	}
	if owed := c.owed(); paid != want.paid || len(owed) > 0 {
		c.t.Errorf("PAY-R8 paid is %d (%v) and owed %v, want %d", paid, c.billed()[had:], owed, want.paid)
	}
	c.nothingIsPaidBack()
	for who, n := range map[string]int{contact: want.told, c.ada.Username: want.told, c.mia.Username: want.told, c.jon.Username: 0} {
		if all := lettersTo(c.letters, who); len(all) != n {
			says := []string{}
			for _, one := range all {
				says = append(says, one.Open(c.t).Subject)
			}
			c.t.Errorf("PAY-R16 %s has %d emails, want %d: %q", who, len(all), n, says)
		}
	}
}

func (w aCell) run(t *testing.T) {
	c := aPayerWithMail(t, theLastEvening(), "big")
	c.sellsHuge()
	c.alsoSells("tiny", "Tiny", 500, ofTiny)
	switch w.noted {
	case anEnd:
		c.notes()
	case "tiny":
		c.notes("tiny")
	}
	had := len(c.billed())
	taken, today := false, int64(0)
	c.overTheTurn(w.back, func(now time.Time, when string) {
		if !now.Before(theFirst(0, 0)) && !w.at.Before(now) && w.noted != nothingNoted { // nothing was chosen yet
			a := mainOf(plainly(c.owner().at("/plan")))
			if a.saysNone(t, "design E9 "+when, "you keep the", "March 31"); a.buttonOf(keepMine) != nil {
				t.Errorf("design E9 %s what was noted has come, and it can be kept", when)
			}
		}
		if !now.Equal(w.at) {
			return
		}
		var last answer
		taken, today, last = c.wishes(c.owner(), w.wish)
		if want, sure := w.taken(); sure && taken != want {
			t.Errorf("PAY-AC14 %s it is taken %v, want %v: %s says %.500s", when, taken, want, last.path, mainOf(last).words)
		}
		if w.wish == keepIt && w.noted != nothingNoted && w.come() && !w.turned() {
			last.saysAll(t, "design E9 "+when, hasBegun)
		}
		page := mainOf(plainly(c.anotherOwner().at("/plan")))
		page.saysNone(t, "design E7 for the other owner "+when, couldNotBe)
		switch {
		case w.again():
		case taken && w.away():
			page.saysAll(t, "design E2 until Stripe has heard of it", beingAsked)
		case taken && w.come() && !w.turned(): // it is there at once
			c.is("design E22 "+when+" it has", strings.Fields(c.has(c.acme))[0], strings.ToUpper(w.wish[:1])+w.wish[1:])
		}
	})
	c.cameOutAs("in April", had, w.ends(taken, today))
	mainOf(c.agrees("PAY-AC14 in April", c.owner())).saysNone(t, "PAY-AC14 in April", beingAsked, couldNotBe)
}

// sweep runs a part of the table, and says how many cells there were. The thin one has each wish at
// each moment, and any two of the four sides meet in it.
func sweep(t *testing.T, thin bool) (ran int) {
	t.Helper()
	for i, wish := range sweepWishes {
		for j, moment := range sweepMoments {
			for k, noted := range sweepNoted {
				for l, back := range sweepBack {
					if thin != (k == (i+j)%3 && l == (i+2*j)%3) {
						continue
					}
					ran++
					one := aCell{wish, noted, atTheTurn{moment, back}}
					t.Run(one.called(wish, noted), func(t *testing.T) {
						t.Parallel()
						one.run(t)
					})
				}
			}
		}
	}
	return ran
}

// TestTheLastWishHoldsAroundTheTurnOfAMonth is a ninth of the table.
func TestTheLastWishHoldsAroundTheTurnOfAMonth(t *testing.T) { // PAY-AC14, PAY-AC25, PAY-R8, PAY-R16, design E7, E9, E22
	t.Parallel()
	if ran := sweep(t, true); ran != 25 {
		t.Errorf("%d cells ran, want 25", ran)
	}
}

// TestSlow_TheLastWishHoldsAroundTheTurnOfAMonth is the rest of it.
func TestSlow_TheLastWishHoldsAroundTheTurnOfAMonth(t *testing.T) { // PAY-AC14, PAY-AC25, PAY-R8, PAY-R16, design E7, E9, E22
	t.Parallel()
	if ran := sweep(t, false); ran != 200 {
		t.Errorf("%d cells ran, want 200", ran)
	}
}
