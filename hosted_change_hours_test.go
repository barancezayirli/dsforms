package main

import (
	"context"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	ofservice "github.com/barancezayirli/formward/internal/hosted"
	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// The ten hours between the turn of a month here and at Stripe, and a Stripe that is away over them
// (T24 of phase 3, the second strict review). What was noted for the 1st has come at midnight, also
// where Stripe can't be asked. The driver is in hosted_changing_test.go and hosted_change_turn_test.go.

const hasBegun = "Your new month has begun."

var atOnceSaid = regexp.MustCompile(`(?i)\b(at once|now|today)\b`)

// downNow is what the page of a smaller plan would send, whatever its button says of when.
func (c *counter) downNow(v *visitor, page answer) (path string, form url.Values) {
	c.t.Helper()
	for _, one := range buttonsOf(page) {
		if strings.HasPrefix(one, "Go down") {
			return v.fills(page, one, nil)
		}
	}
	c.t.Fatalf("PAY-AC14 %s has no button to go down, but %q: %.500s", page.path, buttonsOf(page), mainOf(page).words)
	return "", nil
}

// TestWhatHasComeCanNotBeKept: from midnight on the page says nothing of what was noted for the
// 1st, and has no button that takes it back. One that is sent from a page of before changes nothing,
// says why, and nothing is charged that was given up.
func TestWhatHasComeCanNotBeKept(t *testing.T) { // PAY-AC14, PAY-AC25, PAY-R8, design E9, E22; N1
	t.Parallel()
	for what, one := range map[string]struct {
		notes []string
		now   string // the plan from midnight on
		april []int64
	}{"it ends": {[]string{}, "Start", nil}, "a smaller plan": {[]string{"small"}, "Small", []int64{1100}}} {
		for _, away := range []bool{false, true} {
			for _, waits := range []bool{false, true} {
				if waits && (!away || len(one.notes) > 0) {
					continue
				}
				t.Run(fmt.Sprintf("%s, Stripe is away %v, another choice waits %v", what, away, waits), func(t *testing.T) {
					t.Parallel()
					c := aPayerWithMail(t, theLastEvening(), "big")
					c.notes(one.notes...)
					ada := c.owner()
					path, form := ada.fills(plainly(ada.at("/plan")), keepMine, nil)
					down, small := "", url.Values(nil)
					if waits {
						down, small = c.downOn(ada, c.opensPay(ada, "small"))
					}
					had, mended := len(c.billed()), func() {}
					if away {
						mended = c.stripe.Breaks("* *", stripetest.Away)
					}
					if waits { // a smaller plan in the place of the end
						ada.lands(ada.post(down, small))
						c.startsAgain(c.asBefore) // which ends what was waited for
						ada = c.owner()
					}
					for _, now := range []time.Time{theFirst(0, 0), theFirst(3, 0), theFirst(9, 59)} {
						c.itIs(now)
						when := "at " + now.Format("15:04")
						a := mainOf(plainly(ada.at("/plan")))
						a.saysAll(t, "design E22 "+when, "is on the "+one.now+" plan")
						a.saysNone(t, "design E22 "+when, "you keep the", "March 31")
						if a.buttonOf(keepMine) != nil {
							t.Errorf("design E9 %s the page has %q", when, keepMine)
						}
						b := plainly(ada.lands(c.notToStripe("design E9", ada.post(path, form))))
						b.saysAll(t, "design E9 kept "+when, hasBegun)
						mainOf(b).saysAll(t, "design E9 kept "+when, "is on the "+one.now+" plan")
						mainOf(b).saysNone(t, "design E9 kept "+when, "goes on")
					}
					if waits {
						return // what becomes of what waits is in TestAWishThatIsLostOverTheTurnIsTold
					}
					c.startsAgain(c.asBefore)
					mended()
					c.itIs(theFirst(13, 0))
					c.takesOver()
					c.settled()
					c.agrees("design E9 in the new month", c.owner())
					c.is("design E9 in the new month it has", strings.Fields(c.has(c.acme))[0], one.now)
					if more := c.billed()[had:]; !slices.Equal(more, one.april) {
						t.Errorf("PAY-R8 for April paid is %v, want %v", more, one.april)
					}
				})
			}
		}
	}
}

// TestABiggerPlanOfTheFirstHoursCanBeConfirmed as long as Stripe gives for it: its month began
// already, so midnight doesn't end it.
func TestABiggerPlanOfTheFirstHoursCanBeConfirmed(t *testing.T) { // PAY-AC13, PAY-R9, design E22, E33; N2
	t.Parallel()
	for _, chosen := range []time.Time{theFirst(0, 1), theFirst(3, 0)} {
		t.Run(chosen.Format("15:04"), func(t *testing.T) {
			t.Parallel()
			c := aPayerWithMail(t, theLastEvening(), "big")
			c.sellsHuge()
			c.picks(stripetest.Asks)
			c.itIs(chosen)
			c.takesOver()
			ada := c.owner()
			o := c.offers(ada, "huge")
			had := len(c.billed())
			page := ada.post(o.path, o.form).to
			if !strings.HasPrefix(page, "https://invoice.example/i/") {
				t.Fatalf("design E33 it leads to %q, want Stripe's page of the invoice", page)
			}
			for _, now := range []time.Time{chosen, theFirst(4, 0), theFirst(9, 30)} {
				c.itIs(now)
				c.behind.LookAtStripe(t.Context())
				when := "design E33 at " + now.Format("15:04")
				for _, path := range []string{"/plan", c.payFor("huge")} {
					mainOf(plainly(ada.at(path))).saysAll(t, when+" "+path, "Your bank wants you to confirm the payment", "April 1", "10:00 UTC")
				}
				if owed := c.owed(); !slices.Equal(owed, []int64{o.today}) {
					t.Errorf("%s open are %v, want what waits, of %d", when, owed, o.today)
				}
			}
			if err := c.stripe.Pays(page, ""); err != nil {
				t.Fatalf("design E33 half an hour before Stripe's turn it can't be paid: %v", err)
			}
			c.takesOver()
			c.is("PAY-AC13 confirmed, it has", c.saidThere(), "Huge")
			c.agrees("PAY-AC13 confirmed", ada)
			c.picks(stripetest.Good)
			c.itIs(theFirst(13, 0))
			c.takesOver()
			c.agrees("PAY-AC13 in the new month", ada)
			if more := c.billed()[had:]; !slices.Equal(more, []int64{o.today, 99000}) {
				t.Errorf("PAY-R8 paid is %v, want %d of the last hours and 99000 for April", more, o.today)
			}
			c.nobodyIsTold("PAY-AC13 it was in time")
		})
	}
}

// TestASmallerPlanOfTheFirstHoursIsDoneAtOnce: here the month has turned, and Stripe takes the
// month afterwards, as that plan. The page names no day that is over, and nobody is told that it
// could not be done.
func TestASmallerPlanOfTheFirstHoursIsDoneAtOnce(t *testing.T) { // PAY-AC14, PAY-R8, PAY-R9, design E7, E22; N3
	t.Parallel()
	for short, one := range map[string]struct {
		has   string
		april []int64
	}{"small": {"Small", []int64{1100}}, "start": {"Start", nil}} {
		for _, chosen := range []time.Time{theFirst(0, 1), theFirst(9, 30)} {
			t.Run(short+" at "+chosen.Format("15:04"), func(t *testing.T) {
				t.Parallel()
				c := aPayerWithMail(t, theLastEvening(), "big")
				c.itIs(chosen)
				c.takesOver()
				ada, had := c.owner(), len(c.billed())
				page := c.opensPay(ada, short)
				if !atOnceSaid.MatchString(strings.ReplaceAll(mainOf(page).words, "you use now", "")) {
					t.Errorf("PAY-R9 the page doesn't say that it is done at once: %.400s", mainOf(page).words)
				}
				mainOf(page).saysNone(t, "PAY-R9 the page", "until March 31", "until April 30", "From May 1")
				path, form := c.downNow(ada, page)
				a := plainly(ada.lands(c.notToStripe("design E7", ada.post(path, form))))
				a.saysNone(t, "design E7 it is done", couldNotBe, beingAsked)
				mainOf(a).saysAll(t, "PAY-AC14 it is done", "is on the "+one.has+" plan")
				c.is("PAY-AC14 it has", strings.Fields(c.has(c.acme))[0], one.has)
				plainly(c.anotherOwner().at("/plan")).saysNone(t, "design E7 for the other owner", couldNotBe)
				c.itIs(theFirst(13, 0))
				c.takesOver()
				c.agrees("PAY-AC14 in the new month", c.owner())
				if more := c.billed()[had:]; !slices.Equal(more, one.april) {
					t.Errorf("PAY-R8 for April paid is %v, want %v", more, one.april)
				}
				c.nobodyIsTold("PAY-AC14 it was in time")
			})
		}
	}
}

// TestAChoiceIsMeantForTheTurnThatItsPageNamed, and not for one that the copy here still has: Stripe
// has been away since before the month turned there. May 1 is named, and in May it is so.
func TestAChoiceIsMeantForTheTurnThatItsPageNamed(t *testing.T) { // PAY-AC14, PAY-R9, PAY-R16, design E7, E22; N4
	t.Parallel()
	for what, one := range map[string]struct {
		does func(c *counter, v *visitor)
		want string
	}{
		"a smaller plan": {func(c *counter, v *visitor) { v.lands(v.post(c.downOn(v, c.opensPay(v, "small")))) }, "Big; then Small"},
		"the first plan": {func(c *counter, v *visitor) { v.lands(v.post(c.downOn(v, c.opensPay(v, "start")))) }, "Big; then nothing"},
		"and kept": {func(c *counter, v *visitor) {
			v.lands(v.post(c.downOn(v, c.opensPay(v, "small"))))
			v.lands(v.press(plainly(v.at("/plan")), keepMine, nil))
		}, "Big"},
	} {
		for _, now := range []time.Time{theFirst(12, 0), at(2027, 4, 5, 12, 0)} {
			t.Run(what+", on "+now.Format("January 2"), func(t *testing.T) {
				t.Parallel()
				c := aPayerWithMail(t, theLastEvening(), "big")
				mended := c.stripe.Breaks("* *", stripetest.Away)
				c.itIs(now)
				c.behind.LookAtStripe(t.Context())
				ada := c.owner()
				one.does(c, ada)
				c.startsAgain(c.asBefore)
				c.passes(time.Hour)
				mended()
				c.behind.LookAtStripe(t.Context())
				c.settled()
				c.takesOver()
				c.is("PAY-AC14 with Stripe back it has", c.saidThere(), one.want)
				mainOf(c.agrees("PAY-AC14 with Stripe back", c.owner())).saysNone(t, "PAY-AC14 with Stripe back", beingAsked)
				if all := c.billed(); all[len(all)-1] != 3300 {
					t.Errorf("PAY-R8 for April paid is %v, want 3300", all)
				}
				c.nobodyIsTold("PAY-R16 it is in time for May 1")
			})
		}
	}
}

// TestAWishThatIsLostOverTheTurnIsTold once to each owner and to whoever runs the service, also
// where it stood in the place of another plan: what was wanted from the 1st on isn't what began.
func TestAWishThatIsLostOverTheTurnIsTold(t *testing.T) { // PAY-AC14, PAY-R8, PAY-R16, design E7, E22; N5
	t.Parallel()
	for what, one := range map[string]struct {
		notes  []string
		wants  string
		has    string // what Stripe has then
		april  []int64
		begins string // the plan that the owners are told of
	}{
		"a dearer plan in the place of a cheaper one": {[]string{"tiny"}, "small", "Tiny", []int64{500}, "Tiny"},
		"a cheaper one in the place of a dearer one":  {[]string{"small"}, "tiny", "Small; then Tiny", []int64{1100}, "Tiny"},
		"the first plan in the place of a smaller":    {[]string{"small"}, "start", "Small; then nothing", []int64{1100}, "Start"},
		"a smaller plan in the place of the end":      {[]string{}, "small", "", nil, "Start"},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			c := aPayerWithMail(t, theLastEvening(), "big")
			c.alsoSells("tiny", "Tiny", 500, ofTiny)
			c.notes(one.notes...)
			ada, had := c.owner(), len(c.billed())
			path, form := c.downOn(ada, c.opensPay(ada, one.wants))
			mended := c.stripe.Breaks("* *", stripetest.Away)
			ada.lands(c.notToStripe("design E7", ada.post(path, form)))
			for _, now := range []time.Time{theFirst(0, 1), theFirst(9, 0), theFirst(12, 0)} {
				c.itIs(now)
				c.behind.LookAtStripe(t.Context())
			}
			c.startsAgain(c.asBefore)
			mended()
			c.itIs(theFirst(13, 0))
			for range 3 {
				c.takesOver()
				c.behind.Round(t.Context())
				c.settled()
				c.startsAgain(c.asBefore)
				c.passes(24 * time.Hour)
			}
			c.is("PAY-AC14 with Stripe back it has", c.saidThere(), one.has)
			mainOf(c.agrees("PAY-AC14 with Stripe back", c.owner())).saysNone(t, "PAY-AC14 with Stripe back", beingAsked)
			if more := c.billed()[had:]; !slices.Equal(more, one.april) {
				t.Errorf("PAY-R8 for April paid is %v, want %v", more, one.april)
			}
			c.nothingIsPaidBack()
			c.toldOnce("PAY-R16", tooLate, one.begins)
		})
	}
}

const ofTiny = "formward=plan place=1 forms=9 users=9 submissions=90 held_days=9 emails=9 agents=no"

// toldOnce fails unless whoever runs the service and each owner have one email, and what the owners
// read has these words.
func (c *counter) toldOnce(what string, words ...string) {
	c.t.Helper()
	c.settled()
	for who, want := range map[string]int{contact: 1, c.ada.Username: 1, c.mia.Username: 1, c.jon.Username: 0} {
		all := lettersTo(c.letters, who)
		if len(all) != want {
			c.t.Errorf("%s %s has %d emails, want %d", what, who, len(all), want)
			continue
		}
		for _, one := range all {
			says := strings.Join(strings.Fields(strings.NewReplacer("\u2068", "", "\u2069", "").Replace(one.Open(c.t).Text)), " ")
			for _, word := range append([]string{"Acme zz-acme"}, words...) {
				if who != contact && !strings.Contains(says, word) {
					c.t.Errorf("%s the email to %s doesn't say %q: %s", what, who, word, says)
				}
			}
		}
	}
}

// TestARefusalOfALaterLookIsSaid: Stripe was away when it was chosen, and won't do it when it is
// asked. That is said to the first owner who comes, once, and to whoever runs the service, once, and
// nobody asks Stripe for it again.
func TestARefusalOfALaterLookIsSaid(t *testing.T) { // PAY-AC14, PAY-R16, design E7; N5
	t.Parallel()
	for what, one := range map[string]struct {
		notes []string // nil for nothing noted
		wants string   // "" to keep the plan
		stays string
	}{
		"the first plan": {nil, "start", "Big"},
		"a smaller plan": {nil, "small", "Big"},
		"kept":           {[]string{"small"}, "", "Big; then Small"},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			c := aPayerWithMail(t, midMarch(), "big")
			if one.notes != nil {
				c.notes(one.notes...)
			}
			w := c.asksBy(&tillThat{})
			ada := c.owner()
			path, form := "", url.Values(nil)
			if one.wants == "" {
				path, form = ada.fills(plainly(ada.at("/plan")), keepMine, nil)
			} else {
				path, form = c.downOn(ada, c.opensPay(ada, one.wants))
			}
			// What asks beside the page gets one of the two at each time, and never comes through between them.
			w.is(func() { w.notes = pay.ErrAway })
			mainOf(plainly(ada.lands(ada.post(path, form)))).saysAll(t, "design E2 Stripe is away", beingAsked)
			w.is(func() { w.notes = fmt.Errorf("zz: %w", pay.ErrRequest) })
			c.passes(time.Minute)
			c.behind.LookAtStripe(t.Context())
			c.settled()
			asked := 0
			w.is(func() { asked = w.asked })
			for range 3 {
				c.passes(24 * time.Hour)
				c.takesOver()
				c.behind.Round(t.Context())
				c.settled()
			}
			w.is(func() {
				if w.asked != asked {
					t.Errorf("design E7 Stripe is asked %d times more for what it refuses", w.asked-asked)
				}
			})
			c.is("design E7 Stripe has", c.saidThere(), one.stays)
			plainly(c.as(c.jon, c.acme).at("/plan")).saysNone(t, "PAY-R3 an admin, who chose nothing, reads", couldNotBe)
			mia := c.anotherOwner()
			a := plainly(mia.at("/plan"))
			a.saysAll(t, "design E7 three days later", couldNotBe)
			mainOf(a).saysNone(t, "design E7 three days later", beingAsked)
			plainly(c.owner().at("/plan")).saysNone(t, "design E7 once an owner has read it", couldNotBe)
			c.agrees("design E7 once an owner has read it", mia)
			if n := len(lettersTo(c.letters, contact)); n != 1 {
				t.Errorf("PAY-R16 whoever runs the service has %d emails, want one", n)
			}
		})
	}
}

// TestARefusalThatNobodyReadsAsksStripeNothing: what was noted before the bigger plan is noted again,
// so all that is left is for an owner to read. The looks of each minute leave it alone.
func TestARefusalThatNobodyReadsAsksStripeNothing(t *testing.T) { // PAY-AC13, PAY-R16, design E24, E30; N6
	t.Parallel()
	for what, notes := range map[string][]string{"nothing was noted": nil, "a smaller plan was noted": {"small"}} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			c := aPayerWithMail(t, midMarch(), "big")
			c.sellsHuge()
			if notes != nil {
				c.notes(notes...)
			}
			w := c.asksBy(&tillThat{leaves: true}) // it can't be reached after the no, so the answer can't say it
			c.picks(stripetest.Refused)
			ada := c.owner()
			o := c.offers(ada, "huge")
			ada.post(o.path, o.form)
			w.is(func() { w.leaves, w.away = false, false })
			c.picksUnseen(stripetest.Good)
			c.passes(time.Minute)
			c.behind.LookAtStripe(t.Context())
			c.settled()
			before := len(c.stripe.Asked())
			for range 5 {
				c.passes(time.Minute)
				c.behind.LookAtStripe(t.Context())
				c.settled()
			}
			if all := c.stripe.Asked()[before:]; len(all) > 0 {
				t.Errorf("design E24 in five minutes Stripe is asked %d times, first %s %s", len(all), all[0].Method, all[0].Path)
			}
			mainOf(plainly(ada.at("/plan"))).saysAll(t, "PAY-AC13 it is still to be read", bankSaidNo)
		})
	}
}

// turnsMeanwhile is a Stripe for whose answer a look waits while the month turns here.
type turnsMeanwhile struct {
	ofservice.Till
	mu   sync.Mutex
	turn func()
}

func (w *turnsMeanwhile) Subscriptions(ctx context.Context, customer, after string) ([]pay.Subscription, string, error) {
	some, next, err := w.Till.Subscriptions(ctx, customer, after)
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.turn != nil {
		w.turn()
		w.turn = nil
	}
	return some, next, err
}

// TestALookThatGoesOverMidnightDropsNoWish: it asked at 23:59 how the plan stands, and it is 00:00
// when it does what was chosen. Stripe has the month still.
func TestALookThatGoesOverMidnightDropsNoWish(t *testing.T) { // PAY-AC14, PAY-R8, design E9, E22; N7
	t.Parallel()
	for what, one := range map[string]struct {
		wants, has string
		april      int64
	}{"kept": {"", "Big", 3300}, "a smaller plan in the place of the end": {"small", "Small", 1100}} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			c := aPayerWithMail(t, theLastEvening(), "big")
			c.notes()
			ada, had := c.owner(), len(c.billed())
			path, form := "", url.Values(nil)
			if one.wants == "" {
				path, form = ada.fills(plainly(ada.at("/plan")), keepMine, nil)
			} else {
				path, form = c.downOn(ada, c.opensPay(ada, one.wants))
			}
			mended := c.stripe.Breaks("* *", stripetest.Away)
			ada.lands(ada.post(path, form))
			slow := &turnsMeanwhile{}
			c.startsAgain(func(d *hostedDeps) { c.asBefore(d); slow.Till, d.till = d.till, slow })
			mended()
			c.itIs(at(2027, 3, 31, 23, 59))
			slow.mu.Lock()
			slow.turn = func() { c.itIs(theFirst(0, 0).Add(time.Second)) }
			slow.mu.Unlock()
			c.behind.LookAtStripe(t.Context())
			c.settled()
			c.itIs(theFirst(13, 0))
			c.takesOver()
			c.settled()
			c.is("PAY-AC14 in the new month Stripe has", c.saidThere(), one.has)
			c.agrees("PAY-AC14 in the new month", c.owner())
			if more := c.billed()[had:]; !slices.Equal(more, []int64{one.april}) {
				t.Errorf("PAY-R8 for April paid is %v, want %d", more, one.april)
			}
			c.nobodyIsTold("PAY-AC14 it was in time")
		})
	}
}

// TestWhoeverGaveThePlanUpBuysFromMidnightOn: here the plan is over, so each page of a plan is the
// one before the payment, with its sum, and not the one of a change. What was sent from a page of
// before midnight changes nothing. The payment itself is in hosted_buys_anew_test.go.
func TestWhoeverGaveThePlanUpBuysFromMidnightOn(t *testing.T) { // PAY-AC7, PAY-AC14, PAY-R9, design E22; N9
	t.Parallel()
	for _, away := range []bool{false, true} {
		t.Run(fmt.Sprintf("Stripe is away %v", away), func(t *testing.T) {
			t.Parallel()
			c := aPayer(t, theLastEvening(), "big")
			c.sellsHuge()
			c.notes()
			c.itIs(at(2027, 3, 31, 23, 50))
			ada := c.owner()
			more := c.offers(ada, "huge")
			down, form := c.downOn(ada, c.opensPay(ada, "small"))
			keep, kept := ada.fills(plainly(ada.at("/plan")), keepMine, nil)
			writes, paid := c.writes(), c.billed()
			if away {
				c.stripe.Breaks("* *", stripetest.Away)
			}
			buys := func(when, short string, a answer) {
				t.Helper()
				a = mainOf(plainly(a))
				a.saysNone(t, "PAY-AC7 "+when+", "+short, justBeginning, "Go down")
				if a.buttonOf(goOn) == nil && !(away && a.buttonOf("Try again") != nil) {
					t.Errorf("PAY-AC7 %s %s can't be bought: %q at %s, %.400s", when, short, buttonsOf(a), a.path, a.words)
				}
			}
			for _, now := range []time.Time{theFirst(0, 0), theFirst(0, 10), theFirst(5, 0), theFirst(9, 59)} {
				c.itIs(now)
				c.behind.LookAtStripe(t.Context())
				when := "at " + now.Format("15:04")
				if now.Equal(theFirst(0, 0)) { // a page that comes in its place names what is paid
					buys(when+" sent from before midnight", "huge", ada.lands(c.notToStripe("PAY-AC7", ada.post(more.path, more.form))))
					buys(when+" sent from before midnight", "small", ada.lands(c.notToStripe("PAY-AC7", ada.post(down, form))))
					plainly(ada.lands(c.notToStripe("design E9", ada.post(keep, kept)))).saysAll(t, "design E9 kept "+when, hasBegun)
				}
				for _, short := range []string{"small", "big", "huge"} {
					buys(when, short, ada.at(c.payFor(short)))
				}
				choose := ada.at(thePlans)
				for _, short := range []string{"small", "big", "huge"} {
					if !strings.Contains(choose.body, ada.root+"/admin"+c.payFor(short)) {
						t.Errorf("PAY-AC7 %s the page of the plans doesn't lead to %s", when, short)
					}
				}
				if to := ada.post(ada.root+"/admin"+c.payFor("huge")+"/card", nil).to; strings.HasPrefix(to, "https://") {
					t.Errorf("PAY-AC7 %s whoever pays for nothing is led to the card, at %s", when, to)
				}
			}
			c.is("PAY-AC7 at Stripe there is from midnight on", c.saidThere(), "")
			if n := c.writes() - writes; n != 0 || !slices.Equal(c.billed(), paid) {
				t.Errorf("PAY-AC7 something was asked to change at Stripe %d times, and paid is %v, was %v", n, c.billed(), paid)
			}
		})
	}
}
