package hosted_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/hosted"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// Only the payment for a change is disputed: an extra that was added, or a bigger plan within the month.
// Where the bank hasn't decided after 14 days, that change goes as if the dispute had been lost at that
// moment, and the plan stays (owner, 2026-12-27). Of a whole month it is as it was, and
// held by paid_back_test.go and failed_days_test.go. What is expected comes from planning/specs/payments.md
// (PAY-D10, PAY-R13), the design's E28 and E32, and the epic's T27. The drivers are in
// failed_crossing_test.go, paid_back_test.go, turn_grid_test.go and turn_wish_test.go.

// aDispute is what they had, what a change made of it whose payment is disputed, and what is said of the
// day on which it goes. What stops with each other plan is in hosted_stops_test.go in the root.
type aDispute struct {
	came, to              []string
	notice, onPage, email string
}

var disputes = map[string]aDispute{
	"an extra": {[]string{"small"}, []string{"small", "mail"},
		"then Email stops.", "Email stops, and the Small plan stays. Nothing is deleted.",
		"Email stops for Boxworks. The Small plan stays, and nothing is deleted."},
	"a bigger plan": {[]string{"small"}, []string{"big"},
		"then you go back to the Small plan.", "zz-name 0 goes back to the Small plan. Nothing is deleted.",
		"Boxworks goes back to the Small plan, and nothing is deleted."},
	"a bigger plan beside Email": {[]string{"small", "mail"}, []string{"big", "mail"},
		"then you go back to the Small plan.", "zz-name 0 goes back to the Small plan. Nothing is deleted.",
		"Boxworks goes back to the Small plan, and nothing is deleted."},
	"a plan beside Email alone": {[]string{"mail"}, []string{"small", "mail"},
		"then you go back to the Start plan.", "zz-name 0 goes back to the Start plan. Agents stop. Nothing is deleted.",
		"Boxworks goes back to the Start plan, and nothing is deleted."},
}

var (
	midApril     = aprilThe(5, 12, 0)
	overMidApril = midApril.Add(14 * day)
	// The 1st lies between this one and its fourteenth day, April 9.
	inMarch     = marchThe(26, 12, 0)
	overTheTurn = inMarch.Add(14 * day)
)

// isDisputedOn is somebody who pays for these, and whose bank takes back what a change of this day cost.
func (d aDispute) isDisputedOn(t *testing.T, at time.Time) ready {
	t.Helper()
	x := paying(t, at, stripetest.Good, d.came...)
	x.changesWith(stripetest.Disputed, d.to...)
	if is := x.standing(0); !is.Disputed || !is.Failed.Equal(at) {
		t.Fatalf("design E32 it is disputed: %v, since %v, want since %v, or this tests nothing", is.Disputed, is.Failed, at)
	}
	return x
}

// changesWith is a change that this card pays, and the months after it are paid with a good one.
func (x ready) changesWith(card stripetest.Card, products ...string) {
	x.t.Helper()
	x.paysWith(x.customer, card)
	x.changesTo(x.subscription, products...)
	x.paysWith(x.customer, stripetest.Good)
	x.heard(x.r)
}

// isOnly fails unless they have these, here and at Stripe, nothing is missing or waits for the next month,
// and nothing went back: what is disputed is the bank's, and all else is paid and theirs.
func (x ready) isOnly(what string, products []string) {
	x.t.Helper()
	x.is("PAY-D10 "+what+" it has", x.gets(0), has(products))
	x.is("PAY-D10 "+what+" Stripe has", x.itemsThere(x.subscription), strings.Join(slices.Sorted(slices.Values(products)), " "))
	x.is("PAY-D10 "+what+" at Stripe it is", x.status(x.subscription), "active")
	if is := x.standing(0); !is.Failed.IsZero() || is.Disputed || !is.NextAt.IsZero() {
		x.t.Errorf("PAY-D10 %s it stands as missing since %v, disputed: %v, with %v from %v; want nothing of it", what, is.Failed, is.Disputed, is.Next, is.NextAt)
	}
	if waits := x.waitsThere(x.customer); len(waits) > 0 || x.balance() != 0 {
		x.t.Errorf("PAY-R13 %s these wait for the next invoice: %q, and the balance is %d", what, waits, x.balance())
	}
	x.is("PAY-R14 "+what+" the money is", x.money(x.customer), fmt.Sprintf("%d taken, 0 back", len(x.sums(x.customer))))
}

// costsInMay fails unless May is paid once, for these.
func (x ready) costsInMay(what string, products []string) {
	x.t.Helper()
	if got, times := x.paidFor(mayBegins, juneBegins); got != costOf(products) || times != 1 {
		x.t.Errorf("PAY-R13 %s %d is paid for May with %d payments, want %d with 1", what, got, times, costOf(products))
	}
}

// TestOnlyTheDisputedChangeGoesAfterTwoWeeks: until then all works. What the bank decides after it changes
// nothing any more, and each owner has the one email of it.
func TestOnlyTheDisputedChangeGoesAfterTwoWeeks(t *testing.T) { // PAY-D10, PAY-R13, design E28, E32, N1, N4
	t.Parallel()
	for name, d := range disputes {
		for _, then := range []string{"not decided", "lost", "won"} {
			t.Run(name+", then "+then, func(t *testing.T) {
				t.Parallel()
				x := d.isDisputedOn(t, midApril)
				told := x.toOwners()
				if len(told) != 1 {
					t.Errorf("PAY-AC26 of the dispute the owner was told %q, want once", told)
				}
				x.leapsTo(x.r, overMidApril.Add(-time.Minute))
				x.is("PAY-D10 a minute before the two weeks are over it has", x.gets(0), has(d.to))
				x.leapsTo(x.r, overMidApril.Add(time.Minute))
				x.isOnly("with the two weeks over", d.came)
				x.leapsTo(x.r, overMidApril.Add(3*day))
				if then != "not decided" {
					x.stripe.Decides(x.customer, then)
					x.heard(x.r)
				}
				x.r.minute()
				x.isOnly("once it is "+then, d.came)
				for _, at := range []time.Time{inMay, mayBegins.AddDate(0, 0, 9)} {
					x.leapsTo(x.r, at)
					x.isOnly("on "+at.Format("January 2"), d.came)
				}
				x.costsInMay("after a dispute that was "+then, d.came)
				if got := x.toOwners(); !slices.Equal(got, told) {
					t.Errorf("PAY-AC26 of one dispute the owner was told %q", got)
				}
				x.hasWritten("of a dispute over a change", 0)
			})
		}
	}
}

// TestADisputeOverAChangeThatIsWonInTimeLeavesIt, for good.
func TestADisputeOverAChangeThatIsWonInTimeLeavesIt(t *testing.T) { // PAY-D10, design E32, N5
	t.Parallel()
	for name, d := range disputes {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			x := d.isDisputedOn(t, midApril)
			x.leapsTo(x.r, midApril.Add(9*day))
			x.stripe.Decides(x.customer, "won")
			x.heard(x.r)
			for _, at := range []time.Time{overMidApril.Add(time.Hour), inMay} {
				x.leapsTo(x.r, at)
				x.isOnly("won in time, on "+at.Format("January 2"), d.to)
			}
			x.costsInMay("won in time", d.to)
		})
	}
}

// TestTheMonthAndAChangeOfItAreDisputed: it goes by the month, whichever was first. The plan stays until the
// month's own two weeks are over, and is over then.
func TestTheMonthAndAChangeOfItAreDisputed(t *testing.T) { // PAY-D10, PAY-R13, design E32, N2
	t.Parallel()
	for _, changeFirst := range []bool{true, false} {
		t.Run(fmt.Sprint("the change was first ", changeFirst), func(t *testing.T) {
			t.Parallel()
			x := paying(t, marchThe(27, 12, 0), stripetest.Good, "small")
			if changeFirst {
				x.changesWith(stripetest.Disputed, "small", "mail")
			}
			x.leapsTo(x.r, lateInMarch)
			x.paysWith(x.customer, stripetest.Disputed)
			x.at(aprilThe(1, 12, 0))
			x.heard(x.r)
			if !changeFirst {
				x.leapsTo(x.r, midApril)
				x.changesWith(stripetest.Disputed, "small", "mail")
			}
			x.paysWith(x.customer, stripetest.Good)
			for _, at := range []time.Time{aprilThe(10, 12, 1), aprilThe(14, 12, 0)} {
				x.leapsTo(x.r, at)
				if got := x.gets(0); !strings.HasPrefix(got, "Small ") {
					t.Errorf("PAY-D10 on %s, before the two weeks of the month are over, it has %q, want Small", at.Format("January 2"), got)
				}
			}
			x.leapsTo(x.r, aprilThe(15, 12, 0))
			x.isOver(x.r, "PAY-D10 with the two weeks of the month over", x.customer, x.subscription)
		})
	}
}

// ---- time goes over it ----

// overAWish is a change of March whose dispute runs over the turn, with what was chosen for May on April 3,
// a minute before its two weeks are over.
func (w aWish) overAWish(chosen bool) func(t *testing.T) ready {
	return func(t *testing.T) ready {
		t.Helper()
		x := aDispute{came: w.came, to: w.to}.isDisputedOn(t, inMarch)
		x.leapsTo(x.r, aprilThe(3, 12, 0))
		if chosen {
			x.notes(w.noted)
			x.unheard()
		}
		x.leapsTo(x.r, overTheTurn.Add(-time.Minute))
		x.is("PAY-D10 a minute before the two weeks are over it has", x.gets(0), has(w.to))
		x.at(overTheTurn.Add(time.Minute))
		return x
	}
}

// TestTheMonthTurnsWithinTheTwoWeeks: April was charged with the change in it, and what that is too much
// goes back. What an owner chose for May comes as chosen: an end, a smaller plan, a stop, or nothing. The
// same where the program is stopped at each request of it.
func TestTheMonthTurnsWithinTheTwoWeeks(t *testing.T) { // PAY-D10, PAY-R13, PAY-AC14, PAY-AC32, design E9, E28, E30, E32, N6
	t.Parallel()
	turnsWithinTheTwoWeeks(t, true)
}

// TestNothingIsChosenAsTheMonthTurnsWithinTheTwoWeeks is the half of it that can stand in another part on GitHub.
func TestNothingIsChosenAsTheMonthTurnsWithinTheTwoWeeks(t *testing.T) { // PAY-D10, PAY-R13, PAY-AC14, PAY-AC32, design E9, E28, E30, E32, N6
	t.Parallel()
	turnsWithinTheTwoWeeks(t, false)
}

func turnsWithinTheTwoWeeks(t *testing.T, chosen bool) {
	t.Helper()
	for name, w := range wishes {
		may, what := w.may, name
		if !chosen {
			may, what = w.came, "nothing chosen, of "+strings.Join(w.came, " and ")
		}
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			x := w.overAWish(chosen)(t)
			x.r.minute()
			x.is("PAY-D10 with the two weeks over it has", x.gets(0), has(w.came))
			x.isMended(x.r, "N6", w.came, may, costOf(w.came))
		})
		t.Run(what+", stopped", func(t *testing.T) {
			t.Parallel()
			atEachStop(t, w.overAWish(chosen), func(_ *testing.T, stopped string, r *running, x ready) {
				x.isMended(r, "N6 "+stopped, w.came, may, costOf(w.came))
			})
		})
	}
}

// TestWhatIsNotedForThe1stSurvivesTheEndOfADispute within one month.
func TestWhatIsNotedForThe1stSurvivesTheEndOfADispute(t *testing.T) { // PAY-D10, PAY-AC14, PAY-AC25, design E9, E30, E32, N6
	t.Parallel()
	for name, w := range wishes {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			x := aDispute{came: w.came, to: w.to}.isDisputedOn(t, midApril)
			x.leapsTo(x.r, aprilThe(8, 12, 0))
			x.notes(w.noted)
			x.unheard()
			x.leapsTo(x.r, overMidApril.Add(time.Minute))
			x.is("PAY-D10 with the two weeks over it has", x.gets(0), has(w.came))
			want := strings.Join(slices.Sorted(slices.Values(w.may)), " ")
			if want == "" {
				want = "the end"
			}
			here, there := x.comes()
			x.is("PAY-AC14 the service says that on May 1 there comes", here, want)
			x.is("PAY-AC14 at Stripe on May 1 there comes", there, want)
			x.leapsTo(x.r, inMay)
			x.is("PAY-AC14 in May it has", x.gets(0), has(w.may))
			if got, _ := x.paidFor(mayBegins, juneBegins); got != costOf(w.may) {
				t.Errorf("PAY-AC14 %d is paid for May, want %d", got, costOf(w.may))
			}
		})
	}
}

// TestStoppedAsADisputedChangeGoes, at each request of it: it is gone once, and nothing else is.
func TestStoppedAsADisputedChangeGoes(t *testing.T) { // PAY-D10, PAY-AC32, design E28, E32, N6
	t.Parallel()
	for name, d := range disputes {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			atEachStop(t, func(t *testing.T) ready {
				t.Helper()
				x := d.isDisputedOn(t, midApril)
				x.leapsTo(x.r, overMidApril.Add(-time.Minute))
				x.at(overMidApril.Add(time.Minute))
				return x
			}, func(_ *testing.T, stopped string, r *running, x ready) {
				x.isOnly(stopped, d.came)
				x.leapsTo(r, inMay)
				x.isOnly(stopped+" in May", d.came)
				x.costsInMay(stopped, d.came)
			})
		})
	}
}

// TestStripeIsAwayAsADisputedChangeIsToGo, for two days: nothing is taken before it can be asked, and then
// the change alone.
func TestStripeIsAwayAsADisputedChangeIsToGo(t *testing.T) { // PAY-D10, PAY-R16, design E22, E32, N6
	t.Parallel()
	for name, d := range disputes {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			x := d.isDisputedOn(t, midApril)
			x.leapsTo(x.r, overMidApril.Add(-20*time.Hour))
			mended := x.stripe.Breaks(all, stripetest.Away)
			x.goesOnTo(x.r, overMidApril.Add(2*day))
			x.is("PAY-R16 while Stripe is away it has", x.gets(0), has(d.to))
			mended()
			x.goesOnTo(x.r, overMidApril.Add(3*day))
			x.isOnly("with Stripe back", d.came)
			x.leapsTo(x.r, inMay)
			x.isOnly("in May", d.came)
			x.costsInMay("with Stripe away over the two weeks", d.came)
		})
	}
}

// TestAnotherChangeBesideADisputedOne, three days after it: it is paid, and stays. Where that one is
// disputed too, each goes when its own two weeks are over.
func TestAnotherChangeBesideADisputedOne(t *testing.T) { // PAY-D10, PAY-R13, design E28, E32, N6
	t.Parallel()
	for name, tc := range map[string]struct{ first, both, second []string }{
		"an extra, then a bigger plan": {[]string{"small", "mail"}, []string{"big", "mail"}, []string{"big"}},
		"a bigger plan, then an extra": {[]string{"big"}, []string{"big", "mail"}, []string{"small", "mail"}},
	} {
		for _, card := range []stripetest.Card{stripetest.Good, stripetest.Disputed} {
			t.Run(fmt.Sprintf("%s, both disputed %v", name, card == stripetest.Disputed), func(t *testing.T) {
				t.Parallel()
				x := aDispute{came: []string{"small"}, to: tc.first}.isDisputedOn(t, midApril)
				x.leapsTo(x.r, aprilThe(8, 12, 0))
				x.changesWith(card, tc.both...)
				x.leapsTo(x.r, overMidApril.Add(-time.Minute))
				x.is("PAY-D10 a minute before the two weeks of the first are over it has", x.gets(0), has(tc.both))
				x.leapsTo(x.r, overMidApril.Add(time.Minute))
				x.is("PAY-D10 with the two weeks of the first over it has", x.gets(0), has(tc.second))
				stays := tc.second
				if card == stripetest.Disputed {
					x.leapsTo(x.r, overMidApril.Add(3*day-time.Minute))
					x.is("PAY-D10 a minute before those of the second are over it has", x.gets(0), has(tc.second))
					x.leapsTo(x.r, overMidApril.Add(3*day+time.Minute))
					stays = []string{"small"}
				}
				x.isOnly("in the end", stays)
				x.leapsTo(x.r, inMay)
				x.isOnly("in May", stays)
				x.costsInMay("after both", stays)
			})
		}
	}
}

// ---- what is said ----

// TestADisputedChangeSaysWhatGoes, in the notice and on the page, also once the month has turned: the extra
// that stops or the plan that they go back to, with the day. After it nothing is said, and they can add it
// again.
func TestADisputedChangeSaysWhatGoes(t *testing.T) { // PAY-D10, PAY-R13, PAY-AC26, design E32, N3, N4
	t.Parallel()
	for name, d := range disputes {
		for _, at := range []time.Time{midApril, inMarch} {
			t.Run(name+", since "+at.Format("January 2"), func(t *testing.T) {
				t.Parallel()
				whoPays(t, strings.Join(d.came, " "), func(t *testing.T, b *buyer) {
					b.itIs(at)
					customer := b.standing(0).Customer
					b.paysWith(customer, stripetest.Disputed)
					b.changesTo(b.standing(0).Subscription, d.to...)
					b.paysWith(customer, stripetest.Good)
					b.hearsAll()
					b.lastsUntilDone()
					since, ends := at.Format("January 2"), at.Add(14*day).Format("January 2")
					looks := []time.Time{at.Add(time.Hour), at.Add(8 * day)}
					for _, look := range looks {
						b.itIs(look)
						on := "on " + look.Format("January 2")
						notice := "The payment of " + since + " is disputed. All works until " + ends + ", " + d.notice
						if all := b.opens(ada, thePlan).all(); !strings.Contains(all, notice) || !strings.Contains(all, "See what happens") {
							t.Errorf("N3 %s no notice says %q: %.400s", on, notice, all)
						}
						g := b.opens(ada, toFix)
						b.reads("N3 "+on, g, "Your payment is disputed", "The payment of "+since+" is disputed, and the bank has taken the money back until that is decided.",
							since+" The payment was disputed. Everything still works.", ends+" "+d.onPage, "not: goes to the", "not: email stops", "not: Fix your payment")
						if got := pressedOn(g); len(got) != 0 {
							t.Errorf("design E32 %s the page has the buttons %q", on, got)
						}
					}
					b.itIs(at.Add(14*day + time.Hour))
					b.lastsUntilDone()
					b.is("PAY-D10 after it it has", b.gets(0), has(d.came))
					b.reads("N4 after it", b.opens(ada, thePlan), "not: disputed", "not: Your plan has ended")
					again := b.extraPage()
					if name != "an extra" {
						again = b.payFor(d.to[0])
					}
					if g := b.opens(ada, again); !strings.Contains(g.body, "<form") || g.code != 200 || g.says("again from") {
						t.Errorf("N4 it can't be added again: %d, to %q: %s", g.code, g.to, g.words)
					}
				})
			})
		}
	}
}

// TestTheMonthIsDisputedBesideAChange, so that the notice and the page speak of the first plan.
func TestTheMonthIsDisputedBesideAChange(t *testing.T) { // PAY-D10, design E32, N2, N3
	t.Parallel()
	owingAt(t, stripetest.Disputed, func(t *testing.T, b *buyer, customer string) {
		b.itIs(midApril)
		b.changesTo(b.standing(0).Subscription, "big", "mail")
		b.hearsAll()
		b.lastsUntilDone()
		b.reads("N2", b.opens(ada, toFix), "The payment of April 1 is disputed", "April 15 zz-name 0 goes to the Start plan. Email and agents stop. Nothing is deleted.", "not: goes back")
	})
}

// TestTheEmailOfADisputedChangeSaysWhatGoes, with the day, and nothing of the first plan where they don't
// go to it.
func TestTheEmailOfADisputedChangeSaysWhatGoes(t *testing.T) { // PAY-D10, PAY-AC41, PAY-AC26, design E32, N3, O4
	t.Parallel()
	for name, d := range disputes {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			x := paying(t, midApril, stripetest.Good, d.came...)
			x.called(0, "Boxworks")
			x.changesWith(stripetest.Disputed, d.to...)
			all := slices.DeleteFunc(slices.Clone(x.letters), func(one aLetter) bool { return !strings.HasPrefix(one.to, "zz-ada") })
			if len(all) != 1 {
				t.Fatalf("PAY-AC41 Ada has %d emails, want one", len(all))
			}
			l := all[0]
			x.is("PAY-AC41 the email is called", l.subject, "Your payment is disputed")
			x.is("PAY-AC41 it says", bare(l.Intro), "The payment of April 5 is disputed, and the bank has taken the money back until that is decided. On April 19 "+d.email)
			if l.Button == nil || l.Button.Text != "See your payment" {
				t.Errorf("PAY-AC41 the button is %+v", l.Button)
			}
			hosted.SaysTheSame(t, name, l.Letter)
		})
	}
}
