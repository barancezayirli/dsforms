package hosted_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// What an owner chose for the next 1st, while a month that has turned is still to be mended (J1 of T27 of
// phase 3): it is another wish than the one for the month that turned, and is never lost by the mending.
// And a month that went back ends the plan by when it went back, however late anybody looks (J2). What is
// expected comes from planning/specs/payments.md (PAY-R12 to PAY-R14, PAY-AC14, PAY-AC29, PAY-AC30), and
// the design's E9, E28, E30 and E32. The driver is in turn_grid_test.go and turn_test.go.

// aWish is what an owner chose in April for May, over a month that is mended after it.
type aWish struct {
	came, to []string // what they came with, and what a change in March made of it that went back
	noted    []string // for May, as it was chosen beside what was there then. Empty is the end
	may      []string // what May is for, without that change
}

var wishes = map[string]aWish{
	"cancelled":      {came: []string{"small"}, to: []string{"big"}},
	"a smaller plan": {came: []string{"big"}, to: []string{"big", "mail"}, noted: []string{"small", "mail"}, may: []string{"small"}},
	"Email stopped":  {came: []string{"small", "mail"}, to: []string{"big", "mail"}, noted: []string{"big"}, may: []string{"small"}},
}

// notes has something noted at Stripe for the next 1st, as an owner's choice leaves it there.
func (x ready) notes(products []string) {
	x.t.Helper()
	key := fmt.Sprint("zz-wish-", x.now().Unix())
	if len(products) == 0 {
		x.must(x.client.CancelAtEnd(context.Background(), key, x.subscription))
		return
	}
	x.must(x.client.ChangeLater(context.Background(), key, x.subscription, x.priced(products...)))
}

// comes is what comes on the next 1st, here and at Stripe: "small mail", "the end", or "" where all goes on.
func (x ready) comes() (here, there string) {
	x.t.Helper()
	name := func(at time.Time, all []pay.Price) string {
		if at.IsZero() {
			return ""
		}
		if len(all) == 0 {
			return "the end"
		}
		var out []string
		for short, id := range x.product {
			if slices.ContainsFunc(all, func(p pay.Price) bool { return p.Product == id }) {
				out = append(out, short)
			}
		}
		slices.Sort(out)
		return strings.Join(out, " ")
	}
	is := x.standing(0)
	at, err := x.client.Subscription(context.Background(), x.subscription)
	x.must(err)
	if !at.EndsAt.IsZero() {
		return name(is.NextAt, is.Next), "the end"
	}
	return name(is.NextAt, is.Next), name(at.NextAt, at.Next)
}

// isMended fails unless they have what should be in April, which is paid once at its price, and in May
// what was chosen for it, and pay that. april is what is kept of all that April was charged.
func (x ready) isMended(r *running, what string, now, may []string, april int) {
	x.t.Helper()
	want := strings.Join(slices.Sorted(slices.Values(may)), " ")
	switch {
	case len(may) == 0:
		want = "the end"
	case slices.Equal(now, may):
		want = ""
	}
	for _, to := range []time.Time{aprilThe(10, 12, 0), aprilThe(20, 12, 0)} {
		x.leapsTo(r, to)
		r.minute()
		on := what + " on " + to.Format("January 2")
		x.is(on+" it has", x.gets(0), has(now))
		x.is(on+" at Stripe it is", x.status(x.subscription), "active")
		here, there := x.comes()
		x.is("PAY-AC14 "+on+" the service says that on May 1 there comes", here, want)
		if want == "" && there == strings.Join(now, " ") {
			there = "" // the same is noted where it was off sale
		}
		x.is("PAY-AC14 "+on+" at Stripe on May 1 there comes", there, want)
		if got, _ := x.paidFor(aprilBegins, mayBegins); got != april {
			x.t.Errorf("PAY-R13 %s %d is kept for April, want %d", on, got, april)
		}
	}
	for _, to := range []time.Time{inMay, mayBegins.AddDate(0, 0, 9)} {
		x.leapsTo(r, to)
		r.minute()
		on := what + " on " + to.Format("January 2")
		x.is("PAY-AC14 "+on+" it has", x.gets(0), has(may))
		status, times := "active", 1
		if len(may) == 0 {
			status, times = "canceled", 0
		} else {
			x.is("PAY-AC14 "+on+" at Stripe it is for", x.itemsThere(x.subscription), strings.Join(slices.Sorted(slices.Values(may)), " "))
		}
		x.is("PAY-AC14 "+on+" at Stripe it is", x.status(x.subscription), status)
		if got, n := x.paidFor(mayBegins, mayBegins.AddDate(0, 1, 0)); got != costOf(may) || n != times {
			x.t.Errorf("PAY-AC14 %s %d is paid for May with %d payments, want %d with %d", on, got, n, costOf(may), times)
		}
		if got, _ := x.paidFor(aprilBegins, mayBegins); got != april {
			x.t.Errorf("PAY-R13 %s %d is kept for April, want %d", on, got, april)
		}
	}
}

// chosenBefore is a change of March whose money went back, by the bank or by hand, and the owner chose
// something for May on April 3. The service hears of the money on April 6.
func (w aWish) chosenBefore(lost, offSale bool) func(t *testing.T) ready {
	return func(t *testing.T) ready {
		t.Helper()
		x := paying(t, march.Add(7*day), stripetest.Good, w.came...)
		if lost {
			x.paysWith(x.customer, stripetest.Disputed)
		}
		x.changesTo(x.subscription, w.to...)
		x.paysWith(x.customer, stripetest.Good)
		x.heard(x.r)
		if offSale {
			x.changes(w.came[0], "active", "false")
		}
		x.leapsTo(x.r, lateInMarch)
		if !lost {
			x.paysBack(x.customer, 0, 0)
		}
		x.at(aprilThe(3, 12, 0))
		if got, _ := x.paidFor(aprilBegins, mayBegins); got != costOf(w.to) {
			t.Fatalf("Stripe took %d for April, want %d, or this tests nothing", got, costOf(w.to))
		}
		x.notes(w.noted)
		if lost {
			x.heard(x.r)
			x.is("design E9 once it is chosen it has", x.gets(0), has(w.to))
		}
		x.at(aprilThe(6, 12, 0))
		if lost {
			x.stripe.Decides(x.customer, "lost")
		}
		x.hears(x.r)
		return x
	}
}

// TestAWishForTheNextMonthOutlivesTheMending of the month that turned: an end, a smaller plan and an
// extra that is to stop. Also where the former plan isn't sold any more, and is held for May 1.
func TestAWishForTheNextMonthOutlivesTheMending(t *testing.T) { // PAY-R13, PAY-AC14, PAY-AC29, PAY-AC30, design E9, E28, E30, T27 J1
	t.Parallel()
	for name, w := range wishes {
		for _, lost := range []bool{true, false} {
			for _, offSale := range []bool{false, true} {
				what := fmt.Sprintf("%s, lost %v, off sale %v", name, lost, offSale)
				t.Run(what, func(t *testing.T) {
					t.Parallel()
					x := w.chosenBefore(lost, offSale)(t)
					x.r.minute()
					x.r.minute()
					x.is("PAY-R13 the minute after it is known it has", x.gets(0), has(w.came))
					x.isMended(x.r, "T27 J1", w.came, w.may, costOf(w.came))
				})
				for _, where := range []string{"* *", "POST /v1/subscriptions/*"} {
					t.Run(what+", then Stripe is away at "+where, func(t *testing.T) {
						t.Parallel()
						x := w.chosenBefore(lost, offSale)(t)
						mended := x.stripe.Breaks(where, stripetest.Away)
						x.r.minute()
						x.at(aprilThe(8, 12, 0))
						mended()
						x.r.minute()
						x.isMended(x.r, "T27 J1 with Stripe away for two days", w.came, w.may, costOf(w.came))
					})
				}
			}
		}
	}
}

// TestSlow_StoppedWhileAWishWaitsForTheNextMonth, at each request of the mending: both are done, once.
func TestSlow_StoppedWhileAWishWaitsForTheNextMonth(t *testing.T) { // PAY-AC14, PAY-AC32, PAY-R13, T27 J1
	t.Parallel()
	stoppedWhileItWaits(t, false)
}

// TestSlow_StoppedWhileAWishWaitsForWhatIsOffSale is the other half, a part of its own on GitHub.
func TestSlow_StoppedWhileAWishWaitsForWhatIsOffSale(t *testing.T) { // PAY-AC14, PAY-AC32, PAY-R13, T27 J1
	t.Parallel()
	stoppedWhileItWaits(t, true)
}

func stoppedWhileItWaits(t *testing.T, offSale bool) {
	t.Helper()
	for name, w := range wishes {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			atEachStop(t, w.chosenBefore(true, offSale), func(_ *testing.T, stopped string, r *running, x ready) {
				x.isMended(r, "T27 J1 "+stopped, w.came, w.may, costOf(w.came))
			})
		})
	}
}

// boughtAnew are Small, and Big that went back in March and was put back then. In April they buy Big
// again, and Email beside it, choose something for May, and then Email's money goes back.
func boughtAnew(noted []string) func(t *testing.T) ready {
	return func(t *testing.T) ready {
		t.Helper()
		x := paying(t, march.Add(day), stripetest.Good, "small")
		x.changesTo(x.subscription, "big")
		x.heard(x.r)
		x.at(march.Add(2 * day))
		x.givesBack(0)
		x.r.minute()
		x.is("design E28 with Big given back Stripe has", x.itemsThere(x.subscription), "small")
		x.leapsTo(x.r, aprilThe(5, 12, 0))
		x.changesTo(x.subscription, "big")
		x.heard(x.r)
		x.at(aprilThe(6, 12, 0))
		x.changesTo(x.subscription, "big", "mail")
		x.heard(x.r)
		x.at(aprilThe(8, 12, 0))
		x.notes(noted)
		if len(x.stripe.News()) > x.told { // a plan that is noted has none
			x.hears(x.r)
		}
		x.r.minute()
		x.at(aprilThe(9, 12, 0))
		x.paysBack(x.customer, 0, 0)
		x.hears(x.r)
		return x
	}
}

var wishesAnew = map[string]struct{ noted, may []string }{
	"cancelled": {}, "a smaller plan": {[]string{"small", "mail"}, []string{"small"}}, "Email stopped": {[]string{"big"}, []string{"big"}},
}

// TestAWishStaysWhereAnOlderMonthHadTheSamePlan: Big went back in March, and that says nothing of the Big
// that was bought in April. Only Email is taken out, and what was chosen for May stays.
func TestAWishStaysWhereAnOlderMonthHadTheSamePlan(t *testing.T) { // PAY-R13, PAY-AC14, PAY-AC29, PAY-AC30, design E28, E30, T27 J1
	t.Parallel()
	for name, tc := range wishesAnew {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			x := boughtAnew(tc.noted)(t)
			all := x.sums(x.customer) // March, Big, April, Big again and Email
			x.r.minute()
			x.r.minute()
			x.is("design E28 with Email given back it has", x.gets(0), has([]string{"big"}))
			x.isMended(x.r, "T27 J1", []string{"big"}, tc.may, 1100+all[len(all)-2])
		})
	}
}

// TestSlow_StoppedWhereAnOlderMonthHadTheSamePlan is that with the program stopped at each request.
func TestSlow_StoppedWhereAnOlderMonthHadTheSamePlan(t *testing.T) { // PAY-R13, PAY-AC14, PAY-AC29, PAY-AC30, design E28, E30, T27 J1
	t.Parallel()
	for name, tc := range wishesAnew {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			atEachStop(t, boughtAnew(tc.noted), func(_ *testing.T, stopped string, r *running, x ready) {
				all := x.sums(x.customer)
				x.isMended(r, "T27 J1 "+stopped, []string{"big"}, tc.may, 1100+all[len(all)-2])
			})
		})
	}
}

// TestAnOwnerCancelsWhileTheFormerPlanIsHeld for May 1, on the pages, and keeps it after all: Small isn't
// sold any more, so Stripe has Big until then, and they have Small.
func TestAnOwnerCancelsWhileTheFormerPlanIsHeld(t *testing.T) { // PAY-AC14, PAY-AC29, PAY-AC30, design E9, E28, T27 J1
	t.Parallel()
	for name, tc := range map[string]struct {
		does func(b *buyer)
		may  []string
	}{
		"nothing is chosen":       {func(*buyer) {}, []string{"small"}},
		"cancelled":               {func(b *buyer) { b.posts(ada, cancelling) }, nil},
		"cancelled and then kept": {func(b *buyer) { b.posts(ada, cancelling); b.lastsUntilDone(); b.keeps(ada) }, []string{"small"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			whoPays(t, "small", func(t *testing.T, b *buyer) {
				b.startHasRoom()
				is := b.standing(0)
				x := ready{shop: b.shop, r: b.r, customer: is.Customer, subscription: is.Subscription}
				b.changesTo(x.subscription, "big")
				b.hearsAll()
				b.itIs(lateInMarch)
				x.paysBack(x.customer, 0, 0)
				b.changes("small", "active", "false")
				b.goes(time.Until(aprilThe(2, 12, 0))) // the news comes only now
				b.hearsAll()
				b.lastsUntilDone()
				b.hearsAll()
				b.is("design E28 on April 2 it has", b.gets(0), onSmall)
				b.is("design E28 on April 2 Stripe has", b.stripeHas(), "big; then small")
				b.itIs(aprilThe(3, 12, 0))
				tc.does(b)
				b.hearsAll()
				b.lastsUntilDone()
				page := b.opens(ada, thePlan)
				if says := page.says("April 30"); says != (len(tc.may) == 0) {
					t.Errorf("design E9 the page says that it ends on April 30: %v, want %v: %s", says, len(tc.may) == 0, page.words)
				}
				for _, at := range []time.Time{aprilThe(4, 12, 0), aprilThe(20, 12, 0)} {
					b.itIs(at)
					b.lastsUntilDone()
					b.is("design E28 on "+at.Format("January 2")+" it has", b.gets(0), onSmall)
					if got, _ := x.paidFor(aprilBegins, mayBegins); got != 1100 {
						t.Errorf("PAY-R13 on %s %d is kept for April, want 1100", at.Format("January 2"), got)
					}
				}
				for _, at := range []time.Time{inMay, mayBegins.AddDate(0, 0, 9)} {
					b.itIs(at)
					b.lastsUntilDone()
					b.is("PAY-AC14 on "+at.Format("January 2")+" it has", b.gets(0), has(tc.may))
					if got, _ := x.paidFor(mayBegins, mayBegins.AddDate(0, 1, 0)); got != costOf(tc.may) {
						t.Errorf("PAY-AC14 on %s %d is paid for May, want %d", at.Format("January 2"), got, costOf(tc.may))
					}
				}
			})
		})
	}
}

// ---- a month that went back, seen late ----

// seenLate is Small, of which all of March went back, and nobody looks until then.
func seenLate(back string, lost bool, seen time.Time) func(t *testing.T) ready {
	return func(t *testing.T) ready {
		t.Helper()
		card := stripetest.Good
		if lost {
			card = stripetest.Disputed
		}
		x := paying(t, march.Add(time.Hour), card, "small")
		x.paysWith(x.customer, stripetest.Good)
		x.r.stops()
		x.at(turnMoments[back])
		if lost {
			x.stripe.Decides(x.customer, "lost")
		} else {
			x.paysBack(x.customer, 0, 0)
		}
		x.at(seen)
		x.r = x.opens()
		x.hears(x.r)
		return x
	}
}

var looks = []time.Time{aprilThe(1, 10, 30), aprilThe(9, 12, 0), time.Date(2027, time.May, 1, 5, 0, 0, 0, time.UTC),
	time.Date(2027, time.May, 1, 10, 30, 0, 0, time.UTC), inMay, time.Date(2027, time.June, 2, 12, 0, 0, 0, time.UTC), time.Date(2027, time.September, 2, 12, 0, 0, 0, time.UTC)}

// TestAMonthThatWentBackEndsThePlanHoweverLateItIsSeen: over since March, and each month that was charged
// after it goes back. One that went back once it was over ends nothing, however late that is seen.
func TestAMonthThatWentBackEndsThePlanHoweverLateItIsSeen(t *testing.T) { // PAY-AC29, PAY-R13, PAY-D10, design E32, T27 J2
	t.Parallel()
	for _, seen := range looks {
		for _, lost := range []bool{false, true} {
			for back, ends := range map[string]bool{"March 25": true, "March 31 21:00": true, "April 1 05:00": true, "April 1 10:30": false} {
				if back == "April 1 10:30" && lost {
					continue // the bank took it in March, whenever it is decided
				}
				t.Run(fmt.Sprintf("back on %s, lost %v, seen on %s", back, lost, seen.Format("January 2 15:04")), func(t *testing.T) {
					t.Parallel()
					x := seenLate(back, lost, seen)(t)
					x.r.minute()
					x.r.minute()
					x.at(x.now().Add(2 * time.Hour)) // a month that is a draft is charged by now
					x.r.minute()
					got, _ := x.paidFor(aprilBegins, x.now())
					if ends {
						if x.isOver(x.r, "T27 J2", x.customer, x.subscription); got != 0 {
							t.Errorf("T27 J2 of what was charged after March %d is kept, want nothing", got)
						}
						return
					}
					x.stillGoesOn("T27 J2 with March back in April", got)
				})
			}
		}
	}
}

// stillGoesOn fails unless they have Small, and every month from April on was paid and is kept.
func (x ready) stillGoesOn(what string, kept int) {
	x.t.Helper()
	x.is(what+" it has", x.gets(0), onSmall)
	x.is(what+" at Stripe it is", x.status(x.subscription), "active")
	months := 0
	for from := aprilBegins; from.Add(11 * time.Hour).Before(x.now()); from = from.AddDate(0, 1, 0) { // when Stripe charges it
		months++
	}
	if kept != 1100*months {
		x.t.Errorf("%s %d is kept from April on, want %d for %d months", what, kept, 1100*months, months)
	}
}

// TestStoppedWhereAMonthThatWentBackIsSeenAfterTwoTurns, at each request that it takes.
func TestStoppedWhereAMonthThatWentBackIsSeenAfterTwoTurns(t *testing.T) { // PAY-AC29, PAY-AC32, PAY-R13, T27 J2
	t.Parallel()
	atEachStop(t, seenLate("March 31 21:00", false, inMay), func(t *testing.T, stopped string, r *running, x ready) {
		x.isOver(r, "T27 J2 "+stopped, x.customer, x.subscription)
		if got, _ := x.paidFor(time.Time{}, x.now()); got != 0 {
			t.Errorf("T27 J2 %s %d is kept in all, want nothing", stopped, got)
		}
	})
}
