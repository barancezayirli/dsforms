package hosted_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// A mending that is still noted when something else is chosen (L1 and L2 of T27 of phase 3): after the
// 1st that its wish was for, and by an owner whose plan has ended and who buys anew. What is expected
// comes from planning/specs/payments.md (PAY-R12, PAY-R13, PAY-AC14, PAY-AC29, PAY-AC30), and the design's
// E9 and E28. The drivers are in changer_test.go, turn_waits_test.go and turn_grid_test.go.

var juneBegins = mayBegins.AddDate(0, 1, 0)

// goesBack has a change of this day disputed, chooses on April 3, and the bank takes the money of that
// change back on April 9, once before was done.
func (b *buyer) goesBack(changed time.Time, to string, chooses func(x ready), before func()) ready {
	b.t.Helper()
	b.startHasRoom()
	is := b.standing(0)
	x := ready{shop: b.shop, r: b.r, customer: is.Customer, subscription: is.Subscription}
	b.itIs(changed)
	x.paysWith(x.customer, stripetest.Disputed)
	b.changesTo(x.subscription, strings.Fields(to)...)
	x.paysWith(x.customer, stripetest.Good)
	b.hearsAll()
	b.lastsUntilDone()
	b.itIs(aprilThe(3, 12, 0))
	chooses(x)
	b.hearsAll()
	b.lastsUntilDone()
	b.itIs(aprilThe(9, 12, 0))
	before()
	b.stripe.Decides(x.customer, "lost")
	b.hearsAll()
	b.lastsUntilDone()
	return x
}

// TestWhatIsChosenAfterThe1stIsForTheNextOne, though the mending of the month before goes on until May 20:
// what an owner chooses on May 10 holds from June 1, and May stays what it was and is paid for that.
func TestWhatIsChosenAfterThe1stIsForTheNextOne(t *testing.T) { // PAY-AC14, PAY-AC30, PAY-R13, design E9, E28, T27 L1
	t.Parallel()
	for name, tc := range map[string]struct {
		inApril   func(b *buyer, x ready)
		inMay     func(b *buyer)
		may, june string
	}{
		"the end":                     {func(*buyer, ready) {}, theyCancel, "small mail", ""},
		"that Email stops":            {func(*buyer, ready) {}, theyStopMail, "small mail", "small"},
		"the end, with Email out now": {func(b *buyer, x ready) { x.notes(without(b, "mail")) }, theyCancel, "small", ""},
	} {
		// Stripe takes the former plan alone not, or nothing that changes something, so that what May was
		// charged too much can't go back either.
		for _, fails := range []string{overThe1st[1], "POST *"} {
			t.Run(name+", failing at "+fails, func(t *testing.T) {
				t.Parallel()
				whoPays(t, "small mail", func(t *testing.T, b *buyer) {
					var mended func()
					x := b.goesBack(marchThe(27, 12, 0), "big mail", func(x ready) { tc.inApril(b, x) }, func() { mended = b.stripe.Breaks(overThe1st[1], stripetest.Away) })
					if fails != overThe1st[1] {
						mended()
						mended = b.stripe.Breaks(fails, stripetest.Away)
					}
					b.itIs(time.Date(2027, time.May, 10, 12, 0, 0, 0, time.UTC))
					b.lastsUntilDone()
					b.is("PAY-R13 on May 10 it has", b.gets(0), has(of(tc.may)))
					tc.inMay(b)
					b.lastsUntilDone()
					// The last day of what is there is May 31, and what comes is from June 1.
					if is := b.standing(0); !is.NextAt.Equal(juneBegins) || len(is.Next) != len(of(tc.june)) {
						t.Errorf("T27 L1 what is noted on May 10 is %v from %v, want %q from June 1", is.Next, is.NextAt, tc.june)
					}
					if page := b.opens(ada, thePlan); tc.june == "" && !page.says("Until May 31 you keep the Small plan.") {
						t.Errorf("design E9 the page doesn't say that they keep the plan until May 31: %s", page.words)
					}
					for _, one := range []struct {
						at  time.Time
						has string
					}{{mayBegins.AddDate(0, 0, 11), tc.may}, {mayBegins.AddDate(0, 0, 21), tc.may}, {mayBegins.AddDate(0, 0, 30), tc.may}, {juneBegins.AddDate(0, 0, 1), tc.june}, {juneBegins.AddDate(0, 0, 9), tc.june}} {
						if one.at.After(mayBegins.AddDate(0, 0, 20)) {
							mended()
						}
						b.itIs(one.at.Add(12 * time.Hour))
						b.lastsUntilDone()
						on := one.at.Format("January 2")
						b.is("PAY-AC14 on "+on+" it has", b.gets(0), has(of(one.has)))
						if kept, want := first(x.paidFor(mayBegins, juneBegins)), costOf(of(tc.may)); one.at.After(mayBegins.AddDate(0, 0, 20)) && kept != want {
							t.Errorf("PAY-R13 on %s %d is kept for May, want %d", on, kept, want)
						}
					}
					if kept, _ := x.paidFor(juneBegins, juneBegins.AddDate(0, 1, 0)); kept != costOf(of(tc.june)) {
						t.Errorf("PAY-AC14 %d is kept for June, want %d", kept, costOf(of(tc.june)))
					}
				})
			})
		}
	}
}

// ---- a plan that has ended, and they buy anew ----

// endedWith has the plan of an owner of Small end while a note of this kind about it is still there. It
// gives when the plan is over, and what has Stripe answer again.
var endedWith = map[string]func(b *buyer, o *otherwise) (over time.Time, mended func()){
	// Stripe takes no change, so the end that they chose meanwhile is only noted here. May begins there, and
	// its draft is never charged.
	service.ChangeBack: func(b *buyer, _ *otherwise) (time.Time, func()) {
		var mended func()
		b.goesBack(aprilThe(2, 12, 0), "big", func(ready) {}, func() { mended = b.stripe.Breaks(overThe1st[1], stripetest.Away) })
		b.itIs(aprilThe(12, 12, 0))
		theyCancel(b)
		return mayBegins.Add(10*time.Hour + 20*time.Minute), mended
	},
	// The change is put back, and the end that this took away can't be noted there again.
	service.ChangeLess: func(b *buyer, o *otherwise) (time.Time, func()) {
		b.goesBack(aprilThe(2, 12, 0), "big", func(ready) { theyCancel(b) }, func() { o.is(errors.New("zz Stripe is away"), false) })
		return mayBegins.Add(10*time.Hour + 20*time.Minute), func() { o.is(nil, false) }
	},
	// The former price isn't sold any more, so it is held for May 1. The plan is ended by hand before.
	service.ChangeHeld: func(b *buyer, _ *otherwise) (time.Time, func()) {
		b.goesBack(aprilThe(2, 12, 0), "big", func(ready) {}, func() {
			b.changesPrice("small", 1400)()
			b.sets("small", "place=2")
		})
		return aprilThe(12, 12, 0), func() {}
	},
}

func first(cents, _ int) int { return cents }

// buysAnew pays for these on a payment page, and gives what was taken and when. Whoever has the page
// open pays there, whatever the service does meanwhile.
func (b *buyer) buysAnew(customer string, products ...string) (cents int, at time.Time) {
	b.t.Helper()
	b.goes(time.Minute)
	at = b.now().Truncate(time.Second) // as Stripe has it, which knows no part of one
	b.buysAgain(0, customer, products...)
	all := b.sums(customer)
	return all[len(all)-1], at
}

// isAsBought fails unless they have what they bought anew, at Stripe and on the pages, with nothing noted
// for the 1st, and all of its payment stays.
func (x ready) isAsBought(b *buyer, what, bought string, cents int, at, next time.Time) {
	b.t.Helper()
	b.is("PAY-R13 "+what+" it has", b.gets(0), has(of(bought)))
	b.is("T27 L2 "+what+" Stripe has", b.stripeHas(), bought)
	if is := b.standing(0); is.Subscription == x.subscription || !is.NextAt.IsZero() {
		b.t.Errorf("T27 L2 %s it stands with %s and %v from %v, want the new one with nothing noted", what, is.Subscription, is.Next, is.NextAt)
	}
	if kept, _ := x.paidFor(at, next); kept != cents {
		b.t.Errorf("T27 L2 %s %d is kept of what was paid anew, want %d", what, kept, cents)
	}
	another := "big"
	if bought == another {
		another = "small"
	}
	b.reads("T27 L2 "+what, b.opens(ada, thePlan), "not: ends on", "not: again from", "not: could not be done")
	if g := b.opens(ada, b.payFor(another)); !anOffer.MatchString(g.body) {
		b.t.Errorf("PAY-AC13 %s the page of %s has nothing to press. It is answered %d, to %q: %s", what, another, g.code, g.to, g.words)
	}
}

// TestWhatIsBoughtAnewHasNoPartInAnOldMending: a plan has ended while a note of its mending is still
// there, and the owner buys the same one, another or email alone, on that day, or once the three days
// are over in which a draft of the old one is waited for. Also with the program killed before it hears.
func TestWhatIsBoughtAnewHasNoPartInAnOldMending(t *testing.T) { // PAY-AC29, PAY-AC32, PAY-R12, PAY-R13, design E28, T27 L2
	t.Parallel()
	for kind, ends := range endedWith {
		for _, bought := range []string{"small", "big", "mail"} {
			for when, waits := range map[string]time.Duration{"on that day": 0, "killed on that day": 0, "four days later": 4 * day} {
				t.Run(fmt.Sprintf("noted is %q, bought is %s, %s", kind, bought, when), func(t *testing.T) {
					t.Parallel()
					whoPaysOtherwise(t, "small", func(t *testing.T, b *buyer, o *otherwise) {
						is := b.standing(0)
						x := ready{shop: b.shop, r: b.r, customer: is.Customer, subscription: is.Subscription}
						over, mended := ends(b, o)
						b.itIs(over)
						b.lastsUntilDone()
						if got := b.changing().Kind; got != kind {
							t.Fatalf("what is noted as the plan ends is %q, so this tests nothing", got)
						}
						if kind == service.ChangeHeld { // this one goes as soon as the end is seen
							b.stripe.Does("DELETE", "subscriptions/"+x.subscription)
							b.goes(waits)
						} else {
							b.is("PAY-AC14 once it is over it has", b.gets(0), has(nil))
							mended()
							b.itIs(over.Add(100*time.Minute + waits))
							b.lastsUntilDone()
						}
						cents, at := b.buysAnew(x.customer, bought)
						if when == "killed on that day" {
							b.startsAgainAt(b.now().Add(time.Hour))
							x.r = b.r
						}
						b.hearsAll()
						b.lastsUntilDone()
						next := time.Date(at.Year(), at.Month()+1, 1, 0, 0, 0, 0, time.UTC)
						x.isAsBought(b, "once it is paid", bought, cents, at, next)
						for _, days := range []int{1, 4} {
							b.itIs(at.AddDate(0, 0, days))
							b.lastsUntilDone()
							x.isAsBought(b, fmt.Sprintf("%d days later", days), bought, cents, at, next)
						}
						b.itIs(next.Add(36 * time.Hour))
						b.lastsUntilDone()
						x.isAsBought(b, "in the next month", bought, cents, at, next)
						want := costOf(of(bought))
						if kind == service.ChangeHeld && bought == "small" {
							want = 1400 // its new price
						}
						if kept, times := x.paidFor(next, next.AddDate(0, 1, 0)); kept != want || times != 1 {
							t.Errorf("T27 L2 %d is paid for the next month with %d payments, want %d with 1", kept, times, want)
						}
						b.is("PAY-R13 the old one is", b.status(x.subscription), "canceled")
					})
				})
			}
		}
	}
}

// TestWhatTheOldPlanOwesGoesBackThoughTheyBoughtAnew: May was charged before Stripe could be reached, the
// plan is over since April 30, and what was taken for May can't be given back until they have bought again.
func TestWhatTheOldPlanOwesGoesBackThoughTheyBoughtAnew(t *testing.T) { // PAY-AC14, PAY-AC29, PAY-R13, design E9, E28, T27 L2
	t.Parallel()
	for _, kind := range []string{service.ChangeBack, service.ChangeLess} {
		for _, bought := range []string{"small", "big", "mail"} {
			for _, killed := range []bool{false, true} {
				t.Run(fmt.Sprintf("noted is %q, bought is %s, killed %v", kind, bought, killed), func(t *testing.T) {
					t.Parallel()
					whoPaysOtherwise(t, "small", func(t *testing.T, b *buyer, o *otherwise) {
						is := b.standing(0)
						x := ready{shop: b.shop, r: b.r, customer: is.Customer, subscription: is.Subscription}
						_, mended := endedWith[kind](b, o)
						b.itIs(mayBegins.Add(9 * time.Hour))
						reached := b.stripe.Breaks(all, stripetest.Away)
						b.itIs(mayBegins.Add(11*time.Hour + 30*time.Minute))
						given := b.stripe.Breaks("POST /v1/refunds", stripetest.Away)
						reached()
						b.hearsAll()
						b.lastsUntilDone()
						mended()
						bills := b.now()
						if kept, _ := x.paidFor(mayBegins, bills); kept == 0 || b.changing().Kind != kind {
							t.Fatalf("%d is kept for May and noted is %q, so this tests nothing", kept, b.changing().Kind)
						}
						b.is("PAY-AC14 once it is over it has", b.gets(0), has(nil))
						cents, at := b.buysAnew(x.customer, bought)
						if killed {
							b.startsAgainAt(b.now().Add(time.Hour))
							x.r = b.r
						}
						b.hearsAll()
						b.lastsUntilDone()
						given()
						b.goes(2 * time.Minute)
						for _, days := range []int{1, 5} {
							b.itIs(at.AddDate(0, 0, days))
							b.lastsUntilDone()
							what := fmt.Sprintf("%d days later", days)
							if kept, _ := x.paidFor(mayBegins, bills); kept != 0 {
								t.Errorf("PAY-R13 %s %d is kept of what the old plan took for May, want nothing", what, kept)
							}
							x.isAsBought(b, what, bought, cents, at, juneBegins)
						}
						b.is("PAY-AC14 the old one is", b.status(x.subscription), "canceled")
					})
				})
			}
		}
	}
}
