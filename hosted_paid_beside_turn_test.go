package main

import (
	"fmt"
	"path"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// The bigger plan that waits can't be closed, up to the turn of the month at Stripe. Earlier than a day before that turn
// nothing is noted, and from then on what was chosen is noted all the same: Stripe itself drops what waits with it
// (planning/research/phase-3-stripe.md, "The bank asks").

// stripesTurn is when the month turns at Stripe, ten hours after it does here.
func stripesTurn() time.Time { return theFirst(10, 0) }

// aLateChoice is a choice at a moment near the turn, while a bigger plan waits that was chosen before it.
type aLateChoice struct {
	besideOne
	at      time.Time
	pressed bool // by an owner, and not found by a look
}

// lateChoices are each choice of an owner, 25 and 23 hours before the turn at Stripe and in the last minutes in which one
// can be made, since from midnight on nothing can be chosen until Stripe has turned the month (hosted_change_turn_test.go).
// Beside them is what a look finds in the last minutes: a bigger plan whose time is over.
func lateChoices() map[string]aLateChoice {
	all := map[string]aLateChoice{}
	for when, at := range map[string]time.Time{"25 hours before": stripesTurn().Add(-25 * time.Hour), "23 hours before": stripesTurn().Add(-23 * time.Hour),
		"minutes before midnight": theFirst(0, 0).Add(-5 * time.Minute)} {
		for _, one := range refusedWhileOneWaits {
			all[one.name+", "+when] = aLateChoice{besideOne{note: one.note, waits: waitsFrom(one.note, at.Add(-30*time.Minute)),
				does: pressesAndCanBeDone(one.does), after: chosenOver(one.name, one.note), turn: theFirst(13, 0)}, at, true}
		}
	}
	for _, note := range []string{"nothing", "the end", "a stopped extra", "a smaller plan"} {
		all["its time is over, "+note] = aLateChoice{besideOne{note: note, waits: atTheEnd(note), does: (*counter).takesOver, after: eachNote[note],
			turn: theFirst(13, 0)}, stripesTurn().Add(-10 * time.Minute), false}
	}
	return all
}

// pressesAndCanBeDone presses it, and fails where the page after it says that it could not be done.
func pressesAndCanBeDone(does pressIt) func(c *counter) {
	return func(c *counter) {
		c.t.Helper()
		c.reads(does, c.owner()).saysNone(c.t, "design E7 the press", couldNotBe)
	}
}

// nobodyReadsThatItCouldNotBeDone opens the page of the plan for both owners. The program starts again after it, which ends
// the minute in which a page is waited for.
func (c *counter) nobodyReadsThatItCouldNotBeDone(when string) {
	c.t.Helper()
	for _, who := range []*visitor{c.owner(), c.anotherOwner()} {
		mainOf(plainly(who.at("/plan"))).saysNone(c.t, "design E7 "+when, couldNotBe)
	}
	c.asksThrough(c.stripe.Transport())
}

// closings is how often the closing of what waits was asked for.
func (c *counter) closings() (n int) {
	for _, one := range c.stripe.Asked() {
		if is, _ := path.Match(aClosing, one.Path); is {
			n++
		}
	}
	return n
}

// looksUntil has the service look every quarter of an hour, as far as something is due, until then.
func (c *counter) looksUntil(then time.Time) {
	c.t.Helper()
	for c.now().Before(then) {
		c.passes(min(15*time.Minute, then.Sub(c.now())))
		c.takesOver()
	}
	c.settled()
}

// The closing fails up to the turn, for either reason. Each is a test of its own, and their names begin apart, so that
// GitHub runs them in two parts (.github/workflows/test.yml).

func TestAChoiceBesideAClosingWithoutAnAnswerCostsNoMonthThatNobodyWanted(t *testing.T) { // PAY-AC13, PAY-AC14, PAY-AC25, PAY-AC32, PAY-R8, design E22, E30, E33
	t.Parallel()
	costsNoMonthThatNobodyWanted(t, "no answer", stripetest.Away)
}

func TestAPlanWhoseClosingIsRefusedCostsNoMonthThatNobodyWanted(t *testing.T) { // PAY-AC13, PAY-AC14, PAY-AC25, PAY-AC32, PAY-R8, design E22, E30, E33
	t.Parallel()
	costsNoMonthThatNobodyWanted(t, "refused", stripetest.Names)
}

// costsNoMonthThatNobodyWanted: the 1st takes what was chosen, or the bigger plan where that was paid meanwhile.
func costsNoMonthThatNobodyWanted(t *testing.T, how string, trouble stripetest.Trouble) {
	t.Helper()
	for name, one := range lateChoices() {
		for pays, at := range map[string]time.Time{"nobody pays": {}, "paid five minutes later": one.at.Add(5 * time.Minute),
			"paid two hours later": one.at.Add(2 * time.Hour), "paid right before the turn": stripesTurn().Add(-8 * time.Minute)} {
			if !at.IsZero() && !at.Before(stripesTurn()) {
				continue
			}
			t.Run(fmt.Sprintf("%s, %s, %s", name, how, pays), func(t *testing.T) {
				t.Parallel()
				c, page := one.waits(t)
				mended := c.stripe.Breaks("POST "+aClosing, trouble)
				c.itIs(one.at)
				had, want := len(c.billed()), one.after.april
				one.does(c)
				c.asksThrough(c.stripe.Transport()) // which ends the minute in which the press is waited for
				early := stripesTurn().Sub(one.at) > 24*time.Hour
				if early {
					c.is("design E33 more than a day before the turn Stripe has", c.saidThere(), eachNote[one.note].stays)
				} else if one.pressed {
					c.is("design E30 within a day of the turn the press itself notes it, and Stripe has", c.saidThere(), one.after.stays)
				}
				tried := c.closings()
				if !at.IsZero() {
					c.looksUntil(at)
					c.nobodyReadsThatItCouldNotBeDone("before it is paid")
					err := c.stripe.Pays(page, stripetest.Good)
					if err == nil {
						want = one.theBiggerOne().april
						had++
					} else if early && at.Before(stripesTurn().Add(-24*time.Hour)) {
						t.Fatalf("nothing is noted yet, and the bigger plan can't be paid: %v", err)
					}
				}
				c.looksUntil(stripesTurn().Add(-time.Minute))
				if at.IsZero() && c.closings() == tried {
					t.Error("PAY-AC13 the closing failed, and it isn't tried again up to the turn")
				}
				c.nobodyReadsThatItCouldNotBeDone("before the turn")
				if got := len(c.billed()); got != had || len(c.owed()) > 0 && !at.IsZero() {
					t.Errorf("PAY-AC13 before the turn there are %d paid invoices, and open are %v, want %d and none", got, c.owed(), had)
				}
				if len(c.subscriptions()) > 0 {
					c.picksUnseen(stripetest.Good) // so that the month is paid
				}
				c.took(one.turn, want)
				mended()
				had = len(c.billed())
				c.passes(26 * time.Hour)
				c.takesOver()
				c.behind.Round(t.Context())
				c.settled()
				if more := c.billed()[had:]; len(more) > 0 || len(c.owed()) > 0 {
					t.Errorf("PAY-R8 a day after the turn they paid %v more, and open are %v", more, c.owed())
				}
				c.agrees("PAY-AC14 in the new month", c.owner()).saysNone(t, "PAY-AC14 in the new month", tooLate)
				for _, who := range []string{c.ada.Username, c.mia.Username} {
					if got := lettersTo(c.letters, who); len(got) > 0 {
						t.Errorf("PAY-AC14 it was noted in time, and %s has %d emails", who, len(got))
					}
				}
			})
		}
	}
}

// TestABiggerPlanIsPaidAsItsClosingFails: chosen 25 hours before the turn, and the first look of the last day notes it,
// though the closing fails. The bigger plan is paid right before each request of that look.
func TestABiggerPlanIsPaidAsItsClosingFails(t *testing.T) { // PAY-AC13, PAY-AC14, PAY-AC25, PAY-R8, design E30, E33
	t.Parallel()
	for name, one := range lateChoices() {
		if stripesTurn().Sub(one.at) != 25*time.Hour {
			continue
		}
		beside := one.besideOne
		beside.fails = true
		beside.waits = func(t *testing.T) (*counter, string) {
			t.Helper()
			c, page := one.waits(t)
			c.itIs(one.at)
			mended := c.stripe.Breaks("POST "+aClosing, stripetest.Away)
			one.does(c)
			c.asksThrough(c.stripe.Transport()) // which ends the minute in which the press is waited for
			mended()
			return c, page
		}
		beside.does = func(c *counter) { c.t.Helper(); c.itIs(stripesTurn().Add(-23 * time.Hour)); c.takesOver() }
		t.Run(name, func(t *testing.T) { t.Parallel(); beside.holds(t) })
	}
}

// TestALatePurchaseLandsRightBeforeARefusedNote: nothing waits for the bank. A bigger plan that was asked for before the
// choice is taken by Stripe in the moment before the note of the choice, which Stripe refuses. What was paid counts.
func TestALatePurchaseLandsRightBeforeARefusedNote(t *testing.T) { // PAY-AC13, PAY-AC14, PAY-AC25, PAY-AC32, PAY-R8, design E7, E30, Q7
	t.Parallel()
	for _, one := range refusedWhileOneWaits {
		t.Run(one.name, func(t *testing.T) {
			t.Parallel()
			c := hasNoted(t, one.note, stripetest.Good)
			way := &aWay{RoundTripper: c.stripe.Transport(), ends: eachEnding["given up after ten seconds, and taken then"]}
			c.asksThrough(way)
			_ = plainly(c.owner().lands(up("huge")(c, c.owner())))
			c.passes(2 * time.Minute)
			w := &crossesOnce{RoundTripper: way, at: one.asks, before: func() {
				way.landing()()
				c.stripe.Meets("POST "+one.asks, stripetest.Names)
			}}
			c.asksThrough(w)
			c.settled()
			_ = c.owner().at("/plan") // which says once that it could not be done
			c.is("before the choice Stripe has", c.saidThere(), eachNote[one.note].stays)
			_ = c.reads(one.does, c.owner())
			if !w.isMet() {
				t.Fatal("nothing was asked to be noted, so this tests nothing")
			}
			c.settled()
			c.passes(time.Minute)
			c.takesOver()
			c.settled()
			c.bought(one.note, "Huge", 99000)
		})
	}
}
