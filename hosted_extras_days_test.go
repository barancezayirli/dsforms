package main

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// An extra, and time that passes over a step of it (T25 of phase 3): Stripe is away, the service
// begins anew, no news comes, and the month turns meanwhile. To stop one and to keep one name no
// sum, so they are written down before Stripe is asked, and done as soon as it can be. The driver
// is in hosted_extras_test.go and hosted_change_turn_test.go, and the days that go by in
// hosted_days_go_by_test.go.

// aPayerWithRoom is aPayerWithMail, with a second extra on sale.
func aPayerWithRoom(t *testing.T, day time.Time, shorts ...string) *counter {
	t.Helper()
	letters := postbox.Open(t)
	c := aCounter(t, time.Date(day.Year(), day.Month()-1, 20, 12, 0, 0, 0, time.UTC), func(d *hostedDeps) { d.sendsTo(letters) })
	c.letters = letters
	c.sellsRoom()
	c.paysFor(stripetest.Good, shorts...)
	c.becomes(c.mia, c.acme, roles.Owner)
	c.joinsAs(c.jon, c.acme, c.ada, roles.Admin)
	c.itIs(day)
	c.takesOver()
	return c
}

// toStopIt and toKeepIt are what the buttons beside email send.
func (c *counter) toStopIt(v *visitor, short string) answer {
	return v.lands(v.post(v.root+"/admin"+c.extraAt(short)+"/stop", nil))
}

func (c *counter) toKeepIt(v *visitor, short string) answer {
	return v.lands(v.post(v.root+"/admin"+c.extraAt(short)+"/keep", nil))
}

// looks is one look at that time, while Stripe is away: what waits for it goes on in the background.
func (c *counter) looks(at time.Time) {
	c.t.Helper()
	c.itIs(at)
	c.behind.LookAtStripe(c.t.Context())
}

// looksAgain is Stripe back, with no news of what happened: the next look, and nobody pressing.
func (c *counter) looksAgain(at time.Time) {
	c.t.Helper()
	c.looks(at)
	c.settled()
}

// TestAnExtraEndsOnItsDayWhateverComesBetween: at midnight, with what is known here alone. It is
// charged no more, the plan beside it once, and nobody is told that something came too late.
func TestAnExtraEndsOnItsDayWhateverComesBetween(t *testing.T) { // PAY-AC16, PAY-AC30, PAY-R8, design E9, E22
	t.Parallel()
	for what, one := range map[string]struct {
		paid     []string
		had, has string
		april    []int64
	}{
		"beside a plan": {[]string{"small", "mail"}, mailOnMid, onSmall, []int64{1100}},
		"alone":         {[]string{"mail"}, mailOnMain, onStart, nil},
	} {
		for name, how := range aroundIt {
			t.Run(what+", "+name, func(t *testing.T) {
				t.Parallel()
				c := aPayerWithMail(t, midMarch(), one.paid...)
				c.stops(c.owner(), "Email")
				had := len(c.billed())
				c.itIs(at(2027, 3, 30, 18, 0))
				c.goesBy(how, at(2027, 4, 2, 18, 0), func(now time.Time) {
					when, has := "on "+now.Format("January 2 15:04"), one.has
					row := plainly(mainOf(c.owner().at("/plan"))).rowOf(t, "Email")
					if now.Month() == time.March {
						has = one.had
						row.saysAll(t, "plan.extra.ending "+when, "until March 31")
					} else {
						row.saysNone(t, "PAY-AC16 "+when, "until ")
						if row.buttonOf(keepsIt) != nil || row.buttonOf(stopsIt) != nil {
							t.Errorf("PAY-AC16 %s it is over, and can be stopped or kept: %q", when, buttonsOf(row))
						}
					}
					c.is("PAY-R8 "+when+" it has", c.has(c.acme), has)
				})
				c.allAgrees("PAY-AC16 after it", c.owner())
				if more := c.billed()[had:]; !slices.Equal(more, one.april) {
					t.Errorf("PAY-R8 for April paid is %v, want %v", more, one.april)
				}
				c.nobodyIsTold("PAY-AC16 it ended on its day")
			})
		}
	}
}

// TestAnExtraThatIsPressedWhileStripeIsAwayIsDoneLater: nobody has to press it again, also where
// the service was stopped, or where Stripe did it and its answer and its news are lost. Until then
// the page says that it is being confirmed.
func TestAnExtraThatIsPressedWhileStripeIsAwayIsDoneLater(t *testing.T) { // PAY-AC16, PAY-AC32, PAY-R16, design E2, E3, E7
	t.Parallel()
	for name, one := range map[string]struct {
		press func(*counter, *visitor, string) answer
		notes []string
		want  string
	}{
		"stopped": {(*counter).toStopIt, nil, "Email, Small; then Small"},
		"kept":    {(*counter).toKeepIt, []string{"small"}, "Email, Small"},
	} {
		for how, breaks := range map[string]struct {
			what    string
			trouble stripetest.Trouble
		}{"Stripe is away": {"* *", stripetest.Away}, "the answer is lost": {"POST *", stripetest.Lost}} {
			for _, stops := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s, %s, the service stops %v", name, how, stops), func(t *testing.T) {
					t.Parallel()
					c := aPayerWithMail(t, midMarch(), "small", "mail")
					if one.notes != nil {
						c.notes(one.notes...)
					}
					ada, paid := c.owner(), c.paidAll()
					mended := c.stripe.Breaks(breaks.what, breaks.trouble)
					a := one.press(c, ada, "mail")
					a.claims(t, "PAY-R16")
					if breaks.trouble == stripetest.Away {
						plainly(ada.at("/plan")).saysAll(t, "design E2 Stripe can't be asked", beingAsked)
					}
					mended()
					if stops {
						c.startsAgain(c.asBefore)
					}
					c.looksAgain(c.now().Add(time.Minute))
					ada = c.owner()
					c.is("PAY-AC32 a minute later Stripe has", c.saidThere(), one.want)
					c.is("PAY-R8 paid is", c.paidAll(), paid)
					mainOf(c.allAgrees("PAY-AC16 a minute later", ada)).saysNone(t, "PAY-AC16 a minute later", beingAsked)
				})
			}
		}
	}
}

// TestTwoThingsAreChosenWhileStripeIsAway, by two owners or by one: both hold once Stripe is back,
// and of two that say the opposite the later one. None is lost because another was chosen after it.
func TestTwoThingsAreChosenWhileStripeIsAway(t *testing.T) { // PAY-AC16, PAY-AC32, PAY-R16, design E4, E7, E9, E30
	t.Parallel()
	for what, one := range map[string]struct {
		paid, notes []string // nil for nothing noted
		first, then func(c *counter, v *visitor)
		want        string
	}{
		"two extras are stopped": {[]string{"small", "room", "mail"}, nil,
			func(c *counter, v *visitor) { c.toStopIt(v, "room") }, func(c *counter, v *visitor) { c.toStopIt(v, "mail") }, "Email, Room, Small; then Small"},
		"both are, on the first plan": {[]string{"room", "mail"}, nil,
			func(c *counter, v *visitor) { c.toStopIt(v, "room") }, func(c *counter, v *visitor) { c.toStopIt(v, "mail") }, "Email, Room; then nothing"},
		"one is stopped, and another is kept": {[]string{"small", "room", "mail"}, []string{"small", "room"},
			func(c *counter, v *visitor) { c.toStopIt(v, "room") }, func(c *counter, v *visitor) { c.toKeepIt(v, "mail") }, "Email, Room, Small; then Email, Small"},
		"one is stopped, and the plan is kept": {[]string{"big", "mail"}, []string{"small", "mail"},
			func(c *counter, v *visitor) { c.toStopIt(v, "mail") }, func(_ *counter, v *visitor) { v.lands(v.post(v.root+"/admin"+keepAt, nil)) }, "Big, Email; then Big"},
		"the plan is kept, and one is stopped": {[]string{"big", "mail"}, []string{"small", "mail"},
			func(_ *counter, v *visitor) { v.lands(v.post(v.root+"/admin"+keepAt, nil)) }, func(c *counter, v *visitor) { c.toStopIt(v, "mail") }, "Big, Email; then Big"},
		"stopped, and kept after all": {[]string{"small", "mail"}, nil,
			func(c *counter, v *visitor) { c.toStopIt(v, "mail") }, func(c *counter, v *visitor) { c.toKeepIt(v, "mail") }, "Email, Small"},
		"kept, and stopped after all": {[]string{"small", "mail"}, []string{"small"},
			func(c *counter, v *visitor) { c.toKeepIt(v, "mail") }, func(c *counter, v *visitor) { c.toStopIt(v, "mail") }, "Email, Small; then Small"},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			c := aPayerWithRoom(t, midMarch(), one.paid...)
			if one.notes != nil {
				c.notes(one.notes...)
			}
			ada, mia := c.owner(), c.as(c.mia, c.acme)
			paid := c.paidAll()
			mended := c.stripe.Breaks("* *", stripetest.Away)
			one.first(c, ada)
			c.passes(time.Minute)
			one.then(c, mia)
			mended()
			c.looksAgain(c.now().Add(time.Minute))
			c.is("PAY-AC32 with Stripe back it has", c.saidThere(), one.want)
			c.is("PAY-R8 paid is", c.paidAll(), paid)
			mainOf(c.allAgrees("PAY-AC16 with Stripe back", c.owner())).saysNone(t, "PAY-AC16 with Stripe back", beingAsked)
		})
	}
}

// TestAnExtraThatIsStoppedTooLate: Stripe could not be reached until its month had turned. It
// stops with the next month, which its row names, whoever runs the service and each owner are told
// once, and nothing is paid back by itself. As with a smaller plan (T24, C1).
func TestAnExtraThatIsStoppedTooLate(t *testing.T) { // PAY-AC16, PAY-R8, PAY-R16, design E7, E22, E34
	t.Parallel()
	for what, one := range map[string]struct {
		paid, notes []string // nil for nothing noted
		has         string
		april       int64
		may         []int64
	}{
		"beside a plan":              {[]string{"small", "mail"}, nil, "Email, Small; then Small", 1800, []int64{1100}},
		"alone, on the first plan":   {[]string{"mail"}, nil, "Email; then nothing", 700, nil},
		"with a smaller plan noted":  {[]string{"big", "mail"}, []string{"small", "mail"}, "Email, Small; then Small", 1800, []int64{1100}},
		"with the first plan noted":  {[]string{"big", "mail"}, []string{"mail"}, "Email; then nothing", 700, nil},
		"beside one that stops then": {[]string{"small", "room", "mail"}, []string{"small", "mail"}, "Email, Small; then Small", 1800, []int64{1100}},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			c := aPayerWithRoom(t, at(2027, 3, 30, 12, 0), one.paid...)
			if one.notes != nil {
				c.notes(one.notes...)
			}
			c.itIs(theLastEvening())
			ada := c.owner()
			mended := c.stripe.Breaks("* *", stripetest.Away)
			c.toStopIt(ada, "mail")
			plainly(ada.at("/plan")).saysAll(t, "design E2 Stripe can't be asked", beingAsked)
			for _, now := range []time.Time{theFirst(0, 1), theFirst(9, 0)} {
				c.looks(now)
			}
			c.itIs(theFirst(13, 0))
			mended()
			c.looksAgain(theFirst(13, 1))
			c.takesOver()
			c.settled()
			ada = c.owner()
			c.is("PAY-AC16 with Stripe back it has", c.saidThere(), one.has)
			c.allAgrees("PAY-AC16 with Stripe back", ada).rowOf(t, "Email").saysAll(t, "plan.extra.ending", "until April 30")
			words := []string{"Email was to stop for Acme zz-acme on April 1.", tooLate + ", so April was charged as before.", "It stops on May 1 now.", "Write to " + contact}
			c.isToldOnce("PAY-R16", "Email", one.april, words...)
			c.nothingIsPaidBack()

			had := len(c.billed())
			c.startsAgain(c.asBefore)
			c.itIs(at(2027, 5, 1, 13, 0))
			c.takesOver()
			c.behind.Round(t.Context())
			c.settled()
			c.allAgrees("PAY-AC16 in May", c.owner())
			if more := c.billed()[had:]; !slices.Equal(more, one.may) {
				t.Errorf("PAY-R8 for May paid is %v, want %v", more, one.may)
			}
			c.isToldOnce("PAY-R16 in May", "Email", one.april, words...)
		})
	}
}

// TestAnExtraThatIsKeptInTimeWhileStripeIsAway over midnight: Stripe has the month still, so it
// goes on and is charged once. Where Stripe is back only when its month has turned, it is over:
// nothing is charged that they don't have, and each owner and whoever runs the service are told
// once, since the one who pressed it takes it as kept.
func TestAnExtraThatIsKeptInTimeWhileStripeIsAway(t *testing.T) { // PAY-AC16, PAY-R8, PAY-R16, design E7, E9, E22
	t.Parallel()
	for what, one := range map[string]struct {
		paid, notes []string
		back        time.Time
		there, has  string
		april       []int64
		told        int
	}{
		"back in the morning":            {[]string{"small", "mail"}, []string{"small"}, theFirst(8, 0), "Email, Small", mailOnMid, []int64{1800}, 0},
		"back in the morning, alone":     {[]string{"mail"}, []string{}, theFirst(8, 0), "Email", mailOnMain, []int64{700}, 0},
		"back when it is over":           {[]string{"small", "mail"}, []string{"small"}, theFirst(13, 0), "Small", onSmall, []int64{1100}, 1},
		"back when it is over, it alone": {[]string{"mail"}, []string{}, theFirst(13, 0), "", onStart, nil, 1},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			c := aPayerWithMail(t, midMarch(), one.paid...)
			c.notes(one.notes...)
			c.itIs(theLastEvening())
			ada, had := c.owner(), len(c.billed())
			mended := c.stripe.Breaks("* *", stripetest.Away)
			c.toKeepIt(ada, "mail")
			plainly(ada.at("/plan")).saysAll(t, "design E2 Stripe can't be asked", beingAsked)
			c.looks(theFirst(0, 1))
			c.startsAgain(c.asBefore) // which ends what was waited for
			mended()
			c.looksAgain(one.back)
			c.is("PAY-AC16 with Stripe back it has", c.saidThere(), one.there)
			c.is("PAY-AC16 with Stripe back they have", c.has(c.acme), one.has)
			c.looksAgain(theFirst(14, 0))
			for range 3 {
				c.behind.Round(t.Context())
				c.settled()
				c.startsAgain(c.asBefore)
				c.looksAgain(c.now().Add(24 * time.Hour))
			}
			c.is("PAY-AC16 three days later they have", c.has(c.acme), one.has)
			mainOf(c.allAgrees("PAY-AC16 three days later", c.owner())).saysNone(t, "PAY-R16 three days later", beingAsked)
			if more := c.billed()[had:]; !slices.Equal(more, one.april) {
				t.Errorf("PAY-R8 for April paid is %v, want %v", more, one.april)
			}
			for who, want := range map[string]int{contact: one.told, c.ada.Username: one.told, c.mia.Username: one.told, c.jon.Username: 0} {
				all := lettersTo(c.letters, who)
				if len(all) != want {
					t.Errorf("PAY-R16 %s has %d emails, want %d", who, len(all), want)
					continue
				}
				for _, one := range all {
					if says := one.Open(t).Text; !strings.Contains(says, "Acme zz-acme") || !strings.Contains(says, "Email") {
						t.Errorf("PAY-R16 the email to %s doesn't say which extra of whom it is: %s", who, says)
					}
				}
			}
		})
	}
}

// TestAnExtraIsStoppedInTheFirstHours of a month, before Stripe takes it: April isn't paid, and of
// the extra nothing of it is. So it ends at once, as a plan does that is cancelled then, and the
// question names no day until which it works.
func TestAnExtraIsStoppedInTheFirstHours(t *testing.T) { // PAY-AC16, PAY-R8, PAY-R9, design E22, plan.extra.stop
	t.Parallel()
	for what, one := range map[string]struct {
		paid  []string
		has   string
		april []int64
	}{
		"beside a plan": {[]string{"small", "mail"}, onSmall, []int64{1100}},
		"alone":         {[]string{"mail"}, onStart, nil},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			c := aPayerWithMail(t, theFirst(5, 0), one.paid...)
			ada, had := c.owner(), len(c.billed())
			a := mainOf(plainly(ada.press(plainly(ada.at("/plan")).rowOf(t, "Email"), stopsIt, nil)))
			if !regexp.MustCompile(`(?i)\b(at once|now|today)\b`).MatchString(a.words) {
				t.Errorf("PAY-R9 the question doesn't say that it ends at once: %.500s", a.words)
			}
			a.saysNone(t, "PAY-R9 the question", "until March 31", "until April 30", "which is paid")
			c.toStopIt(ada, "mail")
			c.is("PAY-R8 stopped, it has", c.has(c.acme), one.has)
			c.itIs(theFirst(13, 0))
			c.takesOver()
			c.is("PAY-R8 after Stripe's turn it has", c.has(c.acme), one.has)
			c.allAgrees("PAY-AC16 after Stripe's turn", c.owner())
			if more := c.billed()[had:]; !slices.Equal(more, one.april) {
				t.Errorf("PAY-R8 for April paid is %v, want %v", more, one.april)
			}
			c.nobodyIsTold("PAY-AC16 it was stopped in time")
		})
	}
}

// TestNoExtraIsAddedInTheFirstHours of a month for which something was noted: Stripe has the month
// before, so its sum would be of what isn't there any more. The page says when it can be.
func TestNoExtraIsAddedInTheFirstHours(t *testing.T) { // PAY-AC16, PAY-R9, design E22
	t.Parallel()
	for what, one := range map[string]struct{ paid, notes []string }{
		"the same one was stopped": {[]string{"small", "mail"}, []string{"small"}},
		"a smaller plan":           {[]string{"big"}, []string{"small"}},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			c := aPayer(t, theLastEvening(), one.paid...)
			c.notes(one.notes...)
			var old *namedSum
			c.itIs(at(2027, 3, 31, 23, 50))
			ada := c.owner()
			if len(one.paid) == 1 {
				o := c.offersExtra(ada, "mail")
				old = &o
			}
			c.itIs(theFirst(0, 10))
			was, paid := c.saidThere(), c.paidAll()
			if old != nil {
				plainly(ada.lands(c.notToStripe("design E22", ada.post(old.path, old.form)))).saysAll(t, "design E22 sent after midnight", justBeginning)
			}
			for _, now := range []time.Time{theFirst(0, 10), theFirst(9, 59)} {
				c.itIs(now)
				ada = c.owner()
				a := c.opensExtra(ada, "mail")
				mainOf(a).saysAll(t, "design E22 at "+now.Format("15:04"), justBeginning)
				for _, no := range buttonsOf(a) {
					if no == goOn || strings.HasPrefix(no, addFor) || no == keepsIt {
						t.Errorf("design E22 at %s it has %q", now.Format("15:04"), no)
					}
				}
			}
			c.is("design E22 Stripe has", c.saidThere(), was)
			c.is("design E22 paid is", c.paidAll(), paid)
			c.itIs(theFirst(11, 5))
			c.takesOver()
			ada = c.owner()
			c.adds(ada, "mail")
			c.is("PAY-AC16 after eleven it has", c.has(c.acme), mailOnMid)
			c.allAgrees("PAY-AC16 after eleven", ada)
		})
	}
}

// TestAnExtraIsPaidAndTheMonthTurnsBeforeItIsKnown: Stripe took the money on the last evening and
// is away until the next day. It is there then, it is paid for April once, and what was noted
// beside it isn't lost.
func TestAnExtraIsPaidAndTheMonthTurnsBeforeItIsKnown(t *testing.T) { // PAY-AC16, PAY-AC32, PAY-R7, design E2, E22, E30
	t.Parallel()
	for what, one := range map[string]struct {
		paid, notes []string
		has         string
		april       int64
	}{
		"nothing was noted":        {[]string{"small"}, nil, "Email, Small", 1100 + 700},
		"a smaller plan was noted": {[]string{"big"}, []string{"small"}, "Small", 1100}, // which stays so over the extra
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			c := aPayerWithMail(t, at(2027, 3, 30, 12, 0), one.paid...)
			if one.notes != nil {
				c.notes(one.notes...)
			}
			ada := c.owner()
			o := c.offersExtra(ada, "mail")
			had := len(c.billed())
			paid, letGo := c.stripe.Holds("POST /v1/subscriptions/*")
			got := make(chan answer, 1)
			go func() { got <- ada.post(o.path, o.form) }()
			c.awaitsIt("the extra to be paid", paid)
			mended := c.stripe.Breaks("* *", stripetest.Away)
			letGo()
			select {
			case a := <-got:
				plainly(ada.lands(c.notToStripe("design E2", a))).claims(t, "design E2")
			case <-time.After(20 * time.Second):
				t.Fatal("design E7 after 20 seconds it is not answered")
			}
			for _, now := range []time.Time{theFirst(0, 1), theFirst(9, 0)} {
				c.looks(now)
			}
			c.itIs(theFirst(13, 0))
			mended()
			c.looksAgain(theFirst(13, 1))
			c.is("PAY-AC32 with Stripe back it has", c.saidThere(), one.has)
			mainOf(c.allAgrees("PAY-R7 with Stripe back", c.owner())).saysNone(t, "PAY-R7 with Stripe back", beingAsked)
			more := c.billed()[had:]
			sum := int64(0)
			for _, n := range more {
				sum += n
			}
			if want := o.today + one.april; sum != want {
				t.Errorf("PAY-R8 for the last days and April paid is %v, want %d in all", more, want)
			}
			if one.notes != nil {
				c.settled()
				c.ownersRead("PAY-R16", "Email could not be kept", tooLate, "it stopped as was noted before", "nothing is charged for it", "add it again")
			}
		})
	}
}

// TestAnExtraWaitsForTheBankOverMidnight: it ends with the month, as another plan does. Nothing of
// it is owed, and what was noted beside it holds.
func TestAnExtraWaitsForTheBankOverMidnight(t *testing.T) { // PAY-AC16, PAY-AC13, design E22, E30, E33
	t.Parallel()
	for what, one := range map[string]struct {
		paid, notes []string
		then        string
		april       int64
	}{
		"nothing was noted":        {[]string{"small"}, nil, "Small", 1100},
		"a smaller plan was noted": {[]string{"big"}, []string{"small"}, "Small", 1100},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			c := aPayerWithMail(t, at(2027, 3, 25, 12, 0), one.paid...)
			if one.notes != nil {
				c.notes(one.notes...)
			}
			c.itIs(at(2027, 3, 31, 1, 30))
			c.costs("mail", 9000) // so that the bank is asked for the 32.5 hours that are left
			c.takesOver()
			c.picks(stripetest.Asks)
			ada, had := c.owner(), len(c.billed())
			o := c.offersExtra(ada, "mail")
			page := ada.post(o.path, o.form).to
			if !strings.HasPrefix(page, "https://invoice.example/i/") {
				t.Fatalf("design E33 it leads to %q, want Stripe's page of the invoice", page)
			}
			c.looksAgain(theFirst(0, 1))
			if err := c.stripe.Pays(page, stripetest.Good); err == nil {
				t.Error("design E33 after midnight it can still be paid")
			}
			c.is("design E30 after midnight Stripe has", c.saidThere(), one.then)
			c.picks(stripetest.Good)
			c.itIs(theFirst(13, 0))
			c.takesOver()
			c.is("design E30 in the new month Stripe has", c.saidThere(), one.then)
			c.allAgrees("design E30 in the new month", c.owner())
			if more := c.billed()[had:]; !slices.Equal(more, []int64{one.april}) || len(c.owed()) > 0 {
				t.Errorf("PAY-R8 for April paid is %v and owed %v, want %d", more, c.owed(), one.april)
			}
			c.nobodyIsTold("PAY-AC16 it was noted in time")
		})
	}
}

// TestAnExtraEndsWithAMonthThatIsNotPaid: the card is refused on the 1st. What is owed is the plan
// alone, and the extra that ended isn't kept by the days there are to pay it.
func TestAnExtraEndsWithAMonthThatIsNotPaid(t *testing.T) { // PAY-AC16, PAY-R8, PAY-R12, design E30
	t.Parallel()
	c := aPayer(t, at(2027, 3, 30, 12, 0), "small", "mail")
	c.stops(c.owner(), "Email")
	c.picks(stripetest.Refused)
	for _, now := range []time.Time{theFirst(12, 0), at(2027, 4, 5, 12, 0)} {
		c.itIs(now)
		c.takesOver()
		c.is("PAY-R12 on "+now.Format("January 2")+" it has", c.has(c.acme), onSmall)
		if owed := c.owed(); !slices.Equal(owed, []int64{1100}) {
			t.Errorf("PAY-R8 on %s open are %v, want the plan alone", now.Format("January 2"), owed)
		}
		row := plainly(mainOf(c.owner().at("/plan"))).rowOf(t, "Email")
		if row.saysNone(t, "PAY-AC16", "until "); row.buttonOf(keepsIt) != nil || row.buttonOf(stopsIt) != nil {
			t.Errorf("PAY-AC16 it is over, and can be stopped or kept: %q", buttonsOf(row))
		}
	}
}

// TestAnExtraIsStoppedInAMonthThatNobodyToldOf: the last month that is known here to be paid is
// the one before. No turn was missed by that, so nobody is told so.
func TestAnExtraIsStoppedInAMonthThatNobodyToldOf(t *testing.T) { // PAY-AC16, PAY-AC30, PAY-R8, design E7, E22
	t.Parallel()
	c := aPayerWithMail(t, midMarch(), "small", "mail")
	c.itIs(at(2027, 4, 10, 12, 0)) // with no news, and no night
	ada := c.owner()
	mended := c.stripe.Breaks("* *", stripetest.Away)
	c.toStopIt(ada, "mail")
	mended()
	c.looksAgain(c.now().Add(time.Minute))
	c.is("PAY-AC16 a minute later Stripe has", c.saidThere(), "Email, Small; then Small")
	c.allAgrees("PAY-AC16 a minute later", c.owner()).rowOf(t, "Email").saysAll(t, "plan.extra.ending", "until April 30")
	c.nobodyIsTold("PAY-AC16 it was stopped in time")
}
