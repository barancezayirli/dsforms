package hosted_test

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// A payment that a night has seen is judged, or named as one that couldn't be: silence is never the end (T67 of phase
// 6, after its review). The other tests are in paid_night_test.go and paid_unheard_test.go.

// unjudged is what is told of a payment whose month is over, where nobody can say any more what there was in it.
const unjudged = "paid in a month that is over, which couldn't be judged in time"

// isToldOnce fails unless whoever runs the service was told one thing of organization n, and it is one of these.
func (s *shop) isToldOnce(what string, n int, oneOf ...string) {
	s.t.Helper()
	if got := s.named(n); len(got) != 1 || !slices.Contains(oneOf, got[0]) {
		s.t.Errorf("%s whoever runs the service was told %q of number %d, want one of %q, once", what, got, n, oneOf)
	}
}

// failsTheNight has Stripe answer nothing about any one subscription for a night.
func (x *aShape) failsTheNight() {
	x.t.Helper()
	mended := x.stripe.Breaks("GET /v1/subscriptions/*", stripetest.Away)
	x.sleeps(x.r)
	mended()
}

// undoes has it pay for Big, and be put back at Stripe, with no news of either.
func (x *aShape) undoes() {
	x.t.Helper()
	x.isUndone(x.subscription, func() { x.changesTo(x.subscription, "big") })
}

// endsByHand is somebody at Stripe who ends it at once, and the news of it.
func (x *aShape) endsByHand() {
	x.t.Helper()
	x.stripe.Does("DELETE", "subscriptions/"+x.subscription)
	x.heard()
	x.isSo("it has ended", x.standing(0).State == pay.Ended)
}

// lostOverTheTurn is what became of one that pays for Small, in the last hours of March and after it, and what whoever
// runs the service has to hear of it. A month that is over is held beside what they had here at its end. Only a copy
// that was put back has nothing of that.
var lostOverTheTurn = map[string]struct {
	does   func(x *aShape)
	oneOf  []string // one of these is told, once
	silent bool     // is right, too
}{
	"Stripe is away for the last night": {func(x *aShape) {
		x.undoes()
		x.failsTheNight()
	}, []string{ofSmall}, false},
	"the last night fails for that one alone": {func(x *aShape) {
		x.undoes()
		mended := x.stripe.Breaks("GET /v1/subscriptions/"+x.subscription, stripetest.Fails)
		x.sleeps(x.r)
		mended()
	}, []string{ofSmall}, false},
	"the program is off for three nights": {func(x *aShape) {
		x.undoes()
		x.r.stops()
		x.at(x.now().Add(3 * day))
		x.r = x.opens()
	}, []string{ofSmall}, false},
	"the last night fails, and the new month is heard of by day": {func(x *aShape) {
		x.undoes()
		x.failsTheNight()
		x.at(aprilThe(1, 12, 0))
		x.heard()
	}, []string{ofSmall}, false},
	"the last night fails, and the next look is before the new month is paid": {func(x *aShape) {
		x.undoes()
		x.failsTheNight()
		x.at(aprilThe(1, 10, 30))
		x.r.round()
	}, []string{ofSmall}, false},
	"it is suspended until the new month": {func(x *aShape) {
		x.undoes()
		x.suspends(0)
		x.r.turn()
		x.unheard()
		x.sleeps(x.r)
		x.at(aprilThe(3, 12, 0))
		x.restores(0)
		x.r.turn()
	}, []string{ofSmall}, false},
	"the last night fails, and it has ended with the month": {func(x *aShape) {
		x.undoes()
		x.must(x.client.CancelAtEnd(x.t.Context(), "zz-ends", x.subscription))
		x.unheard()
		x.failsTheNight()
	}, []string{ofSmall}, false},

	"a copy from before it is put back, and it is gone": {func(x *aShape) {
		putBack := x.copies()
		x.undoes()
		x.at(aprilThe(2, 12, 0))
		x.r = putBack(x.r)
	}, []string{ofSmall, unjudged}, false},
	"it was asked about in the last night, and is gone before the turn": {func(x *aShape) {
		x.at(aprilThe(1, 3, 30))
		x.r.round()
		x.at(aprilThe(1, 9, 0))
		x.undoes()
	}, []string{ofSmall}, false},

	"it is bought again in the new month": {func(x *aShape) {
		x.undoes()
		x.failsTheNight()
		x.at(aprilThe(1, 12, 0))
		x.changesTo(x.subscription, "big")
		x.heard()
	}, []string{ofSmall}, false},
	"it ends with the month, and the end is heard of by day": {func(x *aShape) {
		x.undoes()
		x.must(x.client.CancelAtEnd(x.t.Context(), "zz-ends", x.subscription))
		x.unheard()
		x.failsTheNight()
		x.at(aprilThe(1, 12, 0))
		x.heard()
	}, []string{ofSmall}, false},
	"it is ended by hand on the same evening": {func(x *aShape) {
		x.undoes()
		x.endsByHand()
	}, []string{ofSmall}, false},
	"it is ended by hand in the middle of a month": {func(x *aShape) {
		x.goesTo(aprilThe(8, 12, 0))
		x.undoes()
		x.endsByHand()
	}, []string{ofSmall}, false},

	// ---- and the month was right ----
	"it is ended by hand": {func(x *aShape) { x.endsByHand() }, nil, true},
	"what was bought is there, and it is ended by hand": {func(x *aShape) {
		x.changesTo(x.subscription, "big")
		x.heard()
		x.passes()
		x.endsByHand()
	}, nil, true},
	"an extra of long ago stops with the 1st, and a plan of the last evening stays": {func(x *aShape) {
		x.changesTo(x.subscription, "small", "mail")
		x.heard()
		x.goesTo(aprilThe(30, 6, 0))
		x.changesTo(x.subscription, "big", "mail")
		x.heard()
		x.passes()
		x.later("big")
		x.failsTheNight()
		x.at(mayFirst.Add(12 * time.Hour))
		x.heard()
	}, nil, true},
	"what was bought is there, and nobody told us": {func(x *aShape) {
		x.changesTo(x.subscription, "big")
		x.unheard()
		x.failsTheNight()
	}, []string{ofSmall, unjudged}, true},
	"what was bought right before the turn is there, and nobody told us": {func(x *aShape) {
		x.at(aprilThe(1, 3, 30))
		x.r.round()
		x.at(aprilThe(1, 9, 0))
		x.changesTo(x.subscription, "big")
		x.unheard()
	}, []string{ofSmall, unjudged}, true},
	"what was bought right before the turn is there": {func(x *aShape) {
		x.at(aprilThe(1, 9, 0))
		x.changesTo(x.subscription, "big")
		x.heard()
	}, nil, true},
	"what was bought is there, and it is suspended until the new month": {func(x *aShape) {
		x.changesTo(x.subscription, "big")
		x.heard()
		x.passes()
		x.suspends(0)
		x.r.turn()
		x.goesTo(aprilThe(3, 12, 0))
		x.restores(0)
		x.r.turn()
	}, nil, true},
	"what was bought is there until the 1st, and it is suspended until the new month": {func(x *aShape) {
		x.changesTo(x.subscription, "big")
		x.heard()
		x.passes()
		x.later("small")
		x.suspends(0)
		x.r.turn()
		x.goesTo(aprilThe(3, 12, 0))
		x.restores(0)
		x.r.turn()
	}, nil, true},
	"a copy from before it is put back, and it is there": {func(x *aShape) {
		putBack := x.copies()
		x.changesTo(x.subscription, "big")
		x.heard()
		x.at(aprilThe(2, 12, 0))
		x.r = putBack(x.r)
	}, []string{unjudged}, true},
	"what was bought is there until the 1st, and the new month is heard of by day": {func(x *aShape) {
		x.changesTo(x.subscription, "big")
		x.heard()
		x.passes()
		x.later("small")
		x.failsTheNight()
		x.at(aprilThe(1, 12, 0))
		x.heard()
	}, nil, true},
	"what was bought is there until the 1st, and the program is off for three nights": {func(x *aShape) {
		x.changesTo(x.subscription, "big")
		x.heard()
		x.passes()
		x.later("small")
		x.r.stops()
		x.at(x.now().Add(3 * day))
		x.r = x.opens()
	}, nil, true},
	"what was bought is there, and the last night fails": {func(x *aShape) {
		x.changesTo(x.subscription, "big")
		x.heard()
		x.failsTheNight()
	}, nil, true},
	"what was bought is there until the 1st, and the last night fails": {func(x *aShape) {
		x.changesTo(x.subscription, "big")
		x.heard()
		x.passes()
		x.later("small")
		x.failsTheNight()
	}, nil, true},
	"what was bought is there, ends with the month, and the last night fails": {func(x *aShape) {
		x.changesTo(x.subscription, "big")
		x.heard()
		x.passes()
		x.ends()
		x.failsTheNight()
	}, nil, true},
}

// TestWhatWasPaidInAMonthThatIsOverIsNotLost: no night could look at it before the month was over.
func TestWhatWasPaidInAMonthThatIsOverIsNotLost(t *testing.T) { // LCH-R15, LCH-AC14, design E19
	t.Parallel()
	for name, one := range lostOverTheTurn {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s, r, all := manyPay(t, 1)
			s.goesOnTo(r, marchThe(31, 6, 0))
			x := &aShape{shop: s, r: r, customer: s.standing(0).Customer, subscription: all[0]}
			one.does(x)
			ends := func(what string) {
				t.Helper()
				if one.silent && len(s.named(0)) == 0 {
					return
				}
				if one.oneOf == nil {
					s.isNamed(what, 0)
				} else {
					s.isToldOnce(what, 0, one.oneOf...)
				}
			}
			s.sleeps(x.r)
			s.sleeps(x.r)
			ends("LCH-R15 two nights later")
			for range 12 {
				s.sleeps(x.r)
			}
			ends("LCH-R15 two weeks later")
		})
	}
}

// TestAFirstPurchaseThatIsUndoneIsNotLost: they paid for the first time on the last evening of the month.
func TestAFirstPurchaseThatIsUndoneIsNotLost(t *testing.T) { // LCH-R15, LCH-AC14, design E19
	t.Parallel()
	for undone, want := range map[bool][]string{true: {ofSmall}, false: nil} {
		t.Run(fmt.Sprintf("undone %v", undone), func(t *testing.T) {
			t.Parallel()
			s, r := opensAt(t, 2, march)
			s.buys(1, "small")
			s.hears(r)
			r.minute()
			s.goesOnTo(r, marchThe(31, 12, 0))
			x := &aShape{shop: s, r: r}
			x.customer, x.subscription = s.buys(0, "big")
			if undone {
				s.isMovedByHand(x.subscription, "small")
			}
			x.heard()
			x.failsTheNight()
			s.at(aprilThe(1, 12, 0))
			x.heard()
			for range 9 {
				s.sleeps(r)
			}
			s.isNamed("LCH-R15 nine nights later", 0, want...)
		})
	}
}

// TestWhatWasJudgedInTimeIsNotNamedOnceItsMonthIsOver, also where the last night of the month fails.
func TestWhatWasJudgedInTimeIsNotNamedOnceItsMonthIsOver(t *testing.T) { // LCH-R15, design E19
	t.Parallel()
	s, r, all := manyPay(t, 2)
	s.goesOnTo(r, marchThe(24, 6, 0))
	x := &aShape{shop: s, r: r, customer: s.standing(0).Customer, subscription: all[0]}
	x.undoes()
	s.sleeps(r)
	s.isNamed("LCH-AC14 the next night", 0, ofSmall)
	s.goesOnTo(r, marchThe(31, 6, 0))
	x.failsTheNight()
	for range 14 {
		s.sleeps(r)
	}
	s.isNamed("LCH-R15 two weeks into the new month", 0, ofSmall)
	s.isNamed("LCH-R15 of the one that is right", 1)
}

// cannotTell are looks that can say nothing of one that pays for Small, whose Big was undone, and how that is over.
var cannotTell = map[string]func(x *aShape) (over func()){
	"it is suspended": func(x *aShape) func() {
		x.undoes()
		x.suspends(0)
		x.r.turn()
		return func() { x.restores(0); x.r.turn() }
	},
	"its restore is under way": func(x *aShape) func() {
		x.undoes()
		x.suspends(0)
		x.r.turn()
		x.isSo("it is paused", x.isPausedThere(x.subscription))
		mended := x.stripe.Breaks("POST /v1/subscriptions/*", stripetest.Away)
		x.restores(0)
		x.r.turn()
		x.isSo("Stripe hasn't taken the restore", x.isPausedThere(x.subscription))
		return func() { mended(); x.r.turn() }
	},
	"it is disputed": func(x *aShape) func() {
		x.changes(stripetest.Disputed, "big")
		x.isSo("it is disputed", x.standing(0).Disputed)
		x.isMovedByHand(x.subscription, "small")
		x.unheard()
		return func() { x.decides(true); x.heard() }
	},
	"its month isn't paid yet": func(x *aShape) func() {
		x.goesTo(marchThe(31, 20, 0))
		x.sleeps(x.r)
		x.at(aprilThe(1, 10, 20))
		x.undoes()
		x.at(aprilThe(1, 10, 40)) // the month is charged at 11
		x.r.round()
		return func() { x.at(aprilThe(1, 12, 0)) }
	},
}

// TestALookThatCanTellNothingIsNotTheLast: what was paid is held beside what is there once that can be told.
func TestALookThatCanTellNothingIsNotTheLast(t *testing.T) { // LCH-R15, design E19
	t.Parallel()
	for name, does := range cannotTell {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s, r, all := manyPay(t, 1)
			s.goesOnTo(r, marchThe(24, 6, 0))
			x := &aShape{shop: s, r: r, customer: s.standing(0).Customer, subscription: all[0]}
			over := does(x)
			if s.now().Before(aprilThe(1, 0, 0)) {
				s.sleeps(r)
				s.sleeps(r)
			}
			s.isNamed("LCH-R15 while nothing can be told", 0)
			s.at(s.now().Add(time.Hour))
			over()
			s.sleeps(r)
			s.sleeps(r)
			s.isNamed("LCH-R15 two nights after it is over", 0, ofSmall)
			for range 8 {
				s.sleeps(r)
			}
			s.isNamed("LCH-R15 ten nights after it is over", 0, ofSmall)
		})
	}
}

// ---- a month that nobody paid ----

// TestAMonthThatWasNeverPaidIsTold: the bill of the month was given up by hand at Stripe, which goes on as if it were
// paid. The next month is charged as any other.
func TestAMonthThatWasNeverPaidIsTold(t *testing.T) { // LCH-R15, design E19
	t.Parallel()
	const told = "paid nothing, has Small"
	for _, how := range []string{"void", "mark_uncollectible"} {
		for _, news := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s, with news %v", how, news), func(t *testing.T) {
				t.Parallel()
				s, r, all := manyPay(t, 2)
				s.goesOnTo(r, marchThe(28, 12, 0))
				customer := s.standing(0).Customer
				s.paysWith(customer, stripetest.Refused)
				s.goesOnTo(r, aprilThe(1, 12, 0))
				s.hears(r)
				r.minute()
				if s.standing(0).Failed.IsZero() {
					t.Fatal("April isn't missing, so this tests nothing")
				}
				s.sleeps(r)
				s.isNamed("LCH-R15 while it is only failing", 0)
				s.at(s.now().Add(6 * time.Hour))
				bill := s.stripe.Does("GET", "subscriptions/"+all[0])["latest_invoice"].(string)
				if got := s.stripe.Does("POST", "invoices/"+bill+"/"+how); got["error"] != nil {
					t.Fatalf("Stripe refuses it: %v", got["error"])
				}
				s.is("given up, Stripe says", s.status(all[0]), "active")
				s.paysWith(customer, stripetest.Good)
				if news {
					s.hears(r)
					r.minute()
				} else {
					s.unheard()
				}
				s.sleeps(r)
				s.sleeps(r)
				s.isNamed("LCH-R15 two nights after it was given up", 0, told)
				s.goesOnTo(r, mayFirst.Add(3*day))
				s.is("in May there are", s.money(customer), "2 taken, 0 back")
				s.isNamed("LCH-R15 in May, which is paid", 0, told)
				s.isNamed("LCH-R15 of the one that paid", 1)
			})
		}
	}
}

// TestAMonthThatHasJustBegunIsNotCalledUnpaid: for an hour its bill is a draft.
func TestAMonthThatHasJustBegunIsNotCalledUnpaid(t *testing.T) { // LCH-R15
	t.Parallel()
	s, r, _ := manyPay(t, 2)
	s.goesOnTo(r, aprilThe(1, 9, 0))
	s.at(aprilThe(1, 10, 30))
	r.round()
	s.isNamed("LCH-R15 before the month is charged", 0)
	for range 3 {
		s.sleeps(r)
	}
	s.isNamed("LCH-R15 once it is paid", 0)
	s.isNamed("LCH-R15 once it is paid", 1)
}

// TestAMonthCountsAsUnpaidADayAfterItBegan at Stripe, on the 1st at 10:00, and not before.
func TestAMonthCountsAsUnpaidADayAfterItBegan(t *testing.T) { // LCH-R15
	t.Parallel()
	s, r, all := manyPay(t, 1)
	s.goesOnTo(r, marchThe(28, 12, 0))
	s.paysWith(s.standing(0).Customer, stripetest.Refused)
	s.goesOnTo(r, aprilThe(1, 12, 0))
	s.hears(r)
	r.minute()
	s.stripe.Does("POST", "invoices/"+s.stripe.Does("GET", "subscriptions/"+all[0])["latest_invoice"].(string)+"/void")
	s.hears(r)
	r.minute()
	s.is("given up, Stripe says", s.status(all[0]), "active")
	s.sleeps(r)
	s.isNamed("LCH-R15 in the night after the 1st", 0)
	s.at(aprilThe(2, 9, 50))
	r.round()
	s.isNamed("LCH-R15 ten minutes before the day is over", 0)
	s.at(aprilThe(2, 10, 10))
	r.round()
	s.isNamed("LCH-R15 ten minutes after the day is over", 0, "paid nothing, has Small")
}

// TestTwoDifferencesAtOnceAreEachToldOnce: something is gone that was paid in the month that is over, and this month
// there is something that nobody paid. Once the first is judged, the second is no news.
func TestTwoDifferencesAtOnceAreEachToldOnce(t *testing.T) { // LCH-R15, design E19
	t.Parallel()
	s, r, all := manyPay(t, 1)
	s.goesOnTo(r, marchThe(31, 6, 0))
	x := &aShape{shop: s, r: r, customer: s.standing(0).Customer, subscription: all[0]}
	x.undoes()
	x.failsTheNight()
	s.at(aprilThe(1, 12, 0))
	s.isMovedByHand(all[0], "big")
	s.unheard()
	s.sleeps(r)
	s.isToldEachOnce("LCH-R15 the next night", 0, ofBig, ofSmall)
	for range 9 {
		s.sleeps(r)
	}
	s.isToldEachOnce("LCH-R15 ten nights later", 0, ofBig, ofSmall)
}

// ---- a pause that is lifted by day ----

// TestAPauseThatADayLiftsIsToldAtNight: the copy that was put back knows nothing of it, and somebody is looked at
// before the night comes.
func TestAPauseThatADayLiftsIsToldAtNight(t *testing.T) { // LCH-R15, design E8c, E19
	t.Parallel()
	for _, anew := range []bool{false, true} {
		t.Run(fmt.Sprintf("starts anew %v", anew), func(t *testing.T) {
			t.Parallel()
			s, r, _, subscriptions := bothPay(t)
			putBack := s.copies()
			s.suspends(0)
			r.turn()
			s.pausedIs("suspended", true, subscriptions[0]) // or this tests nothing
			r = putBack(r)
			s.unheard()
			s.at(s.now().Add(time.Hour))
			s.must(s.lookedAt(r, 0))
			s.pausedIs("design E8c by day", false, subscriptions[0]) // or this tests nothing
			if anew {
				r.stops()
				r = s.opens()
			}
			s.sleeps(r)
			const told = "paid Small and Email, has Small and Email, paused at Stripe"
			s.isNamed("LCH-R15 the next night", 0, told)
			for range 8 {
				s.sleeps(r)
			}
			s.isNamed("LCH-R15 nine nights later", 0, told)
			s.isNamed("LCH-R15 of the other one", 1)
		})
	}
}

// TestALatePauseOfALoggedSuspensionIsNotTold: what was asked for the suspension lands right after the restore, and
// the log says how that came.
func TestALatePauseOfALoggedSuspensionIsNotTold(t *testing.T) { // LCH-R15, design E8c, E19
	t.Parallel()
	for _, byDay := range []bool{true, false} {
		t.Run(fmt.Sprintf("found by day %v", byDay), func(t *testing.T) {
			t.Parallel()
			s, r, _, subscriptions := bothPay(t)
			lands := s.stripe.Late("POST /v1/subscriptions/*", "pause_collection[behavior]")
			s.suspends(0)
			r.turn()
			s.restores(0)
			r.turn()
			lands()
			s.pausedIs("once it landed", true, subscriptions[0]) // or this tests nothing
			s.unheard()
			if byDay {
				s.must(s.lookedAt(r, 0))
				s.pausedIs("design E8c by day", false, subscriptions[0])
			}
			for range 9 {
				s.sleeps(r)
			}
			s.pausedIs("design E8c nine nights later", false, subscriptions[0])
			s.isNamed("LCH-R15 nine nights later", 0)
		})
	}
}

// TestALatePauseLongAfterItsRestoreIsNotTold: it is one of a suspension that the log has, however late it lands.
func TestALatePauseLongAfterItsRestoreIsNotTold(t *testing.T) { // LCH-R15, design E8c, E19
	t.Parallel()
	s, r, _, subscriptions := bothPay(t)
	lands := s.stripe.Late("POST /v1/subscriptions/*", "pause_collection[behavior]")
	s.suspends(0)
	r.turn()
	s.restores(0)
	r.turn()
	s.goesOnTo(r, s.now().AddDate(0, 0, 9))
	lands()
	s.pausedIs("once it landed", true, subscriptions[0]) // or this tests nothing
	s.unheard()
	for range 9 {
		s.sleeps(r)
	}
	s.pausedIs("design E8c nine nights later", false, subscriptions[0])
	s.isNamed("LCH-R15 nine nights later", 0)
}

const aPauseOfOurs = "paid Small and Email, has Small and Email, paused at Stripe"

// TestAPauseOfASecondSuspensionThatACopyDoesNotKnowIsTold, though the copy knows of a first one and of its restore.
func TestAPauseOfASecondSuspensionThatACopyDoesNotKnowIsTold(t *testing.T) { // LCH-R15, design E8c, E19
	t.Parallel()
	for name, tc := range map[string]struct {
		later time.Duration // the copy, after the restore
		waits bool          // Stripe hasn't taken the restore when the copy is made
	}{
		"of the same hour":                       {0, false},
		"a day later":                            {day, false},
		"of while the charge still had to go on": {0, true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s, r, _, subscriptions := bothPay(t)
			s.suspends(0)
			r.turn()
			s.at(s.now().Add(time.Hour))
			mended := func() {}
			if tc.waits {
				mended = s.stripe.Breaks("POST /v1/subscriptions/*", stripetest.Away)
			}
			s.restores(0)
			r.turn()
			s.pausedIs("restored", tc.waits, subscriptions[0])
			s.at(s.now().Add(tc.later))
			putBack := s.copies()
			mended()
			s.at(s.now().Add(time.Hour))
			r.turn()
			s.pausedIs("restored in the end", false, subscriptions[0])
			s.suspends(0)
			r.turn()
			s.pausedIs("suspended again", true, subscriptions[0]) // or this tests nothing
			r = putBack(r)
			s.unheard()
			for range 9 {
				s.sleeps(r)
			}
			s.pausedIs("design E8c open, as the copy says", false, subscriptions[0])
			s.isNamed("LCH-R15 nine nights later", 0, aPauseOfOurs)
		})
	}
}

// TestAPauseWithoutItsMomentIsTold: the mark of an earlier program says "yes", and not of which suspension it is.
func TestAPauseWithoutItsMomentIsTold(t *testing.T) { // LCH-R15, design E8c, E19
	t.Parallel()
	s, r, _, subscriptions := bothPay(t)
	s.suspends(0)
	r.turn()
	s.at(s.now().Add(time.Hour))
	s.restores(0)
	r.turn()
	s.at(s.now().Add(time.Hour))
	if got := s.stripe.Does("POST", "subscriptions/"+subscriptions[0], "pause_collection[behavior]", "void", "metadata[formward_pause]", "yes"); got["error"] != nil {
		t.Fatalf("Stripe refuses it: %v", got["error"])
	}
	s.unheard()
	for range 9 {
		s.sleeps(r)
	}
	s.pausedIs("design E8c it is ours, and", false, subscriptions[0])
	s.isNamed("LCH-R15 nine nights later", 0, aPauseOfOurs)
}

// ---- found, and not told yet ----

// refusesTheNight has the mail server take no email about what differs for a night.
func (x *aShape) refusesTheNight() {
	x.t.Helper()
	x.answersInTurn(func(line string) error {
		if strings.Contains(line, theyDiffer) {
			return errors.New("zz the mail server is away")
		}
		return nil
	})
	x.sleeps(x.r)
	x.answers(nil)
}

// isToldEachOnce fails unless each of these was told of organization n in one line of its own or beside another.
func (s *shop) isToldEachOnce(what string, n int, want ...string) {
	s.t.Helper()
	var told []string
	for _, line := range s.named(n) {
		told = append(told, strings.Split(line, "; ")...)
	}
	if slices.Sort(told); !slices.Equal(told, slices.Sorted(slices.Values(want))) {
		s.t.Errorf("%s whoever runs the service was told %q of number %d, want each of %q once", what, told, n, want)
	}
}

// foundNotTold is what comes after a night that has found something, whose email the mail server refused.
var foundNotTold = map[string]struct {
	inMarch bool // it is found in the month that it is of, else after that
	then    func(x *aShape)
	told    []string
}{
	"it differs in the new month too": {false, func(x *aShape) {
		x.isMovedByHand(x.subscription, "big")
		x.unheard()
	}, []string{ofSmall, ofBig}},
	"it is suspended and restored":              {false, suspendedForANight, []string{ofSmall}},
	"it is suspended and restored in the month": {true, suspendedForANight, []string{ofSmall}},
	"a pause of ours is lifted by day": {false, func(x *aShape) {
		putBack := x.copies()
		x.suspends(0)
		x.r.turn()
		x.isSo("it is paused", x.isPausedThere(x.subscription))
		x.r = putBack(x.r)
		x.unheard()
		x.passes()
		x.must(x.lookedAt(x.r, 0))
		x.isSo("the pause is lifted by day", !x.isPausedThere(x.subscription))
	}, []string{ofSmall, "paid Small, has Small, paused at Stripe"}},
}

func suspendedForANight(x *aShape) {
	x.suspends(0)
	x.r.turn()
	x.sleeps(x.r)
	x.passes()
	x.restores(0)
	x.r.turn()
}

// TestWhatWasFoundIsToldWhateverComesAfterIt.
func TestWhatWasFoundIsToldWhateverComesAfterIt(t *testing.T) { // LCH-R15, design E19
	t.Parallel()
	for name, one := range foundNotTold {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s, r, all := manyPay(t, 1)
			at := marchThe(31, 6, 0)
			if one.inMarch {
				at = marchThe(26, 6, 0)
			}
			s.goesOnTo(r, at)
			x := &aShape{shop: s, r: r, customer: s.standing(0).Customer, subscription: all[0]}
			x.undoes()
			if !one.inMarch {
				x.failsTheNight()
			}
			x.refusesTheNight()
			s.isNamed("LCH-R15 in the night whose email is refused", 0)
			x.passes()
			one.then(x)
			for range 9 {
				s.sleeps(x.r)
			}
			s.isToldEachOnce("LCH-R15 nine nights later", 0, one.told...)
		})
	}
}

// TestWhatOneEmailHasNoRoomForIsToldWhateverComesAfterIt, to those that wait for the next night.
func TestWhatOneEmailHasNoRoomForIsToldWhateverComesAfterIt(t *testing.T) { // LCH-R15, design E19
	t.Parallel()
	synctest.Test(t, func(t *testing.T) { // or what many are asked takes its time
		s, r, all := manyPay(t, 53)
		s.goesOnTo(r, marchThe(31, 6, 0))
		for n := range all {
			s.isUndone(all[n], func() { s.changesTo(all[n], "big") })
		}
		x := &aShape{shop: s, r: r}
		x.failsTheNight()
		s.sleeps(r)
		var waits []int
		for n := range all {
			if len(s.named(n)) == 0 {
				waits = append(waits, n)
			}
		}
		if len(waits) != 3 {
			t.Fatalf("%d wait for another night, want 3, or this tests nothing", len(waits))
		}
		s.at(s.now().Add(time.Hour))
		s.suspends(waits[0])
		r.turn()
		s.isMovedByHand(all[waits[1]], "big")
		s.unheard()
		s.sleeps(r)
		s.at(s.now().Add(time.Hour))
		s.restores(waits[0])
		r.turn()
		for range 8 {
			s.sleeps(r)
		}
		s.isToldEachOnce("LCH-R15 of one that was suspended", waits[0], ofSmall)
		s.isToldEachOnce("LCH-R15 of one that differs anew", waits[1], ofSmall, ofBig)
		s.isToldEachOnce("LCH-R15 of one that only waited", waits[2], ofSmall)
		r.stops()
	})
}

// ---- what comes while a look runs ----

// TestSuspendedWhileTheNightLooks: the command says so after the look has begun, so it is not named.
func TestSuspendedWhileTheNightLooks(t *testing.T) { // LCH-R15, design E8, E19
	t.Parallel()
	s, r, all := manyPay(t, 2)
	s.at(s.now().Add(time.Hour))
	s.isMovedByHand(all[0], "big")
	s.isMovedByHand(all[1], "big")
	s.unheard()
	r.stops()
	way := &between{to: s.stripe.Transport()}
	r = s.starts(setup{till: s.clientBy(way)})
	is := false
	way.from(func(n int) (cut, lost bool) {
		if !is && way.requests()[n-1] == "GET /v1/subscriptions/"+all[0] {
			is = true
			s.suspends(0)
		}
		return false, false
	})
	s.sleeps(r)
	if !is {
		t.Fatal("nobody asked about it, so this tests nothing")
	}
	s.isNamed("LCH-R15 suspended as the night looks,", 0)
	s.isNamed("LCH-AC14 of the other one", 1, ofBig)
}

// TestARestoreThatTheNightFinishesIsNotNamed: Stripe didn't take it by day, and the look of the night lifts the pause.
func TestARestoreThatTheNightFinishesIsNotNamed(t *testing.T) { // LCH-R15, design E8c, E19
	t.Parallel()
	s, r, _, subscriptions := bothPay(t)
	s.suspends(0)
	r.turn()
	mended := s.stripe.Breaks("POST /v1/subscriptions/*", stripetest.Away)
	s.restores(0)
	r.turn()
	s.pausedIs("while Stripe doesn't take the restore", true, subscriptions[0])
	mended()
	s.unheard()
	for range 3 {
		s.sleeps(r)
		s.pausedIs("LCH-R14 after the night", false, subscriptions[0])
		s.isNamed("LCH-R15 after the night", 0)
	}
}

// TestAWishThatStripeDoesNotTakeOverTheTurn: a bigger plan was bought, that Email stops was noted for April, and then the
// money of the bigger one went back. Stripe takes that by half or not at all. What April was charged beyond Small goes
// back, so Small is paid and there, and Stripe alone still has something else.
func TestAWishThatStripeDoesNotTakeOverTheTurn(t *testing.T) { // LCH-R15, LCH-AC14, design E19, E28
	t.Parallel()
	for name, tc := range map[string]struct{ cuts, stripeHas, still string }{
		"none of it":             {"POST /v1/subscription", "big", "Big"},
		"the note is taken away": {"POST /v1/subscriptions", "big mail", "Big and Email"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			whoPays(t, "small mail", func(t *testing.T, b *buyer) {
				b.startHasRoom()
				b.itIs(marchThe(24, 16, 0))
				b.changesTo(b.standing(0).Subscription, "big", "mail")
				b.hearsAll()
				b.hasNoted("big")
				way := &between{to: b.stripe.Transport()}
				way.from(func(n int) (cut, lost bool) { return strings.HasPrefix(way.requests()[n-1], tc.cuts), false })
				b.asksThrough(way)
				b.paysBack(b.standing(0).Customer, 0, 0)
				b.hearsAll()
				inMarch := "paid Small and Email, has Small and Email, Stripe goes on with " + tc.still
				b.itIs(b.nextNight())
				b.r.round()
				b.isNamed("LCH-R15 in March", 0, inMarch)
				before := b.paid()
				for b.now().Before(aprilThe(5, 0, 0)) {
					b.itIs(b.nextNight())
					b.r.round()
				}
				b.is("in April it has", b.gets(0), onSmall)
				b.is("in April Stripe has", b.stripeHas(), tc.stripeHas)
				if got := b.paid() - before; got != 1100 {
					t.Fatalf("for April %d is kept, want 1100 for Small, or this tests something else", got)
				}
				b.isNamed("LCH-R15 in April", 0, inMarch, "paid Small, has Small, Stripe goes on with "+tc.still)
			})
		})
	}
}

// ---- a night that fails ----

const notCompared = "Stripe: its subscriptions couldn't be compared"

// TestATroubleThatLastsIsLoggedOnce, however many nights it lasts, and again when it is back.
func TestATroubleThatLastsIsLoggedOnce(t *testing.T) { // LCH-R15, PAY-R16
	t.Parallel()
	if !ownprocess.Is(t) { // it reads the log
		return
	}
	for _, where := range []string{"GET /v1/refunds", "GET /v1/subscriptions"} {
		t.Run(where, func(t *testing.T) {
			s, r, _ := manyPay(t, 3)
			for _, when := range []string{"at first", "when it is back"} {
				mended := s.stripe.Breaks(where, stripetest.Away)
				said := ownprocess.Logged(func() {
					for range 4 {
						s.sleeps(r)
					}
				})
				mended()
				if n := strings.Count(said, notCompared); n != 1 {
					t.Errorf("PAY-R16 %s the log says %d times in four nights that it couldn't be compared, want once:\n%s", when, n, said)
				}
				s.sleeps(r)
				s.sleeps(r)
			}
		})
	}
}

// TestANightWhoseLastOneFailsIsNotWhole: one that Stripe has no more is marked in the first night, and the second one
// can't ask about it. The mark stays, so the third night believes it, and the log says that the second one failed.
func TestANightWhoseLastOneFailsIsNotWhole(t *testing.T) { // LCH-R15, PAY-R16, design E24, E25
	t.Parallel()
	if !ownprocess.Is(t) { // it reads the log
		return
	}
	synctest.Test(t, func(t *testing.T) {
		s, r := opensAt(t, 2, march)
		_, first := s.buys(0, "small")
		s.buys(1, "big")
		s.hears(r)
		r.catchesUp()
		for range 9 { // so that nobody else has a reason to be asked about
			s.sleeps(r)
		}
		s.unheard()
		s.stripe.Forgets(first)
		s.theNight(r)
		s.is("design E25 after the first night it has", s.gets(0), onSmall)
		mended := s.stripe.Breaks("GET /v1/subscriptions/"+first, stripetest.Busy)
		since := len(s.stripe.Asked())
		said := ownprocess.Logged(func() { s.theNight(r) })
		mended()
		if of, _ := s.askedOf(since); !of[first] {
			t.Fatal("the second night doesn't ask about it, so this tests nothing")
		}
		if n := strings.Count(said, notCompared); n != 1 {
			t.Errorf("PAY-R16 the log says %d times that the second night couldn't compare, want once:\n%s", n, said)
		}
		s.is("design E25 after the second night it has", s.gets(0), onSmall)
		s.theNight(r)
		s.is("design E25 after the third night it has", s.gets(0), onStart)
		r.stops()
	})
}

// TestANightNotedInTheFutureIsNone: the clock ran ahead once. What was paid is told the next night all the same.
func TestANightNotedInTheFutureIsNone(t *testing.T) { // LCH-R15, LCH-AC14
	t.Parallel()
	for name, ahead := range map[string]time.Duration{"two days": 2 * day, "forty days": 40 * day, "ten years": 3650 * day} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s, r, all := manyPay(t, 4)
			s.goesOnTo(r, marchThe(24, 20, 0))
			s.sql(-1, fmt.Sprintf("UPDATE paid_night SET whole = whole + %d", ahead.Nanoseconds()))
			for n := range 3 { // so that none is found by its turn in the week alone
				s.isUndone(all[n], func() { s.changesTo(all[n], "big") })
			}
			s.sleeps(r)
			for n := range 3 {
				s.isNamed("LCH-AC14 the next night", n, ofSmall)
			}
			s.isNamed("LCH-R15 of the one that has what it paid", 3)
		})
	}
}

// TestWithoutWhatWasToldNothingIsTold: a night can't read what the ones before it have told. It says nothing, and the
// next one that can says what is new, and nothing twice.
func TestWithoutWhatWasToldNothingIsTold(t *testing.T) { // LCH-R15, design E19
	t.Parallel()
	for name, one := range map[string]struct{ breaks, mends string }{
		"none of it can be read": {"ALTER TABLE paid_checks RENAME TO zz_away", "ALTER TABLE zz_away RENAME TO paid_checks"},
		"one row can't be read":  {"UPDATE paid_checks SET month = 'zz' WHERE organization_id = '%s'", "UPDATE paid_checks SET month = 0 WHERE organization_id = '%s'"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s, r, all := manyPay(t, 3)
			s.at(s.now().Add(time.Hour))
			s.isMovedByHand(all[0], "big")
			s.unheard()
			s.sleeps(r)
			s.isNamed("LCH-R15 the first night", 0, ofBig)
			s.at(s.now().Add(time.Hour))
			s.isMovedByHand(all[1], "big")
			s.unheard()
			about := func(statement string) string {
				if strings.Contains(statement, "%s") {
					return fmt.Sprintf(statement, s.ids[2])
				}
				return statement
			}
			s.sql(-1, about(one.breaks))
			s.sleeps(r)
			s.isNamed("LCH-R15 in the night that can't read it, of what was told", 0, ofBig)
			s.isNamed("LCH-R15 in the night that can't read it, of what is new", 1)
			s.sql(-1, about(one.mends))
			for range 9 {
				s.sleeps(r)
			}
			s.isNamed("LCH-R15 after it, of what was told", 0, ofBig)
			s.isNamed("LCH-R15 after it, of what is new", 1, ofBig)
			s.isNamed("LCH-R15 of the one that is right", 2)
		})
	}
}
