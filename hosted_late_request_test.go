package main

import (
	"cmp"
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
// What was bought last holds, and the late one is undone as a whole: to the cent it is as if it had never come. The rows on what was pressed last are in hosted_pressed_last_test.go.

// aNewer is Huge, bought after Big was asked for, by an organization with Small, or the other way round where it is cheaper.
// Before and after are what is noted then.
type aNewer struct {
	cheaper       bool
	paid          []string
	before, after pressIt
	between       time.Duration // from asking for the older one to the newer, 0 for two minutes
	has           aPurchase     // what Stripe has at last, and what April costs
}

var eachNewer = map[string]aNewer{
	"alone":                       {paid: []string{"small"}, has: aPurchase{then: "Huge", april: 99000}},
	"50 minutes between":          {paid: []string{"small"}, between: 50 * time.Minute, has: aPurchase{then: "Huge", april: 99000}}, // of which Stripe credits Small too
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

// isBought has the older one be asked for without an answer, and the newer one be bought two minutes later. lands has Stripe
// take the older one.
func (n aNewer) isBought(from *counter, t *testing.T) (b *aBuyer, copies map[string]string, lands func()) {
	t.Helper()
	b = &aBuyer{counter: from.again(t), buys: n.has}
	older, newer := "big", "huge"
	if n.cheaper {
		older, newer = newer, older
	}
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
	_ = plainly(b.owner().lands(up(older)(b.counter, b.owner())))
	b.asksThrough(w)
	b.passes(cmp.Or(n.between, 2*time.Minute))
	b.takesOver()
	b.settled()
	_ = b.owner().at("/plan") // which says once that it could not be done
	copies["a copy between the two"], _ = b.copiedAsItIs()
	press(up(newer))
	now, _, _ := strings.Cut(n.has.then, "; then ")
	if has, _, _ := strings.Cut(b.saidThere(), "; then "); has != now {
		t.Fatalf("%s is bought, and Stripe has %q, so this tests nothing", newer, b.saidThere())
	}
	copies["a copy of both"], _ = b.copiedAsItIs()
	press(n.after)
	b.is("before Stripe takes the older one it has", b.saidThere(), n.has.then)
	return b, copies, func() {
		w.landing()()
		if has, _, _ := strings.Cut(b.saidThere(), "; then "); has == now {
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

// isAsBefore fails where something is left of the late one: a sum on the balance, a line that waits for the next invoice, or
// a second purchase of the plan that holds.
func (b *aBuyer) isAsBefore(when string, balance int64) {
	b.t.Helper()
	if has := b.onTheBalance(); has != balance {
		b.t.Errorf("PAY-R8 %s the balance is %d, want %d as before", when, has, balance)
	}
	if loose := b.inStripe("GET", "invoiceitems", "pending", "true")["data"].([]any); len(loose) > 0 {
		b.t.Errorf("PAY-R8 %s %d lines wait for the next invoice, want none", when, len(loose))
	}
	newer := b.price["big"]
	if strings.Contains(b.buys.then, "Huge") {
		newer = b.price["huge"]
	}
	times := 0
	for _, one := range b.inStripe("GET", "invoices", "limit", "100")["data"].([]any) {
		i := one.(map[string]any)
		if i["billing_reason"] != "subscription_update" {
			continue
		}
		for _, line := range i["lines"].(map[string]any)["data"].([]any) {
			is := line.(map[string]any)
			if is["amount"].(float64) > 0 && is["pricing"].(map[string]any)["price_details"].(map[string]any)["price"] == newer {
				times++
			}
		}
	}
	if times != 1 {
		b.t.Errorf("PAY-R14 %s there are %d invoices of a purchase of what holds, want the one", when, times)
	}
}

// staysNewer has rounds, a night and the 1st come after the older one was taken. had is what the bank had taken before,
// and balance what was on the balance then.
func (b *aBuyer) staysNewer(had []int64, balance int64) {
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
		b.isAsBefore(when, balance)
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
	took := b.byCard()
	took = took[:len(took)-len(had)]
	if b.buys.april == 0 {
		if len(took) > 0 {
			b.t.Errorf("PAY-R8 nothing is left to pay for, and the bank took %v in April", took)
		}
	} else if !slices.Equal(took, []int64{b.buys.april + balance}) {
		b.t.Errorf("PAY-R8 the bank took %v in April, want %d", took, b.buys.april+balance)
	} else {
		b.isAsBefore("in April", 0)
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
				b.staysNewer(had, 0)
			})
		}
	}
}

// paysAnExtra has somebody add Email, which a part of the credit pays.
func paysAnExtra(b *aBuyer, credit int64) {
	b.t.Helper()
	b.inStripe("POST", fmt.Sprint("subscriptions/", b.subscription()["id"]), "items[0][price]", b.price["mail"], "proration_behavior", "always_invoice", "payment_behavior", "error_if_incomplete")
	if has := b.onTheBalance(); has <= -credit || has >= 0 {
		b.t.Fatalf("the balance is %d of %d, so the extra was not paid from it and this tests nothing", has, -credit)
	}
}

// TestTheCreditOfAnOlderPurchaseIsTakenAsFarAsItIsThere: somebody used a part of it, or all, before the late one was undone.
// Only what is left is taken, and no card is asked for the rest. What was on the balance before stays there. Where nothing
// is left, a cent may be given to have it noted at Stripe, and no more (decided on 2026-12-28).
func TestTheCreditOfAnOlderPurchaseIsTakenAsFarAsItIsThere(t *testing.T) { // PAY-AC13, PAY-R8, PAY-R14, Q7
	t.Parallel()
	one := eachNewer["alone"]
	from := one.begins(t)
	for what, is := range map[string]struct {
		before int64                         // on the balance, of their own
		uses   func(b *aBuyer, credit int64) // nil for nothing
		gives  int64                         // by hand after that, and before anybody looks
		has    aPurchase
	}{
		"beside a credit of their own": {before: -500, has: one.has},
		"a part was used":              {uses: func(b *aBuyer, _ int64) { b.hasOnTheBalance(20000) }, has: one.has},
		"all of it was used":           {uses: func(b *aBuyer, credit int64) { b.hasOnTheBalance(credit) }, has: one.has},
		"an extra was paid from it":    {uses: paysAnExtra, has: aPurchase{then: "Email, Huge", april: 99700}},
		"an extra was paid from it, and then 100 dollars are given by hand": {uses: paysAnExtra, gives: -10000, has: aPurchase{then: "Email, Huge", april: 99700}},
		"nothing was used, and 100 dollars are given by hand":               {gives: -10000, has: one.has},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			b, _, lands := one.isBought(from, t)
			b.hasARunner()
			b.hasOnTheBalance(is.before)
			had := b.byCard()
			lands()
			credit := is.before - b.onTheBalance()
			if credit <= 20000 {
				t.Fatalf("the late one left %d on the balance, so this tests nothing", credit)
			}
			if is.uses != nil {
				is.uses(b, credit)
			}
			b.hasOnTheBalance(is.gives)
			b.buys = is.has
			balance := is.before + is.gives
			if what == "all of it was used" {
				for range 2 {
					b.passes(time.Minute)
					b.takesOver()
					b.settled()
				}
				if b.onTheBalance() == -1 {
					balance = -1
				}
			}
			b.staysNewer(had, balance)
			if told := b.toldTheRunner(); len(told) != 0 {
				t.Errorf("PAY-R16 whoever runs the service has %d emails, want none: %q", len(told), told)
			}
		})
	}
}

// TestTheCreditOfAnOlderPurchaseIsNotTakenAtOnce: Stripe can't be reached for it, or does it and its answer is lost. It is
// asked for again until it is gone, and gone once. Where Stripe refuses it, whoever runs the service is told once.
func TestTheCreditOfAnOlderPurchaseIsNotTakenAtOnce(t *testing.T) { // PAY-AC13, PAY-AC32, PAY-R8, PAY-R14, PAY-R16, design E7, Q7
	t.Parallel()
	one := eachNewer["alone"]
	from := one.begins(t)
	for how, trouble := range map[string]stripetest.Trouble{"there is no answer": stripetest.Away, "it is done, and the answer is lost": stripetest.Lost, "500": stripetest.Fails, "it is refused": stripetest.Refuses} {
		t.Run(how, func(t *testing.T) {
			t.Parallel()
			b, _, lands := one.isBought(from, t)
			b.hasARunner()
			had := b.byCard()
			lands()
			mended := b.stripe.Breaks("POST /v1/customers/*/balance_transactions", trouble)
			for _, d := range []time.Duration{time.Minute, time.Minute, 10 * time.Minute, 25 * time.Hour, 25 * time.Hour} {
				b.passes(d)
				if d > time.Hour {
					b.behind.Round(t.Context())
				}
				b.takesOver()
				b.settled()
				if n := b.reads("with the credit still there"); n != 0 {
					t.Errorf("design E7 they read %d times that something could not be done", n)
				}
				if got := b.byCard(); !slices.Equal(got, had) {
					t.Errorf("PAY-R8 the bank has taken %v, want no more than %v", got, had)
				}
			}
			mended()
			want := 0
			if trouble == stripetest.Refuses { // it is left to them, and nobody is told once more
				want = 1
				b.hasARunner()
				b.takesOver()
				b.settled()
				b.agrees("PAY-AC13 with the credit refused", b.owner())
			} else {
				b.staysNewer(had, 0)
			}
			if told := b.toldTheRunner(); len(told) != want || want == 1 && !strings.Contains(told[0], b.acme) {
				t.Errorf("PAY-R16 whoever runs the service has %d emails, want %d: %q", len(told), want, told)
			}
		})
	}
}

// TestTheCreditIsTakenAlsoWhereThePriceIsHeld: Stripe refuses the price, or that a line of it is deleted, so the newer plan is
// noted for the 1st. The credit of the late one is taken all the same. Where that is cut off it is not said to be done, and
// the next look does it. Whoever runs the service is told once of lines that stay, and once more where the credit is refused
// too: these are two facts, and each is to be done by hand by itself. Once Stripe takes all of it again,
// no line is left that April would be charged for beside its price.
func TestTheCreditIsTakenAlsoWhereThePriceIsHeld(t *testing.T) { // PAY-AC13, PAY-AC32, PAY-R8, PAY-R14, PAY-R16, design E28, Q7
	t.Parallel()
	one := eachNewer["alone"]
	from := one.begins(t)
	for held, refuses := range map[string]string{"the price is refused": "POST /v1/subscriptions/*", "a line stays": "DELETE /v1/invoiceitems/*"} {
		for how, trouble := range map[string]stripetest.Trouble{"there is no answer": stripetest.Away, "500": stripetest.Fails, "it is done, and the answer is lost": stripetest.Lost, "it is refused": stripetest.Refuses} {
			t.Run(held+"/"+how, func(t *testing.T) {
				t.Parallel()
				b, _, lands := one.isBought(from, t)
				b.hasARunner()
				had := b.byCard()
				lands()
				credit := b.onTheBalance()
				takes := b.stripe.Breaks(refuses, stripetest.Refuses)
				mended := b.stripe.Breaks("POST /v1/customers/*/balance_transactions", trouble)
				for range 4 {
					b.passes(time.Minute)
					b.takesOver()
					b.settled()
					err := b.behind.Look(t.Context(), b.acme)
					if has := b.onTheBalance(); trouble != stripetest.Refuses && has == credit && err == nil {
						t.Errorf("PAY-R14 %d is still on the balance, and the look says that all is done", has)
					}
				}
				mended()
				b.passes(time.Hour)
				want := 0
				if trouble == stripetest.Refuses {
					want = 1 // it is left to them, also where Stripe would take it by now
				} else if trouble != stripetest.Fails { // which Stripe goes on saying to the same key for a day
					if err := b.behind.Look(t.Context(), b.acme); err != nil || b.onTheBalance() != 0 {
						t.Errorf("PAY-R8 at the next look the balance is %d, want 0: %v", b.onTheBalance(), err)
					}
				}
				for range 2 {
					b.passes(25 * time.Hour)
					b.behind.Round(t.Context())
					b.takesOver()
					b.settled()
				}
				b.hasARunner()
				b.takesOver()
				b.settled()
				// The lines that stay and the credit are two facts, with an email each.
				lines, told := 0, b.toldTheRunner()
				for _, one := range told {
					if strings.Contains(one, "next invoice") {
						lines++
					}
					if !strings.Contains(one, b.acme) {
						t.Errorf("PAY-R16 whoever runs the service isn't told whose it is: %q", one)
					}
				}
				stays := 0
				if held == "a line stays" {
					stays = 1
				}
				if lines != stays || len(told)-lines != want {
					t.Errorf("PAY-R16 whoever runs the service has %d emails of lines and %d of the credit, want %d and %d: %q", lines, len(told)-lines, stays, want, told)
				}
				if got := b.byCard(); !slices.Equal(got, had) {
					t.Errorf("PAY-R8 the bank has taken %v, want no more than %v", got, had)
				}
				if trouble == stripetest.Refuses {
					return // what is left is for them to do
				}
				plan, emails := b.gives([]string{"Huge"})
				b.is("PAY-AC13 here it has", b.has(b.acme), fmt.Sprintf("%s with %d emails", plan, emails))
				takes()
				for range 2 {
					b.passes(25 * time.Hour)
					b.behind.Round(t.Context())
					b.takesOver()
					b.settled()
				}
				b.isAsBefore("once Stripe takes all of it again", 0)
				b.took(theFirst(13, 0), one.has.april)
				if got, want := b.byCard(), append([]int64{one.has.april}, had...); !slices.Equal(got, want) {
					t.Errorf("PAY-R14 by April the bank has taken %v, want %v", got, want)
				}
			})
		}
	}
}

// TestALineOfALatePurchaseIsRefused: here the lines that are left make the next month dearer, by what Huge costs more than it
// was paid for. Stripe is asked again until they are gone. Where that is after the turn, what April was charged too much goes
// back, once. The older ways to the same are in internal/hosted/lines_refused_test.go.
func TestALineOfALatePurchaseIsRefused(t *testing.T) { // PAY-AC13, PAY-R8, PAY-R14, PAY-R16, design E28, Q7
	t.Parallel()
	one := eachNewer["alone"]
	from := one.begins(t)
	for _, how := range []string{"once", "for an hour", "until the month has turned"} {
		t.Run(how, func(t *testing.T) {
			t.Parallel()
			b, _, lands := one.isBought(from, t)
			b.hasARunner()
			had := b.byCard()
			lands()
			rounds := func(n int) {
				for range n {
					b.passes(time.Minute)
					b.takesOver()
					b.settled()
				}
			}
			const aLine = "DELETE /v1/invoiceitems/*"
			switch how {
			case "once":
				b.stripe.Meets(aLine, stripetest.Refuses)
				rounds(6)
			default:
				mended := b.stripe.Breaks(aLine, stripetest.Refuses)
				rounds(6)
				if how == "for an hour" {
					b.passes(time.Hour)
					mended()
					b.passes(time.Hour)
					rounds(2)
					break
				}
				b.turnsTo(theFirst(13, 0))
				dear := b.charged()[0][0]
				if dear <= one.has.april {
					t.Fatalf("April took %d, so this tests nothing", dear)
				}
				mended()
				b.passes(time.Hour)
				rounds(2)
				b.passes(25 * time.Hour)
				b.behind.Round(t.Context())
				rounds(2)
				if got := b.charged()[0]; got != [2]int64{dear, dear - one.has.april} || b.onTheBalance() != 0 {
					t.Errorf("PAY-R14 April took %v of the card and gave that much back, and the balance is %d; want %d back and 0", got, b.onTheBalance(), dear-one.has.april)
				}
				b.is("PAY-AC13 in April Stripe has", b.saidThere(), one.has.then)
				b.agrees("PAY-AC13 in April", b.owner())
			}
			if how != "until the month has turned" {
				b.isAsBefore("once Stripe takes it again", 0)
				b.staysNewer(had, 0)
			}
			if told := b.toldTheRunner(); len(told) > 1 || how != "once" && len(told) != 1 {
				t.Errorf("PAY-R16 whoever runs the service has %d emails, want one, or none where the next try did it: %q", len(told), told)
			}
		})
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
				b.staysNewer(had, 0)
			})
		})
	}
}

// TestTheWayBackToTheNewerPurchaseIsRefused by Stripe, whenever it is asked: they have what they paid for here all the same,
// as with any change that can't be put back, and the 1st takes its price. No card is asked for anything until then, nobody
// reads that something could not be done, and whoever runs the service is told once at most.
func TestTheWayBackToTheNewerPurchaseIsRefused(t *testing.T) { // PAY-AC13, PAY-R8, PAY-R14, PAY-R16, design E7, E28, Q7
	t.Parallel()
	for _, what := range slices.Sorted(maps.Keys(eachNewer)) {
		if strings.HasSuffix(what, "before") {
			continue // that is over by then
		}
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			one := eachNewer[what]
			b, _, lands := one.isBought(one.begins(t), t)
			b.hasARunner()
			had := b.byCard()
			lands()
			b.stripe.Breaks("POST /v1/subscriptions/*", stripetest.Refuses)
			now, _, _ := strings.Cut(one.has.then, "; then ")
			plan, emails := b.gives(strings.Split(now, ", "))
			for n, d := range []time.Duration{time.Minute, 5 * time.Minute, 25 * time.Hour, 25 * time.Hour} {
				b.passes(d)
				if d > time.Hour {
					b.behind.Round(t.Context())
				}
				b.takesOver()
				b.settled()
				if n == 0 { // two looks can be needed
					continue
				}
				b.is("PAY-AC13 refused, here it has", b.has(b.acme), fmt.Sprintf("%s with %d emails", plan, emails))
				a := plainly(mainOf(b.owner().at("/plan")))
				a.saysAll(t, "PAY-AC13 refused", "is on the "+plan+" plan")
				if strings.Contains(a.words, couldNotBe) {
					t.Errorf("design E7 they read of what Stripe refused us: %s", a.words)
				}
				if got := b.byCard(); !slices.Equal(got, had) {
					t.Errorf("PAY-R8 the bank has taken %v, want no more than %v", got, had)
				}
			}
			b.took(theFirst(13, 0), one.has.april)
			b.agrees("PAY-AC13 refused, on the 1st", b.owner())
			want := had
			if one.has.april > 0 {
				want = append([]int64{one.has.april}, had...)
			}
			if got := b.byCard(); !slices.Equal(got, want) {
				t.Errorf("PAY-R8 by April the bank has taken %v, want %v", got, want)
			}
			if told := b.toldTheRunner(); len(told) > 1 {
				t.Errorf("PAY-R16 whoever runs the service has %d emails, want one at most: %q", len(told), told)
			}
		})
	}
}

// hasARunner is a next start of the program, which knows where whoever runs it gets their email.
func (b *aBuyer) hasARunner() {
	b.t.Helper()
	b.startsAgain(func(d *hostedDeps) { b.asBefore(d); d.cfg.Hosted.Contact = theRunner })
}

const theRunner = "zz-runner@example.com"

func (b *aBuyer) toldTheRunner() (all []string) {
	b.t.Helper()
	for _, one := range b.letters.Got() {
		if slices.Contains(one.To, theRunner) {
			all = append(all, allOf(one.Open(b.t)))
		}
	}
	return all
}

// ---- the older one is the dearer one ----

// eachCheaper is Big, bought after Huge was asked for: the card is charged for Huge when that comes, and all of it goes back.
var eachCheaper = map[string]aNewer{
	"alone":                      {cheaper: true, paid: []string{"small"}, has: aPurchase{then: "Big", april: 3300}},
	"50 minutes between":         {cheaper: true, paid: []string{"small"}, between: 50 * time.Minute, has: aPurchase{then: "Big", april: 3300}},
	"an extra beside":            {cheaper: true, paid: []string{"small", "mail"}, has: aPurchase{then: "Big, Email", april: 4000}},
	"the end noted before":       {cheaper: true, paid: []string{"small"}, before: pressing(cancelAt), has: aPurchase{then: "Big", april: 3300}},
	"the end noted after":        {cheaper: true, paid: []string{"small"}, after: pressing(cancelAt), has: aPurchase{then: "Big; then nothing"}},
	"a smaller plan noted after": {cheaper: true, paid: []string{"small"}, after: down("small"), has: aPurchase{then: "Big; then Small", april: 1100}},
	"an extra stopped after":     {cheaper: true, paid: []string{"small", "mail"}, after: stopsTheEmail, has: aPurchase{then: "Big, Email; then Big", april: 3300}},
}

// atStripe is the address of the customer there, also once nothing is paid for any more.
func (b *aBuyer) atStripe() string {
	b.t.Helper()
	return fmt.Sprint("customers/", (&aWitness{counter: b.counter}).charges()[0]["customer"])
}

// onTheBalance is what the customer owes, and below zero what they have.
func (b *aBuyer) onTheBalance() int64 {
	b.t.Helper()
	return int64(b.inStripe("GET", b.atStripe())["balance"].(float64))
}

// hasOnTheBalance is a credit of so much, as somebody gives one at Stripe.
func (b *aBuyer) hasOnTheBalance(cents int64) {
	b.t.Helper()
	if cents != 0 {
		b.inStripe("POST", b.atStripe()+"/balance_transactions", "amount", fmt.Sprint(cents), "currency", "usd")
	}
}

// charged are what the bank took and what it gave back of each, the newest first.
func (b *aBuyer) charged() (all [][2]int64) {
	b.t.Helper()
	for _, one := range (&aWitness{counter: b.counter}).charges() {
		all = append(all, [2]int64{int64(one["amount"].(float64)), int64(one["amount_refunded"].(float64))})
	}
	return all
}

// lateCharge has the older one be taken, and gives what the card was charged for it.
func (b *aBuyer) lateCharge(lands func()) (cents int64) {
	b.t.Helper()
	had := len(b.charged())
	lands()
	all := b.charged()
	if len(all) != had+1 || all[0][1] != 0 {
		b.t.Fatalf("the card was charged %v, so this tests nothing", all)
	}
	return all[0][0]
}

// holds fails unless Big is there, and nobody reads or is told that something went wrong.
func (b *aBuyer) holds(when string) {
	b.t.Helper()
	b.is("PAY-AC13 "+when+" Stripe has", b.saidThere(), b.buys.then)
	if a := b.agrees("PAY-AC13 "+when, b.owner()); strings.Contains(a.words, couldNotBe) { // it is said to whoever comes first
		b.t.Errorf("design E7 %s they read that something could not be done: %s", when, a.words)
	}
}

// isWhole fails unless so much of the late charge is back on the card, once, and nothing else is, and the balance is as it
// was. That is all of it, but for one that the bank has given back.
func (b *aBuyer) isWhole(when string, late, back, balance int64) {
	b.t.Helper()
	all := b.charged()
	if len(all) == 0 || all[0] != [2]int64{late, back} {
		b.t.Errorf("PAY-R8 %s the bank has taken and given back %v, want %d of the last one back", when, all, back)
	}
	for _, one := range all[min(1, len(all)):] {
		if one[1] != 0 {
			b.t.Errorf("PAY-R8 %s of %d is %d back, which was paid for what they have", when, one[0], one[1])
		}
	}
	b.isAsBefore(when, balance)
}

// staysCheaper has rounds, a night and the 1st come after the older one was taken. told is how many emails whoever runs the
// service gets.
func (b *aBuyer) staysCheaper(late, back, balance int64, told int) {
	b.t.Helper()
	b.hasARunner()
	for n, d := range []time.Duration{time.Minute, time.Minute, time.Hour, 25 * time.Hour, 25 * time.Hour} {
		b.passes(d)
		if d > time.Hour { // a night
			b.behind.Round(b.t.Context())
		}
		b.takesOver()
		b.settled()
		if n > 0 { // two looks can be needed
			when := fmt.Sprintf("after round %d", n+1)
			b.holds(when)
			b.isWhole(when, late, back, balance)
		}
	}
	had := len(b.charged())
	b.took(theFirst(13, 0), b.buys.april)
	b.agrees("PAY-AC13 on the 1st", b.owner())
	// The balance pays first, and the card what is left: April costs its price once, to the cent.
	var want []int64
	if byCard := b.buys.april + balance; byCard > 0 {
		want = []int64{byCard}
	}
	var took []int64
	for _, one := range b.charged()[:len(b.charged())-had] {
		took = append(took, one[0])
	}
	if !slices.Equal(took, want) {
		b.t.Errorf("PAY-R8 the bank took %v in April, want %v", took, want)
	}
	if left := min(b.buys.april+balance, 0); b.onTheBalance() != left {
		b.t.Errorf("PAY-R8 in April the balance is %d, want %d", b.onTheBalance(), left)
	}
	if got := b.toldTheRunner(); len(got) != told {
		b.t.Errorf("PAY-R16 whoever runs the service has %d emails, want %d: %q", len(got), told, got)
	}
}

// TestADearerOlderPurchaseThatComesLateGoesBack: the owner bought the cheaper one after it, so that one holds. What the card
// was charged is back on the card, and what the balance paid is on the balance.
func TestADearerOlderPurchaseThatComesLateGoesBack(t *testing.T) { // PAY-AC13, PAY-AC14, PAY-AC29, PAY-R8, PAY-R14, ORG-AC31, design E7, E24, E28, E30, Q7
	t.Parallel()
	for what, one := range eachCheaper {
		from := one.begins(t)
		for _, balance := range []int64{0, -20000} {
			for _, comes := range []string{"nothing", "a restart", "a copy of neither", "a copy between the two", "a copy of both"} {
				if balance != 0 && comes != "nothing" && comes != "a copy of neither" {
					continue
				}
				t.Run(fmt.Sprintf("%s/%d on the balance/%s", what, balance, comes), func(t *testing.T) {
					t.Parallel()
					b, copies, lands := one.isBought(from, t)
					b.hasOnTheBalance(balance)
					b.passes(20 * time.Minute)
					late := b.lateCharge(lands)
					if balance != 0 && b.onTheBalance() != 0 {
						t.Fatalf("%d is on the balance, so it paid no part and this tests nothing", b.onTheBalance())
					}
					switch {
					case copies[comes] != "":
						b = b.comesBack(copies[comes])
					case comes == "a restart":
						b.startsAgain(b.asBefore)
					}
					b.staysCheaper(late, late, balance, 0)
				})
			}
		}
	}
}

// TestTheWayBackFromADearerPurchaseIsKilled at each of its steps: it is gone to the end, and nothing is paid back twice.
func TestTheWayBackFromADearerPurchaseIsKilled(t *testing.T) { // PAY-AC13, PAY-AC29, PAY-AC32, PAY-R8, design E28, E34, Q7
	t.Parallel()
	for what, balance := range map[string]int64{"alone": -20000, "an extra beside": 0, "the end noted after": 0} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			one := eachCheaper[what]
			from := one.begins(t)
			var later sync.Map // what has Stripe take the older one, by the organization
			killedAtEach(t, func(t *testing.T) *counter {
				b, _, lands := one.isBought(from, t)
				b.hasOnTheBalance(balance)
				later.Store(b.dir, lands)
				return b.counter
			}, func(c *counter) {
				lands, _ := later.Load(c.dir)
				lands.(func())()
				c.passes(time.Minute)
				c.takesOver()
			}, func(c *counter) {
				b := &aBuyer{counter: c, buys: one.has}
				all := b.charged()
				if len(all) != 4 { // February, March, Big and Huge
					t.Fatalf("PAY-R8 at the kill the bank has taken %v, want four sums", all)
				}
				b.staysCheaper(all[0][0], all[0][0], balance, 0)
			})
		})
	}
}

// TestTheMoneyOfADearerPurchaseIsNotGivenBackAtOnce: Stripe can't be reached for it, or does it and its answer is lost. It is
// asked for again until it is there, once, and nobody is told. Where Stripe refuses it, whoever runs the service is told
// once, for they have to do it by hand. Once the money is back, Big holds.
func TestTheMoneyOfADearerPurchaseIsNotGivenBackAtOnce(t *testing.T) { // PAY-AC13, PAY-AC29, PAY-R8, PAY-R16, design E7, E28, Q7
	t.Parallel()
	for how, one := range map[string]struct {
		trouble stripetest.Trouble
		balance int64
	}{
		"there is no answer": {stripetest.Away, 0}, "it is done, and the answer is lost": {stripetest.Lost, 0}, "500": {stripetest.Fails, 0},
		"it is done and the answer is lost, beside a balance": {stripetest.Lost, -20000}, "it is refused": {stripetest.Refuses, 0},
	} {
		t.Run(how, func(t *testing.T) {
			t.Parallel()
			is := eachCheaper["alone"]
			b, _, lands := is.isBought(is.begins(t), t)
			b.hasARunner()
			b.hasOnTheBalance(one.balance)
			late := b.lateCharge(lands)
			mended := b.stripe.Breaks("POST /v1/refunds", one.trouble)
			refused := one.trouble == stripetest.Refuses
			for n, d := range []time.Duration{time.Minute, time.Minute, 10 * time.Minute, 25 * time.Hour, 25 * time.Hour} {
				b.passes(d)
				if d > time.Hour {
					b.behind.Round(t.Context())
				}
				b.takesOver()
				b.settled()
				when := fmt.Sprintf("with the money still to go back, after round %d,", n+1)
				if n := b.reads(when); n != 0 {
					t.Errorf("design E7 %s they read %d times that something could not be done", when, n)
				}
				if all := b.charged(); all[0][0] != late || len(all) != 4 { // February, March, Big and Huge
					t.Errorf("PAY-R8 %s the bank has %v, want no more taken", when, all)
				}
			}
			if !refused {
				mended()
				b.staysCheaper(late, late, one.balance, 0)
				return
			}
			b.hasARunner()
			b.passes(25 * time.Hour)
			b.behind.Round(t.Context())
			b.takesOver()
			b.settled()
			b.agrees("PAY-AC13 refused, after another start,", b.owner())
			told := b.toldTheRunner()
			if len(told) != 1 || !strings.Contains(told[0], b.acme) {
				t.Errorf("PAY-R16 whoever runs the service has %d emails, want one that names the organization: %q", len(told), told)
			}
			if all := b.charged(); all[0] != [2]int64{late, 0} {
				t.Errorf("PAY-R8 refused, the bank has %v of the last one, want %d taken and nothing back", all[0], late)
			}
			mended()
			b.inStripe("POST", "refunds", "payment_intent", fmt.Sprint((&aWitness{counter: b.counter}).charges()[0]["payment_intent"])) // by hand
			b.staysCheaper(late, late, one.balance, 1)
		})
	}
}

// TestADearerPurchaseIsDisputedAsItsMoneyGoesBack: after the service read how it stands, and before the money is asked back.
// While the bank decides nothing goes back, by the card or the balance, and nothing says that it did. Only what the dispute
// is not over can be back already: Stripe gives that when it is asked (tried at the test account). Once the bank has
// decided, what is still ours goes back, once, and the cheaper one holds.
func TestADearerPurchaseIsDisputedAsItsMoneyGoesBack(t *testing.T) { // PAY-AC13, PAY-AC29, PAY-D10, PAY-R8, PAY-R13, PAY-R14, design E28, E32, Q7
	t.Parallel()
	is := eachCheaper["alone"]
	from := is.begins(t)
	for when, w := range map[string]*crossesOnce{"as its invoice is read": {at: "/v1/invoices/*", reads: true}, "as the money is asked back": {at: "/v1/refunds"}} {
		for _, decides := range []string{"won", "lost"} {
			for _, balance := range []int64{0, -20000} {
				t.Run(fmt.Sprintf("%s/%s/%d on the balance", when, decides, balance), func(t *testing.T) {
					t.Parallel()
					b, _, lands := is.isBought(from, t)
					b.hasOnTheBalance(balance)
					late := b.lateCharge(lands)
					id := fmt.Sprint((&aWitness{counter: b.counter}).charges()[0]["id"])
					moved := func() int { return len(b.inStripe("GET", b.atStripe()+"/balance_transactions")["data"].([]any)) }
					had := moved()
					if b.onTheBalance() != 0 {
						t.Fatalf("%d is on the balance, so this tests nothing", b.onTheBalance())
					}
					w := &crossesOnce{RoundTripper: b.stripe.Transport(), at: w.at, reads: w.reads, before: func() { b.stripe.Disputes(id) }}
					b.asksThrough(w)
					b.settled()
					var rest int64 // what the dispute is not over
					for _, d := range []time.Duration{time.Minute, time.Minute, time.Hour, 25 * time.Hour} {
						b.passes(d)
						if d > time.Hour {
							b.behind.Round(t.Context())
						}
						b.takesOver()
						b.settled()
						if !w.isMet() {
							continue
						}
						if of := b.inStripe("GET", "disputes", "charge", id)["data"].([]any)[0].(map[string]any); !w.reads {
							rest = late - int64(of["amount"].(float64))
						}
						all := b.charged()
						back := all[0][1]
						if all[0][0] != late || back != 0 && back != rest || b.onTheBalance() != 0 || moved() != had {
							t.Errorf("PAY-R8 while the bank decides it has %v of the last one, and the balance is %d after %d movements; want %d taken, no more than %d back, and 0 after %d", all[0], b.onTheBalance(), moved(), late, rest, had)
						}
					}
					if !w.isMet() {
						t.Fatal("nobody asked for the money back, so this tests nothing")
					}
					b.stripe.DecidesOf(id, decides)
					b.passes(time.Minute)
					b.takesOver()
					b.settled()
					back := late
					if decides == "lost" { // the bank has given the rest of it back
						back = b.charged()[0][1]
						if back != 0 && back != rest {
							t.Errorf("PAY-R8 lost, %d of the last one is back beside what the bank gave back, want no more than %d", back, rest)
						}
					}
					b.staysCheaper(late, back, balance, 0)
				})
			}
		}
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

// TestAPurchaseThatCameInTimeIsNeverUndone: the clock of the service was ahead when Big was bought, or at both purchases, and
// it was put right. By what the service wrote Big was chosen after Huge, but Stripe took each at once, so none came late.
// Huge holds, also once the moment has come that was written with Big, and no money moves.
func TestAPurchaseThatCameInTimeIsNeverUndone(t *testing.T) { // PAY-AC13, PAY-AC14, PAY-R8, PAY-R14, design E7, E24, Q7
	t.Parallel()
	cameInTime(t, func(what string) bool { return what == "two minutes later" })
}

// TestSlow_APurchaseThatCameInTimeIsNeverUndone is the rest of them: at once, and with something noted between the two.
func TestSlow_APurchaseThatCameInTimeIsNeverUndone(t *testing.T) { // PAY-AC13, PAY-AC14, PAY-R8, PAY-R14, design E7, E24, Q7
	t.Parallel()
	cameInTime(t, func(what string) bool { return what != "two minutes later" })
}

func cameInTime(t *testing.T, runs func(what string) bool) {
	t.Helper()
	huge := aPurchase{then: "Huge", april: 99000}
	for what, one := range map[string]struct {
		paid []string
		gap  time.Duration
		note pressIt // half of the gap after Big
		has  aPurchase
	}{
		"at once":                          {paid: []string{"small"}, has: huge},
		"two minutes later":                {paid: []string{"small"}, gap: 2 * time.Minute, has: huge},
		"a smaller plan is noted between":  {paid: []string{"small"}, gap: 2 * time.Minute, note: down("small"), has: huge},
		"the end is noted between":         {paid: []string{"small"}, gap: 2 * time.Minute, note: pressing(cancelAt), has: huge},
		"that an extra stops, in between,": {paid: []string{"small", "mail"}, gap: 2 * time.Minute, note: stopsTheEmail, has: aPurchase{then: "Email, Huge; then Huge", april: 99000}},
	} {
		if !runs(what) {
			continue
		}
		from := aNewer{paid: one.paid}.begins(t)
		for _, by := range []time.Duration{10 * time.Second, 50 * time.Second, 3 * time.Hour, 24 * time.Hour} {
			for _, both := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s/%v ahead/at both %v", what, by, both), func(t *testing.T) {
					t.Parallel()
					b := &aBuyer{counter: from.again(t), buys: one.has}
					w := &aWay{RoundTripper: b.stripe.Transport(), ends: eachEnding["answered"]}
					b.asksThrough(w)
					press := func(ahead bool, does pressIt) {
						t.Helper()
						presses := func() { _ = plainly(b.owner().lands(does(b.counter, b.owner()))) }
						if ahead {
							b.ahead(by, w, presses)
						} else {
							presses()
							b.settled()
						}
					}
					press(true, up("big"))
					if has, _, _ := strings.Cut(b.saidThere(), "; then "); !strings.Contains(has, "Big") {
						t.Fatalf("Stripe has %q, so this tests nothing", has)
					}
					if one.note != nil {
						b.passes(one.gap / 2)
						press(both, one.note)
						if !strings.Contains(b.saidThere(), "; then ") {
							t.Fatalf("Stripe has %q, so nothing is noted and this tests nothing", b.saidThere())
						}
						b.passes(one.gap / 2)
					} else {
						b.passes(one.gap)
					}
					press(both, up("huge"))
					b.is("before anybody looks Stripe has", b.saidThere(), one.has.then)
					had := b.byCard()
					holds := func(when string) {
						t.Helper()
						b.takesOver()
						b.settled()
						if err := b.behind.Look(t.Context(), b.acme); err != nil { // which no news asks for by then
							t.Errorf("PAY-R14 %s the look ends with %v", when, err)
						}
						b.settled()
						b.is("PAY-AC13 "+when+" Stripe has", b.saidThere(), one.has.then)
						if got := b.byCard(); !slices.Equal(got, had) {
							t.Errorf("PAY-R8 %s the bank has taken %v, want no more than %v", when, got, had)
						}
						b.nothingIsPaidBack()
						b.isAsBefore(when, 0)
					}
					holds("right after")
					b.passes(by + time.Second)
					holds("once that moment has come")
					b.staysNewer(had, 0)
				})
			}
		}
	}
}
