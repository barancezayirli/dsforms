package main

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// The way out of a plan, and time that passes over a step of it (T26 of phase 3): Stripe is away,
// the service begins anew, no news comes, and the month turns meanwhile. What an owner chose is
// written down before Stripe is asked, as every other choice is, and is done as soon as it can be.
// The driver is in hosted_cancel_test.go, hosted_changing_test.go and hosted_change_turn_test.go.

// smallAndMail is what the small plan and the extra have together.
const smallAndMail = "Small with 470 emails"

// aWhile is what goes on between two moments, with a look every few hours and a round each night.
type aWhile struct{ away, off, anew bool }

// aroundIt are the ways in which nobody hears of a day.
var aroundIt = map[string]aWhile{
	"no news comes":                         {},
	"Stripe is away":                        {away: true},
	"the service is off":                    {off: true},
	"the service begins anew at every noon": {anew: true},
}

// goesBy lets time pass until a moment, and has that look and round once it is over. No news of
// Stripe arrives. at is called at each stop on the way where the service is there.
func (c *counter) goesBy(how aWhile, until time.Time, at func(now time.Time)) {
	c.t.Helper()
	mended := func() {}
	if how.away {
		mended = c.stripe.Breaks("* *", stripetest.Away)
	}
	for next := c.now().UTC().Truncate(12 * time.Hour).Add(12 * time.Hour); next.Before(until) && !how.off; next = next.Add(12 * time.Hour) {
		c.itIs(next)
		if how.anew && next.Hour() == 12 {
			c.startsAgain(c.asBefore)
		}
		if next.Hour() == 0 {
			at(next) // before anything was looked at
		}
		if next.Hour() == 0 && !how.anew {
			c.itIs(next.Add(3*time.Hour + 30*time.Minute))
			c.behind.Round(c.t.Context())
		}
		c.behind.LookAtStripe(c.t.Context())
		c.settled()
		at(c.now().UTC())
	}
	c.itIs(until)
	mended()
	if how.off || how.anew {
		c.startsAgain(c.asBefore)
	}
	c.behind.LookAtStripe(c.t.Context())
	c.behind.Round(c.t.Context())
	c.settled()
}

// TestAPlanEndsOnItsDayWhateverComesBetween: at midnight, with what is known here alone, and not a
// month later. Nothing more is charged, and nobody is told that something came too late.
func TestAPlanEndsOnItsDayWhateverComesBetween(t *testing.T) { // PAY-AC25, PAY-AC30, PAY-R8, design E9, E22
	t.Parallel()
	for name, how := range aroundIt {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c := aPayerWithMail(t, midMarch(), "small", "mail")
			c.cancels(c.owner())
			paid := strings.TrimLeft(c.paidAll(), "0123456789 ")
			c.itIs(at(2027, 3, 30, 18, 0))
			c.goesBy(how, at(2027, 4, 2, 18, 0), func(now time.Time) {
				has := onStart
				if now.Month() == time.March {
					has = smallAndMail
				}
				c.is("PAY-R8 on "+now.Format("January 2 15:04")+" it has", c.has(c.acme), has)
				a := plainly(mainOf(c.owner().at("/plan")))
				a.claims(t, "PAY-AC25")
				a.saysNone(t, "PAY-AC25 on "+now.Format("January 2 15:04"), "Next payment on", tooLate)
			})
			ada := c.owner()
			c.saysTheSame("after it", ada)
			c.agrees("PAY-AC25 after it", ada)
			c.itIs(at(2027, 5, 2, 12, 0))
			c.is("PAY-AC25 a month later paid is", strings.TrimLeft(c.paidAll(), "0123456789 "), paid)
			c.nobodyIsTold("PAY-AC25 it ended on its day")
		})
	}
}

// TestWhatIsPressedWhileStripeIsAwayIsDoneLater: nobody has to press it again, also where the
// service was stopped, or where Stripe did it and its answer and its news are lost. Until then the
// page says that it is being confirmed, and not that it is done.
func TestWhatIsPressedWhileStripeIsAwayIsDoneLater(t *testing.T) { // PAY-AC25, PAY-AC32, PAY-R16, design E2, E3, E7
	t.Parallel()
	for name, press := range map[string]func(*visitor) answer{"cancel": toCancel, "keep": toKeep} {
		for _, stops := range []bool{false, true} {
			for how, breaks := range map[string]func(c *counter) (mended func()){
				"Stripe is away":     func(c *counter) func() { return c.stripe.Breaks("* *", stripetest.Away) },
				"the answer is lost": func(c *counter) func() { return c.stripe.Breaks("POST *", stripetest.Lost) },
			} {
				t.Run(fmt.Sprintf("%s, %s, the service stops %v", name, how, stops), func(t *testing.T) {
					t.Parallel()
					c := aPayerWithMail(t, midMarch(), "small", "mail")
					if name == "keep" {
						c.cancels(c.owner())
					}
					ada := c.owner()
					mended := breaks(c)
					a := c.lands(ada, press(ada))
					a.claims(t, "PAY-R16")
					a.saysNone(t, "PAY-R16", "was cancelled", "is cancelled", "goes on as before", "went wrong", "has ended")
					if strings.HasPrefix(how, "Stripe") {
						a.saysAll(t, "design E2 Stripe can't be asked", beingAsked)
					}
					mended()
					if stops {
						c.startsAgain(c.asBefore)
					}
					c.passes(time.Minute)
					c.behind.LookAtStripe(t.Context()) // with no news
					c.settled()
					ada = c.owner()
					want := "Email, Small"
					if name == "cancel" {
						want += "; then nothing"
					}
					c.is("PAY-AC32 a minute later Stripe has", c.saidThere(), want)
					c.saysTheSame("a minute later", ada).saysNone(t, "PAY-AC25 a minute later", beingAsked)
					c.agrees("PAY-AC25 a minute later", ada)
				})
			}
		}
	}
}

// TestACancellationThatComesTooLate: Stripe could not be reached until its month had turned. It
// ends with the next month, which the page names, whoever runs the service and each owner are
// told once, and nothing is paid back by itself. As with a smaller plan (T24, C1).
func TestACancellationThatComesTooLate(t *testing.T) { // PAY-AC25, PAY-R8, PAY-R16, design E7, E22, E34
	t.Parallel()
	for what, one := range map[string]struct {
		at    time.Time
		notes []string // what was to happen on April 1 before it was cancelled
		has   string
		april int64
	}{
		"on the last evening":               {theLastEvening(), nil, "Email, Small; then nothing", 1800},
		"in the first hours of the month":   {theFirst(3, 0), nil, "Email, Small; then nothing", 1800},
		"with an extra that was to stop":    {theLastEvening(), []string{"small"}, "Small; then nothing", 1100},
		"with a plan, not an extra, to end": {theLastEvening(), []string{"mail"}, "Email; then nothing", 700},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			c := aPayerWithMail(t, at(2027, 3, 30, 12, 0), "small", "mail")
			if one.notes != nil {
				c.notes(one.notes...)
			}
			c.itIs(one.at)
			ada := c.owner()
			mended := c.stripe.Breaks("* *", stripetest.Away)
			c.lands(ada, toCancel(ada)).saysAll(t, "design E2 Stripe can't be asked", beingAsked)
			c.itIs(theFirst(9, 0))
			c.behind.LookAtStripe(t.Context())
			c.itIs(theFirst(13, 0))
			mended()
			c.takesOver()
			c.settled()
			ada = c.owner()
			c.is("PAY-AC25 with Stripe back it has", c.saidThere(), one.has)
			c.saysTheSame("with Stripe back", ada).saysAll(t, "PAY-AC25", "Your plan ends on April 30.")
			c.agrees("PAY-AC25 with Stripe back", ada)
			c.isToldOnce("PAY-AC25", "", one.april, "Acme zz-acme", "April 1.", tooLate, "May 1", "Write to "+contact)
			c.nothingIsPaidBack()

			had := len(c.billed())
			c.startsAgain(c.asBefore)
			c.itIs(at(2027, 5, 1, 13, 0))
			c.takesOver()
			c.is("PAY-AC25 in May it has", c.has(c.acme), onStart)
			c.saysTheSame("in May", c.owner())
			if more := c.billed()[had:]; len(more) > 0 {
				t.Errorf("PAY-AC25 for May paid is %v, want nothing", more)
			}
			c.isToldOnce("PAY-AC25 in May", "", one.april)
		})
	}
}

// TestKeptBeforeMidnightAndStripeIsAwayOverIt: it was in time, so while Stripe has the month still
// it goes on, is charged once, and nobody loses anything by the next morning.
func TestKeptBeforeMidnightAndStripeIsAwayOverIt(t *testing.T) { // PAY-AC25, PAY-R8, PAY-R16, design E9, E22
	t.Parallel()
	c := aPayerWithMail(t, midMarch(), "small", "mail")
	c.cancels(c.owner())
	c.itIs(theLastEvening())
	ada := c.owner()
	mended := c.stripe.Breaks("* *", stripetest.Away)
	c.lands(ada, toKeep(ada)).saysAll(t, "design E2 Stripe can't be asked", beingAsked)
	c.itIs(theFirst(0, 1))
	c.behind.LookAtStripe(t.Context())
	c.lands(ada, ada.get(ada.root+"/admin"+billingAt)).saysNone(t, "PAY-R16 just after midnight", "has ended")
	mended()
	c.itIs(theFirst(8, 0))
	c.behind.LookAtStripe(t.Context())
	c.settled()
	ada = c.owner()
	c.is("PAY-AC25 in the morning Stripe has", c.saidThere(), "Email, Small")
	c.is("PAY-AC25 in the morning it has", c.has(c.acme), smallAndMail)
	c.saysTheSame("in the morning", ada)
	had := len(c.billed())
	c.itIs(theFirst(13, 0))
	c.takesOver()
	c.agrees("PAY-AC25 in the new month", ada)
	if more := c.billed()[had:]; len(more) != 1 || more[0] != 1800 {
		t.Errorf("PAY-AC25 for April paid is %v, want 1800 once", more)
	}
	c.nobodyIsTold("PAY-AC25 it was kept in time")
}

// TestKeptInTimeAndStripeIsAwayUntilItIsOver: it can't be kept any more, and nothing is charged for
// a month that they don't have. Each owner and whoever runs the service are told once, since the
// one who pressed it takes it as kept.
func TestKeptInTimeAndStripeIsAwayUntilItIsOver(t *testing.T) { // PAY-AC25, PAY-R16, design E7, E9, E22
	t.Parallel()
	c := aPayerWithMail(t, midMarch(), "small", "mail")
	c.cancels(c.owner())
	c.itIs(theLastEvening())
	ada := c.owner()
	mended := c.stripe.Breaks("* *", stripetest.Away)
	c.lands(ada, toKeep(ada)).saysAll(t, "design E2 Stripe can't be asked", beingAsked)
	paid := strings.TrimLeft(c.paidAll(), "0123456789 ")
	for _, now := range []time.Time{theFirst(0, 1), theFirst(9, 0), theFirst(12, 0)} {
		c.itIs(now)
		c.behind.LookAtStripe(t.Context())
	}
	c.itIs(theFirst(13, 0))
	mended()
	for range 3 {
		c.behind.LookAtStripe(t.Context())
		c.behind.Round(t.Context())
		c.settled()
		c.startsAgain(c.asBefore)
		c.passes(24 * time.Hour)
	}
	ada = c.owner()
	c.is("PAY-AC25 it has", c.has(c.acme), onStart)
	c.is("PAY-AC25 paid is", strings.TrimLeft(c.paidAll(), "0123456789 "), paid)
	c.saysTheSame("then", ada).saysNone(t, "PAY-R16", beingAsked)
	for who, want := range map[string]int{contact: 1, c.ada.Username: 1, c.mia.Username: 1, c.jon.Username: 0} {
		all := lettersTo(c.letters, who)
		if len(all) != want {
			t.Errorf("PAY-R16 %s has %d emails, want %d", who, len(all), want)
			continue
		}
		for _, one := range all {
			if says := one.Open(t).Text; !strings.Contains(says, "Acme zz-acme") || !strings.Contains(says, "ended") {
				t.Errorf("PAY-R16 the email to %s doesn't say which plan has ended: %s", who, says)
			}
		}
	}
}

// TestTheMorningAfterATurnThatNobodyToldOf: April was paid with a card that was chosen on the last
// evening, whoever chose it didn't come back, and no news came of either. After the next night the
// pages name that card and the next payment, and not a day that is over.
func TestTheMorningAfterATurnThatNobodyToldOf(t *testing.T) { // PAY-AC24, PAY-AC30, design E2, E22
	t.Parallel()
	for name, how := range aroundIt {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c := aPayerWithMail(t, midMarch(), "small")
			c.itIs(at(2027, 3, 31, 18, 0))
			had := c.chargedTo()
			c.stripe.Picks(c.toTheCard(c.owner()), stripetest.Slow)
			c.goesBy(how, at(2027, 4, 2, 18, 0), func(time.Time) {})
			c.is("PAY-AC24 the cards were", strings.Join(c.chargedTo(), ", "), strings.Join(append(had, "7726"), ", "))
			ada := c.owner()
			c.is("PAY-AC24 on April 2 the card is", c.saysTheSame("on April 2", ada).said(t, "Card"), "Visa ending in 7726")
			plan := plainly(mainOf(ada.at("/plan")))
			plan.saysAll(t, "design E22 on April 2 the page of the plan", "Next payment on May 1")
		})
	}
}

// TestCancelledInAMonthThatNobodyToldOf: Stripe is away, and here the last month that is known to
// be paid is the one before. No turn was missed by that, so nobody is told so.
func TestCancelledInAMonthThatNobodyToldOf(t *testing.T) { // PAY-AC25, PAY-AC30, PAY-R8, design E7, E22
	t.Parallel()
	c := aPayerWithMail(t, midMarch(), "small", "mail")
	c.itIs(at(2027, 4, 10, 12, 0)) // with no news, and no night
	ada := c.owner()
	mended := c.stripe.Breaks("* *", stripetest.Away)
	c.lands(ada, toCancel(ada)).saysAll(t, "design E2 Stripe can't be asked", beingAsked)
	mended()
	c.passes(time.Minute)
	c.behind.LookAtStripe(t.Context())
	c.settled()
	ada = c.owner()
	c.is("PAY-AC25 a minute later Stripe has", c.saidThere(), "Email, Small; then nothing")
	c.saysTheSame("a minute later", ada).saysAll(t, "PAY-AC25", "Your plan ends on April 30.")
	c.nobodyIsTold("PAY-AC25 it was cancelled in time")
}
