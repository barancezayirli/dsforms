package hosted_test

import (
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// While a month that has turned is still being mended, since Stripe takes no change (K1 and K2 of T27 of
// phase 3): what an owner chose for the next 1st is what every page says and what every press goes by, and
// it keeps its date, however long the mending takes. What is expected comes from planning/specs/payments.md
// (PAY-R12 to PAY-R14, PAY-AC14, PAY-AC25, PAY-AC29, PAY-AC30), and the design's E9, E28 and E30. The
// drivers are in changer_test.go, and in turn_grid_test.go and turn_test.go.

// onThePages is an owner who chose something on April 3. The bank had disputed the change of March 27
// that came before it, and takes that money back on April 6, while Stripe takes no change. While a
// payment is disputed the pages take an end alone, so what else was chosen is noted at Stripe, as a page
// leaves it there. Whoever has nothing disputed chooses it on our page.
type onThePages struct {
	came, to string                  // what they came with, and what March 27 made of it
	chooses  func(b *buyer, x ready) // on April 3
	onPage   func(b *buyer)          // the same with nothing disputed, nil where that is no other press
	may      string                  // what May is for then
	presses  map[string]pressed      // on April 6
}

// pressed is what is pressed while the mending waits, and what May is for after it. Of a page that can't
// do it until then nothing is taken, so that what was chosen before stays.
type pressed struct {
	does   func(b *buyer, open map[string]url.Values)
	may    string
	cannot bool
}

func theyCancel(b *buyer)   { b.t.Helper(); b.lands(ada, b.posts(ada, cancelling)) }
func theyKeep(b *buyer)     { b.t.Helper(); b.keeps(ada) }
func theyStopMail(b *buyer) { b.t.Helper(); b.lands(ada, b.stopsMail()) }
func theyKeepMail(b *buyer) { b.t.Helper(); b.lands(ada, b.keepsMail()) }

// by is a press that has no page open since before.
func by(does func(b *buyer), may string) pressed {
	return pressed{does: func(b *buyer, _ map[string]url.Values) { b.t.Helper(); does(b) }, may: may}
}

// fromAnOldPage presses a plan on the page that names a sum of before.
func fromAnOldPage(short, may string) pressed {
	return pressed{does: func(b *buyer, open map[string]url.Values) {
		b.t.Helper()
		b.says1("PAY-R13 from an old page", b.sends(ada, short, open[short]), notDone)
	}, may: may, cannot: true}
}

// without is what Stripe has now, but for one of it.
func without(b *buyer, short string) []string {
	b.t.Helper()
	now, _, _ := strings.Cut(b.stripeHas(), ";")
	return slices.DeleteFunc(strings.Fields(now), func(one string) bool { return one == short })
}

const theEnd, goesOnAsItIs = "", "nothing is pressed"

var mendings = map[string]onThePages{
	"nothing": {came: "small mail", to: "big mail", chooses: func(*buyer, ready) {}, may: "small mail", presses: map[string]pressed{
		"to cancel": by(theyCancel, theEnd), "to stop Email": by(theyStopMail, "small"),
		"Big": fromAnOldPage("big", "small mail"),
	}},
	"the end": {came: "small mail", to: "big mail", chooses: func(b *buyer, _ ready) { b.t.Helper(); theyCancel(b) }, may: theEnd, presses: map[string]pressed{
		"to stop Email": by(theyStopMail, theEnd), "to cancel": by(theyCancel, theEnd), "to keep the plan": by(theyKeep, "small mail"),
		"Big": fromAnOldPage("big", theEnd),
	}},
	"that Email stops": {came: "small mail", to: "big mail", chooses: func(b *buyer, x ready) { b.t.Helper(); x.notes(without(b, "mail")) }, onPage: theyStopMail, may: "small", presses: map[string]pressed{
		"to stop Email": by(theyStopMail, "small"), "to keep Email": by(theyKeepMail, "small mail"), "to cancel": by(theyCancel, theEnd),
		"Big": fromAnOldPage("big", "small"),
	}},
	"a smaller plan": {came: "big", to: "big mail", chooses: func(b *buyer, x ready) { b.t.Helper(); x.notes(append(without(b, "big"), "small")) }, onPage: func(b *buyer) { b.t.Helper(); b.chooses(ada, "small") }, may: "small", presses: map[string]pressed{
		"to keep the plan": by(theyKeep, "big"), "to cancel": by(theyCancel, theEnd), "Small": fromAnOldPage("small", "small"),
	}},
}

// theirPages are the page of the plan and that of payment above its invoices, without what is only said
// while a press is not at Stripe yet.
func (b *buyer) theirPages() (plan, payment string) {
	b.t.Helper()
	b.opens(ada, thePlan) // what is said once is said here
	said := func(words string) string {
		return strings.Join(strings.Fields(strings.ReplaceAll(words, beingConfirmed, "")), " ")
	}
	above, _, _ := strings.Cut(b.opens(ada, billing).words, "Invoices ")
	return said(b.opens(ada, thePlan).words), said(above)
}

// of is what is there of these short names, sorted.
func of(shorts string) []string { return slices.Sorted(slices.Values(strings.Fields(shorts))) }

// plays goes on until April 8 and gives what the pages say at each moment. Until then the mending fails at
// that request. With "" nothing goes back, and nothing fails.
func (w onThePages) plays(t *testing.T, fails string, press *pressed, then func(b *buyer, x ready)) (says map[string]string) {
	t.Helper()
	says = map[string]string{}
	goesBack := fails != ""
	whoPays(t, w.came, func(t *testing.T, b *buyer) {
		b.startHasRoom()
		is := b.standing(0)
		x := ready{shop: b.shop, r: b.r, customer: is.Customer, subscription: is.Subscription}
		open := map[string]url.Values{}
		b.itIs(time.Date(2027, time.March, 26, 12, 0, 0, 0, time.UTC))
		another := "big"
		if strings.Contains(w.came, "big") {
			another = "small"
		}
		_, open[another], _ = b.offered(ada, another)
		b.itIs(time.Date(2027, time.March, 27, 12, 0, 0, 0, time.UTC))
		if goesBack {
			x.paysWith(x.customer, stripetest.Disputed)
			b.changesTo(x.subscription, strings.Fields(w.to)...)
			x.paysWith(x.customer, stripetest.Good)
			b.hearsAll()
			b.lastsUntilDone()
		}
		b.itIs(aprilThe(3, 12, 0))
		if goesBack || w.onPage == nil {
			w.chooses(b, x)
		} else {
			w.onPage(b)
		}
		b.hearsAll()
		b.lastsUntilDone()
		b.itIs(aprilThe(6, 12, 0))
		mended := func() {}
		if goesBack {
			mended = b.stripe.Breaks(fails, stripetest.Away)
			b.stripe.Decides(x.customer, "lost")
		}
		reads := func(when string) {
			plan, payment := b.theirPages()
			says[when+", the plan"], says[when+", payment"] = plan, payment
		}
		b.hearsAll()
		b.lastsUntilDone()
		b.is("PAY-R13 on April 6 it has", b.gets(0), has(of(w.came)))
		if press != nil && (goesBack || !press.cannot) {
			press.does(b, open)
			b.lastsUntilDone()
		}
		reads("on April 6")
		b.itIs(aprilThe(8, 12, 0))
		mended()
		b.lastsUntilDone()
		b.goes(2 * time.Minute)
		b.hearsAll()
		b.lastsUntilDone()
		reads("on April 8")
		if then != nil {
			then(b, x)
		}
	})
	return says
}

// TestWhatWasChosenIsWhatEachPageSaysAndEachPressGoesBy, while the month before it is mended: the pages say
// what they say to somebody who chose the same with nothing gone back. An end that was noted stays one
// where Email is stopped after it. What can't be done until then changes nothing.
func TestWhatWasChosenIsWhatEachPageSaysAndEachPressGoesBy(t *testing.T) { // PAY-R13, PAY-AC14, PAY-AC25, PAY-AC29, PAY-AC30, design E9, E28, E30, T27 K1
	t.Parallel()
	for chosen, w := range mendings {
		each := map[string]*pressed{goesOnAsItIs: nil}
		for name, one := range w.presses {
			each[name] = &one
		}
		for name, press := range each {
			t.Run(fmt.Sprintf("chosen is %s, then %s", chosen, name), func(t *testing.T) {
				t.Parallel()
				may := of(w.may)
				if press != nil {
					may = of(press.may)
				}
				want := w.plays(t, "", press, nil)
				for _, fails := range overThe1st[:2] {
					t.Run("failing at "+fails, func(t *testing.T) {
						t.Parallel()
						got := w.plays(t, fails, press, func(b *buyer, x ready) { x.mayIs(b, of(w.came), may) })
						for when, words := range want {
							if got[when] != words {
								t.Errorf("T27 K1 %s it reads\n%s\nand to somebody of whom nothing went back\n%s", when, got[when], words)
							}
						}
					})
				}
			})
		}
	}
}

// mayIs fails unless they have what they came with until May, which April is paid for once, and from May 1
// on what was chosen for it, and pay that.
func (x ready) mayIs(b *buyer, came, may []string) {
	b.t.Helper()
	for _, one := range []struct {
		at, from time.Time
		has      []string
	}{
		{aprilThe(10, 12, 0), aprilBegins, came}, {aprilThe(20, 12, 0), aprilBegins, came},
		{inMay, mayBegins, may}, {mayBegins.AddDate(0, 0, 9), mayBegins, may},
	} {
		b.itIs(one.at)
		b.lastsUntilDone()
		on := one.at.Format("January 2")
		b.is("PAY-AC14 on "+on+" it has", b.gets(0), has(one.has))
		if kept, _ := x.paidFor(one.from, one.from.AddDate(0, 1, 0)); kept != costOf(one.has) {
			b.t.Errorf("PAY-AC14 on %s %d is kept for the month, want %d", on, kept, costOf(one.has))
		}
	}
}

// ---- a mending that lasts over the next 1st ----

// lastsOver is a choice of April 3 for May, over a change of March that the bank takes back on April 9 at
// nine in the evening. From then on Stripe fails there until May 2, or it is killed once so many requests
// have arrived. The service looks each day meanwhile, or is off after that evening until May 2.
func (w aWish) lastsOver(where string, killedAfter int, off bool) func(t *testing.T) ready {
	return func(t *testing.T) ready {
		t.Helper()
		x := paying(t, march.Add(7*day), stripetest.Good, w.came...)
		x.paysWith(x.customer, stripetest.Disputed)
		x.changesTo(x.subscription, w.to...)
		x.paysWith(x.customer, stripetest.Good)
		x.heard(x.r)
		x.leapsTo(x.r, lateInMarch)
		x.leapsTo(x.r, aprilThe(3, 12, 0))
		x.notes(w.noted)
		x.heard(x.r)
		x.leapsTo(x.r, aprilThe(9, 21, 0))
		x.stripe.Decides(x.customer, "lost")
		x.hears(x.r)
		if killedAfter < 0 {
			return x // to see what the mending asks
		}
		if killedAfter > 0 {
			x.from(func(is int) (cut, lost bool) { return is > killedAfter, is == killedAfter })
			x.r.minute()
			x.r.stops()
			x.from(nil)
			x.at(inMay) // nothing runs until then
			x.r = x.opens()
			return x
		}
		first := where
		if where == all {
			first = overThe1st[1] // it hears that the money is lost, and then nothing any more
		}
		mended := x.stripe.Breaks(first, stripetest.Away)
		x.r.minute()
		x.is("PAY-R13 on April 9 it has", x.gets(0), has(w.came))
		if off {
			x.r.stops()
			mended()
			x.at(inMay)
			x.r = x.opens()
			x.hears(x.r)
			return x
		}
		if where == all {
			mended()
			mended = x.stripe.Breaks(all, stripetest.Away)
		}
		x.leapsTo(x.r, aprilThe(30, 12, 0))
		x.is("PAY-R13 on April 30 it has", x.gets(0), has(w.came))
		x.leapsTo(x.r, mayBegins.Add(12*time.Hour))
		x.is("PAY-AC14 on May 1, with Stripe still failing, it has", x.gets(0), has(w.may))
		x.at(inMay)
		mended()
		return x
	}
}

// cameOnTime fails unless what was chosen has held from May 1 on, and May and June are paid for that. Where
// Stripe had put the change back and its lines were still there as the month turned, they are borne and
// never charged later: they are worth what the change cost for April, which went back on the card already.
// May is less by that, and June by what is more than May, and no month after it. Of a
// plan that ended it stays on the balance. With Email stopped these
// are the sums: 3300 less 1100 is 2200, May and June should cost 1100 each, so that neither takes anything,
// and the 700 that Stripe has on May's bill for Email go to the balance, as they would on a right bill.
func (x ready) cameOnTime(r *running, what string, w aWish, canBeBorne ...int) {
	x.t.Helper()
	month := costOf(w.may)
	borne := x.leftOnMay()
	if !slices.Contains(canBeBorne, borne) {
		x.t.Errorf("T27 K2 %s %d is borne, want one of %v", what, borne, canBeBorne)
	}
	may := max(0, month-borne)
	june := max(0, month-max(0, borne-month))
	july := max(0, month-max(0, borne-2*month))
	for _, to := range []time.Time{mayBegins.AddDate(0, 0, 2).Add(12 * time.Hour), mayBegins.AddDate(0, 0, 9).Add(12 * time.Hour), mayBegins.AddDate(0, 1, 1).Add(12 * time.Hour)} {
		if to.After(x.now()) {
			x.leapsTo(r, to)
		}
		r.minute()
		on := what + " on " + to.Format("January 2")
		x.is("PAY-AC14 "+on+" it has", x.gets(0), has(w.may))
		status := "active"
		if len(w.may) == 0 {
			status = "canceled"
		} else {
			x.is("PAY-AC14 "+on+" at Stripe it is for", x.itemsThere(x.subscription), strings.Join(slices.Sorted(slices.Values(w.may)), " "))
		}
		x.is("PAY-AC14 "+on+" at Stripe it is", x.status(x.subscription), status)
		if got, _ := x.paidFor(aprilBegins, mayBegins); got != costOf(w.came) {
			x.t.Errorf("PAY-R13 %s %d is kept for April, want %d", on, got, costOf(w.came))
		}
		if got, _ := x.paidFor(mayBegins, juneBegins); got != may {
			x.t.Errorf("PAY-AC14 %s %d is kept for May, want %d of %d, with %d borne", on, got, may, month, borne)
		}
	}
	julyBegins := juneBegins.AddDate(0, 1, 0)
	if got, _ := x.paidFor(juneBegins, julyBegins); got != june {
		x.t.Errorf("PAY-AC14 %s %d is kept for June, want %d of %d, with %d borne", what, got, june, month, borne)
	}
	if borne == 0 {
		return
	}
	x.leapsTo(r, julyBegins.AddDate(0, 0, 1).Add(12*time.Hour))
	r.minute()
	if got, _ := x.paidFor(julyBegins, julyBegins.AddDate(0, 1, 0)); got != july {
		x.t.Errorf("PAY-AC14 %s %d is kept for July, want %d of %d, with %d borne", what, got, july, month, borne)
	}
	rest := max(0, borne-3*month) // of a plan that ended there is no bill that could take it
	if left := fmt.Sprint(x.stripe.Does("GET", "customers/"+x.customer)["balance"]); left != fmt.Sprint(-rest) {
		x.t.Errorf("PAY-AC14 %s in July the balance is %s, want %d", what, left, -rest)
	}
}

// canBeBorne is nothing, or what the change cost for April, and never more.
func (w aWish) canBeBorne() []int { return []int{0, costOf(w.to) - costOf(w.came)} }

// leftOnMay is what the lines of a change that was put back take off the bill of May: those for days before
// it begins.
func (x ready) leftOnMay() (cents int) {
	x.t.Helper()
	rows, _ := x.stripe.Does("GET", "invoices", "customer", x.customer, "limit", "100")["data"].([]any)
	for _, one := range rows {
		bill := one.(map[string]any)
		if at := time.Unix(int64(bill["created"].(float64)), 0); at.Before(mayBegins) || !at.Before(mayBegins.AddDate(0, 0, 1)) {
			continue
		}
		for _, l := range bill["lines"].(map[string]any)["data"].([]any) {
			line := l.(map[string]any)
			if from := line["period"].(map[string]any)["start"].(float64); time.Unix(int64(from), 0).Before(mayBegins) {
				cents -= int(line["amount"].(float64))
			}
		}
	}
	return cents
}

// overThe1st are the ways in which Stripe fails for so long: after it has put the change back and dropped
// what was noted, before that, and in all.
var overThe1st = []string{"DELETE /v1/invoiceitems/*", "POST /v1/subscriptions/*", all}

const all = "* *"

// TestAWishKeepsItsDateThoughTheMendingLastsLonger than the month: an end, a smaller plan and an extra that
// is to stop hold from May 1, though Stripe takes the rest on May 2 alone. A plan that was to end is over
// since April 30, and what was taken for May goes back.
func TestAWishKeepsItsDateThoughTheMendingLastsLonger(t *testing.T) { // PAY-R13, PAY-AC14, PAY-AC25, PAY-AC29, PAY-AC30, design E9, E28, E30, T27 K2
	t.Parallel()
	for name, w := range wishes {
		for _, where := range overThe1st {
			t.Run(name+", failing at "+where, func(t *testing.T) {
				t.Parallel()
				x := w.lastsOver(where, 0, false)(t)
				x.r.minute()
				x.r.minute()
				x.cameOnTime(x.r, "T27 K2", w, w.canBeBorne()...)
			})
		}
	}
}

// TestSlow_AWishKeepsItsDateThoughStoppedInMay is that with nothing running until May 2, and the program
// killed then, at each request of the mending.
func TestSlow_AWishKeepsItsDateThoughStoppedInMay(t *testing.T) { // PAY-R13, PAY-AC14, PAY-AC25, PAY-AC29, PAY-AC30, design E9, E28, E30, T27 K2
	t.Parallel()
	for name, w := range wishes {
		for _, where := range overThe1st {
			if where == all || where == overThe1st[1] && len(w.noted) == 0 {
				continue // the first is as the one before it, and of the second Stripe itself has ended it
			}
			t.Run(name+", failing at "+where+", off until May 2 and killed then", func(t *testing.T) {
				t.Parallel()
				atEachStop(t, w.lastsOver(where, 0, true), func(_ *testing.T, stopped string, r *running, x ready) {
					x.cameOnTime(r, "T27 K2 "+stopped, w, w.canBeBorne()...)
				})
			})
		}
	}
}

// TestSlow_AWishKeepsItsDateThoughNothingRunsUntilMay: the program is killed in the middle of the mending, after
// each request of it, and begins again on May 2.
func TestSlow_AWishKeepsItsDateThoughNothingRunsUntilMay(t *testing.T) { // PAY-AC14, PAY-AC32, PAY-R13, T27 K2
	t.Parallel()
	for name, w := range wishes {
		mends := func(t *testing.T) ready { // on April 9, with nothing in the way
			t.Helper()
			return w.lastsOver("", -1, false)(t)
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			for n := range asksOfAMinute(t, mends) {
				t.Run(fmt.Sprintf("killed after request %d", n+1), func(t *testing.T) {
					t.Parallel()
					x := w.lastsOver("", n+1, false)(t)
					borne, dropped := w.canBeBorne(), 0
					for _, one := range x.stripe.Asked() {
						if one.Method == http.MethodDelete && strings.HasPrefix(one.Path, "/v1/invoiceitems/") {
							dropped++
						}
					}
					// Another plan leaves two lines, which are deleted one after the other: 1100 for the former
					// plan, and 3300 less for the one that went back. Killed between the two, with nothing that
					// runs until May, the 3300 alone are left. That is borne here and nowhere else: in the other
					// order the 1100 would be left, and the owner would pay them for nothing.
					if dropped == 1 && w.to[0] != w.came[0] {
						borne = []int{costOf(w.to[:1])}
					}
					x.r.minute()
					x.r.minute()
					x.cameOnTime(x.r, "T27 K2", w, borne...)
				})
			}
		})
	}
}
