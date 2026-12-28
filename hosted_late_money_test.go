package main

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"
)

// What becomes of a payment once a late purchase has given way to the newer one (Q7 of the QA of phase 3): the end is the
// same as where the late one never came. So each row is run twice, with it and without, by the same clock. The way back
// itself is in hosted_late_request_test.go.

// aFate is what becomes of a payment. On its days, counted from the way back, something happens to the charge.
type aFate struct {
	ofTheMonth bool // the payment of March for Small, and not the one of the newer plan
	underWay   bool // the first day's is right before or after Stripe is asked for the way back
	after      bool
	days       map[int]func(b *aBuyer, charge map[string]any)
}

func isPaidBackByHand(b *aBuyer, charge map[string]any) {
	b.inStripe("POST", "refunds", "payment_intent", fmt.Sprint(charge["payment_intent"]))
}

func goesToTheirBank(b *aBuyer, charge map[string]any) { b.stripe.Disputes(fmt.Sprint(charge["id"])) }

func bankSays(how string) func(*aBuyer, map[string]any) {
	return func(b *aBuyer, charge map[string]any) { b.stripe.DecidesOf(fmt.Sprint(charge["id"]), how) }
}

var eachFate = map[string]aFate{
	"paid back by hand":                           {days: map[int]func(*aBuyer, map[string]any){0: isPaidBackByHand}},
	"paid back by hand a week later":              {days: map[int]func(*aBuyer, map[string]any){7: isPaidBackByHand}},
	"disputed, and undecided for 14 days":         {days: map[int]func(*aBuyer, map[string]any){0: goesToTheirBank}},
	"disputed, and lost":                          {days: map[int]func(*aBuyer, map[string]any){0: goesToTheirBank, 3: bankSays("lost")}},
	"disputed, and won before the 14 days":        {days: map[int]func(*aBuyer, map[string]any){0: goesToTheirBank, 5: bankSays("won")}},
	"paid back by hand right before the way back": {underWay: true, days: map[int]func(*aBuyer, map[string]any){0: isPaidBackByHand}},
	"paid back by hand right after the way back":  {underWay: true, after: true, days: map[int]func(*aBuyer, map[string]any){0: isPaidBackByHand}},
	"the month's is disputed, and lost":           {ofTheMonth: true, days: map[int]func(*aBuyer, map[string]any){0: goesToTheirBank, 3: bankSays("lost")}},
}

// daysOfIt are the days from March 16 on which something happens or is over, and the ones after them. The last is April 4.
var daysOfIt = []int{0, 1, 3, 4, 5, 7, 8, 14, 15, 16, 19}

// aStanding is how it stands on one day.
type aStanding struct {
	there, here, reads string
	paid, balance      int64 // what the bank took, less what went back, and what is on the balance
}

// differsFrom says how it differs from the same day without the late purchase. The way back is paid by the days, so a sum
// may be less by what the hour between the two costs, and more by a few cents.
func (is aStanding) differsFrom(want aStanding) string {
	var no []string
	for _, one := range [][3]string{{"Stripe has", is.there, want.there}, {"here it has", is.here, want.here}, {"the owner reads", is.reads, want.reads}} {
		if one[1] != one[2] {
			no = append(no, fmt.Sprintf("%s %.400q, and without the late one %.400q", one[0], one[1], one[2]))
		}
	}
	for what, sums := range map[string][2]int64{"they have paid": {is.paid, want.paid}, "the balance is": {is.balance, want.balance}} {
		if less := sums[1] - sums[0]; less > anHour || less < -10 {
			no = append(no, fmt.Sprintf("%s %d, and without the late one %d", what, sums[0], sums[1]))
		}
	}
	return strings.Join(no, "; ")
}

func (b *aBuyer) standing() aStanding {
	b.t.Helper()
	is := aStanding{there: b.saidThere(), here: b.has(b.acme), reads: plainly(mainOf(b.owner().at("/plan"))).words, balance: b.onTheBalance()}
	for _, one := range b.charged() {
		is.paid += one[0] - one[1]
	}
	return is
}

// goesTo is each of those days, with the late purchase or without.
func (f aFate) goesTo(t *testing.T, n aNewer, from *counter, late bool) (all []aStanding) {
	t.Helper()
	b, _, lands := n.isBought(from, t)
	charges := (&aWitness{counter: b.counter}).charges() // the newer plan, March and February
	charge := charges[0]
	if f.ofTheMonth {
		charge = charges[1]
	}
	if len(charges) != 3 {
		t.Fatalf("the bank took %v, so this tests nothing", b.charged())
	}
	b.passes(20 * time.Minute)
	if late {
		lands()
	}
	now := func() { f.days[0](b, charge) }
	looks := func() {
		b.takesOver()
		b.settled()
	}
	switch {
	case f.underWay && late:
		w := &crossesOnce{RoundTripper: b.stripe.Transport(), at: "/v1/subscriptions/*"}
		if n.cheaper {
			w.at = "/v1/refunds"
		}
		if f.after {
			w.after = now
		} else {
			w.before = now
		}
		b.asksThrough(w)
		b.settled()
		b.passes(time.Minute)
		looks()
		if !w.met {
			t.Fatal("PAY-AC13 nobody asked for the way back")
		}
	case f.underWay:
		now()
		looks()
		b.passes(time.Minute)
		looks()
	default:
		for range 2 {
			looks()
			b.passes(time.Minute)
		}
	}
	begins := b.now()
	for _, day := range daysOfIt {
		if day > 0 {
			b.itIs(begins.AddDate(0, 0, day))
			b.behind.Round(t.Context())
		}
		if does := f.days[day]; does != nil && !(f.underWay && day == 0) {
			does(b, charge)
		}
		for range 2 { // two looks can be needed
			looks()
			b.passes(time.Minute)
		}
		all = append(all, b.standing())
	}
	return all
}

// TestAfterTheWayBackAPaymentEndsAsWithoutTheLateOne: what they have, pay, have back and read is the same on each day.
func TestAfterTheWayBackAPaymentEndsAsWithoutTheLateOne(t *testing.T) { // PAY-AC13, PAY-AC29, PAY-D10, PAY-R8, PAY-R13, PAY-R14, design E28, E32, Q7
	t.Parallel()
	for which, all := range map[string]map[string]aNewer{"the dearer one is newer": eachNewer, "the cheaper one is newer": eachCheaper} {
		for _, what := range []string{"alone", "an extra beside"} {
			n := all[what]
			from := n.begins(t)
			for _, fate := range slices.Sorted(maps.Keys(eachFate)) {
				t.Run(which+"/"+what+"/"+fate, func(t *testing.T) {
					t.Parallel()
					want, got := eachFate[fate].goesTo(t, n, from, false), eachFate[fate].goesTo(t, n, from, true)
					for day, want := range want {
						if no := got[day].differsFrom(want); no != "" {
							t.Errorf("PAY-AC13 on day %d %s", daysOfIt[day], no)
							break // the days after it say the same
						}
					}
					if no := got[len(got)-1].differsFrom(want[len(want)-1]); no != "" {
						t.Errorf("PAY-AC13 on April 4 %s", no)
					}
				})
			}
		}
	}
}

// TestNobodyGoesBackToWhatWasPaidBack, or is disputed, before the older one is taken: what was asked for first is there then.
func TestNobodyGoesBackToWhatWasPaidBack(t *testing.T) { // PAY-AC13, PAY-AC29, PAY-D10, PAY-R8, design E28, E32, Q7
	t.Parallel()
	for _, what := range []string{"alone", "an extra beside"} {
		n := eachNewer[what]
		from := n.begins(t)
		for _, fate := range []string{"paid back by hand", "disputed, and undecided for 14 days", "disputed, and lost"} {
			for _, seen := range []bool{true, false} {
				t.Run(fmt.Sprintf("%s/%s/it was seen before: %v", what, fate, seen), func(t *testing.T) {
					t.Parallel()
					b, _, lands := n.isBought(from, t)
					charge := (&aWitness{counter: b.counter}).charges()[0]
					b.passes(20 * time.Minute)
					for _, day := range slices.Sorted(maps.Keys(eachFate[fate].days)) {
						eachFate[fate].days[day](b, charge)
						if seen {
							b.takesOver()
							b.settled()
							b.passes(time.Minute)
						}
					}
					lands()
					for b.now().Before(utc(time.April, 5, 0, 0)) {
						for range 2 {
							b.takesOver()
							b.settled()
							b.passes(time.Minute)
							if strings.Contains(b.saidThere(), "Huge") {
								t.Fatalf("PAY-R8 on %s Stripe has %s, and its payment is not theirs", b.now().Format("January 2"), b.saidThere())
							}
						}
						when := "on " + b.now().Format("January 2")
						b.agrees("PAY-AC13 "+when, b.owner())
						// Until the bank has decided, or the 14 days are over, it is neither theirs nor ours.
						over := fate != "disputed, and undecided for 14 days" || b.now().After(utc(time.March, 31, 12, 0))
						if has := b.onTheBalance(); over && has < -anHour {
							t.Fatalf("PAY-R8 %s the balance is %d, of a payment that went back already", when, has)
						}
						b.passes(24 * time.Hour)
						b.behind.Round(t.Context())
					}
				})
			}
		}
	}
}
