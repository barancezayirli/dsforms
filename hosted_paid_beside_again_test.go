package main

import (
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// What had a bigger plan closed gets no word of how things stand after that, and the plan was paid right before: Stripe
// doesn't answer, or the program is killed as the closing is answered. Whoever looks later has only what is written down
// and what Stripe says: what was paid holds, now and on the 1st.
func TestAPaidPlanHoldsWhereNothingWasReadAfterTheClosing(t *testing.T) { // PAY-AC13, PAY-AC14, PAY-AC32, PAY-R8, design E30, E34, Q7
	t.Parallel()
	all := map[string]besideOne{
		"a purchase went back":                       {note: "nothing", waits: afterAPurchase("nothing"), does: itsMoneyGoesBack},
		"a purchase went back, it was to end":        {note: "the end", waits: afterAPurchase("the end"), does: itsMoneyGoesBack},
		"a purchase went back, an extra was to stop": {note: "a stopped extra", waits: afterAPurchase("a stopped extra"), does: itsMoneyGoesBack},
		"the plan is kept, a smaller one was noted":  {note: "a smaller plan", waits: besideUnknown("a smaller plan"), does: presses(pressing(keepAt))},
		"an extra is stopped":                        {note: "nothing", waits: besideUnknown("nothing"), does: presses(stopsTheEmail)},
		"its time is over, a smaller plan was noted": {note: "a smaller plan", waits: atTheEnd("a smaller plan"), does: itsTimeIsOver},
	}
	for _, one := range refusedWhileOneWaits {
		all[one.name] = besideOne{note: one.note, does: presses(one.does),
			waits: func(t *testing.T) (*counter, string) { return waitsForTheBank(t, one.note) }}
	}
	// Each gives the service as it goes on. closed is what comes right after the closing.
	for how, ends := range map[string]func(c *counter) (closed func(), goesOn func() *counter){
		"no answer": func(c *counter) (func(), func() *counter) {
			return func() { c.stripe.Meets("GET /v1/subscriptions/*", stripetest.Away) }, func() *counter { return c }
		},
		"killed": func(c *counter) (func(), func() *counter) {
			left, back := "", func() {}
			return func() { left, back = c.folderLike(c.dir), c.stripe.Breaks("* *", stripetest.Away) },
				func() *counter { c.stopped(); back(); return c.putBack(left) }
		},
	} {
		for name, one := range all {
			one.turn = theFirst(13, 0)
			t.Run(name+"/"+how, func(t *testing.T) {
				t.Parallel()
				c, page := one.waits(t)
				had := len(c.billed())
				closed, goesOn := ends(c)
				w := &crossesOnce{RoundTripper: c.stripe.Transport(), at: aClosing,
					before: func() { c.must(c.stripe.Pays(page, stripetest.Good)) }, after: closed}
				c.asksThrough(w)
				one.does(c)
				if !w.isMet() {
					t.Fatal("nothing was closed, so this tests nothing")
				}
				c = goesOn()
				c.passes(time.Minute)
				c.takesOver()
				c.settled()
				one.stands(c, had, 1, one.theBiggerOne().then, one.theBiggerOne().april)
			})
		}
	}
}
