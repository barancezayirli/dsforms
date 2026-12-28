package hosted_test

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// A plan that ends since its money went back, in the two states where that is easily taken for
// something else (T27 of phase 3): a month that a credit paid a part of, and a change that was all
// there is left. What is expected comes from planning/specs/payments.md (PAY-R13, PAY-AC29) and the
// design's E28 and E32. The driver is in turn_grid_test.go and turn_test.go.

// ofApril says how much went back of what April was charged, all in all.
func (x ready) ofApril() (cents int) {
	x.t.Helper()
	for _, one := range x.partsBack() {
		cents += one
	}
	return cents
}

// backByHandOfApril is somebody at Stripe who gives back so much of April, or with 0 all that is left.
func (x ready) backByHandOfApril(cents int) {
	x.t.Helper()
	x.paysBack(x.customer, 0, cents)
	x.heard(x.r)
	x.r.minute()
}

// TestAMonthWithACreditInItEndsWithItsMoney: what was paid of April beside a credit all went back, by
// hand or by the bank. The plan ends, as with any other month. A part of it changes nothing.
func TestAMonthWithACreditInItEndsWithItsMoney(t *testing.T) { // PAY-AC29, PAY-R13, PAY-D10, design E32
	t.Parallel()
	for name, tc := range map[string]struct {
		card stripetest.Card
		does func(x ready)
		goes bool // on
	}{
		"given back whole": {stripetest.Good, func(x ready) { x.backByHandOfApril(0) }, false},
		"in two parts": {stripetest.Good, func(x ready) {
			x.backByHandOfApril(300)
			x.stillHas("PAY-AC29 with a part of it back", x.subscription)
			x.backByHandOfApril(0)
		}, false},
		"all but a cent": {stripetest.Good, func(x ready) { x.backByHandOfApril(899) }, true},
		"a lost dispute": {stripetest.Disputed, func(x ready) { x.stripe.Decides(x.customer, "lost"); x.heard(x.r) }, false},
		"a won dispute":  {stripetest.Disputed, func(x ready) { x.stripe.Decides(x.customer, "won"); x.heard(x.r) }, true},
	} {
		for credit, cents := range map[string]int{"a line of April": 900, "what March left on the balance": 1000} {
			t.Run(name+", the credit is "+credit, func(t *testing.T) {
				t.Parallel()
				x := paying(t, march.Add(day), stripetest.Good, "small", "mail")
				month := time.April
				x.credits(cents)
				if cents == 1000 { // more than April asks for: 9.00 are left for May
					x.credits(1700)
					x.leapsTo(x.r, april)
					month = time.May
				}
				x.paysWith(x.customer, tc.card)
				x.leapsTo(x.r, time.Date(2027, month, 3, 12, 0, 0, 0, time.UTC))
				x.heard(x.r)
				if all := x.sums(x.customer); all[len(all)-1] != 900 || len(all) != 2 {
					t.Fatalf("taken were %v, want 900 beside the credit, or this tests nothing", all)
				}
				x.at(time.Date(2027, month, 10, 12, 0, 0, 0, time.UTC))
				x.r.minute()
				tc.does(x)
				x.r.minute()
				if tc.goes {
					x.stillHas("PAY-AC29 with 9.00 beside a credit", x.subscription)
					return
				}
				x.isOver(x.r, "PAY-AC29 with all that was paid of it back", x.customer, x.subscription)
			})
		}
	}
}

// hasABalance is a credit that somebody at Stripe gave them, which no line of an invoice says.
func (x ready) hasABalance(cents int) {
	x.t.Helper()
	x.stripe.Does("POST", "customers/"+x.customer, "balance", fmt.Sprint(-cents))
}

// changedBack are Small, and Big that was given back on the last evening of March while Stripe took
// no change: April asks for 33.00, less a credit. It is April 2, and the service hasn't looked yet.
func changedBack(credit int, gives func(x ready, cents int)) func(t *testing.T) ready {
	return func(t *testing.T) ready {
		t.Helper()
		x := paying(t, march.Add(day), stripetest.Good, "small")
		x.changesTo(x.subscription, "big")
		x.heard(x.r)
		if credit > 0 {
			gives(x, credit)
		}
		x.at(lateInMarch)
		x.paysBack(x.customer, 0, 0)
		x.at(turnMoments["April 2"])
		if got, _ := x.paidFor(aprilBegins, mayBegins); got != 3300-credit {
			t.Fatalf("Stripe took %d for April, want %d, or this tests nothing", got, 3300-credit)
		}
		x.hears(x.r)
		return x
	}
}

// goesOnWithSmall fails unless of April 22.00 went back in one piece, and the plan goes on.
func (x ready) goesOnWithSmall(r *running, what string) {
	x.t.Helper()
	x.leapsTo(r, turnMoments["April 9"].Add(day))
	if got := x.partsBack(); !slices.Equal(got, []int{2200}) {
		x.t.Errorf("%s of April went back %v, want 2200 once", what, got)
	}
	x.leapsTo(r, inMay)
	x.is(what+" in May it has", x.gets(0), onSmall)
	x.is(what+" in May at Stripe it is", x.status(x.subscription), "active")
	if got, times := x.paidFor(mayBegins, mayBegins.AddDate(0, 1, 0)); got != 1100 || times != 1 {
		x.t.Errorf("%s for May %d was paid with %d payments, want 1100", what, got, times)
	}
}

// TestWhatWeGaveBackOurselvesEndsNothing: a credit had paid 11.00 of April, so that the 22.00 which
// were too much are all that was charged. Also for a program that was started since, and for one that
// was stopped at any request on the way.
func TestWhatWeGaveBackOurselvesEndsNothing(t *testing.T) { // PAY-AC29, PAY-AC32, PAY-R13, T27 I1
	t.Parallel()
	for name, gives := range credited {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			x := changedBack(1100, gives)(t)
			x.r.minute()
			x.r.minute()
			x.is("T27 I1 with 22.00 back it has", x.gets(0), onSmall)
			x.r.stops()
			r := x.opens()
			if len(x.stripe.News()) > x.told {
				x.hears(r)
			}
			r.minute()
			x.goesOnWithSmall(r, "T27 I1")

			atEachStop(t, changedBack(1100, gives), func(_ *testing.T, stopped string, r *running, x ready) {
				x.goesOnWithSmall(r, "T27 I1 "+stopped)
			})
		})
	}
}

// credited are the two ways in which somebody at Stripe gives a credit.
var credited = map[string]func(x ready, cents int){
	"a line of April": func(x ready, cents int) { x.credits(cents) }, "the balance": func(x ready, cents int) { x.hasABalance(cents) },
}

// TestTheRestByHandAfterOursEndsIt: we gave back what was too much of April, and then somebody at
// Stripe the rest of it. With that all of it is back, and the plan ends, with a credit in it or not.
func TestTheRestByHandAfterOursEndsIt(t *testing.T) { // PAY-AC29, PAY-R13, T27 I1
	t.Parallel()
	for name, gives := range credited {
		for _, credit := range []int{0, 500} {
			t.Run(fmt.Sprintf("%d by %s", credit, name), func(t *testing.T) {
				t.Parallel()
				x := changedBack(credit, gives)(t)
				x.r.minute()
				x.r.minute()
				if got := x.ofApril(); got != 2200 {
					t.Fatalf("T27 I1 of April %d went back, want 2200", got)
				}
				x.at(turnMoments["April 9"])
				x.r.minute()
				x.is("T27 I1 with 22.00 back it has", x.gets(0), onSmall)
				x.backByHandOfApril(0)
				x.isOver(x.r, "PAY-AC29 with the rest back by hand", x.customer, x.subscription)
				if got := x.ofApril(); got != 3300-credit {
					t.Errorf("PAY-AC29 of April %d went back, want all of %d", got, 3300-credit)
				}
			})
		}
	}
}

// TestTheSameSumByHandEndsIt: before the service looked, somebody at Stripe gave back all that April
// was charged, which is just what it would have given back itself.
func TestTheSameSumByHandEndsIt(t *testing.T) { // PAY-AC29, PAY-R13, T27 I1
	t.Parallel()
	for name, gives := range credited {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			x := changedBack(1100, gives)(t)
			x.backByHandOfApril(0)
			x.isOver(x.r, "PAY-AC29 with 22.00 back by hand", x.customer, x.subscription)
		})
	}
}

// onlyEmailIsLeft are Small, then Email, and from the 1st on the first plan with Email alone. Then the
// payment of Email goes back, on the last evening of March.
func onlyEmailIsLeft(t *testing.T) ready {
	t.Helper()
	x := paying(t, march.Add(day), stripetest.Good, "small")
	x.changesTo(x.subscription, "small", "mail")
	x.must(x.client.ChangeLater(t.Context(), "zz-notes", x.subscription, x.priced("mail")))
	x.heard(x.r)
	x.at(lateInMarch)
	x.r.minute()
	x.paysBack(x.customer, 0, 0)
	return x
}

// hasEnded fails unless nothing is left of it from the 1st on: at Stripe, here, and of the money.
func (x ready) hasEnded(r *running, what string) {
	x.t.Helper()
	x.leapsTo(r, turnMoments["April 9"].Add(day))
	if is := x.standing(0); is.State != pay.Ended {
		x.t.Errorf("%s it stands as %v for %v, want ended", what, is.State, is.Prices)
	}
	x.isOver(r, what, x.customer, x.subscription)
	if got, _ := x.paidFor(aprilBegins, mayBegins.AddDate(0, 1, 0)); got != 0 {
		x.t.Errorf("%s %d is paid from April on, want nothing", what, got)
	}
	if told := x.toOwners(); len(told) > 1 {
		x.t.Errorf("%s the owner is told %q, want once at most", what, told)
	}
}

// TestAChangeThatWasAllThereIsLeft: with its money back nothing is to be paid from the 1st on, so the
// plan ends then, whenever it is first seen. What April was charged goes back.
func TestAChangeThatWasAllThereIsLeft(t *testing.T) { // PAY-AC29, PAY-R13, design E28, T27 I1, I2
	t.Parallel()
	x := onlyEmailIsLeft(t)
	x.heard(x.r)
	x.r.minute()
	x.is("design E28 until the 1st it has", x.gets(0), onSmall)
	x.hasEnded(x.r, "T27 I1 seen at once")
	if _, times := x.paidFor(aprilBegins, mayBegins); times != 0 {
		t.Errorf("T27 I1 seen at once April was charged %d times", times)
	}

	for _, seen := range []string{"April 1 05:00", "April 1 10:30", "April 2", "April 9"} {
		t.Run("seen "+seen, func(t *testing.T) {
			t.Parallel()
			x := onlyEmailIsLeft(t)
			x.r.stops()
			x.at(turnMoments[seen])
			r := x.opens()
			x.heard(r)
			r.minute()
			if turnMoments[seen].After(monthTurns) {
				x.is("T27 I2 it has", x.gets(0), onStart)
				x.is("T27 I2 at Stripe it is", x.status(x.subscription), "canceled")
			}
			x.hasEnded(r, "T27 I2")
		})
	}
}

// TestStoppedWhereAChangeWasAllThereIsLeft, at each request that it takes: on the evening on which it
// went back, and once April was charged.
func TestStoppedWhereAChangeWasAllThereIsLeft(t *testing.T) { // PAY-AC29, PAY-AC32, PAY-R13, T27 I1, I2
	t.Parallel()
	for name, at := range map[string]time.Time{"before the turn": lateInMarch, "after it": turnMoments["April 2"]} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			atEachStop(t, func(t *testing.T) ready {
				x := onlyEmailIsLeft(t)
				x.at(at)
				x.hears(x.r)
				return x
			}, func(_ *testing.T, stopped string, r *running, x ready) { x.hasEnded(r, "T27 I2 "+stopped) })
		})
	}
}

// endsBesideADraft is Small with a credit, whose March went back in its last evening. The service sees
// it at 10:20 of the 1st, when Stripe has made April and not charged it. With the end it never is.
func endsBesideADraft(credit int, gives func(x ready, cents int)) func(t *testing.T) ready {
	return func(t *testing.T) ready {
		t.Helper()
		x := paying(t, march.Add(day), stripetest.Good, "small")
		gives(x, credit)
		x.at(lateInMarch)
		x.paysBack(x.customer, 0, 0)
		x.at(aprilThe(1, 10, 20))
		rows, _ := x.stripe.Does("GET", "invoices", "customer", x.customer, "limit", "1")["data"].([]any)
		if is := rows[0].(map[string]any)["status"]; is != "draft" {
			t.Fatalf("April is %v at 10:20, want a draft, or this tests nothing", is)
		}
		x.hears(x.r)
		return x
	}
}

// keepsItsCredit fails unless the plan is over, April cost nothing, and they have all of their credit.
// Of the balance a draft takes nothing (tried at the real Stripe on 2026-12-25), so nothing is to be put
// back. A line of April went onto it, and is lost with it unless it goes onto the balance, once.
func (x ready) keepsItsCredit(r *running, what string, credit int, kept bool) {
	x.t.Helper()
	var ours []int
	if !kept {
		ours = []int{credit}
	}
	for _, to := range []time.Time{aprilThe(2, 12, 0), aprilThe(5, 12, 0), aprilThe(12, 12, 0)} {
		if to.After(x.now()) {
			x.leapsTo(r, to)
		}
		r.minute()
		on := what + " on " + x.now().Format("January 2")
		if got := x.rests(); !slices.Equal(got, ours) {
			x.t.Errorf("%s these went onto the balance by us: %v, want %v", on, got, ours)
		}
		x.is(on+" they have on the balance", fmt.Sprint(x.balance()), fmt.Sprint(credit))
		if got, times := x.paidFor(aprilBegins, mayBegins); got != 0 || times != 0 {
			x.t.Errorf("%s %d is paid of April with %d payments, want nothing", on, got, times)
		}
	}
	x.isOver(r, what, x.customer, x.subscription)
	x.is(what+", in May they have on the balance", fmt.Sprint(x.balance()), fmt.Sprint(credit))
}

// TestAPlanThatEndsBesideADraftKeepsItsCredit, where it is less than the month and where it is more:
// looked at again for days, started again without the news of it, and stopped at each request.
func TestAPlanThatEndsBesideADraftKeepsItsCredit(t *testing.T) { // PAY-AC29, PAY-AC32, PAY-R13, design E32, T27 I1
	t.Parallel()
	for name, gives := range credited {
		for _, credit := range []int{900, 2900} {
			kept := name == "the balance"
			what := fmt.Sprintf("PAY-R13 with %d by %s", credit, name)
			t.Run(fmt.Sprintf("%d by %s", credit, name), func(t *testing.T) {
				t.Parallel()
				x := endsBesideADraft(credit, gives)(t)
				x.r.minute()
				x.r.minute()
				x.keepsItsCredit(x.r, what, credit, kept)
			})
			t.Run(fmt.Sprintf("%d by %s, started again", credit, name), func(t *testing.T) {
				t.Parallel()
				x := endsBesideADraft(credit, gives)(t)
				x.r.minute()
				x.r.stops()
				x.unheard()
				x.at(aprilThe(4, 12, 0))
				x.keepsItsCredit(x.opens(), what+", started again on April 4", credit, kept)
			})
		}
		t.Run("stopped, by "+name, func(t *testing.T) {
			t.Parallel()
			atEachStop(t, endsBesideADraft(900, gives), func(_ *testing.T, stopped string, r *running, x ready) {
				x.keepsItsCredit(r, "PAY-AC32 "+stopped, 900, name == "the balance")
			})
		})
	}
}
