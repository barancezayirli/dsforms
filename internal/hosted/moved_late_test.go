package hosted_test

import (
	"fmt"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// A purchase that came late (Q7 of the QA of phase 3), in a subscription that somebody at Stripe gives to another living
// organization before it is undone. It is undone once, by the one whose it is. The lines of it in waysToEnd are in
// moved_away_test.go, and how it is undone where nothing is moved in hosted_late_request_test.go.

// aLate is an organization with Small that has bought newer, and of which Stripe takes older after that, asked for before.
type aLate struct{ newer, older string }

var (
	cheaperLate = aLate{newer: "big", older: "mid"} // which leaves a credit on the balance
	dearerLate  = aLate{newer: "mid", older: "big"} // which the card paid
)

const toBalance = "POST /v1/customers/*/balance_transactions"

// cameLate is that, while Stripe doesn't take such a request.
func cameLate(t *testing.T, of aLate, match string) moving {
	t.Helper()
	x := twoOf(t, stripetest.Good, "small")
	x.sells("mid", "Mid", 2200, "formward=plan place=4 forms=23 users=17 submissions=410 held_days=24 emails=140 agents=yes")
	x.heard(x.r)
	// Small costs a cent in 40 minutes. By this moment none falls between the two, which Stripe would credit by a line of its
	// own: that is "50 minutes between" in hosted_late_request_test.go.
	asked := march.Add(80 * time.Minute)
	x.at(asked.Add(2 * time.Minute))
	x.changesTo(x.subscription, of.newer)
	x.heard(x.r)
	x.is("before it comes it has", x.gets(0), has([]string{of.newer}))
	x.at(asked.Add(10 * time.Minute))
	mended := x.stripe.Breaks(match, stripetest.Away)
	x.takesLate(of.older, asked)
	x.heard(x.r)
	return moving{x, mended, false}
}

// takesLate is Stripe that takes a change now which was asked for then.
func (x ready) takesLate(product string, asked time.Time) {
	x.t.Helper()
	rows := x.stripe.Does("GET", "subscriptions/"+x.subscription)["items"].(map[string]any)["data"].([]any)
	got := x.stripe.Does("POST", "subscriptions/"+x.subscription, "items[0][id]", rows[0].(map[string]any)["id"].(string), "items[0][price]", x.price[product],
		"proration_behavior", "always_invoice", "payment_behavior", "error_if_incomplete", "proration_date", fmt.Sprint(asked.Unix()), "metadata[change]", "zz-late", "metadata[asked]", fmt.Sprint(asked.UnixNano()))
	if got["error"] != nil {
		x.t.Fatalf("Stripe refuses the late one: %v", got["error"])
	}
}

// TestALatePurchaseIsUndoneOnceByTheOneWhoseItIs: before anything of it was undone, or between the price and the credit.
// The one that had it does nothing about it any more, also where it looks first. In the end it is as if the late one had
// never come: what holds, what was paid, the balance and the bill of April.
func TestALatePurchaseIsUndoneOnceByTheOneWhoseItIs(t *testing.T) { // PAY-R8, PAY-R14, PAY-AC13, design E23, T31 R2, Q7
	t.Parallel()
	for name, tc := range map[string]struct {
		aLate
		breaks string // what Stripe doesn't take before it is moved
		half   bool   // the price is back by then
	}{
		"a cheaper one, of which nothing is undone":  {cheaperLate, noPost, false},
		"a cheaper one, whose credit is still there": {cheaperLate, toBalance, true},
		"a dearer one, of which nothing is undone":   {dearerLate, noPost, false},
	} {
		for _, moved := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s, moved %v", name, moved), func(t *testing.T) {
				t.Parallel()
				x := cameLate(t, tc.aLate, tc.breaks)
				for range 3 {
					x.at(x.now().Add(time.Minute))
					x.r.minute()
				}
				had, _ := x.paidFor(march.Add(-day), march.Add(90*time.Minute))
				credit, there := x.balance(), tc.older
				if tc.half {
					there = tc.newer
				}
				if is := x.itemsThere(x.subscription); is != there || (credit > 0) != (tc.aLate == cheaperLate) || len(x.rests()) != 0 || len(x.partsBackOf(march.Add(-day), aprilBegins)) != 0 {
					t.Fatalf("Stripe has %q with %d on the balance, want %q and nothing given back or taken, or this tests nothing", is, credit, there)
				}
				told, whose := len(x.written()), 0
				if moved {
					whose = 1
					x.givesAway()
				}
				x.mended()
				if moved {
					since := len(x.stripe.Asked())
					for range 3 {
						_ = x.lookedAt(x.r, 0)
					}
					for _, one := range x.stripe.Asked()[since:] {
						if one.Method != http.MethodGet {
							t.Errorf("T31 R2 for the one that has it no longer Stripe is asked for %s %s", one.Method, one.Path)
						}
					}
					x.hears(x.r)
				}
				for range 3 {
					x.r.minute()
					x.sleeps(x.r)
				}
				is := func(when string) {
					t.Helper()
					x.is("PAY-AC13 "+when+" Stripe has", x.itemsThere(x.subscription), tc.newer)
					x.is("PAY-AC13 "+when+" the one whose it is has", x.gets(whose), has([]string{tc.newer}))
					if moved {
						x.is("T31 R2 "+when+" the other one has", x.gets(0), has(nil))
					}
					if left := x.balance(); left != 0 {
						t.Errorf("PAY-R8 %s the balance is %d, want 0", when, left)
					}
					var taken []int
					if credit > 0 {
						taken = []int{-credit}
					}
					if got := x.rests(); !slices.Equal(got, taken) {
						t.Errorf("PAY-R8 %s we put %v on the balance, want %v", when, got, taken)
					}
					if got, _ := x.paidFor(march.Add(-day), aprilBegins); got != had {
						t.Errorf("PAY-R14 %s %d is kept for March, want %d as before the late one", when, got, had)
					}
					back := 0
					if tc.aLate == dearerLate {
						back = 1
					}
					if got := x.partsBackOf(march.Add(-day), aprilBegins); len(got) != back {
						t.Errorf("PAY-R14 %s %v went back, want %d payments", when, got, back)
					}
					if all := x.waitsThere(x.customer); len(all) != 0 {
						t.Errorf("T27 H4 %s these wait at Stripe for the next invoice: %q", when, all)
					}
				}
				is("nights later")
				x.leapsTo(x.r, aprilBegins.Add(36*time.Hour))
				is("in April")
				want := map[string]int{"mid": 2200, "big": 3300}[tc.newer]
				if got, times := x.paidFor(aprilBegins, aprilBegins.AddDate(0, 1, 0)); got != want || times != 1 {
					t.Errorf("PAY-R14 %d is paid for April in %d payments, want %d in one", got, times, want)
				}
				if all := x.written()[told:]; len(all) != 0 && !moved {
					t.Errorf("PAY-R16 whoever runs the service has %d emails, want none: %q", len(all), all)
				}
				for _, one := range x.written()[told:] {
					if saysItEnded.MatchString(one) {
						t.Errorf("T31 R2 it goes on, and whoever runs the service reads:\n%s", one)
					}
				}
				x.by(func(m *service.Main) error {
					change, err := m.PaidChange(x.ids[0])
					if moved && change.Key != "" {
						t.Errorf("T31 R2 for the one that has it no longer it is still noted to change %+v", change)
					}
					return err
				})
			})
		}
	}
}

// TestALatePurchaseIsUndoneThoughItIsSuspendedMeanwhile: the one that is newer holds once it is restored, and nothing of
// the late one is left.
func TestALatePurchaseIsUndoneThoughItIsSuspendedMeanwhile(t *testing.T) { // LCH-R14, PAY-R8, PAY-AC13, phase 6 design E8, E8c
	t.Parallel()
	for name, of := range map[string]aLate{"a cheaper one": cheaperLate, "a dearer one": dearerLate} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			x := cameLate(t, of, noPost)
			if is := x.itemsThere(x.subscription); is != of.older {
				t.Fatalf("Stripe has %q, want %q, or this tests nothing", is, of.older)
			}
			x.suspends(0)
			x.r.turn()
			x.mended()
			x.goesOnTo(x.r, x.now().Add(2*day))
			x.restores(0)
			x.goesOnTo(x.r, x.now().Add(2*day))
			x.is("PAY-AC13 restored, Stripe has", x.itemsThere(x.subscription), of.newer)
			x.is("PAY-AC13 restored, it has", x.gets(0), has([]string{of.newer}))
			if left := x.balance(); left != 0 {
				t.Errorf("PAY-R8 restored, the balance is %d, want 0", left)
			}
		})
	}
}
