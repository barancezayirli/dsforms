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
	credit     bool // and there, for the credit of the late one, which a dearer late one has none of
	after      bool
	days       map[int]func(b *aBuyer, charge map[string]any)
	over       int  // the day from which on it is as it was before the purchase, 0 for the first, itStays for none
	back       bool // and what the purchase cost is back on the card
}

const itStays = 99

func isPaidBackByHand(b *aBuyer, charge map[string]any) {
	b.inStripe("POST", "refunds", "payment_intent", fmt.Sprint(charge["payment_intent"]))
}

func goesToTheirBank(b *aBuyer, charge map[string]any) { b.stripe.Disputes(fmt.Sprint(charge["id"])) }

func bankSays(how string) func(*aBuyer, map[string]any) {
	return func(b *aBuyer, charge map[string]any) { b.stripe.DecidesOf(fmt.Sprint(charge["id"]), how) }
}

var eachFate = map[string]aFate{
	"paid back by hand":                                  {days: map[int]func(*aBuyer, map[string]any){0: isPaidBackByHand}, back: true},
	"paid back by hand a week later":                     {days: map[int]func(*aBuyer, map[string]any){7: isPaidBackByHand}, over: 7, back: true},
	"disputed, and undecided for 14 days":                {days: map[int]func(*aBuyer, map[string]any){0: goesToTheirBank}, over: 14},
	"disputed, and lost":                                 {days: map[int]func(*aBuyer, map[string]any){0: goesToTheirBank, 3: bankSays("lost")}, over: 3},
	"disputed, and won before the 14 days":               {days: map[int]func(*aBuyer, map[string]any){0: goesToTheirBank, 5: bankSays("won")}, over: itStays},
	"paid back by hand right before the way back":        {underWay: true, days: map[int]func(*aBuyer, map[string]any){0: isPaidBackByHand}, back: true},
	"paid back by hand right after the way back":         {underWay: true, after: true, days: map[int]func(*aBuyer, map[string]any){0: isPaidBackByHand}, back: true},
	"paid back by hand right before the credit is taken": {underWay: true, credit: true, days: map[int]func(*aBuyer, map[string]any){0: isPaidBackByHand}, back: true},
	"the month's is disputed, and lost":                  {ofTheMonth: true, days: map[int]func(*aBuyer, map[string]any){0: goesToTheirBank, 3: bankSays("lost")}, over: 3, back: true},
}

// daysOfIt are the days from March 16 on which something happens or is over, and the ones after them. The last is April 4.
var daysOfIt = []int{0, 1, 3, 4, 5, 7, 8, 14, 15, 16, 19}

// aStanding is how it stands on one day.
type aStanding struct {
	there, here, reads string
	paid, balance      int64 // what the bank took, less what went back, and what is on the balance
}

// differsFrom says how it differs from what it has to be, which is the same day without the late purchase. The sums are the same to the cent.
func (is aStanding) differsFrom(want aStanding) string {
	var no []string
	for _, one := range [][3]string{{"Stripe has", is.there, want.there}, {"here it has", is.here, want.here}, {"the owner reads", is.reads, want.reads}} {
		if one[1] != one[2] {
			no = append(no, fmt.Sprintf("%s %.400q, want %.400q", one[0], one[1], one[2]))
		}
	}
	for what, sums := range map[string][2]int64{"they have paid": {is.paid, want.paid}, "the balance is": {is.balance, want.balance}} {
		if sums[0] != sums[1] {
			no = append(no, fmt.Sprintf("%s %d, want %d", what, sums[0], sums[1]))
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

// byHand is how it has to stand on that day by the rules, and not by a run: what they have there and here, what they have
// paid of the three sums that the bank had taken, and April from the 1st on.
func (f aFate) byHand(b *aBuyer, day int, three [][2]int64) (is aStanding) {
	b.t.Helper()
	newer, price := "Huge", int64(99000)
	if strings.HasPrefix(b.buys.then, "Big") {
		newer, price = "Big", 3300
	}
	names, april := strings.Split(b.buys.then, ", "), b.buys.april
	for _, one := range three {
		is.paid += one[0]
	}
	if day >= f.over {
		names[slices.Index(names, newer)] = "Small"
		april += 1100 - price
		if f.back {
			is.paid -= three[0][0]
		}
		if f.ofTheMonth { // the month itself is lost, and all ends with it
			names, april = nil, 0
		}
	}
	if day >= 16 {
		is.paid += april
	}
	slices.Sort(names)
	is.there, is.here = strings.Join(names, ", "), onStart
	if len(names) > 0 {
		plan, emails := b.gives(names)
		is.here = fmt.Sprintf("%s with %d emails", plan, emails)
	}
	return is
}

// isByHand fails unless it stands like that. What the owner reads is held against the other run.
func (f aFate) isByHand(b *aBuyer, day int, three [][2]int64) {
	b.t.Helper()
	is, want := b.standing(), f.byHand(b, day, three)
	want.reads = is.reads
	if no := is.differsFrom(want); no != "" {
		b.t.Errorf("PAY-AC13 on day %d, by hand and not by a run: %s", day, no)
	}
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
	three := b.charged()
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
	case f.underWay: // both runs have the next start of the program that the crossing needs
		w := &crossesOnce{RoundTripper: b.stripe.Transport()}
		if late {
			w.at = "/v1/subscriptions/*"
			if n.cheaper {
				w.at = "/v1/refunds"
			} else if f.credit {
				w.at = "/v1/customers/*/balance_transactions"
			}
			if f.after {
				w.after = now
			} else {
				w.before = now
			}
		}
		b.asksThrough(w)
		if !late {
			now()
			b.takesOver()
		}
		b.settled()
		b.passes(time.Minute)
		looks()
		if met := w.isMet(); late != met {
			t.Fatalf("PAY-AC13 somebody asked for the way back: %v, want %v", met, late)
		}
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
		f.isByHand(b, day, three)
		if len(all) > 1 {
			b.isAsBefore(fmt.Sprintf("on day %d", day), 0)
		}
	}
	return all
}

// TestAfterTheWayBackAPaymentEndsAsWithoutTheLateOne: what they have, pay, have back and read is the same on each day,
// and is what the rules say of that day.
func TestAfterTheWayBackAPaymentEndsAsWithoutTheLateOne(t *testing.T) { // PAY-AC13, PAY-AC29, PAY-D10, PAY-R8, PAY-R13, PAY-R14, design E28, E32, Q7
	t.Parallel()
	for which, all := range map[string]map[string]aNewer{"the dearer one is newer": eachNewer, "the cheaper one is newer": eachCheaper} {
		for _, what := range []string{"alone", "an extra beside"} {
			n := all[what]
			from := n.begins(t)
			for _, fate := range slices.Sorted(maps.Keys(eachFate)) {
				if n.cheaper && eachFate[fate].credit {
					continue
				}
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

// comesFirst is what becomes of the payment, and only then the late purchase, or none. It gives how it stands from there on.
func (f aFate) comesFirst(t *testing.T, n aNewer, from *counter, late, seen bool) (all []aStanding) {
	t.Helper()
	b, _, lands := n.isBought(from, t)
	charge := (&aWitness{counter: b.counter}).charges()[0]
	three := b.charged()
	b.passes(20 * time.Minute)
	begins := b.now()
	looks := func() {
		for range 2 { // two looks can be needed
			b.takesOver()
			b.settled()
			b.passes(time.Minute)
		}
	}
	for _, day := range slices.Sorted(maps.Keys(f.days)) {
		if day > 0 {
			b.itIs(begins.AddDate(0, 0, day))
		}
		f.days[day](b, charge)
		if seen {
			looks()
		}
	}
	if late {
		if lands(); !strings.Contains(b.saidThere(), "Big") {
			t.Fatalf("Stripe has %q, so it did not take the older one and this tests nothing", b.saidThere())
		}
	}
	looks()
	all = append(all, b.standing())
	for _, day := range daysOfIt {
		if at := begins.AddDate(0, 0, day); at.After(b.now()) {
			b.itIs(at)
			b.behind.Round(t.Context())
			looks()
			all = append(all, b.standing())
			f.isByHand(b, day, three)
			b.isAsBefore("on "+at.Format("January 2"), 0)
		}
	}
	return all
}

// TestALatePurchaseIsUndoneWhateverBecameOfTheNewerOne: what was asked for before a newer one never holds, also where the
// newer one was paid back or disputed before the late one is taken. What it took is back, and all is as if it had never come.
func TestALatePurchaseIsUndoneWhateverBecameOfTheNewerOne(t *testing.T) { // PAY-AC13, PAY-AC29, PAY-D10, PAY-R8, PAY-R13, PAY-R14, design E28, E32, Q7
	t.Parallel()
	fates := map[string]aFate{
		"paid back by hand":              eachFate["paid back by hand"],
		"disputed, and lost":             eachFate["disputed, and lost"],
		"disputed for more than 14 days": {days: map[int]func(*aBuyer, map[string]any){0: goesToTheirBank, 15: func(*aBuyer, map[string]any) {}}, over: 14},
		"disputed, and undecided":        eachFate["disputed, and undecided for 14 days"],
	}
	for _, what := range []string{"alone", "an extra beside"} {
		n := eachNewer[what]
		from := n.begins(t)
		for name, fate := range fates {
			for _, seen := range []bool{true, false} {
				t.Run(fmt.Sprintf("%s/%s/it was seen before: %v", what, name, seen), func(t *testing.T) {
					t.Parallel()
					want, got := fate.comesFirst(t, n, from, false, seen), fate.comesFirst(t, n, from, true, seen)
					for at, want := range want {
						if no := got[at].differsFrom(want); no != "" {
							t.Errorf("PAY-AC13 at look %d after it %s", at+1, no)
							break // the ones after it say the same
						}
					}
				})
			}
		}
	}
}
