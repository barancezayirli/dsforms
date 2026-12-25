package hosted_test

import (
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// "Go on to payment" (T22 of phase 3): what has to be named before, which payment page it leads
// to, and what becomes of one that was open. The driver is in buyer_test.go.

// TestOnlyWhatWasNamedToThemCanBePaid: a press leads to Stripe where the page before it has named
// each price of it to that person, for that organization, with the day of the next payment. Where it
// hasn't, the page comes, and the next press goes on.
func TestOnlyWhatWasNamedToThemCanBePaid(t *testing.T) { // PAY-R9, PAY-AC7, design E26
	t.Parallel()
	inApril := func(b *buyer) { b.goes(time.Until(time.Date(2027, time.April, 1, 10, 0, 0, 0, time.UTC))) }
	for what, tt := range map[string]struct {
		before func(b *buyer)
		says   string
	}{
		"nothing was opened":              {func(*buyer) {}, ""},
		"another plan was":                {func(b *buyer) { b.opens(ada, b.payFor("small")) }, ""},
		"another owner did":               {func(b *buyer) { b.opens(mia, b.payFor("big")) }, ""},
		"of another organization of hers": {func(b *buyer) { b.asksAt(1, ada, "GET", b.payFor("big"), nil) }, ""},
		"the next payment is on another day": {func(b *buyer) {
			b.opens(ada, b.payFor("big"))
			inApril(b)
		}, "May 1, 2027"},
		"it was another price then": {func(b *buyer) {
			b.opens(ada, b.payFor("big"))
			b.changesPrice("big", 4400)()
			b.hears(b.r)
			b.r.catchesUp()
		}, "$44.00"},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			atTheTill(t, func(t *testing.T, b *buyer) {
				tt.before(b)
				g := b.presses(ada, "big", "mail")
				if g.code != http.StatusOK || !g.says("Upgrade to the Big plan") || !g.says(tt.says) || strings.Count(g.body, " checked") != 1 {
					t.Fatalf("PAY-R9 %s, and she is answered %d, to %q, want the page with %q and the extra ticked: %s", what, g.code, g.to, tt.says, g.words)
				}
				b.onlyOpen("before the sum was named", "")
				p := b.ofStripe("PAY-R9 with the sum named", b.presses(ada, "big", "mail"))
				b.onlyOpen("once it was", p.id)
			})
		})
	}
	t.Run("an extra that is not sold", func(t *testing.T) {
		t.Parallel()
		atTheTill(t, func(t *testing.T, b *buyer) {
			b.sells("seats", "Seats", 500, "formward=extra place=2 users=3")
			b.hears(b.r)
			b.r.catchesUp()
			b.opens(ada, b.payFor("small"))
			b.isWithdrawn("mail")
			g := b.presses(ada, "small", "mail", "seats")
			if g.code != http.StatusOK || !g.says("An extra that you ticked is not sold any more.") || strings.Count(g.body, " checked") != 1 || g.says("430") {
				t.Fatalf("PAY-AC4 an extra was withdrawn, and she is answered %d: %s", g.code, g.words)
			}
			b.onlyOpen("before she knows of it", "")
			p := b.ofStripe("PAY-AC4 without it", b.presses(ada, "small", "seats"))
			if want := b.pageOf(p.id).cents; want == 0 || b.way().Page != p.id || len(b.way().Extras) != 1 {
				t.Errorf("PAY-AC4 kept is %+v, and the page is for %d", b.way(), want)
			}
		})
	})
}

// TestThePaymentPageAsksForTheSumThatWasJustNamed, however old the page is that is open for the
// same choice. One that asks for more is ended, and so is one that is an hour old.
func TestThePaymentPageAsksForTheSumThatWasJustNamed(t *testing.T) { // PAY-R9, PAY-AC7, PAY-AC15, finding J1 of T22
	t.Parallel()
	for later, same := range map[time.Duration]bool{20 * time.Second: true, 50 * time.Minute: false, 61 * time.Minute: false, 23 * time.Hour: false} {
		t.Run(later.String(), func(t *testing.T) {
			t.Parallel()
			atTheTill(t, func(t *testing.T, b *buyer) {
				first := b.ofStripe("PAY-AC15", b.goesOn(ada, "big"))
				b.goes(later)
				named := b.today(b.opens(mia, b.payFor("big")))
				if same != (named == first.cents) {
					t.Fatalf("this tests nothing: %d is named, and the page that is open asks for %d", named, first.cents)
				}
				second := b.ofStripe("PAY-AC15 "+later.String()+" later", b.presses(mia, "big"))
				if second.cents != named {
					t.Errorf("PAY-R9 our page names %d cents, and the payment page asks for %d", named, second.cents)
				}
				if (second.id == first.id) != same {
					t.Errorf("PAY-AC15 %v later the page is %s, and before it was %s", later, second.id, first.id)
				}
				b.onlyOpen("after both", second.id)
			})
		})
	}
}

// TestWhatBecomesOfTheEarlierPage where something else is chosen: it can't be paid any more once
// there is another, whatever is known of it here. Where Stripe can't say so, no other is opened.
func TestWhatBecomesOfTheEarlierPage(t *testing.T) { // PAY-AC15, PAY-AC10, design E5, E29
	t.Parallel()
	const asksForOne = "POST /v1/checkout/sessions"
	opened := func(b *buyer) string { return b.ofStripe("the first choice", b.goesOn(ada, "small")).id }
	refused := func(how stripetest.Trouble) func(b *buyer) string {
		return func(b *buyer) string {
			mended := b.stripe.Breaks(asksForOne, how)
			g := b.goesOn(ada, "small")
			mended()
			if g.code != http.StatusOK || !g.says(noPageNow) || !g.says(nothingWasPaid) {
				b.t.Fatalf("PAY-AC10 Stripe opens no page, and she is answered %d: %s", g.code, g.words)
			}
			return strings.Join(b.canBePaid(), ", ")
		}
	}
	for what, tt := range map[string]struct {
		first  func(b *buyer) (id string)
		before func(b *buyer, id string) (after func())
		then   string // "another", "none", "paid"
	}{
		"it is open":                      {first: opened, then: "another"},
		"it was opened, and nobody knows": {first: refused(stripetest.Lost), then: "another"},
		"it was never made":               {first: refused(stripetest.Away), then: "another"},
		"Stripe would make none any more": {first: refused(stripetest.Away), then: "another", before: func(b *buyer, _ string) func() { b.isWithdrawn("mail"); b.isWithdrawnQuietly("small"); return nil }},
		"it has ended by itself":          {first: opened, then: "another", before: func(b *buyer, id string) func() { b.stripe.Does("POST", "checkout/sessions/"+id+"/expire"); return nil }},
		"Stripe doesn't know it":          {first: opened, then: "another", before: func(b *buyer, id string) func() { b.stripe.Forgets(id); return nil }},
		"it was paid":                     {first: opened, then: "paid", before: func(b *buyer, id string) func() { b.paysOn(b.pageOf(id)); return nil }},
		"Stripe can't end it": {first: opened, then: "none", before: func(b *buyer, id string) func() {
			return b.stripe.Breaks("* /v1/checkout/sessions/"+id+"*", stripetest.Fails)
		}},
		"Stripe can't end it, or say more": {first: opened, then: "none", before: func(b *buyer, id string) func() { return b.stripe.Breaks("* *", stripetest.Away) }},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			atTheTill(t, func(t *testing.T, b *buyer) {
				first := tt.first(b)
				b.opens(mia, b.payFor("big"))
				after := func() {}
				if tt.before != nil {
					if mends := tt.before(b, first); mends != nil {
						after = mends
					}
				}
				g := b.presses(mia, "big")
				after()
				switch tt.then {
				case "another":
					b.onlyOpen("after another choice", b.ofStripe("PAY-AC15 the other choice", g).id)
				case "paid":
					if g.code != http.StatusSeeOther || !strings.HasPrefix(g.to, thePlan+"?") {
						t.Errorf("PAY-AC15 the first was paid, and she is answered %d, to %q, want to the plan", g.code, g.to)
					}
					b.onlyOpen("beside one that was paid", "")
				case "none":
					if g.code != http.StatusOK || !g.says(noPageNow) || g.says(nothingWasPaid) {
						t.Errorf("PAY-AC10 the first may have been paid, and she is answered %d: %s", g.code, g.words)
					}
					b.onlyOpen("while the first can't be ended", first)
					b.onlyOpen("once Stripe answers again", b.ofStripe("PAY-AC10 tried again", b.presses(mia, "big")).id)
				}
			})
		})
	}
}

// isWithdrawnQuietly is a plan that nobody here has heard of that it isn't sold any more.
func (b *buyer) isWithdrawnQuietly(short string) {
	b.t.Helper()
	b.changes(short, "active", "false")
	b.unheard()
}

// TestStripeKnowsBetterWhatIsSold: it refuses a page for what was changed there a moment ago. Then
// what is sold is read again, and the page comes with what holds now, or it says that it can't be
// paid for.
func TestStripeKnowsBetterWhatIsSold(t *testing.T) { // PAY-R9, PAY-AC4, PAY-AC10, PAY-AC15, design E7
	t.Parallel()
	for what, tt := range map[string]struct {
		changes func(b *buyer)
		code    int
		to      string
		says    []string
	}{
		"another price": {func(b *buyer) { b.changesPrice("small", 1950)(); b.unheard() }, http.StatusOK, "", []string{"Upgrade to the Small plan", "$19.50, tax included", "Go on to payment"}},
		"another price of an extra": {func(b *buyer) { b.changesPrice("mail", 950)(); b.unheard() }, http.StatusOK, "",
			[]string{"Upgrade to the Small plan", "$9.50 a month", "Go on to payment"}},
		"not sold any more": {func(b *buyer) { b.isWithdrawnQuietly("small") }, http.StatusSeeOther, thePlans, nil},
		"something is wrong there": {func(b *buyer) {
			b.changesPrice("small", 1950)()
			b.sets("big", "forms=many")
			b.unheard()
		}, http.StatusOK, "", []string{noPageNow, nothingWasPaid, "Try again"}},
		"it can't be read": {func(b *buyer) {
			b.changesPrice("small", 1950)()
			b.unheard()
			b.stripe.Breaks("GET /v1/products*", stripetest.Fails)
		}, http.StatusOK, "", []string{noPageNow, nothingWasPaid, "Try again"}},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			atTheTill(t, func(t *testing.T, b *buyer) {
				b.opens(ada, b.payFor("small"))
				tt.changes(b)
				g := b.presses(ada, "small", "mail")
				if g.code != tt.code || g.to != tt.to {
					t.Errorf("PAY-R9 %s, and she is answered %d, to %q, want %d, to %q", what, g.code, g.to, tt.code, tt.to)
				}
				for _, one := range tt.says {
					if !g.says(one) {
						t.Errorf("PAY-R9 %s, and the page doesn't say %q: %s", what, one, g.words)
					}
				}
				b.onlyOpen("for what is sold otherwise", "")
			})
		})
	}
}

// TestTwoPressesWhileStripeHangs: each is answered within ten seconds, and neither is told that
// nothing was paid while the other may be on a page. Another organization waits for nothing.
func TestTwoPressesWhileStripeHangs(t *testing.T) { // PAY-AC10, PAY-AC15, design E7
	t.Parallel()
	atTheTill(t, func(t *testing.T, b *buyer) {
		for _, who := range []string{ada, mia} {
			b.opens(who, b.payFor("small"))
		}
		b.stripe.Breaks("POST /v1/c*", stripetest.Never)
		began := time.Now()
		var both sync.WaitGroup
		for _, who := range []string{ada, mia} {
			both.Go(func() {
				if g := b.presses(who, "small"); g.code != http.StatusOK || !g.says(noPageNow) {
					t.Errorf("PAY-AC10 Stripe hangs, and %s is answered %d: %s", who, g.code, g.words)
				}
				if took := time.Since(began); took > 10*time.Second+100*time.Millisecond {
					t.Errorf("design E7 %s waits for %v", who, took)
				}
			})
		}
		both.Go(func() {
			if g := b.asksAt(1, ada, "GET", thePlans, nil); g.code != http.StatusOK || time.Since(began) > time.Second {
				t.Errorf("design E7 the plans of another organization are answered %d after %v", g.code, time.Since(began))
			}
		})
		both.Wait()
		b.onlyOpen("while Stripe hangs", "")
	})
}

// TestWhateverIsRefusedThereIsOnePaymentPage: with each question to the main database refused as
// somebody goes on to pay, she is led to the one page that can be paid, or reads that there is
// none now. Pressed again, it leads there.
func TestWhateverIsRefusedThereIsOnePaymentPage(t *testing.T) { // PAY-AC15, PAY-AC10, design E5, E15, E29
	t.Parallel()
	for what, first := range map[string]string{"the first choice": "", "after another choice": "small"} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			atTheTill(t, func(t *testing.T, b *buyer) {
				db := b.r.base.DB()
				kept := dbfail.Keep(t, db)
				q := dbfail.Watch(t, db)
				begins := func() {
					kept.Back()
					for _, id := range b.canBePaid() {
						b.stripe.Does("POST", "checkout/sessions/"+id+"/expire")
					}
					if first != "" {
						b.ofStripe("the choice before", b.goesOn(mia, first))
					}
					b.opens(ada, b.payFor("big"))
				}
				q.Unwatched(begins)
				var g got
				q.EachAloneOf(t, 0, 1, func() { g = b.presses(ada, "big") }, func(refused string) {
					q.Unwatched(func() {
						open := b.canBePaid()
						if len(open) > 1 {
							t.Errorf("PAY-AC15 %s %d payment pages can be paid", refused, len(open))
						}
						switch {
						case g.code == http.StatusSeeOther:
							if p := b.ofStripe("PAY-AC15 "+refused, g); fmt.Sprint(open) != fmt.Sprint([]string{p.id}) {
								t.Errorf("PAY-AC15 %s she is led to %s, and these can be paid: %q", refused, p.id, open)
							}
						case g.code >= 500, g.code == http.StatusOK && g.says(noPageNow):
						default:
							t.Errorf("PAY-AC10 %s she is answered %d: %s", refused, g.code, g.words)
						}
						p := b.ofStripe("PAY-AC15 pressed again, after it went on "+refused, b.presses(ada, "big"))
						b.onlyOpen("pressed again, after it went on "+refused, p.id)
						b.is("PAY-AC15 kept is the page", b.way().Page, p.id)
						begins()
					})
				})
			})
		})
	}
}
