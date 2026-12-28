package hosted_test

import (
	"net/http"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// How often the pages of one organization ask Stripe (phase 3 end, P2): thirty loads at once and one more
// each second, at most three of them at a time, whoever of its owners opens them. Beyond it a page is as
// with Stripe away, and looks again. What an owner presses, the news and the night have no part in it. The
// driver is in buyer_test.go, and the clock is that of the bubble.

const (
	loadsAtOnce = 30
	asksAtOnce  = 3
	pageHas     = 10 * time.Second // in all, for what a page asks
	thePayments = thePlan + "/payment"
)

var looksAgain = regexp.MustCompile(`data-again="[1-9]\d*"`)

// loads opens a page of organization n so many times at one moment, by its owners in turn, and says how
// many of them asked Stripe.
func (b *buyer) loads(n int, path string, times int) (asked int) {
	b.t.Helper()
	who := []string{ada, mia}
	if n > 0 {
		who = who[:1]
	}
	for i := range times {
		before := b.askedOfStripe()
		if g := b.asksAt(n, who[i%len(who)], "GET", path, nil); g.code != http.StatusOK {
			b.t.Fatalf("%s is answered %d, to %q", path, g.code, g.to)
		}
		if b.askedOfStripe() > before {
			asked++
		}
	}
	return asked
}

// usesUp opens the page of payment until none of it is left for organization 0.
func (b *buyer) usesUp() {
	b.t.Helper()
	if asked := b.loads(0, thePayments, 2*loadsAtOnce); asked == 2*loadsAtOnce {
		b.t.Errorf("PAY-R16 all of %d loads at one moment ask Stripe, want %d at most", asked, loadsAtOnce)
	}
}

// inNoTime fails where something had to wait.
func (b *buyer) inNoTime(what string, does func()) {
	b.t.Helper()
	began := time.Now()
	does()
	if took := time.Since(began); took >= time.Second {
		b.t.Errorf("PAY-R16 %s takes %v, want no wait", what, took)
	}
}

// TestThePagesOfAnOrganizationAskStripeSoOften, whoever of its owners opens them.
func TestThePagesOfAnOrganizationAskStripeSoOften(t *testing.T) { // PAY-R16, phase 3 end P2
	t.Parallel()
	whoPays(t, "small mail", func(t *testing.T, b *buyer) {
		b.goes(time.Hour)
		for _, one := range []struct {
			after time.Duration
			want  int
		}{{0, loadsAtOnce}, {time.Second, 1}, {10 * time.Second, 10}, {time.Hour, loadsAtOnce}} {
			if one.after > 0 {
				b.goes(one.after)
			}
			if asked := b.loads(0, thePayments, 3*loadsAtOnce); asked != one.want {
				t.Errorf("PAY-R16 %v later %d of %d loads at one moment ask Stripe, want %d", one.after, asked, 3*loadsAtOnce, one.want)
			}
		}
	})
}

// aSum is on a page: what is paid today is less with each hour of the month.
var aSum = regexp.MustCompile(`\$\d+\.\d\d`)

func (g got) sumless() string { return aSum.ReplaceAllString(g.words, "$") }

// TestAPageBeyondItsTurnsIsAsWithStripeAway, asks nothing, and looks again by itself where something is
// missing. A little later it is whole.
func TestAPageBeyondItsTurnsIsAsWithStripeAway(t *testing.T) { // PAY-R16, PAY-AC25, phase 3 end P2
	t.Parallel()
	for what, one := range map[string]struct {
		at    func(b *buyer) string
		needs bool // the page needs Stripe for what it says
	}{
		"payment and invoices": {func(*buyer) string { return thePayments }, true},
		"a bigger plan":        {func(b *buyer) string { return b.payFor("big") }, true},
		"a smaller plan":       {func(b *buyer) string { return b.payFor("start") }, false},
		"an extra":             {(*buyer).extraPage, true},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			whoPays(t, "small", func(t *testing.T, b *buyer) {
				b.startHasRoom()
				b.goes(time.Hour)
				path := one.at(b)
				whole := b.opens(ada, path)
				mended := b.stripe.Breaks(all, stripetest.Away)
				away := b.opens(ada, path)
				mended()
				b.hearsAll()
				b.goes(time.Hour)
				if whole.code != http.StatusOK || away.code != http.StatusOK || (away.sumless() != whole.sumless()) != one.needs {
					t.Fatalf("the page is answered %d %q\nand with Stripe away %d %q, so this tests nothing", whole.code, whole.words, away.code, away.words)
				}
				b.usesUp()
				before := b.askedOfStripe()
				g := b.opens(mia, path)
				if n := b.askedOfStripe() - before; n != 0 {
					t.Errorf("PAY-R16 beyond it the page asks Stripe %d times", n)
				}
				if g.code != http.StatusOK || g.words != away.words {
					t.Errorf("PAY-R16 beyond it the page is answered %d: %q\nand with Stripe away: %q", g.code, g.words, away.words)
				}
				if looksAgain.MatchString(g.body) != one.needs {
					t.Errorf("PAY-R16 beyond it the page looks again: %v, want %v: %s", !one.needs, one.needs, g.words)
				}
				b.goes(10 * time.Second)
				if g := b.opens(mia, path); g.sumless() != whole.sumless() {
					t.Errorf("PAY-R16 ten seconds later the page reads %q, want %q", g.words, whole.words)
				}
			})
		})
	}
}

// TestAFileBeyondItsTurns of an invoice is as with Stripe away: back on the page, which says so.
func TestAFileBeyondItsTurns(t *testing.T) { // PAY-R16, PAY-AC23, phase 3 end P2
	t.Parallel()
	whoPays(t, "small", func(t *testing.T, b *buyer) {
		id := b.stripe.Does("GET", "invoices", "customer", b.standing(0).Customer)["data"].([]any)[0].(map[string]any)["id"].(string)
		b.goes(time.Hour)
		file := "/plan/invoices/" + id
		if g := b.opens(ada, file); g.code != http.StatusSeeOther || g.to == thePayments {
			t.Fatalf("the file is answered %d, to %q, so this tests nothing", g.code, g.to)
		}
		b.usesUp()
		before := b.askedOfStripe()
		if g := b.opens(ada, file); g.code != http.StatusSeeOther || g.to != thePayments || b.askedOfStripe() != before {
			t.Errorf("PAY-R16 beyond it the file is answered %d, to %q, with %d requests to Stripe", g.code, g.to, b.askedOfStripe()-before)
		}
	})
}

// TestAnOrganizationAtItsLimitTakesNothingFromAnother, also where one person owns both, and where all that
// one may ask at a time is asked and unanswered.
func TestAnOrganizationAtItsLimitTakesNothingFromAnother(t *testing.T) { // PAY-R16, phase 3 end P2
	t.Parallel()
	whoPays(t, "small", func(t *testing.T, b *buyer) {
		b.buys(1, "small")
		b.hearsAll()
		b.goes(time.Hour)
		whole := b.asksAt(1, ada, "GET", thePayments, nil)
		b.usesUp()
		if asked := b.loads(1, thePayments, loadsAtOnce-1); asked != loadsAtOnce-1 {
			t.Errorf("PAY-R16 beside one at its limit %d of %d loads of another ask Stripe", asked, loadsAtOnce-1)
		}
		b.goes(time.Hour)
		letGo := b.opensSlowly(asksAtOnce)
		b.inNoTime("a page beside three of another organization", func() {
			if g := b.asksAt(1, ada, "GET", thePayments, nil); g.words != whole.words {
				t.Errorf("PAY-R16 beside three of another that are unanswered the page reads %q, want %q", g.words, whole.words)
			}
		})
		letGo()
	})
}

// opensSlowly opens the page of payment of organization 0 so many times, each held at its first question
// until letGo, which waits for all of them.
func (b *buyer) opensSlowly(times int) (letGo func()) {
	b.t.Helper()
	var opened sync.WaitGroup
	var free []func()
	for range times {
		arrived, one := b.stripe.Holds("GET *")
		free = append(free, one)
		opened.Go(func() { b.opens(ada, thePayments) })
		select {
		case <-arrived:
		case <-time.After(pageHas):
			b.t.Fatalf("PAY-R16 the page asks Stripe nothing in %v, and no more than two others are open", pageHas)
		}
	}
	return func() {
		for _, one := range free {
			one()
		}
		opened.Wait()
	}
}

// TestThreePagesOfAnOrganizationAskAtATime: the others wait for their turn, and are whole when it comes.
func TestThreePagesOfAnOrganizationAskAtATime(t *testing.T) { // PAY-R16, phase 3 end P2
	t.Parallel()
	whoPays(t, "small", func(t *testing.T, b *buyer) {
		b.goes(time.Hour)
		whole := b.opens(ada, thePayments)
		letGo := b.opensSlowly(asksAtOnce)
		before := b.askedOfStripe()
		var there atomic.Int32
		words := make([]string, 4)
		var waiting sync.WaitGroup
		for i := range words {
			waiting.Go(func() { words[i] = b.opens(mia, thePayments).words; there.Add(1) })
		}
		support.Passes(time.Second)
		if n, came := b.askedOfStripe()-before, there.Load(); n != 0 || came != 0 {
			t.Errorf("PAY-R16 beside three that are unanswered the next ones ask Stripe %d times, and %d are answered. Want them to wait", n, came)
		}
		b.goes(2 * time.Second)
		b.inNoTime("a page whose turn has come", func() { letGo(); waiting.Wait() })
		for _, one := range words {
			if one != whole.words {
				t.Errorf("PAY-R16 the page that waited reads %q, want %q", one, whole.words)
			}
		}
	})
}

// TestAPageWaitsNoLongerThanItHas: Stripe answers nobody. Whoever waits for a turn is answered as with
// Stripe away, in the time of any page, and the turns are free again after it.
func TestAPageWaitsNoLongerThanItHas(t *testing.T) { // PAY-R16, PAY-E7, phase 3 end P2
	t.Parallel()
	whoPays(t, "small", func(t *testing.T, b *buyer) {
		b.goes(time.Hour)
		whole := b.opens(ada, thePayments)
		mended := b.stripe.Breaks(all, stripetest.Away)
		away := b.opens(ada, thePayments)
		mended()
		mended = b.stripe.Breaks(all, stripetest.Never)
		before, began := b.askedOfStripe(), time.Now()
		var opened sync.WaitGroup
		for range 3 * asksAtOnce {
			opened.Go(func() {
				if g := b.opens(ada, thePayments); g.code != http.StatusOK || g.words != away.words {
					t.Errorf("PAY-R16 where Stripe answers nobody the page is answered %d: %q, want %q", g.code, g.words, away.words)
				}
			})
		}
		support.Passes(time.Second)
		if n := b.askedOfStripe() - before; n != asksAtOnce {
			t.Errorf("PAY-R16 of nine pages at one moment %d ask Stripe, want %d", n, asksAtOnce)
		}
		opened.Wait()
		if took := time.Since(began); took > pageHas+time.Second {
			t.Errorf("PAY-R16 they are answered after %v, want %v at most", took, pageHas)
		}
		mended()
		b.goes(time.Minute)
		b.inNoTime("a page after it", func() {
			if g := b.opens(ada, thePayments); g.words != whole.words {
				t.Errorf("PAY-R16 once Stripe answers again the page reads %q, want %q", g.words, whole.words)
			}
		})
	})
}

// crowds are the pages of an organization at their limit, in both ways. letGo lets them end.
var crowds = map[string]func(b *buyer) (letGo func()){
	"used up":                   func(b *buyer) func() { b.usesUp(); return func() {} },
	"three open and unanswered": func(b *buyer) func() { return b.opensSlowly(asksAtOnce) },
}

// TestAPressIsNeverHeldUpByThePages: what an owner chooses is done at once, whatever the pages may ask yet.
func TestAPressIsNeverHeldUpByThePages(t *testing.T) { // PAY-R9, PAY-R16, PAY-AC13, PAY-AC16, PAY-AC25, phase 3 end P2
	t.Parallel()
	for what, one := range map[string]struct {
		has, noted string // before the press
		press      func(b *buyer) (does func() got)
		want       string // what Stripe has after it
	}{
		"a bigger plan": {"small", "", func(b *buyer) func() got {
			_, form, _ := b.offered(ada, "big")
			return func() got { return b.asksAt(0, ada, "POST", b.payFor("big"), form) }
		}, "big"},
		"a smaller plan": {"big", "", func(b *buyer) func() got {
			_, form, _ := b.offered(ada, "small")
			return func() got { return b.asksAt(0, ada, "POST", b.payFor("small"), form) }
		}, "big; then small"},
		"one more extra": {"small", "", func(b *buyer) func() got {
			m := offered.FindStringSubmatch(b.opens(ada, b.extraPage()).body)
			if m == nil {
				b.t.Fatal("the page of the extra has no offer")
			}
			return func() got { return b.presses1(b.extraPage(), map[string][]string{"offer": {m[1]}}) }
		}, "small mail"},
		"an extra stops": {"small mail", "", func(b *buyer) func() got {
			return func() got { return b.presses1(b.extraPage()+"/stop", nil) }
		}, "small mail; then small"},
		"an extra is kept": {"small mail", "small", func(b *buyer) func() got {
			return func() got { return b.presses1(b.extraPage()+"/keep", nil) }
		}, "small mail"},
		"to cancel": {"small", "", func(b *buyer) func() got {
			return func() got { return b.presses1(thePlan+"/cancel", nil) }
		}, "small; then nothing"},
		"to keep the plan": {"small", "nothing", func(b *buyer) func() got {
			return func() got { return b.presses1(keepIt, nil) }
		}, "small"},
	} {
		for how, crowd := range crowds {
			t.Run(what+", "+how, func(t *testing.T) {
				t.Parallel()
				whoPays(t, one.has, func(t *testing.T, b *buyer) {
					b.leaves(omar) // or a smaller plan has no room
					if one.noted != "" {
						b.hasNoted(one.noted)
					}
					b.goes(time.Minute)
					does := one.press(b)
					letGo := crowd(b)
					b.inNoTime("PAY-R9 the press", func() {
						if g := does(); g.code != http.StatusSeeOther || g.to != thePlan && g.to != thePayments {
							t.Errorf("PAY-R9 the press is answered %d, to %q: %s", g.code, g.to, g.words)
						}
					})
					b.is("PAY-R9 after it Stripe has", b.stripeHas(), one.want)
					letGo()
				})
			})
		}
	}
}

// TestTheWayBackFromPayingBeyondItsTurnsIsAsWithStripeAway: a payment is being confirmed, and nobody is told
// that nothing was paid. Both pages look again, and have what is so a little later. They had a plan before,
// whose invoices the pages show.
func TestTheWayBackFromPayingBeyondItsTurnsIsAsWithStripeAway(t *testing.T) { // PAY-AC8, PAY-AC9, PAY-R16, phase 3 end P2
	t.Parallel()
	const nothingPaid = "Nothing was paid, and nothing changed."
	for what, one := range map[string]struct {
		pays bool
		says func(g got) bool // as with Stripe away
		then string
	}{
		"the plan, after paying":   {true, func(g got) bool { return g.says(beingConfirmed) }, "is on the Big plan"},
		"the plans, after leaving": {false, func(g got) bool { return g.says("Choose a plan") && !g.says(nothingPaid) }, nothingPaid},
	} {
		// back is somebody who comes back while the pages are at their limit, or Stripe is away.
		back := func(t *testing.T, crowd func(b *buyer) (letGo func()), after func(b *buyer, g got, path string)) {
			whoPays(t, "small", func(t *testing.T, b *buyer) {
				b.hasNoted("nothing")
				b.itIs(aprilThe(2, 12, 0))
				p := b.ofStripe("PAY-AC7", b.goesOn(ada, "big"))
				link, path := p.left, thePlans+"?"+p.left[strings.Index(p.left, "?")+1:]
				if one.pays {
					b.paysOn(p)
					link, path = p.back, thePlan
				}
				b.goes(time.Minute)
				letGo := crowd(b)
				g := b.follows(ada, link)
				letGo()
				after(b, g, path)
			})
		}
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			var away got
			back(t, func(b *buyer) func() { return b.stripe.Breaks(all, stripetest.Away) }, func(_ *buyer, g got, _ string) { away = g })
			if away.code != http.StatusOK || !one.says(away) {
				t.Fatalf("with Stripe away it is answered %d, to %q: %s", away.code, away.to, away.words)
			}
			for how, crowd := range crowds {
				t.Run(how, func(t *testing.T) {
					t.Parallel()
					back(t, crowd, func(b *buyer, g got, path string) {
						if g.code != http.StatusOK || g.words != away.words {
							t.Errorf("PAY-R16 beyond it the page is answered %d, to %q: %q\nand with Stripe away: %q", g.code, g.to, g.words, away.words)
						}
						if !looksAgain.MatchString(g.body) {
							t.Errorf("PAY-R16 beyond it the page doesn't look again: %s", g.words)
						}
						b.goes(10 * time.Second)
						if g := b.opens(ada, path); !g.says(one.then) || looksAgain.MatchString(g.body) {
							t.Errorf("PAY-R16 ten seconds later the page is answered %d without %q, or waits on: %s", g.code, one.then, g.words)
						}
					})
				})
			}
		})
	}
}

// TestTheCardAndTheReceiptsAreNotHeldUpByThePages: each way to Stripe's page of the card leads there, and the
// receipts go to whoever pressed.
func TestTheCardAndTheReceiptsAreNotHeldUpByThePages(t *testing.T) { // PAY-AC24, PAY-AC28, PAY-R11, PAY-R16, phase 3 end P2
	t.Parallel()
	toCard := func(path func(b *buyer) string) func(b *buyer) {
		return func(b *buyer) {
			if g := b.posts(mia, path(b)); g.code != http.StatusSeeOther || !strings.HasPrefix(g.to, "https://card.example/p/") {
				b.t.Errorf("PAY-AC24 the press is answered %d, to %q, want to Stripe's page of the card", g.code, g.to)
			}
		}
	}
	paying := func(t *testing.T, do func(t *testing.T, b *buyer)) { whoPays(t, "small", do) }
	owing := func(t *testing.T, do func(t *testing.T, b *buyer)) {
		owingAt(t, stripetest.Refused, func(t *testing.T, b *buyer, _ string) { do(t, b) })
	}
	for what, one := range map[string]struct {
		who     func(t *testing.T, do func(t *testing.T, b *buyer))
		presses func(b *buyer)
	}{
		"the card, on the page of payment": {paying, toCard(func(*buyer) string { return theCard })},
		"the card, for a bigger plan":      {paying, toCard(func(b *buyer) string { return b.payFor("big") + "/card" })},
		"the card, for an extra":           {paying, toCard(func(b *buyer) string { return b.extraPage() + "/card" })},
		"the card, for what is missing":    {owing, toCard(func(*buyer) string { return toFix + "/card" })},
		"the receipts": {paying, func(b *buyer) {
			goTo := func() string { return b.stripe.Does("GET", "customers/"+b.standing(0).Customer)["email"].(string) }
			if was := goTo(); was == b.people[mia].Username {
				b.t.Fatalf("they go to %s before, so this tests nothing", was)
			}
			if g := b.posts(mia, receipts); g.code != http.StatusSeeOther || g.to != thePayments {
				b.t.Errorf("PAY-R11 the press is answered %d, to %q", g.code, g.to)
			}
			b.is("PAY-R11 the receipts go to", goTo(), b.people[mia].Username)
		}},
	} {
		for how, crowd := range crowds {
			t.Run(what+", "+how, func(t *testing.T) {
				t.Parallel()
				one.who(t, func(t *testing.T, b *buyer) {
					b.goes(time.Minute)
					letGo := crowd(b)
					b.inNoTime("the press", func() { one.presses(b) })
					letGo()
				})
			})
		}
	}
}

// TestTheFirstPaymentIsNotHeldUpByThePages: they had a plan before, whose invoices the pages show.
func TestTheFirstPaymentIsNotHeldUpByThePages(t *testing.T) { // PAY-AC7, PAY-R9, PAY-R16, phase 3 end P2
	t.Parallel()
	whoPays(t, "small", func(t *testing.T, b *buyer) {
		b.hasNoted("nothing")
		b.itIs(aprilThe(2, 12, 0))
		b.opens(ada, b.payFor("big"))
		b.usesUp()
		b.inNoTime("PAY-R9 the way to the payment page", func() {
			p := b.ofStripe("PAY-AC7", b.presses(ada, "big"))
			b.onlyOpen("PAY-AC7", p.id)
		})
	})
}

// TestTheNewsAndTheNightAreNotHeldUpByThePages, whatever those may ask yet.
func TestTheNewsAndTheNightAreNotHeldUpByThePages(t *testing.T) { // PAY-AC30, PAY-R14, PAY-R16, phase 3 end P2
	t.Parallel()
	for what, looks := range map[string]func(b *buyer){
		"the news":  func(b *buyer) { b.hears(b.r); b.r.LookAtStripe(b.t.Context()) },
		"the night": func(b *buyer) { b.unheard(); b.r.Round(b.t.Context()) },
	} {
		for how, crowd := range crowds {
			t.Run(what+", "+how, func(t *testing.T) {
				t.Parallel()
				whoPays(t, "small", func(t *testing.T, b *buyer) {
					b.goes(time.Minute)
					b.changesTo(b.standing(0).Subscription, "big")
					letGo := crowd(b)
					b.inNoTime("PAY-R14 "+what, func() { looks(b) })
					b.is("PAY-AC30 after "+what+" it has", b.gets(0), onBig)
					letGo()
				})
			})
		}
	}
}

// TestWhoUsesThePagesNormallyNeverMeetsTheLimit: two owners with two tabs each that look again every five
// seconds, one of them who clicks through the pages beside that, and ten tabs opened at one moment.
func TestWhoUsesThePagesNormallyNeverMeetsTheLimit(t *testing.T) { // PAY-R16, PAY-AC25, phase 3 end P2
	t.Parallel()
	whoPays(t, "small", func(t *testing.T, b *buyer) {
		b.startHasRoom()
		b.goes(time.Hour)
		pages := []string{thePayments, b.payFor("big"), b.payFor("start"), b.extraPage(), thePlans, thePlan}
		whole := map[string]string{}
		for _, path := range pages {
			g := b.opens(ada, path)
			if whole[path] = g.sumless(); g.code != http.StatusOK || strings.Contains(g.words, "right now") {
				t.Fatalf("%s is not whole at first: %d, to %q: %s", path, g.code, g.to, g.words)
			}
		}
		b.goes(time.Minute)
		opens := func(when, who, path string) {
			if g := b.opens(who, path); g.sumless() != whole[path] {
				t.Errorf("PAY-R16 %s %s is answered %d: %q, want %q", when, path, g.code, g.words, whole[path])
			}
		}
		for range 5 {
			for _, who := range []string{ada, mia} {
				opens("with ten tabs at one moment", who, thePayments)
			}
		}
		for n := range 60 {
			b.goes(5 * time.Second)
			for _, who := range []string{ada, mia} {
				opens("in a tab that looks again", who, thePayments)
				opens("in a tab that looks again", who, thePlan)
			}
			opens("beside four tabs", mia, pages[n%len(pages)])
		}
	})
}
