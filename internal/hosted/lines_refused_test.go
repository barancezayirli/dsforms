package hosted_test

import (
	"fmt"
	"maps"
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
