package hosted_test

import (
	"fmt"
	"maps"
	"math"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// Where a change goes back, the former price is put back at Stripe, and the lines that this leaves for the next invoice are
// deleted. Here Stripe refuses to delete them (Q7 of the QA of phase 3, 2026-12-28). As long as one of ours is there it is
// asked again, by the gaps of all that can't be finished yet, and whoever runs the service is told once. What somebody
// made by hand stays. How the same goes after a purchase that came late is in hosted_late_request_test.go.

// goesBack are the ways on which a change goes back, for one of April 5. each gives it as it is right before, and what has
// it go.
var goesBack = map[string]func(t *testing.T, d aDispute) (x ready, goes func()){
	isPaidBack: func(t *testing.T, d aDispute) (ready, func()) {
		x := paying(t, midApril, stripetest.Good, d.came...)
		x.changesWith(stripetest.Good, d.to...)
		return x, func() { x.paysBack(x.customer, 0, 0); x.heard(x.r) }
	},
	"its dispute is lost": func(t *testing.T, d aDispute) (ready, func()) {
		x := d.isDisputedOn(t, midApril)
		x.leapsTo(x.r, midApril.Add(3*day))
		return x, func() { x.stripe.Decides(x.customer, "lost"); x.heard(x.r) }
	},
	"its dispute is 14 days old": func(t *testing.T, d aDispute) (ready, func()) {
		x := d.isDisputedOn(t, midApril)
		x.leapsTo(x.r, overMidApril.Add(-time.Minute))
		return x, func() { x.at(overMidApril.Add(time.Minute)); x.r.minute() }
	},
}

// goneBack are the changes, by how many lines they leave: one for what went back, one for the former plan and one for the
// days on which that was there before (tried on 2026-12-28).
var goneBack = map[string]struct {
	aDispute
	lines int
}{
	"an extra":                   {disputes["an extra"], 1},
	"a bigger plan":              {disputes["a bigger plan"], 3},
	"a bigger plan beside Email": {disputes["a bigger plan beside Email"], 3},
	allOfThem:                    {aDispute{came: []string{"small"}, to: []string{"big", "mail"}}, 4},
}

const (
	isPaidBack = "paid back by hand"
	allOfThem  = "both at once"
	onceAlone  = -2 // the first one is refused, once
	eachOfThem = -1 // all of them are
)

// isProvedBy says which cells run. All ways lead to the same putting back, and all changes to the same deleting. So each
// line alone is refused where there are the most of them, each change goes back by hand, and each way has the change with
// the most lines and the one with a single one.
func isProvedBy(way, what string, nth int, overTheTurn bool) bool {
	switch {
	case way == isPaidBack:
		return nth < 0 || what == allOfThem
	case what == allOfThem: // a line on the bill of May is paid back beside what the bank took
		return nth < 0 || overTheTurn
	}
	return what == "an extra" && nth == eachOfThem
}

// refusedLine names the nth of so many lines, and all of them below zero.
func refusedLine(nth, lines int) string {
	if nth < 0 {
		return fmt.Sprintf("all %d", lines)
	}
	return fmt.Sprintf("line %d of %d", nth+1, lines)
}

const (
	aLine      = "DELETE /v1/invoiceitems/*"
	madeByHand = "zz by hand"
)

// lines are those that wait for the next invoice, without what was made by hand: what they are worth, by their ids.
func (x ready) lines() (ids []string, cents map[string]int) {
	x.t.Helper()
	cents = map[string]int{}
	rows, _ := x.stripe.Does("GET", "invoiceitems", "customer", x.customer, "pending", "true", "limit", "100")["data"].([]any)
	for _, one := range rows {
		if is := one.(map[string]any); is["description"] != madeByHand {
			ids = append(ids, is["id"].(string))
			cents[is["id"].(string)] = int(is["amount"].(float64))
		}
	}
	slices.Sort(ids)
	return ids, cents
}

// isRefused has the change go back while Stripe refuses to delete one of the lines, the nth, or all of them where that is
// below zero. It gives what those that stay are worth.
func (x ready) isRefused(goes func(), lines, nth int) (left int, mended func()) {
	x.t.Helper()
	x.stripe.Does("POST", "invoiceitems", "subscription", x.subscription, "amount", "500", "currency", "usd", "description", madeByHand)
	mended = x.stripe.Breaks(aLine, stripetest.Refuses)
	goes()
	ids, cents := x.lines()
	if len(ids) != lines {
		x.t.Fatalf("%d lines wait, want %d, or this tests nothing", len(ids), lines)
	}
	if nth >= 0 {
		of := x.stripe.Breaks("DELETE /v1/invoiceitems/"+ids[nth], stripetest.Refuses)
		mended()
		return cents[ids[nth]], of
	}
	for _, one := range cents {
		left += one
	}
	return left, mended
}

// onlyByHand fails unless nothing of ours waits, and what was made by hand still does. It is taken away then, since May
// would charge it.
func (x ready) onlyByHand(what string) {
	x.t.Helper()
	if all := x.waitsThere(x.customer); !slices.Equal(all, []string{madeByHand}) {
		x.t.Errorf("T27 H4 %s these wait at Stripe for the next invoice: %q, want the one by hand alone", what, all)
	}
	x.noneByHand()
}

func (x ready) noneByHand() {
	x.t.Helper()
	rows, _ := x.stripe.Does("GET", "invoiceitems", "customer", x.customer, "pending", "true", "limit", "100")["data"].([]any)
	for _, one := range rows {
		if is := one.(map[string]any); is["description"] == madeByHand {
			x.stripe.Does("DELETE", "invoiceitems/"+is["id"].(string))
		}
	}
}

// TestALineThatStripeRefusesToDeleteIsAskedForAgain until it is gone, and the next month costs its price.
func TestALineThatStripeRefusesToDeleteIsAskedForAgain(t *testing.T) { // PAY-AC29, PAY-D10, PAY-R8, PAY-R13, PAY-R14, PAY-R16, design E28, E32, Q7
	t.Parallel()
	for way, goes := range goesBack {
		for what, d := range goneBack {
			for nth := onceAlone; nth < d.lines; nth++ {
				if !isProvedBy(way, what, nth, false) {
					continue
				}
				how := refusedLine(nth, d.lines) + ", for an hour"
				if nth == onceAlone {
					how = "the first one, once"
				}
				t.Run(fmt.Sprintf("%s/%s/%s", way, what, how), func(t *testing.T) {
					t.Parallel()
					x, goes := goes(t, d.aDispute)
					told := len(x.written())
					if nth == onceAlone {
						x.stripe.Does("POST", "invoiceitems", "subscription", x.subscription, "amount", "500", "currency", "usd", "description", madeByHand)
						x.stripe.Meets(aLine, stripetest.Refuses)
						goes()
						for range 5 { // the first gaps are 45 seconds and two minutes
							x.at(x.now().Add(time.Minute))
							x.r.minute()
						}
						x.onlyByHand("five minutes later")
						if n := len(x.written()) - told; n > 1 {
							t.Errorf("PAY-R16 whoever runs the service has %d emails, want one at most", n)
						}
					} else {
						_, mended := x.isRefused(goes, d.lines, nth)
						x.is("design E28 it has", x.gets(0), has(d.came))
						since := len(x.stripe.Asked())
						for range 60 {
							x.at(x.now().Add(time.Minute))
							x.r.minute()
						}
						tries := map[string]int{} // by the line
						for _, one := range x.stripe.Asked()[since:] {
							if one.Method == http.MethodDelete && strings.HasPrefix(one.Path, "/v1/invoiceitems/") {
								tries[one.Path]++
							}
						}
						// By the gaps of 45 seconds, 2, 5, 15 and 60 minutes these are five tries at most, and one more for the news. A try
						// may end at the first line that is refused, so it is the most of any line that counts.
						if most := slices.Max(append(slices.Collect(maps.Values(tries)), 0)); most < 3 || most > 6 {
							t.Errorf("T27 H4 in an hour Stripe was asked %d times to delete the same line, want 3 to 6 times", most)
						}
						x.toRunnerOnce("while a line stays")
						mended()
						x.at(x.now().Add(time.Hour)) // the longest gap
						x.r.minute()
						x.onlyByHand("an hour after Stripe takes it again")
					}
					x.is("design E28 then it has", x.gets(0), has(d.came))
					x.leapsTo(x.r, inMay)
					x.isInMay("T27 H4 the lines gone", d.came)
					if left := x.balance(); left != 0 {
						t.Errorf("PAY-R8 the balance is %d, want 0", left)
					}
					if n := len(x.written()) - told; n > 1 {
						t.Errorf("PAY-R16 by May whoever runs the service has %d emails, want one at most", n)
					}
				})
			}
		}
	}
}

// TestALineThatStripeRefusesToDeleteUntilTheMonthHasTurned is on the bill of May. Where that makes it dearer, what is too
// much goes back, once. Where it makes it cheaper, that is borne, and never charged later.
func TestALineThatStripeRefusesToDeleteUntilTheMonthHasTurned(t *testing.T) { // PAY-AC29, PAY-D10, PAY-R8, PAY-R13, PAY-R14, PAY-R16, design E28, E32, Q7
	t.Parallel()
	for way, goes := range goesBack {
		for what, d := range goneBack {
			for nth := eachOfThem; nth < d.lines; nth++ {
				if !isProvedBy(way, what, nth, true) {
					continue
				}
				t.Run(fmt.Sprintf("%s/%s/%s", way, what, refusedLine(nth, d.lines)), func(t *testing.T) {
					t.Parallel()
					x, goes := goes(t, d.aDispute)
					left, mended := x.isRefused(goes, d.lines, nth)
					if ids, _ := x.lines(); nth >= 0 { // the others are gone, by us or by somebody
						for n, id := range ids {
							if n != nth {
								x.stripe.Does("DELETE", "invoiceitems/"+id)
							}
						}
					}
					x.leapsTo(x.r, aprilThe(30, 12, 0))
					x.noneByHand()
					x.leapsTo(x.r, mayBegins.Add(12*time.Hour))
					x.at(inMay)
					mended()
					cost := costOf(d.came)
					borne := max(0, -left)
					may, june := max(0, cost-borne), max(0, cost-max(0, borne-cost))
					for _, at := range []time.Time{inMay.Add(time.Hour), mayBegins.AddDate(0, 0, 9), juneBegins.Add(36 * time.Hour)} {
						x.leapsTo(x.r, at)
						on := "on " + at.Format("January 2")
						x.is("design E28 "+on+" it has", x.gets(0), has(d.came))
						if got, times := x.paidFor(mayBegins, juneBegins); got != may || times > 1 {
							t.Errorf("PAY-R14 %s %d is kept for May in %d payments, want %d in one, with lines of %d", on, got, times, may, left)
						}
					}
					var back []int
					if left > 0 {
						back = []int{left}
					}
					if got := x.partsBackOf(mayBegins, juneBegins); !slices.Equal(got, back) {
						t.Errorf("PAY-R14 of May went back %v, want %v", got, back)
					}
					if got, times := x.paidFor(juneBegins, juneBegins.AddDate(0, 1, 0)); got != june || times > 1 {
						t.Errorf("PAY-R14 %d is paid for June in %d payments, want %d", got, times, june)
					}
					if all := x.waitsThere(x.customer); len(all) != 0 {
						t.Errorf("T27 H4 in June these wait at Stripe for the next invoice: %q", all)
					}
					x.toRunnerOnce("while a line stays")
				})
			}
		}
	}
}

// TestALineThatChargesIsDeletedBeforeThoseThatGive: right before the month turns the program is stopped between two of them,
// or Stripe refuses the rest. What stays is on the bill of May, and it is never dearer by it: no money has to go back.
func TestALineThatChargesIsDeletedBeforeThoseThatGive(t *testing.T) { // PAY-AC29, PAY-R8, PAY-R13, PAY-R14, design E28, E32, Q7
	t.Parallel()
	for what, d := range goneBack {
		for gone := 1; gone < d.lines; gone++ {
			for _, how := range []string{"it is stopped", "the rest is refused"} {
				t.Run(fmt.Sprintf("%s/%s after %d of %d", what, how, gone, d.lines), func(t *testing.T) {
					t.Parallel()
					x, goes := goesBack[isPaidBack](t, d.aDispute)
					x.leapsTo(x.r, mayBegins.Add(-10*time.Minute))
					stopped := how == "it is stopped"
					var before map[string]int
					asked, cut, mended := 0, false, func() {}
					x.from(func(n int) (bool, bool) {
						x.between.mu.Lock()
						one := x.came[n-1]
						x.between.mu.Unlock()
						if strings.HasPrefix(one, "DELETE /v1/invoiceitems/") {
							if asked++; asked == 1 {
								_, before = x.lines()
							}
							if asked == gone+1 {
								if cut = stopped; !stopped {
									mended = x.stripe.Breaks(aLine, stripetest.Refuses)
								}
							}
						}
						return cut, false
					})
					goes()
					if stopped {
						x.r.stops()
					}
					x.from(nil)
					ids, cents := x.lines()
					if len(before) != d.lines || len(ids) != d.lines-gone {
						t.Fatalf("%d of %d lines wait, want %d of %d, or this tests nothing", len(ids), len(before), d.lines-gone, d.lines)
					}
					left := 0
					for _, one := range cents {
						left += one
					}
					if left > 0 {
						t.Errorf("PAY-R8 of the lines %v these are left right before the turn: %v, which charge %d", before, cents, left)
					}
					if stopped {
						x.at(inMay)
						x.r = x.opens()
						x.r.minute()
					} else {
						x.leapsTo(x.r, inMay)
						mended()
					}
					x.leapsTo(x.r, mayBegins.AddDate(0, 0, 9))
					x.is("design E28 in May it has", x.gets(0), has(d.came))
					if got, times := x.paidFor(mayBegins, juneBegins); got > costOf(d.came) || times > 1 {
						t.Errorf("PAY-R14 %d is paid for May in %d payments, want %d at most", got, times, costOf(d.came))
					}
					if got := x.partsBackOf(mayBegins, juneBegins); len(got) != 0 {
						t.Errorf("PAY-R14 of May went back %v, so it was charged too much", got)
					}
				})
			}
		}
	}
}

// TestAnExtraThatSomebodyAddsByHandIsPaidOnce: whoever runs the service adds Email at Stripe, from today on or from the first
// moment of the month. Its line has the shape of one that a putting back leaves, but a day of its own, and it is theirs: it
// stays, May charges it, and nothing of it goes back. Where a line of ours is still there beside it, that one goes.
func TestAnExtraThatSomebodyAddsByHandIsPaidOnce(t *testing.T) { // PAY-AC29, PAY-R8, PAY-R14, design E28, Q7
	t.Parallel()
	none := func() {}
	goesBack := func(x ready) {
		x.changesTo(x.subscription, "big")
		x.heard(x.r)
		x.at(x.now().Add(time.Hour))
		x.paysBack(x.customer, 0, 0)
		x.heard(x.r)
		x.r.minute()
	}
	for what, tc := range map[string]struct {
		has   []string // with Email
		ours  int      // how many lines of ours are still there as it is added
		makes func(x ready) (mended func())
	}{
		"a purchase was paid by a credit alone": {has: []string{"big", "mail"}, makes: func(x ready) func() {
			x.stripe.Does("POST", "customers/"+x.customer+"/balance_transactions", "amount", fmt.Sprint(-x.today("big")), "currency", "usd")
			had := len(x.sums(x.customer))
			x.changesTo(x.subscription, "big")
			x.heard(x.r)
			if len(x.sums(x.customer)) != had || x.balance() != 0 {
				x.t.Fatalf("the bank took %v and %d is on the balance, so the credit did not pay it and this tests nothing", x.sums(x.customer), x.balance())
			}
			return none
		}},
		"a purchase was put back": {has: []string{"small", "mail"}, makes: func(x ready) func() {
			goesBack(x)
			// By hand where the service left one, so that this tells of the extra alone.
			ids, _ := x.lines()
			for _, id := range ids {
				x.stripe.Does("DELETE", "invoiceitems/"+id)
			}
			return none
		}},
		"a purchase is put back, and its lines are still there": {has: []string{"small", "mail"}, ours: 3, makes: func(x ready) func() {
			mended := x.stripe.Breaks(aLine, stripetest.Refuses)
			goesBack(x)
			return mended
		}},
	} {
		for _, whole := range []bool{true, false} { // from the first moment of the month, or from today
			t.Run(fmt.Sprintf("%s/for the whole month %v", what, whole), func(t *testing.T) {
				t.Parallel()
				x := paying(t, midApril, stripetest.Good, "small")
				mended := tc.makes(x)
				back := x.partsBackOf(aprilBegins, mayBegins)
				ours, _ := x.lines()
				if x.itemsThere(x.subscription) != tc.has[0] || len(ours) != tc.ours {
					t.Fatalf("Stripe has %q and %d lines wait, want %q and %d, or this tests nothing", x.itemsThere(x.subscription), len(ours), tc.has[0], tc.ours)
				}
				x.at(x.now().Add(time.Hour))
				item := x.stripe.Does("GET", "subscriptions/"+x.subscription)["items"].(map[string]any)["data"].([]any)[0].(map[string]any)
				begins, ends := item["current_period_start"].(float64), item["current_period_end"].(float64)
				from := begins
				if !whole {
					from = float64(x.now().Unix())
				}
				line := int(math.Round(float64(costOf([]string{"mail"})) * (ends - from) / (ends - begins)))
				if got := x.stripe.Does("POST", "subscriptions/"+x.subscription, "items[0][price]", x.price["mail"], "proration_behavior", "create_prorations", "proration_date", fmt.Sprintf("%.0f", from)); got["error"] != nil {
					t.Fatalf("Stripe refuses it: %v", got["error"])
				}
				all, cents := x.lines()
				theirs := slices.DeleteFunc(all, func(id string) bool { return slices.Contains(ours, id) })
				if len(theirs) != 1 || cents[theirs[0]] != line {
					t.Fatalf("these lines wait: %v, want one of %d more, or this tests nothing", cents, line)
				}
				mended()
				x.heard(x.r)
				for _, at := range []time.Time{x.now().Add(2 * time.Hour), x.now().Add(3 * day), aprilThe(30, 12, 0)} {
					x.leapsTo(x.r, at)
					on := "on " + at.Format("January 2")
					if now, cents := x.lines(); !slices.Equal(now, theirs) {
						t.Errorf("PAY-R8 %s these lines wait: %v, want the one by hand of %d", on, cents, line)
					}
					x.is(on+" it has", x.gets(0), has(tc.has))
				}
				want := costOf(tc.has) + line
				for _, at := range []time.Time{inMay, mayBegins.AddDate(0, 0, 9), juneBegins.Add(36 * time.Hour)} {
					x.leapsTo(x.r, at)
					on := "on " + at.Format("January 2")
					if got, times := x.paidFor(mayBegins, juneBegins); got != want || times != 1 {
						t.Errorf("PAY-R14 %s %d is kept for May in %d payments, want %d in one, with %d for April", on, got, times, want, line)
					}
					if got := append(x.partsBackOf(aprilBegins, mayBegins), x.partsBackOf(mayBegins, juneBegins)...); !slices.Equal(got, back) {
						t.Errorf("PAY-R14 %s went back %v, want %v as before it was added", on, got, back)
					}
					if left := x.balance(); left != 0 {
						t.Errorf("PAY-R8 %s the balance is %d, want 0", on, left)
					}
				}
				if got, times := x.paidFor(juneBegins, juneBegins.AddDate(0, 1, 0)); got != costOf(tc.has) || times != 1 {
					t.Errorf("PAY-R14 %d is paid for June in %d payments, want %d in one", got, times, costOf(tc.has))
				}
			})
		}
	}
}
