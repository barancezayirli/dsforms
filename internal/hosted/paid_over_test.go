package hosted_test

import (
	"testing"
	"time"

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
