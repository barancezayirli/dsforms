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

// What an owner chose isn't lost where the month turns before it is noted at Stripe (T24 of phase
// 3, the strict review's C1). Here a month turns at midnight UTC of the 1st, and at Stripe ten
// hours later. The driver is in hosted_changing_test.go.

const (
	justBeginning = "Your new month is just beginning. You can change the plan again from 11:00 UTC today."
	tooLate       = "We could not reach our payment provider in time"
)

// theLastEvening is two hours before the month turns here, and twelve before it does at Stripe.
func theLastEvening() time.Time { return at(2027, 3, 31, 22, 0) }

func theFirst(hour, minute int) time.Time { return at(2027, 4, 1, hour, minute) }

// sellsHuge has a plan on sale of which even the last twelve hours of a month cost more than the
// smallest sum that a bank is asked for.
func (c *counter) sellsHuge() { c.t.Helper(); c.alsoSells("huge", "Huge", 99000, ofHuge) }

// ---- the bank ----

// TestAChangeThatWaitsForTheBankEndsWithTheMonth: at midnight, and not only when Stripe drops it.
// The look after it notes again what was noted before, for which there are ten hours.
func TestAChangeThatWaitsForTheBankEndsWithTheMonth(t *testing.T) { // PAY-AC13, PAY-AC14, design E22, E30, E33
	t.Parallel()
	for what, one := range map[string]struct {
		paid, notes []string // nil for nothing noted
		then        string   // what there is from the 1st on
		sum         int64
		looks       []time.Time
	}{
		"nothing was noted":     {[]string{"small"}, nil, "Small", 1100, []time.Time{theFirst(9, 45)}},
		"it was to end":         {[]string{"small"}, []string{}, "", 0, []time.Time{theFirst(0, 1)}},
		"a smaller plan":        {[]string{"big"}, []string{"small"}, "Small", 1100, []time.Time{theFirst(0, 1), theFirst(9, 45)}},
		"an extra was to stop":  {[]string{"small", "mail"}, []string{"small"}, "Small", 1100, []time.Time{theFirst(9, 45)}},
		"the plan alone to end": {[]string{"small", "mail"}, []string{"mail"}, "Email", 700, []time.Time{theFirst(0, 1)}},
	} {
		for _, look := range one.looks {
			t.Run(what+", a look at "+look.Format("15:04"), func(t *testing.T) {
				t.Parallel()
				c := aPayerWithMail(t, theLastEvening(), one.paid...)
				c.sellsHuge()
				if one.notes != nil {
					c.notes(one.notes...)
				}
				c.picks(stripetest.Asks)
				ada := c.owner()
				o := c.offers(ada, "huge")
				page := ada.post(o.path, o.form).to
				if !strings.HasPrefix(page, "https://invoice.example/i/") {
					t.Fatalf("design E33 it leads to %q, want Stripe's page of the invoice", page)
				}
				c.itIs(theFirst(0, 0).Add(-time.Minute))
				c.takesOver()
				if owed := c.owed(); !slices.Equal(owed, []int64{o.today}) {
					t.Errorf("design E33 a minute before midnight open are %v, want what waits, of %d", owed, o.today)
				}
				c.itIs(look)
				c.takesOver()
				if err := c.stripe.Pays(page, stripetest.Good); err == nil {
					t.Error("design E33 after midnight it can still be paid")
				}
				c.is("design E30 after the look Stripe has", c.saidThere(), one.then)
				c.agrees("design E30 after the look", ada)
				c.picks(stripetest.Good)
				had := len(c.billed())
				c.itIs(theFirst(13, 0))
				c.takesOver()
				c.is("design E30 in the new month Stripe has", c.saidThere(), one.then)
				c.agrees("design E30 in the new month", ada)
				if more := c.billed()[had:]; one.sum == 0 && len(more) > 0 || one.sum > 0 && !slices.Equal(more, []int64{one.sum}) {
					t.Errorf("PAY-AC14 for the new month paid is %v, want %d", more, one.sum)
				}
				c.nobodyIsTold("PAY-AC14 it was noted in time")
			})
		}
	}
}

// TestConfirmedInTheLastMinutes: it is there, and what was to stop stops with the month.
func TestConfirmedInTheLastMinutes(t *testing.T) { // PAY-AC13, design E30, E33
	t.Parallel()
	c := aPayerWithMail(t, theLastEvening(), "small", "mail")
	c.sellsHuge()
	c.notes("small")
	c.picks(stripetest.Asks)
	ada := c.owner()
	o := c.offers(ada, "huge")
	page := ada.post(o.path, o.form).to
	c.itIs(at(2027, 3, 31, 23, 55))
	c.must(c.stripe.Pays(page, ""))
	c.takesOver()
	c.is("design E33 Stripe has", c.saidThere(), "Email, Huge; then Huge")
	c.agrees("design E33", ada)
	c.picks(stripetest.Good)
	c.itIs(theFirst(13, 0))
	c.takesOver()
	c.is("design E30 in the new month Stripe has", c.saidThere(), "Huge")
	c.agrees("design E30 in the new month", ada)
	c.nobodyIsTold("PAY-AC14 it was noted in time")
}

// TestThePageSaysUntilWhenItCanBeConfirmed: 23 hours, and never beyond the month.
func TestThePageSaysUntilWhenItCanBeConfirmed(t *testing.T) { // PAY-AC13, PAY-R9, design E33
	t.Parallel()
	for name, one := range map[string]struct {
		asked time.Time
		says  []string
	}{
		"in the middle of a month": {midMarch(), []string{"March 17", "21:00 UTC"}},
		"on the last evening":      {theLastEvening(), []string{"April 1", "00:00 UTC"}},
		"a day before its end":     {at(2027, 3, 30, 22, 30), []string{"March 31", "21:30 UTC"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c := aPayer(t, one.asked, "small")
			c.sellsHuge()
			c.picks(stripetest.Asks)
			ada := c.owner()
			o := c.offers(ada, "huge")
			ada.post(o.path, o.form)
			for _, path := range []string{"/plan", c.payFor("huge")} {
				mainOf(plainly(ada.at(path))).saysAll(t, "design E33 "+path, one.says...)
			}
		})
	}
}

// ---- the first hours ----

// TestNothingElseIsChosenInTheFirstHours of a month for which something was noted: Stripe still has
// the month before, so a sum would be of what isn't there any more. The page says when it can be.
// Whoever has nothing any more can buy: TestWhoeverGaveThePlanUpBuysFromMidnightOn.
func TestNothingElseIsChosenInTheFirstHours(t *testing.T) { // PAY-AC14, PAY-R9, design E22
	t.Parallel()
	for what, one := range map[string]struct {
		paid, notes []string
		now         string // what it is on from midnight on
	}{
		"a smaller plan":          {[]string{"big"}, []string{"small"}, "small"},
		"the plan, and an extra":  {[]string{"big", "mail"}, []string{"mail"}, "start"},
		"an extra that was to go": {[]string{"big", "mail"}, []string{"big"}, "big"},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			c := aPayer(t, theLastEvening(), one.paid...)
			c.sellsHuge()
			c.notes(one.notes...)
			// Pages that were opened before midnight, and are sent within their hour.
			c.itIs(at(2027, 3, 31, 23, 50))
			ada := c.owner()
			more := c.offers(ada, "huge")
			down, form := c.downOn(ada, c.opensPay(ada, "small"))
			keep := url.Values(nil)
			if a := plainly(ada.at("/plan")); a.buttonOf(keepMine) != nil {
				_, keep = ada.fills(a, keepMine, nil)
			}
			c.itIs(theFirst(0, 10))
			was, writes, paid := c.saidThere(), c.writes(), c.billed()
			for path, form := range map[string]url.Values{more.path: more.form, down: form} {
				a := plainly(ada.lands(c.notToStripe("design E22 sent after midnight", ada.post(path, form))))
				a.claims(t, "design E22 sent after midnight")
				if path != down || one.now != "small" { // that one has begun
					a.saysAll(t, "design E22 sent after midnight, "+path, justBeginning)
				}
			}
			if keep != nil {
				a := ada.lands(c.notToStripe("PAY-AC14 kept after midnight", ada.post(ada.root+"/admin"+keepAt, keep)))
				a.saysAll(t, "PAY-AC14 kept after midnight", hasBegun)
			}
			for _, now := range []time.Time{theFirst(0, 10), theFirst(5, 0), theFirst(9, 59)} {
				c.itIs(now)
				ada = c.owner()
				for _, short := range []string{"start", "small", "big", "huge"} {
					if short == one.now {
						continue
					}
					a := c.opensPay(ada, short)
					mainOf(a).saysAll(t, "design E22 "+now.Format("15:04")+", "+short, justBeginning)
					mainOf(a).saysNone(t, "design E22 "+now.Format("15:04")+", "+short, "for the days left", "Try again in a few minutes")
					for _, one := range buttonsOf(a) {
						if strings.HasPrefix(one, upgradeFor) || strings.HasPrefix(one, goDown) || one == goOn {
							t.Errorf("design E22 %s the page of %s has %q", now.Format("15:04"), short, one)
						}
					}
				}
				c.takesOver()
			}
			c.is("design E22 Stripe has", c.saidThere(), was)
			if n := c.writes() - writes; n != 0 || !slices.Equal(c.billed(), paid) {
				t.Errorf("design E22 something was asked to change at Stripe %d times, and paid is %v, was %v", n, c.billed(), paid)
			}
			c.itIs(theFirst(11, 5))
			c.takesOver()
			ada = c.owner()
			a := c.opensPay(ada, "huge")
			mainOf(a).saysNone(t, "design E22 after eleven", justBeginning)
			if !slices.ContainsFunc(buttonsOf(a), func(one string) bool { return strings.HasPrefix(one, upgradeFor) || one == goOn }) {
				t.Errorf("design E22 after eleven it can't be chosen: %q, %.500s", buttonsOf(a), mainOf(a).words)
			}
		})
	}
}

// ---- too late ----

// aMiss is a choice that could not be noted at Stripe before the month turned there.
type aMiss struct {
	paid       []string
	does       func(c *counter, v *visitor) (mended func())
	has        string // what Stripe has once it is noted
	april, may int64  // what these months cost
	then       string // what it has in May
	owners     []string
	runner     string
}

func choicesThatMiss() map[string]aMiss {
	down := func(short string) func(c *counter, v *visitor) func() {
		return func(c *counter, v *visitor) func() {
			path, form := c.downOn(v, c.opensPay(v, short))
			mended := c.stripe.Breaks("POST *", stripetest.Away)
			v.lands(v.post(path, form))
			return mended
		}
	}
	was := []string{"Acme zz-acme was to", "April 1.", tooLate + ", so April was charged as before.", "May 1", "Write to " + contact + " and we will put this right."}
	return map[string]aMiss{
		"a smaller plan": {[]string{"big"}, down("small"), "Big; then Small", 3300, 1100, "Small",
			[]string{"Acme zz-acme was to go down to Small on April 1. " + tooLate + ", so April was charged as before. It goes down on May 1 now. Write to " + contact + " and we will put this right."}, "Small"},
		"the first plan":         {[]string{"big"}, down("start"), "Big; then nothing", 3300, 0, "", was, ""},
		"the plan, not an extra": {[]string{"big", "mail"}, down("start"), "Big, Email; then Email", 4000, 700, "Email", was, ""},
	}
}

// comesTooLate does it on the last evening, with Stripe back at noon of the 1st.
func (one aMiss) comesTooLate(t *testing.T) (c *counter, ada *visitor) {
	t.Helper()
	c = aPayerWithMail(t, theLastEvening(), one.paid...)
	ada = c.owner()
	mended := one.does(c, ada)
	for _, now := range []time.Time{theFirst(0, 1), theFirst(9, 0), theFirst(12, 0)} {
		c.itIs(now)
		c.behind.LookAtStripe(t.Context())
	}
	mended()
	c.itIs(theFirst(13, 0))
	return c, c.owner()
}

// TestAChoiceThatComesTooLateIsNotedForTheNext1st: Stripe could not be reached until its month had
// turned. The month is paid as before, the same is noted a month later, whoever runs the service
// and each owner are told once, and nothing is paid back by itself.
func TestAChoiceThatComesTooLateIsNotedForTheNext1st(t *testing.T) { // PAY-AC14, PAY-R8, PAY-R16, design E7, E22
	t.Parallel()
	for what, one := range choicesThatMiss() {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			c, ada := one.comesTooLate(t)
			c.takesOver()
			c.settled()
			c.is("PAY-AC14 with Stripe back it has", c.saidThere(), one.has)
			c.agrees("PAY-AC14 with Stripe back", ada)
			if all := c.billed(); all[len(all)-1] != one.april {
				t.Errorf("PAY-AC14 for April paid is %v, want %d", all, one.april)
			}
			c.isToldOnce("PAY-AC14", one.runner, one.april, one.owners...)

			// Nobody is told again: not by later looks, nor after a stop, nor in the month in which it begins.
			paid := c.paidAll()
			c.startsAgain(c.asBefore)
			for range 3 {
				c.passes(24 * time.Hour)
				c.takesOver()
				c.behind.Round(t.Context())
				c.settled()
			}
			c.is("PAY-AC14 three days later it has", c.saidThere(), one.has)
			c.is("PAY-AC14 paid is", c.paidAll(), paid)
			c.nothingIsPaidBack()
			had := len(c.billed())
			c.itIs(at(2027, 5, 1, 13, 0))
			c.takesOver()
			c.is("PAY-AC14 in May it has", c.saidThere(), one.then)
			c.agrees("PAY-AC14 in May", c.owner())
			if more := c.billed()[had:]; one.may == 0 && len(more) > 0 || one.may > 0 && !slices.Equal(more, []int64{one.may}) {
				t.Errorf("PAY-AC14 for May paid is %v, want %d", more, one.may)
			}
			c.behind.Round(t.Context())
			c.settled()
			c.isToldOnce("PAY-AC14 in May", one.runner, one.april, one.owners...)
		})
	}
}

// TestWhatIsNotedComesOverABiggerPlan that was chosen on the last evening, after which Stripe can't be reached until noon
// of the 1st: it stayed noted there. Where the bank refused the bigger one, or waits for it, nothing is lost. Where it was
// paid, it ended with the month, nothing more is charged for it, and each owner is told once.
func TestWhatIsNotedComesOverABiggerPlan(t *testing.T) { // PAY-AC13, PAY-AC14, PAY-R8, PAY-R16, design E7, E22, E30, E33, Q7
	t.Parallel()
	const everything = "* *"
	for what, one := range map[string]struct {
		paid, notes []string
		card        stripetest.Card
		away        string // what can't be reached, from when the bigger one is chosen where it isn't everything
		has, plan   string // what Stripe has from the 1st on, and the plan of it
		april       int64
	}{
		"a smaller plan, and the bank refused": {[]string{"big"}, []string{"small"}, stripetest.Refused, everything, "Small", "Small", 1100},
		"an extra stops, and the bank refused": {[]string{"small", "mail"}, []string{"small"}, stripetest.Refused, everything, "Small", "Small", 1100},
		"the end, and the bank waits":          {[]string{"small"}, []string{}, stripetest.Asks, everything, "", "Start", 0},
		"an extra stops, and it is paid":       {[]string{"small", "mail"}, []string{"small"}, stripetest.Good, "POST /v1/subscription_schedules/*", "Small", "Small", 1100},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			c := aPayerWithMail(t, theLastEvening(), one.paid...)
			c.sellsHuge()
			c.notes(one.notes...)
			if one.card != stripetest.Good {
				c.picks(one.card)
			}
			ada := c.owner()
			o := c.offers(ada, "huge")
			mended := func() {}
			if one.away != everything {
				mended = c.stripe.Breaks(one.away, stripetest.Away)
			}
			switch a := ada.post(o.path, o.form); one.card {
			case stripetest.Asks:
				if !strings.HasPrefix(a.to, theBanksPage) {
					t.Fatalf("design E33 it leads to %q", a.to)
				}
			case stripetest.Refused:
				mainOf(plainly(must(t, ada.lands(a), http.StatusOK))).saysAll(t, "design E8", bankSaidNo)
			default:
				ada.lands(a).saysNone(t, "design E7 it is paid", couldNotBe)
			}
			c.picksUnseen(stripetest.Good) // so that the month is paid
			had := len(c.billed())
			if one.away == everything {
				mended = c.stripe.Breaks(one.away, stripetest.Away)
			}
			if one.away == everything { // once here: after a refusal nothing waits, and nobody has to ask before there is news
				r, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "https://stripe.invalid/v1/products", nil)
				c.must(err)
				if a, err := c.stripe.Transport().RoundTrip(r); err == nil {
					c.must(a.Body.Close())
					if a.StatusCode < http.StatusInternalServerError {
						t.Fatalf("Stripe answers %d, so it is not away", a.StatusCode)
					}
				}
			}
			for _, now := range []time.Time{theFirst(0, 1), theFirst(9, 0), theFirst(12, 0)} {
				c.itIs(now)
				c.behind.LookAtStripe(t.Context())
				if one.card != stripetest.Good { // what was noted begins here by the copy alone
					at := "design E22 at " + now.Format("15:04")
					page := mainOf(plainly(c.owner().at("/plan")))
					page.saysAll(t, at, "is on the "+one.plan+" plan")
					page.saysNone(t, at, couldNotBe, beingAsked, bankSaidNo)
				}
			}
			mended()
			c.itIs(theFirst(13, 0))
			c.takesOver()
			c.settled()
			for _, when := range []string{"with Stripe back", "a day later"} {
				c.is("PAY-AC14 "+when+" it has", c.saidThere(), one.has)
				c.agrees("PAY-AC14 "+when, c.owner()).saysNone(t, "PAY-AC14 "+when, beingAsked)
				want := []int64{one.april}
				if one.april == 0 {
					want = nil
				}
				if got := c.billed()[had:]; !slices.Equal(got, want) || len(c.owed()) > 0 {
					t.Errorf("PAY-R8 %s for April paid is %v, and open are %v, want %v and none", when, got, c.owed(), want)
				}
				c.nothingIsPaidBack()
				if one.card == stripetest.Good {
					c.ownersKnow("PAY-AC14 "+when, one.plan)
				} else {
					c.nobodyIsTold("PAY-AC14 " + when + " it was there in time")
				}
				c.startsAgain(c.asBefore)
				c.passes(24 * time.Hour)
				c.takesOver()
				c.behind.Round(t.Context())
				c.settled()
			}
		})
	}
}

// TestWhatIsNotedLateCanBeTakenBack as anything that is noted, and it is out of the way then.
func TestWhatIsNotedLateCanBeTakenBack(t *testing.T) { // PAY-AC14, design E9, E30
	t.Parallel()
	for what, does := range map[string]struct {
		do   func(c *counter, v *visitor)
		want string
	}{
		"kept":               {func(c *counter, v *visitor) { c.keeps(v) }, "Big"},
		"another one chosen": {func(c *counter, v *visitor) { c.goesDown(v, "start") }, "Big; then nothing"},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			c, ada := choicesThatMiss()["a smaller plan"].comesTooLate(t)
			c.takesOver()
			does.do(c, ada)
			for range 2 {
				c.passes(24 * time.Hour)
				c.takesOver()
				c.behind.Round(t.Context())
			}
			c.is("PAY-AC14 "+what+" Stripe has", c.saidThere(), does.want)
			c.agrees("PAY-AC14 "+what, c.owner())
		})
	}
}

// TestTwoMonthsTurnBeforeItIsNoted: the service itself was stopped for long. It is noted for the 1st
// that comes, and told once.
func TestTwoMonthsTurnBeforeItIsNoted(t *testing.T) { // PAY-AC14, PAY-AC32
	t.Parallel()
	c := aPayerWithMail(t, theLastEvening(), "big")
	ada := c.owner()
	path, form := c.downOn(ada, c.opensPay(ada, "small"))
	mended := c.stripe.Breaks("POST *", stripetest.Away)
	ada.lands(ada.post(path, form))
	c.itIs(at(2027, 5, 3, 12, 0))
	c.startsAgain(c.asBefore)
	mended()
	c.takesOver()
	c.settled()
	c.is("PAY-AC14 Stripe has", c.saidThere(), "Big; then Small")
	c.agrees("PAY-AC14", c.owner())
	c.isToldOnce("PAY-AC14", "Small", 3300, tooLate)
	c.startsAgain(c.asBefore)
	c.takesOver()
	c.settled()
	c.isToldOnce("PAY-AC14 after a stop", "Small", 3300, tooLate)
}

// TestWhatWasNotedHasBegunAllTheSame: the owner kept the plan, or chose a smaller one in the place of
// the end, and Stripe could not be reached until what was noted before had begun there. The plan stays
// as Stripe has it, nothing is charged for another one, and the owners are told once.
func TestWhatWasNotedHasBegunAllTheSame(t *testing.T) { // PAY-AC14, PAY-R8, PAY-R16, design E7, E22, E30
	t.Parallel()
	keep := func(_ *counter, v *visitor) (string, url.Values) {
		return v.fills(plainly(v.at("/plan")), keepMine, nil)
	}
	for what, one := range map[string]struct {
		paid, notes []string
		chooses     func(c *counter, v *visitor) (string, url.Values)
		has, plan   string // what Stripe has then, and the plan of it
	}{
		"the plan is kept":                      {[]string{"big"}, []string{"small"}, keep, "Small", "Small"},
		"kept, with an extra that goes on":      {[]string{"big", "mail"}, []string{"small", "mail"}, keep, "Email, Small", "Small"},
		"kept, where it was to end":             {[]string{"big"}, []string{}, keep, "", "Start"},
		"a smaller plan in the place of an end": {[]string{"big"}, []string{}, func(c *counter, v *visitor) (string, url.Values) { return c.downOn(v, c.opensPay(v, "small")) }, "", "Start"},
	} {
		for how, reached := range map[string]bool{"Stripe is away": false, "Stripe did it": true} {
			t.Run(what+", "+how, func(t *testing.T) {
				t.Parallel()
				c := aPayerWithMail(t, theLastEvening(), one.paid...)
				c.notes(one.notes...)
				ada := c.owner()
				path, form := one.chooses(c, ada)
				mended := func() {}
				if !reached {
					mended = c.stripe.Breaks("POST *", stripetest.Away)
				}
				ada.lands(ada.post(path, form))
				c.startsAgain(c.asBefore)
				for _, now := range []time.Time{theFirst(0, 1), theFirst(12, 0)} {
					c.itIs(now)
					c.behind.LookAtStripe(t.Context())
				}
				mended()
				c.itIs(theFirst(13, 0))
				c.takesOver()
				c.settled()
				if reached {
					if got := c.saidThere(); got == one.has {
						t.Fatalf("PAY-AC14 Stripe has %q, so this tests nothing", got)
					}
					c.nobodyIsTold("PAY-AC14 it was there in time")
					return
				}
				paid := c.paidAll()
				c.is("PAY-AC14 with Stripe back it has", c.saidThere(), one.has)
				c.agrees("PAY-AC14 with Stripe back", c.owner())
				c.ownersKnow("PAY-AC14", one.plan)
				c.startsAgain(c.asBefore)
				for range 2 {
					c.passes(24 * time.Hour)
					c.takesOver()
					c.behind.Round(t.Context())
					c.settled()
				}
				c.is("PAY-AC14 two days later it has", c.saidThere(), one.has)
				c.is("PAY-AC14 paid is", c.paidAll(), paid)
				c.nothingIsPaidBack()
				c.ownersKnow("PAY-AC14 two days later", one.plan)
				mainOf(plainly(c.owner().at("/plan"))).saysNone(t, "PAY-AC14 two days later", beingAsked)
			})
		}
	}
}

// ownersKnow fails unless each owner has one email that says which plan holds now, why, and where
// another one can be chosen, and nobody who is no owner has it.
func (c *counter) ownersKnow(what, plan string) {
	c.t.Helper()
	for who, want := range map[string]int{c.ada.Username: 1, c.mia.Username: 1, c.jon.Username: 0} {
		all := lettersTo(c.letters, who)
		if len(all) != want {
			c.t.Fatalf("%s %s has %d emails, want %d", what, who, len(all), want)
		}
		for _, one := range all {
			e := one.Open(c.t)
			says := strings.Join(strings.Fields(strings.NewReplacer("\u2068", "", "\u2069", "").Replace(e.Text)), " ")
			for _, words := range []string{"Acme zz-acme", tooLate, "is on the " + plan + " plan now", "again", "/o/" + c.acme + "/admin/plan"} {
				if !strings.Contains(says, words) {
					c.t.Errorf("%s the email to %s doesn't say %q: %s", what, who, words, says)
				}
			}
		}
	}
}

// ---- the emails ----

// isToldOnce fails unless whoever runs the service was told once which organization it is, what
// was wanted and what was charged, and each owner once these words. Nobody else is told.
func (c *counter) isToldOnce(what, wanted string, charged int64, owners ...string) {
	c.t.Helper()
	for who, want := range map[string]int{contact: 1, c.ada.Username: 1, c.mia.Username: 1, c.jon.Username: 0} {
		if all := lettersTo(c.letters, who); len(all) != want { // all that goes out has gone, once it has settled
			c.t.Fatalf("%s %s has %d emails, want %d", what, who, len(all), want)
		}
	}
	plain := func(who string) string {
		e := lettersTo(c.letters, who)[0].Open(c.t)
		return strings.Join(strings.Fields(strings.NewReplacer("\u2068", "", "\u2069", "").Replace(e.Text)), " ")
	}
	says := plain(contact)
	if !strings.Contains(says, c.acme) && !strings.Contains(says, "Acme zz-acme") {
		c.t.Errorf("%s whoever runs the service isn't told which organization it is: %s", what, says)
	}
	if sum := fmt.Sprintf("%d.%02d", charged/100, charged%100); !strings.Contains(strings.ReplaceAll(says, ",", ""), sum) || !strings.Contains(says, wanted) {
		c.t.Errorf("%s whoever runs the service isn't told that %q was wanted, and %s charged: %s", what, wanted, sum, says)
	}
	for _, who := range []string{c.ada.Username, c.mia.Username} {
		rest := plain(who)
		for _, words := range owners {
			_, after, is := strings.Cut(rest, words)
			if !is {
				c.t.Errorf("%s the email to %s doesn't say %q after what comes before it: %s", what, who, words, plain(who))
				break
			}
			rest = after
		}
	}
}

// nobodyIsTold fails where somebody was.
func (c *counter) nobodyIsTold(what string) {
	c.t.Helper()
	c.behind.Round(c.t.Context())
	c.settled()
	for _, who := range []string{contact, c.ada.Username, c.mia.Username, c.jon.Username} {
		for _, one := range lettersTo(c.letters, who) {
			c.t.Errorf("%s, and %s has an email: %q", what, who, one.Open(c.t).Subject)
		}
	}
}

func (c *counter) nothingIsPaidBack() {
	c.t.Helper()
	rows, _ := c.inStripe("GET", "charges", "limit", "100")["data"].([]any)
	for _, one := range rows {
		if back := one.(map[string]any)["amount_refunded"]; back != 0.0 {
			c.t.Errorf("PAY-AC14 %v was paid back", back)
		}
	}
}

// ---- a stop ----

// overTheTurn is a change that is chosen on the last evening, in a program that is killed at each
// of its steps and started again when the month has turned at Stripe too.
type overTheTurn struct {
	paid, notes []string // nil for nothing noted
	card        stripetest.Card
	do          func(c *counter, v *visitor)
	was         string // what there is from then on where nothing was chosen
	want        string // and with what was chosen
}

// The program is killed at each step, of all kinds of a change. Of what was written down nothing is
// lost: it holds with the month, or it is noted for the next one, and then those who have to know
// are told once.

func moreOverTheTurn(notes []string, card stripetest.Card, want string) overTheTurn {
	paid := []string{"small"}
	if notes != nil {
		paid = append(paid, "mail")
	}
	return overTheTurn{paid, notes, card, func(c *counter, v *visitor) { c.sends(v, "huge") }, "Small", want}
}

func TestKilledAtEachStepOfMoreWhileTheMonthTurns(t *testing.T) { // PAY-AC32, PAY-AC13, design E22, E34
	t.Parallel()
	killedOverTheTurn(t, moreOverTheTurn(nil, stripetest.Good, "Huge"))
}

func TestKilledAtEachStepOfMoreAndAStopWhileTheMonthTurns(t *testing.T) { // PAY-AC32, PAY-AC13, design E22, E30, E34
	t.Parallel()
	killedOverTheTurn(t, moreOverTheTurn([]string{"small"}, stripetest.Good, "Huge"))
}

func TestKilledAtEachStepOfARefusalWhileTheMonthTurns(t *testing.T) { // PAY-AC32, PAY-AC13, design E8, E22, E30, E34
	t.Parallel()
	killedOverTheTurn(t, moreOverTheTurn([]string{"small"}, stripetest.Refused, "Small"))
}

func TestKilledAtEachStepWhileTheBankAndTheMonthTurn(t *testing.T) { // PAY-AC32, PAY-AC13, design E22, E30, E33, E34
	t.Parallel()
	killedOverTheTurn(t, moreOverTheTurn([]string{"small"}, stripetest.Asks, "Small"))
}

func TestKilledAtEachStepOfLessWhileTheMonthTurns(t *testing.T) { // PAY-AC32, PAY-AC14, design E22, E30, E34
	t.Parallel()
	killedOverTheTurn(t, overTheTurn{[]string{"big", "mail"}, []string{"small", "mail"}, stripetest.Good, func(c *counter, v *visitor) { c.sendsDown(v, "start") }, "Email, Small", "Email"})
}

func TestKilledAtEachStepOfLessForAnEndWhileTheMonthTurns(t *testing.T) { // PAY-AC32, PAY-AC14, design E22, E30, E34
	t.Parallel()
	killedOverTheTurn(t, overTheTurn{[]string{"big"}, []string{}, stripetest.Good, func(c *counter, v *visitor) { c.sendsDown(v, "small") }, "", "Small"})
}

func TestKilledAtEachStepOfKeepingWhileTheMonthTurns(t *testing.T) { // PAY-AC32, PAY-AC14, design E22, E30, E34
	t.Parallel()
	killedOverTheTurn(t, overTheTurn{[]string{"big", "mail"}, []string{"small"}, stripetest.Good, func(c *counter, v *visitor) {
		v.post(v.fills(plainly(v.at("/plan")), keepMine, nil))
	}, "Small", "Big"})
}

func killedOverTheTurn(t *testing.T, one overTheTurn) {
	t.Helper()
	killedAtEach(t, func(t *testing.T) *counter {
		c := aPayerWithMail(t, theLastEvening(), one.paid...)
		c.sellsHuge()
		if one.card != stripetest.Good {
			c.picks(one.card)
		}
		if one.notes != nil {
			c.notes(one.notes...)
		}
		return c
	}, func(c *counter) { one.do(c, c.owner()) }, func(c *counter) {
		left, err := c.main.PaidChange(c.acme)
		c.must(err)
		lapses := c.saidThere() == "Email, Huge; then Small" // it was bought, and what was noted before is still there
		if one.card != stripetest.Good {
			c.picksUnseen(stripetest.Good) // so that the month is paid
		}
		c.itIs(theFirst(13, 0))
		c.takesOver()
		c.passes(time.Hour)
		c.behind.Round(c.t.Context())
		c.settled()
		got := c.saidThere()
		now, then, isNoted := strings.Cut(got, "; then ")
		if !isNoted {
			then = now
		}
		then = strings.TrimPrefix(then, "nothing")
		// What was paid is there, whatever else came of it.
		bought := one.want == "Huge" && strings.Contains(now, "Huge")
		want := one.was
		if bought || left.Key != "" && one.want != "Huge" {
			want = one.want
		}
		// What was noted before has begun, and what was chosen in its place would be more.
		begun := (one.want == "Big" || one.was == "") && now == one.was
		if then != want && !begun && !(left.Key == "" && then == one.want) {
			c.t.Errorf("PAY-AC32 after the next start Stripe has %q, want %q from the 1st or the next one on", got, want)
		}
		if owed := c.owed(); len(owed) > 0 {
			c.t.Errorf("PAY-AC32 %v is owed", owed)
		}
		c.agrees("PAY-AC32 after the next start", c.owner())
		plainly(mainOf(c.owner().at("/plan"))).saysNone(c.t, "PAY-AC32 after the next start", beingAsked)
		n := 3 // the days of February, March, and April
		if now == "" {
			n--
		}
		if lapses || strings.Contains(now, "Huge") {
			n++
		}
		if all := c.billed(); len(all) != n {
			c.t.Errorf("PAY-AC32 Stripe has %q, and %d invoices are paid, want %d: %v", got, len(all), n, all)
		}
		c.nothingIsPaidBack()
		switch {
		case lapses:
			c.takesOver()
			c.settled()
			c.ownersKnow("PAY-AC32 it was bought", "Small")
		case begun && left.Key != "":
			c.takesOver()
			c.settled()
			c.ownersKnow("PAY-AC32", map[string]string{"Small": "Small", "": "Start"}[now])
		case isNoted: // and after one more stop: TestAChoiceThatComesTooLateIsNotedForTheNext1st
			c.takesOver()
			c.settled()
			c.isToldOnce("PAY-AC32", "", c.billed()[n-1], tooLate)
		default:
			c.nobodyIsTold("PAY-AC32 nothing came too late")
		}
	})
}
