package main

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// A purchase that got no answer can reach Stripe after a newer one was paid (Q7 of the QA of phase 3): Stripe takes it all
// the same, and what the newer one cost is on the customer's balance (planning/research/phase-3-stripe.md, 2026-12-28).
// What was bought last holds. The rows on what was pressed last are in hosted_pressed_last_test.go.

// aNewer is Huge, bought after Big was asked for, by an organization with Small. Before and after are what is noted then.
type aNewer struct {
	paid          []string
	before, after pressIt
	has           aPurchase // what Stripe has at last, and what April costs
}

var eachNewer = map[string]aNewer{
	"alone":                       {paid: []string{"small"}, has: aPurchase{then: "Huge", april: 99000}},
	"an extra beside":             {paid: []string{"small", "mail"}, has: aPurchase{then: "Email, Huge", april: 99700}},
	"the end noted before":        {paid: []string{"small"}, before: pressing(cancelAt), has: aPurchase{then: "Huge", april: 99000}},
	"a smaller plan noted before": {paid: []string{"small"}, before: down("none"), has: aPurchase{then: "Huge", april: 99000}},
	"an extra stopped before":     {paid: []string{"small", "mail"}, before: stopsTheEmail, has: aPurchase{then: "Email, Huge; then Huge", april: 99000}},
	"the end noted after":         {paid: []string{"small"}, after: pressing(cancelAt), has: aPurchase{then: "Huge; then nothing"}},
	"a smaller plan noted after":  {paid: []string{"small"}, after: down("small"), has: aPurchase{then: "Huge; then Small", april: 1100}},
	"an extra stopped after":      {paid: []string{"small", "mail"}, after: stopsTheEmail, has: aPurchase{then: "Email, Huge; then Huge", april: 99000}},
}

// begins is the organization before any of it, for again.
func (n aNewer) begins(t *testing.T) *counter {
	t.Helper()
	c := aPayerWithMail(t, midMarch(), n.paid...)
	c.sellsHuge()
	c.alsoSells("none", "None", 500, "formward=plan place=4 forms=14 users=12 submissions=1700 held_days=19 emails=0 agents=yes")
	c.stopped()
	return c
}

// isBought has Big be asked for without an answer, and Huge be bought two minutes later. lands has Stripe take Big.
func (n aNewer) isBought(from *counter, t *testing.T) (b *aBuyer, copies map[string]string, lands func()) {
	t.Helper()
	b = &aBuyer{counter: from.again(t), buys: n.has}
	w := &aWay{RoundTripper: b.stripe.Transport(), ends: eachEnding["given up after ten seconds, and taken then"]}
	press := func(does pressIt) {
		t.Helper()
		if does != nil {
			_ = plainly(b.owner().lands(does(b.counter, b.owner())))
			b.settled()
			b.passes(time.Minute)
		}
	}
	copies = map[string]string{}
	press(n.before)
	b.asksThrough(w)
	copies["a copy of neither"], _ = b.copiedAsItIs()
	_ = plainly(b.owner().lands(up("big")(b.counter, b.owner())))
	b.asksThrough(w)
	b.passes(2 * time.Minute)
	b.takesOver()
	b.settled()
	_ = b.owner().at("/plan") // which says once that Big could not be done
	copies["a copy between the two"], _ = b.copiedAsItIs()
	press(up("huge"))
	now, _, _ := strings.Cut(n.has.then, "; then ")
	if has, _, _ := strings.Cut(b.saidThere(), "; then "); has != now {
		t.Fatalf("Huge is bought, and Stripe has %q, so this tests nothing", b.saidThere())
	}
	copies["a copy of both"], _ = b.copiedAsItIs()
	press(n.after)
	b.is("before Stripe takes the older one it has", b.saidThere(), n.has.then)
	return b, copies, func() {
		w.lands()
		if !strings.Contains(b.saidThere(), "Big") {
			b.t.Fatalf("Stripe has %q, so it did not take the older one", b.saidThere())
		}
	}
}

// byCard are the sums that the bank took, the newest first.
func (b *aBuyer) byCard() (all []int64) {
	b.t.Helper()
	for _, one := range (&aWitness{counter: b.counter}).charges() {
		all = append(all, int64(one["amount"].(float64)))
	}
	return all
}

// staysNewer has rounds, a night and the 1st come after the older one was taken. had is what the bank had taken before.
func (b *aBuyer) staysNewer(had []int64) {
	b.t.Helper()
	is := func(when string) {
		b.t.Helper()
		b.is("PAY-AC13 "+when+" Stripe has", b.saidThere(), b.buys.then)
		if a := b.agrees("PAY-AC13 "+when, b.owner()); strings.Contains(a.words, couldNotBe) {
			b.t.Errorf("design E7 %s they read of what holds: %s", when, a.words)
		}
		if got := b.byCard(); !slices.Equal(got, had) {
			b.t.Errorf("PAY-R8 %s the bank has taken %v, want no more than %v", when, got, had)
		}
	}
	for n, d := range []time.Duration{time.Minute, time.Minute, 10 * time.Minute, 30 * time.Minute} {
		b.passes(d)
		b.takesOver()
		b.settled()
		if n > 0 { // two looks can be needed
			is(fmt.Sprintf("after round %d", n+1))
		}
	}
	for _, when := range []string{"after the night", "a day later"} {
		b.passes(25 * time.Hour)
		b.behind.Round(b.t.Context())
		b.takesOver()
		b.settled()
		is(when)
	}
	b.took(theFirst(13, 0), b.buys.april)
	b.agrees("PAY-AC13 on the 1st", b.owner())
	// What is left on the balance is what the hour between the two costs at most, and the few cents more that the way back
	// from the day of the older one costs (tried on 2026-12-28): nobody pays for Huge twice, and nobody has a month of it
	// for nothing.
	const anHour = (99000-1100)/(31*24) + 1
	took := b.byCard()
	took = took[:len(took)-len(had)]
	if b.buys.april == 0 {
		if len(took) > 0 {
			b.t.Errorf("PAY-R8 nothing is left to pay for, and the bank took %v in April", took)
		}
	} else if len(took) != 1 || took[0] < b.buys.april-anHour || took[0] > b.buys.april+10 {
		b.t.Errorf("PAY-R8 the bank took %v in April, want %d but for the cents of an hour", took, b.buys.april)
	}
	b.nothingIsPaidBack()
}

// TestAnOlderPurchaseThatComesLateGivesWay to the one that was bought after it, with all that is noted beside that.
func TestAnOlderPurchaseThatComesLateGivesWay(t *testing.T) { // PAY-AC13, PAY-AC14, PAY-AC16, PAY-R8, PAY-R14, ORG-AC31, design E7, E24, E30, Q7
	t.Parallel()
	for what, one := range eachNewer {
		from := one.begins(t)
		for _, comes := range []string{"nothing", "a restart", "a copy of neither", "a copy between the two", "a copy of both"} {
			t.Run(what+"/"+comes, func(t *testing.T) {
				t.Parallel()
				b, copies, lands := one.isBought(from, t)
				had := b.byCard()
				b.passes(20 * time.Minute)
				lands()
				switch {
				case copies[comes] != "":
					b = b.comesBack(copies[comes])
				case comes == "a restart":
					b.startsAgain(b.asBefore)
				}
				b.staysNewer(had)
			})
		}
	}
}

// TestTheWayBackToTheNewerPurchaseIsKilled at each of its steps: it is gone to the end, and once.
func TestTheWayBackToTheNewerPurchaseIsKilled(t *testing.T) { // PAY-AC13, PAY-AC32, PAY-R8, PAY-R14, design E30, E34, Q7
	t.Parallel()
	for _, what := range []string{"alone", "an extra stopped before", "the end noted after", "a smaller plan noted after"} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			one := eachNewer[what]
			from := one.begins(t)
			type taken struct {
				lands func()
				had   []int64
			}
			var later sync.Map // by the organization
			killedAtEach(t, func(t *testing.T) *counter {
				b, _, lands := one.isBought(from, t)
				later.Store(b.dir, taken{lands, b.byCard()})
				return b.counter
			}, func(c *counter) {
				kept, _ := later.Load(c.dir)
				kept.(taken).lands()
				c.passes(time.Minute)
				c.takesOver()
			}, func(c *counter) {
				b := &aBuyer{counter: c, buys: one.has}
				had := b.byCard()
				if len(had) != 3 { // February, March and Huge
					t.Errorf("PAY-R8 at the kill the bank has taken %v, want three sums", had)
				}
				b.staysNewer(had)
			})
		})
	}
}

// TestTheWayBackToTheNewerPurchaseIsRefused by Stripe, whenever it is asked: whoever runs the service is told once, for they
// have to do it by hand. No card is asked for anything, and what the owner reads is what Stripe has.
func TestTheWayBackToTheNewerPurchaseIsRefused(t *testing.T) { // PAY-AC13, PAY-R8, PAY-R16, design E7, Q7
	t.Parallel()
	for _, what := range slices.Sorted(maps.Keys(eachNewer)) {
		if strings.HasSuffix(what, "before") {
			continue // that is over by then
		}
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			one := eachNewer[what]
			b, _, lands := one.isBought(one.begins(t), t)
			const runner = "zz-runner@example.com"
			has := func(d *hostedDeps) { b.asBefore(d); d.cfg.Hosted.Contact = runner }
			b.startsAgain(has)
			had := b.byCard()
			lands()
			b.stripe.Breaks("POST /v1/subscriptions/*", stripetest.Refuses)
			for range 3 {
				b.passes(5 * time.Minute)
				b.takesOver()
				b.settled()
			}
			for range 3 {
				b.passes(25 * time.Hour)
				b.behind.Round(t.Context())
				b.takesOver()
				b.settled()
				if a := b.agrees("PAY-AC13 refused", b.owner()); strings.Contains(a.words, couldNotBe) {
					t.Errorf("design E7 they read of what Stripe refused us: %s", a.words)
				}
			}
			b.startsAgain(has)
			b.takesOver()
			b.settled()
			var told []string
			for _, one := range b.letters.Got() {
				if slices.Contains(one.To, runner) {
					told = append(told, allOf(one.Open(t)))
				}
			}
			if len(told) != 1 || !strings.Contains(told[0], b.acme) {
				t.Errorf("PAY-R16 whoever runs the service has %d emails, want one that names the organization: %q", len(told), told)
			}
			if got := b.byCard(); !slices.Equal(got, had) {
				t.Errorf("PAY-R8 the bank has taken %v, want no more than %v", got, had)
			}
		})
	}
}

// ---- a moment that has not come ----

// ahead has the clock of the service go before that of Stripe while this is done, and has it put right then. The service
// starts anew with it, by the same way: what a program waits for in its memory goes by another clock than the one of the
// tests, which is not set back.
func (b *aBuyer) ahead(by time.Duration, w *aWay, does func()) {
	b.t.Helper()
	is := b.now()
	b.clock.Store(is.Add(by).UnixNano())
	does()
	b.settled()
	b.itIs(is)
	b.asksThrough(w)
}

// writtenAhead moves each moment that the service wrote at Stripe on by so much, as somebody can by hand.
func (b *aBuyer) writtenAhead(by time.Duration) {
	b.t.Helper()
	sub := b.subscription()
	moved := 0
	moves := func(at string, is map[string]any, beside ...string) {
		b.t.Helper()
		words, _ := is["metadata"].(map[string]any)
		form := beside
		for name, value := range words {
			if at, err := strconv.ParseInt(fmt.Sprint(value), 10, 64); err == nil && time.Unix(0, at).Year() == b.now().Year() {
				form = append(form, "metadata["+name+"]", fmt.Sprint(time.Unix(0, at).Add(by).UnixNano()))
			}
		}
		if len(form) > len(beside) {
			moved++
			b.inStripe("POST", at, form...)
		}
	}
	moves(fmt.Sprint("subscriptions/", sub["id"]), sub)
	id := sub["schedule"]
	if k, is := id.(map[string]any); is {
		id = k["id"]
	}
	if id != nil {
		at := fmt.Sprint("subscription_schedules/", id)
		k := b.inStripe("GET", at)
		form := []string{"end_behavior", fmt.Sprint(k["end_behavior"])} // with its phases as they are
		for n, one := range k["phases"].([]any) {
			phase, is := one.(map[string]any), fmt.Sprintf("phases[%d]", n)
			form = append(form, is+"[proration_behavior]", "none")
			if n == 0 {
				form = append(form, is+"[start_date]", fmt.Sprintf("%.0f", phase["start_date"]), is+"[end_date]", fmt.Sprintf("%.0f", phase["end_date"]))
			} else {
				form = append(form, is+"[duration][interval]", "month", is+"[duration][interval_count]", "1")
			}
			for nth, row := range phase["items"].([]any) {
				form = append(form, fmt.Sprintf("%s[items][%d][price]", is, nth), fmt.Sprint(row.(map[string]any)["price"]), fmt.Sprintf("%s[items][%d][quantity]", is, nth), "1")
			}
		}
		moves(at, k, form...)
	}
	if moved == 0 {
		b.t.Fatal("nothing at Stripe says when it was chosen, so this tests nothing")
	}
}

// TestAMomentThatHasNotComeCountsForNothing: the clock of the service went ahead as something smaller was chosen or
// something bigger was bought, or somebody wrote such a moment at Stripe. It says nothing of which came first, so the day
// that Stripe has itself does, also once that moment has come.
func TestAMomentThatHasNotComeCountsForNothing(t *testing.T) { // PAY-AC13, PAY-AC14, PAY-R8, ORG-AC31, design E24, E30, Q7
	t.Parallel()
	from := hasNoted(t, "nothing", stripetest.Good)
	from.stopped()
	const threeHours, aYear = 3 * time.Hour, 365 * 24 * time.Hour
	for choice, one := range smallerChoices {
		if choice == "the end, in the first minute" {
			continue
		}
		for _, how := range []string{"the clock was ahead at the choice", "a moment by hand on the choice", "the clock was ahead at the purchase"} {
			for _, ends := range []string{"answered", "cut off, and it was taken"} {
				for _, comes := range []string{"nothing", "a restart", "a copy of neither", "a copy between the two"} {
					t.Run(choice+"/"+how+"/"+ends+"/"+comes, func(t *testing.T) {
						t.Parallel()
						b := buyer(from.again(t), eachNote["nothing"], aPurchase{does: up("huge"), then: "Email, Huge", april: 99700})
						w := &aWay{RoundTripper: b.stripe.Transport(), ends: eachEnding[ends]}
						b.asksThrough(w)
						copies := map[string]string{}
						copies["a copy of neither"], _ = b.copiedAsItIs()
						choose := func() { _ = plainly(b.owner().lands(one.does(b.counter, b.owner()))) }
						buy := func() {
							_ = plainly(b.owner().lands(b.buys.does(b.counter, b.owner())))
							if ends != "answered" {
								b.asksThrough(w)
							}
						}
						want := one.under
						switch how {
						case "the clock was ahead at the choice":
							b.ahead(threeHours, w, choose)
						case "a moment by hand on the choice":
							choose()
							b.settled()
							b.writtenAhead(aYear)
						default:
							b.ahead(threeHours, w, buy)
							want = one.beside
						}
						copies["a copy between the two"], _ = b.copiedAsItIs()
						b.passes(65 * time.Second)
						if how != "the clock was ahead at the purchase" {
							buy()
						} else {
							choose()
						}
						if !b.isBought(b.saidThere()) {
							t.Fatalf("Stripe has %q, so this tests nothing", b.saidThere())
						}
						switch {
						case copies[comes] != "":
							b = b.comesBack(copies[comes])
						case comes == "a restart":
							b.startsAgain(b.asBefore)
						}
						b.holdsLast(want, b.saidThere())
					})
				}
			}
		}
	}
}
