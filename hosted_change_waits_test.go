package main

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// What was chosen of the plan and hasn't reached Stripe counts as noted (T24 of phase 3, the
// review's W): the next choice builds on it, and it can be taken back. The same for the way out of
// a plan is in T26, and for an extra in T25.

// choosesNow sends what a page of a smaller plan would, while Stripe takes nothing. Where that page is
// of before another choice, the one that comes in its place is sent. A page that says that it can't
// be chosen now has no button for it: then nothing is, and it says false.
func (c *counter) choosesNow(v *visitor, page answer) bool {
	c.t.Helper()
	a := plainly(v.lands(c.notToStripe("design E7", v.post(c.downOn(v, page)))))
	a.claims(c.t, "PAY-R16")
	if strings.Contains(mainOf(a).words, beingAsked) {
		return true
	}
	if !slices.ContainsFunc(buttonsOf(a), func(one string) bool { return strings.HasPrefix(one, goDown) }) {
		mainOf(a).saysAll(c.t, "design E7 it can't be chosen now", "right now", "Try again in a few minutes")
		return false
	}
	plainly(v.lands(c.notToStripe("design E7", v.post(c.downOn(v, a))))).claims(c.t, "PAY-R16")
	return true
}

// TestWhatWaitsForStripeCountsAsNoted: two owners choose, the second one while Stripe has not heard
// of the first. In the end the last choice holds, whoever was stopped on the way.
func TestWhatWaitsForStripeCountsAsNoted(t *testing.T) { // PAY-AC14, PAY-AC32, PAY-R16, design E4, E7, E9, E30
	t.Parallel()
	const kept = "" // in the place of a plan that is chosen
	for what, one := range map[string]struct {
		paid, notes []string // nil for nothing noted
		first, then string
		want        string
	}{
		"a smaller plan, then kept":                       {[]string{"big"}, nil, "small", kept, "Big"},
		"the first plan, then kept":                       {[]string{"big"}, nil, "start", kept, "Big"},
		"a smaller plan, then kept, with an extra beside": {[]string{"big", "mail"}, nil, "small", kept, "Big, Email"},
		"then kept, with an extra that stops":             {[]string{"big", "mail"}, []string{"big"}, "small", kept, "Big, Email; then Big"},
		"kept, then the smaller plan again":               {[]string{"big"}, []string{"small"}, kept, "small", "Big; then Small"},
		"kept, then the first plan":                       {[]string{"big"}, []string{}, kept, "start", "Big; then nothing"},
		"kept, then another one than before":              {[]string{"big"}, []string{"small"}, kept, "start", "Big; then nothing"},
		"a smaller plan, then the first one":              {[]string{"big"}, nil, "small", "start", "Big; then nothing"},
		"the first plan, then a smaller one":              {[]string{"big"}, nil, "start", "small", "Big; then Small"},
	} {
		for _, stops := range []bool{false, true} {
			t.Run(what+map[bool]string{true: ", and the service stops"}[stops], func(t *testing.T) {
				t.Parallel()
				c := aPayerWithMail(t, midMarch(), one.paid...)
				if one.notes != nil {
					c.notes(one.notes...)
				}
				ada, mia, paid := c.owner(), c.anotherOwner(), c.paidAll()
				var page, hers answer
				if one.first != kept {
					page = c.opensPay(ada, one.first)
				}
				if one.then != kept {
					hers = c.opensPay(mia, one.then)
				}
				mended := c.stripe.Breaks("POST *", stripetest.Away)
				if one.first == kept {
					ada.lands(ada.post(ada.root+"/admin"+keepAt, nil))
				} else if !c.choosesNow(ada, page) {
					t.Fatalf("PAY-AC14 %s can't be chosen, so this tests nothing", one.first)
				}
				c.passes(time.Minute)
				chosen := true
				a := mainOf(plainly(mia.at("/plan")))
				a.saysAll(t, "design E2 before Stripe has heard of it", beingAsked)
				if one.then != kept {
					chosen = c.choosesNow(mia, hers)
				} else {
					if a.buttonOf(keepMine) == nil {
						t.Errorf("design E30 what waits can't be taken back: %q, %.500s", buttonsOf(a), a.words)
					}
					mia.lands(mia.post(mia.root+"/admin"+keepAt, nil))
				}
				if stops {
					c.startsAgain(c.asBefore)
				}
				mended()
				if !chosen {
					c.goesDown(c.anotherOwner(), one.then)
				}
				c.passes(time.Minute)
				c.behind.LookAtStripe(t.Context()) // with no news
				c.settled()
				c.is("PAY-AC14 with Stripe back it has", c.saidThere(), one.want)
				mainOf(c.agrees("PAY-AC14 with Stripe back", c.owner())).saysNone(t, "PAY-AC14 with Stripe back", beingAsked)
				c.is("PAY-AC14 paid is", c.paidAll(), paid)
				c.nobodyIsTold("PAY-AC14 all of it was in time")
			})
		}
	}
}

// TestKeptInTheLastMinuteWhileStripeIsAway until five in the morning: Stripe has the month still, so
// the plan goes on, is there again, and is charged once.
func TestKeptInTheLastMinuteWhileStripeIsAway(t *testing.T) { // PAY-AC14, PAY-R8, PAY-R16, design E7, E9, E22
	t.Parallel()
	for what, one := range map[string]struct {
		paid, notes []string
		has         string
		april       int64
	}{
		"a smaller plan was noted":             {[]string{"big"}, []string{"small"}, "Big", 3300},
		"the first plan was noted":             {[]string{"big"}, []string{}, "Big", 3300},
		"the first plan, and an extra goes on": {[]string{"big", "mail"}, []string{"mail"}, "Big, Email", 4000},
		"a smaller plan, and an extra goes on": {[]string{"big", "mail"}, []string{"small", "mail"}, "Big, Email", 4000},
	} {
		for _, stops := range []bool{false, true} {
			t.Run(what+map[bool]string{true: ", and the service stops"}[stops], func(t *testing.T) {
				t.Parallel()
				c := aPayerWithMail(t, midMarch(), one.paid...)
				c.notes(one.notes...)
				c.itIs(at(2027, 3, 31, 23, 59))
				ada, had := c.owner(), len(c.billed())
				path, form := ada.fills(plainly(ada.at("/plan")), keepMine, nil)
				mended := c.stripe.Breaks("* *", stripetest.Away)
				ada.lands(c.notToStripe("design E7", ada.post(path, form))).saysAll(t, "design E2", beingAsked)
				for _, now := range []time.Time{theFirst(0, 0), theFirst(0, 1), theFirst(4, 0)} {
					c.itIs(now)
					c.behind.LookAtStripe(t.Context())
				}
				if stops {
					c.startsAgain(c.asBefore)
				}
				c.itIs(theFirst(5, 0))
				mended()
				c.behind.LookAtStripe(t.Context())
				c.settled()
				c.is("PAY-AC14 at five Stripe has", c.saidThere(), one.has)
				mainOf(c.agrees("PAY-AC14 at five", c.owner())).saysNone(t, "PAY-AC14 at five", beingAsked)
				c.itIs(theFirst(13, 0))
				c.takesOver()
				c.is("PAY-AC14 in the new month Stripe has", c.saidThere(), one.has)
				c.agrees("PAY-AC14 in the new month", c.owner())
				if more := c.billed()[had:]; !slices.Equal(more, []int64{one.april}) {
					t.Errorf("PAY-R8 for April paid is %v, want %d once", more, one.april)
				}
				c.nobodyIsTold("PAY-AC14 it was kept in time")
			})
		}
	}
}
