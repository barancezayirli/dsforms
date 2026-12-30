package hosted_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// Where all is right nobody is named (T67 of phase 6, LCH-R15): each shape of a month in which what was paid and what
// is there look different, or look alone, and are not. A false alarm is as bad as a missed difference. Beside each
// one stands an organization that does differ, and is told of in the same night: or silence would prove nothing.
// The differences are in paid_differs_test.go.

// aShape is organization 0 on its way through such a month.
type aShape struct {
	*shop
	r                      *running
	customer, subscription string
}

// has it pay for these from 20 March on, and an hour go by.
func (x *aShape) has(products ...string) {
	x.t.Helper()
	x.customer, x.subscription = x.buys(0, products...)
	x.heard()
	x.passes()
}

// heard is the minute after something: the news of it, and what the service does by the clock.
func (x *aShape) heard() {
	x.t.Helper()
	if len(x.stripe.News()) > x.told {
		x.hears(x.r)
	}
	x.r.minute()
}

func (x *aShape) passes() { x.t.Helper(); x.at(x.now().Add(time.Hour)) }

// goesTo is each night and noon until then.
func (x *aShape) goesTo(at time.Time) { x.t.Helper(); x.goesOnTo(x.r, at); x.heard() }

func (x *aShape) changes(card stripetest.Card, products ...string) {
	x.t.Helper()
	x.paysWith(x.customer, card)
	_, err := x.client.Change(x.t.Context(), fmt.Sprint("zz-", x.now().Unix()), x.subscription, x.priced(products...), x.now())
	x.must(err)
	x.paysWith(x.customer, stripetest.Good)
	x.heard()
}

func (x *aShape) later(products ...string) {
	x.t.Helper()
	x.must(x.client.ChangeLater(x.t.Context(), fmt.Sprint("zz-", x.now().Unix()), x.subscription, x.priced(products...)))
	x.heard()
}

func (x *aShape) ends() {
	x.t.Helper()
	x.must(x.client.CancelAtEnd(x.t.Context(), fmt.Sprint("zz-", x.now().Unix()), x.subscription))
	x.heard()
}

// is fails unless what a shape is about is so.
func (x *aShape) isSo(what string, is bool) {
	x.t.Helper()
	if !is {
		x.t.Fatalf("%s: that isn't so, and this tests nothing", what)
	}
}

var (
	midMarch     = marchThe(24, 12, 0)
	lastOfIt     = marchThe(31, 23, 0)
	earlyInApril = aprilThe(2, 12, 0)
	afterApril   = aprilThe(1, 12, 0) // what April costs is paid
)

// agreeing are the shapes, by what the epic calls them.
var agreeing = map[string]func(x *aShape){
	// ---- nothing is paid, and nothing is owed ----
	"free plan":                  func(x *aShape) {},
	"on a plan by hand":          func(x *aShape) { x.pays(0, "Big") },
	"exception, pays nothing":    func(x *aShape) { emails := 7; x.excepts(0, plan.Change{Emails: &emails}) },
	"exception, and pays":        func(x *aShape) { x.has("small", "mail"); emails := 7; x.excepts(0, plan.Change{Emails: &emails}) },
	"by hand, and pays for less": func(x *aShape) { x.has("small"); x.pays(0, "Big"); x.heard() },
	"was deleted": func(x *aShape) {
		x.has("small", "mail")
		x.isDeleted(0)
		x.r.minute()
	},

	// ---- suspended, now or for a part of the month ----
	"suspended": func(x *aShape) { x.has("small", "mail"); x.suspends(0); x.r.turn() },
	"suspended, and nothing asked for April": func(x *aShape) {
		x.has("small", "mail")
		x.suspends(0)
		x.r.turn()
		x.goesTo(aprilThe(5, 12, 0))
	},
	"suspended for days": func(x *aShape) {
		x.has("small", "mail")
		x.suspends(0)
		x.r.turn()
		x.goesTo(midMarch)
		x.restores(0)
		x.r.turn()
	},
	"suspended over the 1st, and restored": func(x *aShape) {
		x.has("small", "mail")
		x.suspends(0)
		x.r.turn()
		x.goesTo(aprilThe(5, 12, 0))
		x.restores(0)
		x.r.turn()
		x.isSo("April isn't charged", x.money(x.customer) == "1 taken, 0 back")
	},
	"suspended, and Stripe is away": func(x *aShape) {
		x.has("small", "mail")
		mended := x.stripe.Breaks("POST /v1/subscriptions/*", stripetest.Away)
		x.suspends(0)
		x.r.turn()
		mended()
	},
	"restored, and Stripe is away": func(x *aShape) {
		x.has("small", "mail")
		x.suspends(0)
		x.r.turn()
		mended := x.stripe.Breaks("POST /v1/subscriptions/*", stripetest.Away)
		x.restores(0)
		x.r.turn()
		x.isSo("it is still paused at Stripe", x.isPausedThere(x.subscription))
		x.sleeps(x.r)
		mended()
	},

	// ---- disputed ----
	"disputed month": func(x *aShape) {
		x.customer, x.subscription = x.stripe.Bought(x.ids[0], stripetest.Disputed, x.priced("small", "mail")...)
		x.paysWith(x.customer, stripetest.Good)
		x.heard()
		x.passes()
		x.isSo("it is disputed", x.standing(0).Disputed)
	},
	"disputed change":                       disputedChange(midMarch, func(x *aShape) {}),
	"disputed change, won":                  disputedChange(midMarch, func(x *aShape) { x.decides(true); x.heard() }),
	"disputed change, lost":                 disputedChange(midMarch, func(x *aShape) { x.decides(false); x.heard() }),
	"disputed change, two weeks later":      disputedChange(earlyInApril, func(x *aShape) { x.goesTo(earlyInApril.Add(15 * day)) }),
	"disputed change, won after two weeks":  disputedChange(earlyInApril, func(x *aShape) { x.goesTo(earlyInApril.Add(15 * day)); x.decides(true); x.heard() }),
	"disputed change, lost after two weeks": disputedChange(earlyInApril, func(x *aShape) { x.goesTo(earlyInApril.Add(15 * day)); x.decides(false); x.heard() }),

	// ---- not paid ----
	"month that fails": failedMonth(func(x *aShape) {}),
	"month that fails, and is paid": failedMonth(func(x *aShape) {
		x.paysWith(x.customer, stripetest.Good)
		x.goesTo(x.now().Add(8 * day))
		x.isSo("April is paid in the end", x.money(x.customer) == "2 taken, 0 back")
	}),
	"month that fails, and it ends": failedMonth(func(x *aShape) {
		x.goesTo(aprilThe(20, 12, 0))
		x.isSo("it has ended", x.standing(0).State == pay.Ended)
	}),
	"bigger plan that waits for the bank": func(x *aShape) {
		x.has("small", "mail")
		x.goesTo(midMarch)
		x.changes(stripetest.Asks, "big", "mail")
	},
	"bigger plan that is refused": func(x *aShape) {
		x.has("small", "mail")
		x.goesTo(midMarch)
		x.changes(stripetest.Refused, "big", "mail")
	},

	// ---- ending, or less from the 1st on ----
	"to end":                              endingAs(func(x *aShape) { x.ends() }, midMarch),
	"to end, the night of the 1st":        endingAs(func(x *aShape) { x.ends() }, lastOfIt),
	"smaller plan":                        fewerAs(midMarch, "small"),
	"smaller plan, the night of the 1st":  fewerAs(lastOfIt, "small"),
	"extra to stop":                       fewerAs(midMarch, "big"),
	"extra to stop, the night of the 1st": fewerAs(lastOfIt, "big"),
	"smaller plan, taken back": func(x *aShape) {
		fewerAs(midMarch, "small")(x)
		x.passes()
		x.must(x.client.KeepAsIs(x.t.Context(), "zz-keep", x.subscription))
		x.heard()
	},
	"ended by hand at Stripe": func(x *aShape) {
		x.has("small", "mail")
		x.goesTo(midMarch)
		x.stripe.Does("DELETE", "subscriptions/"+x.subscription)
		x.heard()
	},
	"ended, and bought anew": func(x *aShape) {
		x.has("big", "mail")
		x.goesTo(midMarch)
		x.stripe.Does("DELETE", "subscriptions/"+x.subscription)
		x.heard()
		x.passes()
		x.subscription = x.buysAgain(0, x.customer, "small")
		x.heard()
	},

	// ---- an extra, or more in the middle of a month ----
	"extra in the month": moreAs([]string{"small", "mail"}),
	"bigger plan":        moreAs([]string{"big"}),
	"several changes":    moreAs([]string{"small", "mail"}, []string{"big", "mail"}),
	"more, and less from the 1st on": func(x *aShape) {
		moreAs([]string{"big", "mail"})(x)
		x.passes()
		x.later("small")
	},
	"more on the last evening": func(x *aShape) {
		x.stripe.Takes(1)
		x.has("small")
		x.goesTo(lastOfIt)
		x.changesTo(x.subscription, "big")
		x.heard()
	},
	"more on the last evening, for too little to charge": func(x *aShape) {
		x.has("small")
		x.goesTo(marchThe(31, 23, 58))
		x.changesTo(x.subscription, "big")
		x.heard()
		x.isSo("it waits for the next invoice", x.money(x.customer) == "1 taken, 0 back")
	},
	"more, and nobody told us": func(x *aShape) {
		x.has("small")
		x.goesTo(midMarch)
		x.changesTo(x.subscription, "big", "mail")
		x.unheard()
	},

	// ---- prices from before, and what makes a sum another one ----
	"price from before": func(x *aShape) {
		x.has("small", "mail")
		x.changesPrice("small", 1900)()
		x.heard()
		x.goesTo(midMarch)
	},
	"price from before, and somebody at Stripe sets it to the one of now": func(x *aShape) {
		x.has("small", "mail")
		before := x.pricesThere(x.subscription)
		x.changesPrice("small", 1900)()
		x.heard()
		x.isMovedByHand(x.subscription, "small")
		x.isSo("it has another price", x.pricesThere(x.subscription) != before)
		x.heard()
	},
	"plan that is sold no more": func(x *aShape) {
		x.has("small", "mail")
		x.stripe.Does("POST", "products/"+x.product["small"], "active", "false")
		x.heard()
	},
	"discount": func(x *aShape) {
		x.has("small", "mail")
		x.stripe.Discounts(x.subscription, 300)
		x.goesTo(afterApril.Add(day))
	},
	"discount of all of it": func(x *aShape) {
		x.has("small")
		x.stripe.Discounts(x.subscription, 1100)
		x.goesTo(afterApril.Add(day))
		x.isSo("no card is charged for April", x.money(x.customer) == "1 taken, 0 back")
	},
	"month paid from the balance": func(x *aShape) {
		x.has("small", "mail")
		x.stripe.Does("POST", "customers/"+x.customer, "balance", "-5000")
		x.goesTo(afterApril.Add(day))
		x.isSo("no card is charged for April", x.money(x.customer) == "1 taken, 0 back")
	},

	// ---- paid back ----
	"part of a month paid back": func(x *aShape) {
		x.has("small", "mail")
		x.paysBack(x.customer, 0, 500)
		x.heard()
	},
	"change paid back": func(x *aShape) {
		moreAs([]string{"big", "mail"})(x)
		x.passes()
		x.paysBack(x.customer, 0, 0)
		x.heard()
		x.isSo("it has the former plan again", x.gets(0) == onSmall)
	},
	"month paid back": func(x *aShape) {
		x.has("small", "mail")
		x.paysBack(x.customer, 0, 0)
		x.heard()
	},
	"second one, ended and paid back": func(x *aShape) {
		x.has("small")
		x.buysAgain(0, x.customer, "big")
		x.heard()
	},

	// ---- the turn of a month ----
	"between Stripe's turn and the payment": func(x *aShape) {
		x.has("small", "mail")
		x.goesTo(aprilThe(1, 10, 30))
		x.r.round()
	},
	"months later": func(x *aShape) { x.has("small", "mail"); x.goesTo(mayFirst.Add(12 * day)) },
}

// disputedChange has the bank take a change back at a moment. After two weeks it counts as lost, which shows only
// where the month still runs then: so those begin in April.
func disputedChange(at time.Time, then func(x *aShape)) func(x *aShape) {
	return func(x *aShape) {
		x.has("small")
		x.goesTo(at)
		x.changes(stripetest.Disputed, "big")
		x.isSo("it is disputed", x.standing(0).Disputed)
		then(x)
	}
}

func failedMonth(then func(x *aShape)) func(x *aShape) {
	return func(x *aShape) {
		x.has("small", "mail")
		x.paysWith(x.customer, stripetest.Refused)
		x.goesTo(afterApril)
		x.isSo("April isn't paid", !x.standing(0).Failed.IsZero())
		x.passes()
		then(x)
	}
}

func endingAs(ends func(x *aShape), at time.Time) func(x *aShape) {
	return func(x *aShape) { x.has("big", "mail"); x.goesTo(at); ends(x) }
}

func fewerAs(at time.Time, products ...string) func(x *aShape) {
	return func(x *aShape) { x.has("big", "mail"); x.goesTo(at); x.later(products...) }
}

func moreAs(steps ...[]string) func(x *aShape) {
	return func(x *aShape) {
		x.has("small")
		for n, products := range steps {
			x.goesTo(midMarch.Add(time.Duration(n) * day))
			x.changesTo(x.subscription, products...)
			x.heard()
		}
	}
}

// TestWhereAllIsRightNobodyIsNamed, in the next night and in each one until a 1st has gone by.
func TestWhereAllIsRightNobodyIsNamed(t *testing.T) { // LCH-R15, LCH-AC14
	t.Parallel()
	for name, does := range agreeing {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s, r := opensAt(t, 2, march)
			_, other := s.buys(1, "small")
			s.hears(r)
			r.minute()
			x := &aShape{shop: s, r: r}
			does(x)
			s.isNamed("LCH-R15 until then,", 1)
			s.isMovedByHand(other, "big")
			s.unheard()
			s.sleeps(r)
			s.isNamed("LCH-R15 the next night", 0)
			s.isNamed("LCH-AC14 of the one that differs", 1, "paid Small, has Big")
			first := time.Date(s.now().Year(), s.now().Month()+1, 3, 4, 0, 0, 0, time.UTC)
			s.goesOnTo(r, first)
			s.isNamed("LCH-R15 after the next 1st", 0)
			s.isNamed("LCH-R15 after the next 1st, of the one that differed", 1, "paid Small, has Big")
		})
	}
}

// TestANightWithoutStripeNamesNobody, and what differs is told in the next one.
func TestANightWithoutStripeNamesNobody(t *testing.T) { // LCH-R15, design E19
	t.Parallel()
	for how, trouble := range map[string]stripetest.Trouble{"away": stripetest.Away, "too busy": stripetest.Busy, "failing": stripetest.Fails} {
		t.Run(how, func(t *testing.T) {
			t.Parallel()
			s, r := opensAt(t, 2, march)
			s.buys(0, "small", "mail")
			_, other := s.buys(1, "small")
			s.hears(r)
			r.minute()
			s.at(s.now().Add(time.Hour))
			s.isMovedByHand(other, "big")
			s.unheard()
			mended := s.stripe.Breaks(all, trouble)
			s.sleeps(r)
			s.isNamed("LCH-R15 Stripe is "+how+", and", 0)
			s.isNamed("LCH-R15 Stripe is "+how+", and", 1)
			mended()
			s.sleeps(r)
			s.isNamed("LCH-R15 a night later", 0)
			s.isNamed("LCH-R15 a night later", 1, "paid Small, has Big")
		})
	}
}
