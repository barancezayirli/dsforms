package hosted_test

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// What the build of T67 decided by itself about a month that is over, and about a pause that stays (phase 6). The
// other tests are in paid_silence_test.go and paid_grid_test.go.

// TestWhatWasPaidForOneThatIsReplacedIsNotLost: it was ended by hand, and another one was bought before the night.
func TestWhatWasPaidForOneThatIsReplacedIsNotLost(t *testing.T) { // LCH-R15, design E19
	t.Parallel()
	s, r, all := manyPay(t, 1)
	s.goesOnTo(r, marchThe(30, 6, 0))
	x := &aShape{shop: s, r: r, customer: s.standing(0).Customer, subscription: all[0]}
	x.undoes()
	x.endsByHand()
	x.passes()
	x.buysAgain(0, x.customer, "small")
	x.heard()
	for range 9 {
		s.sleeps(r)
	}
	s.isNamed("LCH-R15 nine nights later", 0, ofSmall)
}

// TestWhatWasThereBetweenOurTurnAndStripes: Big is bought on the 1st before Stripe turns the month, and Small is
// chosen for after it. Both are of the month that is over here already.
func TestWhatWasThereBetweenOurTurnAndStripes(t *testing.T) { // LCH-R15
	t.Parallel()
	s, r, all := manyPay(t, 1)
	s.goesOnTo(r, marchThe(31, 6, 0))
	x := &aShape{shop: s, r: r, customer: s.standing(0).Customer, subscription: all[0]}
	s.sleeps(r)
	s.at(aprilThe(1, 7, 0))
	x.changesTo(x.subscription, "big")
	x.heard()
	x.passes()
	x.later("small")
	x.failsTheNight()
	for range 9 {
		s.sleeps(r)
	}
	s.isNamed("LCH-R15 nine nights later", 0)
}

// TestAPauseThatStaysIsToldOnce: it is of no suspension that the log has, and Stripe doesn't take for days that it ends.
func TestAPauseThatStaysIsToldOnce(t *testing.T) { // LCH-R15, design E8c, E19
	t.Parallel()
	s, r, _, subscriptions := bothPay(t)
	putBack := s.copies()
	s.suspends(0)
	r.turn()
	r = putBack(r)
	s.unheard()
	mended := s.stripe.Breaks("POST /v1/subscriptions/*", stripetest.Away)
	for range 4 {
		s.at(s.now().Add(time.Hour))
		_ = s.lookedAt(r, 0) // which fails each time
		s.sleeps(r)
	}
	s.pausedIs("while Stripe doesn't take it", true, subscriptions[0])
	s.isNamed("LCH-R15 while Stripe doesn't take it", 0, aPauseOfOurs)
	mended()
	for range 9 {
		s.sleeps(r)
	}
	s.pausedIs("design E8c in the end", false, subscriptions[0])
	s.isNamed("LCH-R15 in the end", 0, aPauseOfOurs)
}

// TestOnePlanAfterAnotherInAMonthThatIsFree: April isn't charged since it was suspended over its 1st, and then one plan
// takes the place of another, twice.
func TestOnePlanAfterAnotherInAMonthThatIsFree(t *testing.T) { // LCH-R15
	t.Parallel()
	s, r := opensAt(t, 1, march)
	s.sells("huge", "Huge", 9900, "formward=plan place=4 forms=51 users=41 submissions=910 held_days=29 emails=610 agents=yes")
	x := &aShape{shop: s, r: r}
	x.has("small", "mail")
	overTheFirst(x)
	x.passes()
	x.changesTo(x.subscription, "big", "mail")
	x.heard()
	x.passes()
	x.changesTo(x.subscription, "huge", "mail")
	x.heard()
	for range 9 {
		s.sleeps(r)
	}
	s.isNamed("LCH-R15 nine nights later", 0)
}

// ---- what the check of the build adds ----

// TestAMonthWaitsADayForTheBillOfTheNext: what there was in March is told by what April began with. That bill was given up,
// and after a day nobody waits for it any more: then it is told by what there is now.
func TestAMonthWaitsADayForTheBillOfTheNext(t *testing.T) { // LCH-R15
	t.Parallel()
	for gone, want := range map[bool][]string{true: {ofSmall, "paid nothing, has Small"}, false: {"paid nothing, has Big"}} {
		t.Run(fmt.Sprintf("what was bought is gone %v", gone), func(t *testing.T) {
			t.Parallel()
			s, r, all := manyPay(t, 1)
			s.goesOnTo(r, marchThe(31, 6, 0))
			x := &aShape{shop: s, r: r, customer: s.standing(0).Customer, subscription: all[0]}
			if gone {
				x.undoes()
			} else {
				x.changesTo(x.subscription, "big")
				x.unheard()
			}
			x.failsTheNight()
			s.paysWith(x.customer, stripetest.Refused)
			s.at(aprilThe(1, 12, 0))
			x.heard()
			s.stripe.Does("POST", "invoices/"+s.stripe.Does("GET", "subscriptions/"+all[0])["latest_invoice"].(string)+"/void")
			x.heard()
			s.is("given up, Stripe says", s.status(all[0]), "active")
			s.sleeps(r)
			s.at(aprilThe(2, 9, 50))
			r.round()
			s.isNamed("LCH-R15 ten minutes before the day is over", 0)
			s.at(aprilThe(2, 10, 10))
			r.round()
			s.isToldEachOnce("LCH-R15 ten minutes after the day is over", 0, want...)
			for range 9 {
				s.sleeps(r)
			}
			s.isToldEachOnce("LCH-R15 nine nights later", 0, want...)
		})
	}
}

// TestTheSameOfTwoMonthsIsOneLineInOneEmail, and each month has its own where a night lies between them.
func TestTheSameOfTwoMonthsIsOneLineInOneEmail(t *testing.T) { // LCH-R15, design E19
	t.Parallel()
	for between, want := range map[bool][]string{false: {ofSmall}, true: {ofSmall, ofSmall}} {
		t.Run(fmt.Sprintf("a night between them %v", between), func(t *testing.T) {
			t.Parallel()
			s, r, all := manyPay(t, 1)
			s.goesOnTo(r, marchThe(31, 6, 0))
			x := &aShape{shop: s, r: r, customer: s.standing(0).Customer, subscription: all[0]}
			x.undoes()
			x.failsTheNight()
			s.at(aprilThe(1, 12, 0))
			if between {
				s.sleeps(r)
				x.passes()
			}
			x.undoes()
			for range 9 {
				s.sleeps(r)
			}
			s.isNamed("LCH-R15 nine nights later", 0, want...)
		})
	}
}

// TestOfOnePlanAfterAnotherTheLastIsMissed: both are gone, and the second had taken the place of the first.
func TestOfOnePlanAfterAnotherTheLastIsMissed(t *testing.T) { // LCH-R15
	t.Parallel()
	for _, free := range []bool{true, false} {
		t.Run(fmt.Sprintf("in a month that is free %v", free), func(t *testing.T) {
			t.Parallel()
			s, r := opensAt(t, 1, march)
			s.sells("huge", "Huge", 9900, "formward=plan place=4 forms=51 users=41 submissions=910 held_days=29 emails=610 agents=yes")
			x := &aShape{shop: s, r: r}
			x.has("small", "mail")
			if free {
				overTheFirst(x)
			}
			x.passes()
			x.changesTo(x.subscription, "big", "mail")
			x.heard()
			x.passes()
			x.changesTo(x.subscription, "huge", "mail")
			x.isMovedByHand(x.subscription, "small")
			x.unheard()
			s.sleeps(r)
			s.sleeps(r)
			paid := "paid Huge and Email, has Small and Email"
			if free { // and nobody paid for Email
				paid = "paid Huge, has Small and Email"
			}
			s.isToldOnce("LCH-R15 two nights later", 0, paid, "paid Huge and Email, has Small and Email")
		})
	}
}

// TestOneThatEndedIsAskedAboutUntilItIsJudged, and no longer: its last month went back whole, or Stripe has it no more.
// Another one is told of in the same night.
func TestOneThatEndedIsAskedAboutUntilItIsJudged(t *testing.T) { // LCH-R15, PAY-R16
	t.Parallel()
	for name, does := range map[string]func(x *aShape){
		"all of its month went back": func(x *aShape) {
			x.undoes()
			x.paysBack(x.customer, 0, 0)
			x.paysBack(x.customer, 1, 0)
			x.endsByHand()
		},
		"Stripe has it no more": func(x *aShape) {
			x.undoes()
			x.endsByHand()
			x.stripe.Forgets(x.subscription)
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s, r, all := manyPay(t, 2)
			s.goesOnTo(r, marchThe(24, 6, 0))
			x := &aShape{shop: s, r: r, customer: s.standing(0).Customer, subscription: all[0]}
			does(x)
			s.isMovedByHand(all[1], "big")
			s.unheard()
			s.sleeps(r)
			s.isNamed("LCH-AC14 of another one", 1, ofBig)
			s.sleeps(r)
			since := len(s.stripe.Asked())
			for range 9 {
				s.sleeps(r)
			}
			if of, _ := s.askedOf(since); of[x.subscription] {
				t.Error("PAY-R16 nights later it is still asked about, and there is nothing more to learn")
			}
			s.isNamed("LCH-R15 nights later", 0)
			s.isNamed("LCH-AC14 of another one, nights later", 1, ofBig)
		})
	}
}

// TestKilledInTheNightThatJudgesAMonth that is over: the next night goes on where it was. It is told twice only where the
// email had gone out before the kill.
func TestKilledInTheNightThatJudgesAMonth(t *testing.T) { // LCH-R15, design E19
	t.Parallel()
	killedAnywhere(t, func(t *testing.T) *shop {
		s, r, all := manyPay(t, 1)
		s.goesOnTo(r, marchThe(31, 6, 0))
		x := &aShape{shop: s, r: r, customer: s.standing(0).Customer, subscription: all[0]}
		x.undoes()
		x.failsTheNight()
		s.at(aprilThe(1, 12, 0))
		s.hears(r) // the 1st is still to be looked at
		r.stops()
		s.at(aprilThe(2, 3, 30))
		return s
	}, func(r *running) { r.LookAtStripe(context.Background()); r.Round(context.Background()) }, func(t *testing.T, s *shop) {
		before := len(s.named(0))
		r := s.opens()
		for range 4 {
			s.sleeps(r)
		}
		if got := s.named(0); len(got) < 1 || len(got) > 1+before || slices.ContainsFunc(got, func(line string) bool { return line != ofSmall }) {
			t.Errorf("LCH-R15 told %d times before the kill, it was told %q in the end, want %q once, and once more at most where it had gone out", before, got, ofSmall)
		}
	})
}

// TestWhatDiffersIsReadOnceMoreBeforeItIsTold: somebody put it right between the two reads of one night. Where the second one
// fails nothing is told, and a later night tells what is so then.
func TestWhatDiffersIsReadOnceMoreBeforeItIsTold(t *testing.T) { // LCH-R15, LCH-AC14, design E19
	t.Parallel()
	for name, tc := range map[string]struct {
		over  bool // it differs in the month that is over, and not in the one that is running
		right bool // it is put right between the two
		fails bool // the second one, and all after it
		want  []string
	}{
		"put right":                                 {false, true, false, nil},
		"put right, and the second read fails":      {false, true, true, nil},
		"the second read fails":                     {false, false, true, []string{ofBig}},
		"over, and its money is back":               {true, true, false, nil},
		"over, its money is back, and a read fails": {true, true, true, nil},
		"over, and the second read fails":           {true, false, true, []string{ofSmall}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s, r, all := manyPay(t, 1)
			x := &aShape{shop: s, r: r, customer: s.standing(0).Customer, subscription: all[0]}
			if tc.over {
				s.goesOnTo(r, marchThe(31, 6, 0))
				x.undoes()
				x.failsTheNight()
				s.at(aprilThe(1, 12, 0))
				x.heard()
			} else {
				s.isMovedByHand(all[0], "big")
				s.unheard()
			}
			r.stops()
			way := &between{to: s.stripe.Transport()}
			r = s.starts(setup{till: s.clientBy(way)})
			reads := 0
			way.from(func(n int) (cut, lost bool) {
				if way.requests()[n-1] != "GET /v1/subscriptions/"+all[0] {
					return false, false
				}
				if reads++; reads == 2 && tc.right {
					if tc.over {
						x.paysBack(x.customer, 1, 0)
					} else {
						s.isMovedByHand(all[0], "small")
					}
					s.unheard()
				}
				return reads > 1 && tc.fails, false
			})
			s.sleeps(r)
			if reads < 2 {
				t.Fatalf("it was read %d times, so this tests nothing", reads)
			}
			if tc.right || tc.fails {
				s.isNamed("LCH-R15 in that night", 0)
			}
			way.from(nil)
			for range 8 { // one night in seven asks about each, whatever is known of it
				s.sleeps(r)
			}
			s.isNamed("LCH-R15 eight nights later", 0, tc.want...)
		})
	}
}

// TestAMonthWaitsAlsoWhereTheNextOneIsFree: it was suspended over the turn, so that April has no bill, and something
// was bought in it all the same, which is right.
func TestAMonthWaitsAlsoWhereTheNextOneIsFree(t *testing.T) { // LCH-R15, design E8, E19
	t.Parallel()
	s, r, all := manyPay(t, 1)
	s.goesOnTo(r, marchThe(31, 6, 0))
	x := &aShape{shop: s, r: r, customer: s.standing(0).Customer, subscription: all[0]}
	x.undoes()
	s.suspends(0)
	r.turn()
	s.at(aprilThe(1, 12, 0))
	x.heard()
	s.restores(0)
	r.turn()
	x.heard()
	s.at(s.now().Add(time.Hour))
	x.changesTo(x.subscription, "small", "mail")
	x.heard()
	for range 9 {
		s.sleeps(r)
	}
	s.isNamed("LCH-R15 nine nights later", 0, ofSmall)
}

// TestWhatIsFoundWhileTheEmailGoesOutIsToldTheNextNight: a look lifts a pause that nobody here knows of in that moment.
func TestWhatIsFoundWhileTheEmailGoesOutIsToldTheNextNight(t *testing.T) { // LCH-R15, design E8c, E19
	t.Parallel()
	s, r, subscriptions := manyPay(t, 1)
	s.at(s.now().Add(time.Hour))
	s.isMovedByHand(subscriptions[0], "big")
	s.unheard()
	meets := 0
	s.answersInTurn(func(line string) error {
		if strings.Contains(line, theyDiffer) {
			if meets++; meets == 1 {
				s.must(s.client.Pause(context.Background(), subscriptions[0], s.now().Add(-time.Minute)))
				s.must(r.Look(context.Background(), s.ids[0])) // not to its end, which this email is a part of
			}
		}
		return nil
	})
	s.sleeps(r)
	if meets != 1 {
		t.Fatalf("%d emails went out, so this tests nothing", meets)
	}
	s.pausedIs("design E8c after that look", false, subscriptions[0])
	s.isNamed("LCH-AC14 in that night", 0, ofBig)
	for range 9 {
		s.sleeps(r)
	}
	s.isNamed("LCH-R15 nine nights later", 0, ofBig, ofBig+", paused at Stripe")
}

// TestOneThatIsAlreadyBeingPutRightIsNotNamed: a purchase that came late is undone by the looks, and one whose month went back
// is ended by them. Each says so itself where Stripe doesn't take it.
func TestOneThatIsAlreadyBeingPutRightIsNotNamed(t *testing.T) { // LCH-R15, PAY-R13, PAY-R14, design E19
	t.Parallel()
	nights := func(x *shop, r *running, mended func()) {
		for range 2 {
			x.sleeps(r)
			x.isNamed("LCH-R15 while Stripe doesn't take it", 0)
		}
		mended()
		for range 9 {
			x.sleeps(r)
		}
		x.isNamed("LCH-R15 nine nights after it does", 0)
	}
	for name, of := range map[string]aLate{"a cheaper one came late": cheaperLate, "a dearer one came late": dearerLate} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			x := cameLate(t, of, noPost)
			nights(x.shop, x.r, x.mended)
		})
	}
	t.Run("its month went back, and what was bought in it is still to go back", func(t *testing.T) {
		t.Parallel()
		s, r, all := manyPay(t, 1)
		s.goesOnTo(r, marchThe(24, 12, 0))
		s.changesTo(all[0], "big")
		s.at(s.now().Add(time.Hour))
		s.hears(r)
		customer := s.standing(0).Customer
		s.paysBack(customer, 1, 0)
		mended := s.stripe.Breaks("POST /v1/refunds", stripetest.Away)
		s.hears(r)
		s.is("while Stripe doesn't take it, of its money", s.money(customer), "2 taken, 1 back")
		nights(s, r, mended)
		s.is("PAY-R13 in the end of its money", s.money(customer), "2 taken, 2 back")
	})
	t.Run("its month went back", func(t *testing.T) {
		t.Parallel()
		s, r, all := manyPay(t, 1)
		s.goesOnTo(r, marchThe(24, 12, 0))
		mended := s.stripe.Breaks("DELETE *", stripetest.Away)
		s.paysBack(s.standing(0).Customer, 0, 0)
		s.at(s.now().Add(time.Hour))
		s.hears(r)
		s.is("while it can't be ended, Stripe says", s.status(all[0]), "active")
		nights(s, r, mended)
	})
}

// TestAMonthOfWhichNothingWasKept: a copy is put back from before they paid for the first time. What is gone of that month
// is told as what couldn't be judged, once, and not from more than forty days back. What April began with is right.
func TestAMonthOfWhichNothingWasKept(t *testing.T) { // LCH-R15, LCH-AC14, design E19
	t.Parallel()
	for name, tc := range map[string]struct {
		buys string // on March 31 for the first time
		does func(x *aShape)
		back time.Time // when the copy is put back
		want []string
	}{
		"it is gone": {"small", (*aShape).undoes, aprilThe(2, 12, 0), []string{unjudged}},
		"it is there": {"small", func(x *aShape) {
			x.changesTo(x.subscription, "big")
			x.heard()
		}, aprilThe(2, 12, 0), nil},
		"what they bought first is gone": {"big", func(x *aShape) {
			x.isMovedByHand(x.subscription, "small")
			x.unheard()
		}, aprilThe(2, 12, 0), []string{unjudged}},
		"it is gone, six weeks after it": {"small", (*aShape).undoes, aprilThe(2, 12, 0).Add(45 * day), nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s, r := opensAt(t, 1, march)
			putBack := s.copies()
			s.goesOnTo(r, marchThe(31, 6, 0))
			x := &aShape{shop: s, r: r}
			x.has(tc.buys)
			x.passes()
			tc.does(x)
			r.stops()
			s.at(tc.back)
			r = putBack(r)
			for range 12 {
				s.sleeps(r)
			}
			s.isNamed("LCH-R15 twelve nights later", 0, tc.want...)
			s.is("and Stripe says", s.status(x.subscription), "active")
		})
	}
}

// TestAMonthAfterTwoSuspensionsIsPaidLikeAnyOther: the second one began while Stripe hadn't taken the end of the first. May is
// given up, and neither of them is why.
func TestAMonthAfterTwoSuspensionsIsPaidLikeAnyOther(t *testing.T) { // LCH-R15, design E8, E19
	t.Parallel()
	s, r, _, all := bothPay(t)
	s.suspends(0)
	r.turn()
	mended := s.stripe.Breaks("POST /v1/subscriptions/*", stripetest.Away)
	s.restores(0)
	r.turn()
	s.pausedIs("while Stripe doesn't take the restore", true, all[0])
	s.at(s.now().Add(time.Hour))
	s.suspends(0)
	r.turn()
	mended()
	s.at(s.now().Add(time.Hour))
	s.restores(0)
	r.turn()
	s.pausedIs("after both", false, all[0])
	s.goesOnTo(r, aprilThe(28, 12, 0))
	s.isNamed("LCH-R15 until then", 0)
	s.paysWith(s.standing(0).Customer, stripetest.Refused)
	s.goesOnTo(r, mayFirst)
	s.hears(r)
	r.minute()
	s.stripe.Does("POST", "invoices/"+s.stripe.Does("GET", "subscriptions/"+all[0])["latest_invoice"].(string)+"/void")
	s.hears(r)
	r.minute()
	s.is("given up, Stripe says", s.status(all[0]), "active")
	for range 9 {
		s.sleeps(r)
	}
	s.isNamed("LCH-R15 nine nights later", 0, "paid nothing, has Small and Email")
}

// TestTheSameOfASecondSubscriptionIsToldAnew: the first one was ended by hand after it was told of, and that is over with it.
func TestTheSameOfASecondSubscriptionIsToldAnew(t *testing.T) { // LCH-R15, design E19
	t.Parallel()
	s, r, all := manyPay(t, 1)
	x := &aShape{shop: s, r: r, customer: s.standing(0).Customer, subscription: all[0]}
	x.passes()
	s.isMovedByHand(all[0], "big")
	s.unheard()
	s.sleeps(r)
	s.isNamed("LCH-AC14 of the first one", 0, ofBig)
	x.passes()
	x.endsByHand()
	s.sleeps(r)
	x.passes()
	x.subscription = s.buysAgain(0, x.customer, "small")
	x.heard()
	x.passes()
	s.isMovedByHand(x.subscription, "big")
	s.unheard()
	for range 9 {
		s.sleeps(r)
	}
	s.isNamed("LCH-AC14 of both", 0, ofBig, ofBig)
}

// TestWhatWasFoundOfASuspendedOneIsToldOnceItIsOpenAgain: no email went out before it was suspended.
func TestWhatWasFoundOfASuspendedOneIsToldOnceItIsOpenAgain(t *testing.T) { // LCH-R15, design E8, E19
	t.Parallel()
	s, r, all := manyPay(t, 2)
	s.goesOnTo(r, marchThe(24, 12, 0))
	x := &aShape{shop: s, r: r, customer: s.standing(0).Customer, subscription: all[0]}
	x.undoes()
	x.refusesTheNight()
	x.passes()
	s.suspends(0)
	r.turn()
	x.passes()
	s.isMovedByHand(all[1], "big")
	s.unheard()
	for range 2 {
		s.sleeps(r)
	}
	s.isNamed("LCH-R15 while it is suspended", 0)
	s.isNamed("LCH-AC14 of the other one", 1, ofBig)
	x.passes()
	s.restores(0)
	r.turn()
	for range 9 {
		s.sleeps(r)
	}
	s.isNamed("LCH-R15 once it is open again", 0, ofSmall)
}

// ---- an earlier subscription that the bank has not decided about ----

// takesAnother ends the subscription by hand and buys another one on the same day, for Small.
func (x *aShape) takesAnother() {
	x.t.Helper()
	x.endsByHand()
	x.passes()
	x.subscription = x.buysAgain(0, x.customer, "small")
	x.heard()
	x.isSo("the second one is the one that counts", x.standing(0).Subscription == x.subscription && x.standing(0).State == pay.Active)
}

// earlierOnes are ways in which the first of two came to its end. The second one comes after it.
var earlierOnes = map[string]func(x *aShape){
	"nothing is open of it": func(x *aShape) {
		x.has("small")
		x.goesTo(marchThe(22, 12, 0))
		x.takesAnother()
	},
	"Stripe has it no more": func(x *aShape) {
		x.has("small")
		x.goesTo(marchThe(22, 12, 0))
		first := x.subscription
		x.takesAnother()
		x.stripe.Forgets(first)
	},
	"the bank has not decided about it": func(x *aShape) {
		x.isDisputedAtOnce()
		x.takesAnother()
	},
	"the bank decided for it, after it had counted as lost": func(x *aShape) {
		x.isDisputedAtOnce()
		x.takesAnother()
		x.goesTo(aprilThe(8, 12, 0))
		x.decides(true)
		x.heard()
	},
}

// isDisputedAtOnce pays for Small with a card whose bank takes it back, and with a good one from then on.
func (x *aShape) isDisputedAtOnce() {
	x.t.Helper()
	x.customer, x.subscription = x.stripe.Bought(x.ids[0], stripetest.Disputed, x.priced("small")...)
	x.paysWith(x.customer, stripetest.Good)
	x.heard()
	x.isSo("it is disputed", x.standing(0).Disputed)
	x.goesTo(marchThe(22, 12, 0))
}

// TestAnEarlierOneThatWaitsForTheBankHoldsNothingUp: what is gone of the second one is told the next night.
func TestAnEarlierOneThatWaitsForTheBankHoldsNothingUp(t *testing.T) { // LCH-R15, LCH-AC14, design E19
	t.Parallel()
	for name, does := range earlierOnes {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s, r := opensAt(t, 1, march)
			x := &aShape{shop: s, r: r}
			does(x)
			s.sleeps(r)
			s.sleeps(r)
			s.isNamed("LCH-R15 before anything is gone", 0)
			x.passes()
			x.undoes()
			s.sleeps(r)
			s.isNamed("LCH-AC14 the next night", 0, ofSmall)
			for range 9 {
				s.sleeps(r)
			}
			s.isNamed("LCH-R15 ten nights later", 0, ofSmall)
		})
	}
}

// TestWhatWasPaidForAnEarlierOneIsJudgedOnceTheBankHasDecided, though something newer was judged meanwhile.
func TestWhatWasPaidForAnEarlierOneIsJudgedOnceTheBankHasDecided(t *testing.T) { // LCH-R15, design E19
	t.Parallel()
	for won, want := range map[bool][]string{true: {ofSmall, "paid Big and Email, has Small and Email"}, false: {ofSmall}} {
		t.Run(fmt.Sprintf("the bank decides for it %v", won), func(t *testing.T) {
			t.Parallel()
			s, r := opensAt(t, 1, march)
			x := &aShape{shop: s, r: r}
			x.has("small", "mail")
			x.changes(stripetest.Disputed, "big", "mail")
			x.isSo("it is disputed", x.standing(0).Disputed)
			x.passes()
			s.isMovedByHand(x.subscription, "small")
			s.unheard()
			x.takesAnother()
			s.sleeps(r)
			x.passes()
			x.undoes()
			s.sleeps(r)
			s.isNamed("LCH-AC14 while the bank hasn't decided", 0, ofSmall)
			x.passes()
			s.decides(won)
			x.heard()
			for range 9 {
				s.sleeps(r)
			}
			s.isNamed("LCH-R15 nine nights after the bank has decided", 0, want...)
		})
	}
}

// ---- what a night found and could not confirm ----

// foundUnpaid are differences that no payment shows, and what is told of each.
var foundUnpaid = map[string]struct {
	does func(s *shop, subscription string)
	want string
}{
	"another plan by hand": {func(s *shop, subscription string) { s.isMovedByHand(subscription, "big") }, ofBig},
	"a pause by hand": {func(s *shop, subscription string) {
		s.stripe.Does("POST", "subscriptions/"+subscription, "pause_collection[behavior]", "void")
	}, "paid Small, has Small, paused at Stripe"},
}

// TestWhatANightFoundAndCouldNotConfirmIsForTheNextNight, of whoever it is: there are eight, and one night in seven asks
// about each whatever is known of it.
func TestWhatANightFoundAndCouldNotConfirmIsForTheNextNight(t *testing.T) { // LCH-R15, LCH-AC14, design E8, E19
	t.Parallel()
	const many = 8
	for found, one := range foundUnpaid {
		for _, heard := range []bool{false, true} {
			for _, way := range []string{"the second read fails", "it is suspended as the night looks", "it is suspended between the two reads"} {
				t.Run(fmt.Sprintf("%s, heard of by day %v, %s", found, heard, way), func(t *testing.T) {
					t.Parallel()
					s, r, all := manyPay(t, many)
					s.goesOnTo(r, marchThe(24, 12, 0)) // whose nights judge what they paid
					for _, subscription := range all {
						one.does(s, subscription)
					}
					if heard {
						s.hears(r)
						r.catchesUp()
					}
					s.unheard()
					r.stops()
					between := &between{to: s.stripe.Transport()}
					r = s.starts(setup{till: s.clientBy(between)})
					reads := map[string]int{}
					between.from(func(n int) (cut, lost bool) {
						for i, subscription := range all {
							if between.requests()[n-1] != "GET /v1/subscriptions/"+subscription {
								continue
							}
							reads[subscription]++
							switch at := reads[subscription]; way {
							case "the second read fails":
								return at > 1, false
							case "it is suspended as the night looks":
								if at == 1 {
									s.suspends(i)
								}
							default:
								if at == 2 {
									s.suspends(i)
								}
							}
						}
						return false, false
					})
					s.sleeps(r)
					between.from(nil)
					var met []int // those that this night came to
					for n, subscription := range all {
						if reads[subscription] > 0 {
							met = append(met, n)
							s.isNamed("LCH-R15 in that night", n)
						}
					}
					if way != "the second read fails" {
						s.at(s.now().Add(time.Hour))
						r.turn()
						for _, n := range met {
							s.restores(n)
						}
						r.turn()
					}
					s.sleeps(r)
					if len(met) == 0 {
						t.Fatal("nobody was asked about, so this tests nothing")
					}
					for _, n := range met {
						s.isNamed("LCH-AC14 the next night", n, one.want)
					}
				})
			}
		}
	}
}

// TestOneThatStripeRefusesEachNightIsAskedOnceANight, and by day not at all. Once it is answered it is told if it is so still,
// and else nobody asks about it any more but on its own night of the week.
func TestOneThatStripeRefusesEachNightIsAskedOnceANight(t *testing.T) { // LCH-R15, PAY-R16, design E19, E24
	t.Parallel()
	for found, one := range foundUnpaid {
		for _, gone := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, gone by then %v", found, gone), func(t *testing.T) {
				t.Parallel()
				s, r, all := manyPay(t, 2)
				s.goesOnTo(r, marchThe(22, 12, 0)) // whose nights judge what they paid
				one.does(s, all[0])
				s.unheard()
				r.stops()
				way := &between{to: s.stripe.Transport()}
				r = s.starts(setup{till: s.clientBy(way)})
				reads, mended := 0, func() {}
				way.from(func(n int) (cut, lost bool) {
					if way.requests()[n-1] == "GET /v1/subscriptions/"+all[0] {
						if reads++; reads == 2 {
							mended = s.stripe.Breaks("GET /v1/subscriptions/"+all[0], stripetest.Refuses)
						}
					}
					return false, false
				})
				s.sleeps(r)
				way.from(nil)
				if reads != 2 {
					t.Fatalf("it was read %d times, so this tests nothing", reads)
				}
				asked := func(does func()) (times int) {
					since := len(s.stripe.Asked())
					does()
					for _, one := range s.stripe.Asked()[since:] {
						if one.Method == http.MethodGet && one.Path == "/v1/subscriptions/"+all[0] {
							times++
						}
					}
					return times
				}
				var nights []int
				for range 4 {
					if n := asked(func() { s.at(s.now().Add(time.Hour)); r.minute(); r.minute() }); n != 0 {
						t.Errorf("PAY-R16 by day it is asked about %d times, want not at all", n)
					}
					nights = append(nights, asked(func() { s.sleeps(r) }))
				}
				if !slices.Equal(nights, []int{1, 1, 1, 1}) {
					t.Errorf("LCH-R15 in four nights that refuse it is asked about %v times, want once in each", nights)
				}
				s.isNamed("LCH-R15 while Stripe refuses it", 0)
				mended()
				if gone {
					s.isMovedByHand(all[0], "small")
					s.stripe.Does("POST", "subscriptions/"+all[0], "pause_collection", "")
					s.unheard()
					s.sleeps(r)
					s.isNamed("LCH-R15 it is right again", 0)
					nights = nil
					for range 4 { // until April 1, which has them all asked about
						nights = append(nights, asked(func() { s.sleeps(r) }))
					}
					if slices.Max(nights) > 1 || len(slices.DeleteFunc(nights, func(n int) bool { return n == 0 })) > 1 {
						t.Errorf("PAY-R16 it is right, and in four nights it is asked about %v times, want once on one of them at most", nights)
					}
					return
				}
				s.sleeps(r)
				s.isNamed("LCH-AC14 the first night that Stripe answers", 0, one.want)
				for range 5 {
					s.sleeps(r)
				}
				s.isNamed("LCH-R15 five nights later", 0, one.want)
			})
		}
	}
}
