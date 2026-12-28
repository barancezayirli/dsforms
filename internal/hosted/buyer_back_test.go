package hosted_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/hosted"
	"github.com/barancezayirli/formward/internal/orgs"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// Back from the payment page (T22 of phase 3): what the page of the plan says, and to whom. The
// driver is in buyer_test.go.

const (
	inSmall     = "zz-name 0 is on the Small plan now."
	twoCameIn   = "Your 2 waiting messages are in the inbox."
	smallAndAll = "Small with 40 emails"
)

// twoWait puts two messages of organization 0 among those that wait.
func (b *buyer) twoWait() {
	b.t.Helper()
	b.comes(0, 0, b.now(), "m1", "m2")
	b.is("before it is paid there is", b.where(0), "m1 waits, m2 waits")
}

// TestWhatWasPaidIsSaidOnce, with what came in by it, to whoever comes back. The address that
// Stripe leads to is left, so that loading the page again says nothing anew.
func TestWhatWasPaidIsSaidOnce(t *testing.T) { // PAY-AC7, PAY-R7, plan.choose.done
	t.Parallel()
	atTheTill(t, func(t *testing.T, b *buyer) {
		b.twoWait()
		p := b.ofStripe("PAY-AC7", b.goesOn(ada, "small"))
		b.paysOn(p)
		if g := b.follows(ada, p.back); g.code != http.StatusSeeOther || g.to != thePlan {
			t.Errorf("PAY-AC7 back from there she is answered %d, to %q, want to the plain page of the plan", g.code, g.to)
		}
		b.is("PAY-R7 by then there is", b.where(0), "m1 in, m2 in")
		if g := b.opens(ada, thePlan); !g.says(inSmall+" "+twoCameIn) || !g.says("Next payment on April 1, 2027.") || g.says(beingConfirmed) {
			t.Errorf("plan.choose.done the page reads %s", g.words)
		}
		for _, who := range []string{ada, mia, omar} {
			if g := b.opens(who, thePlan); g.says("plan now") || g.says("in the inbox.") || g.says(beingConfirmed) {
				t.Errorf("PAY-AC7 the next time %s reads %s", who, g.words)
			}
		}
		b.is("PAY-AC7 it has", b.gets(0), smallAndAll)
	})
}

// TestWhatWasPaidIsThereWhateverIsRefused: with each question to the main database refused as
// somebody comes back, the next look at the page has the plan and what waited, paid once, and
// nobody reads on that it is being confirmed.
func TestWhatWasPaidIsThereWhateverIsRefused(t *testing.T) { // PAY-R7, PAY-AC8, E15
	t.Parallel()
	const parts = 2
	for part := range parts {
		t.Run([]string{"one half", "the other"}[part], func(t *testing.T) {
			t.Parallel()
			// A page that says that it is being confirmed has Stripe asked beside it. Stripe takes a moment, and
			// so that comes after the page, which is of the plan as it was: or it would be a matter of chance
			// what the page asks, and how much.
			moment := func(is hosted.Till) hosted.Till { return slowly{is, time.Millisecond} }
			atTheTillOf(t, moment, func(t *testing.T, b *buyer) {
				b.twoWait()
				p := b.ofStripe("PAY-R7", b.goesOn(ada, "small"))
				b.paysOn(p)
				var ofIts *dbfail.Kept
				b.must(b.r.orgs.Use(context.Background(), b.ids[0], func(o *orgs.Org) error { ofIts = dbfail.Keep(t, o.Store.DB()); return nil }))
				db := b.r.base.DB()
				kept := dbfail.Keep(t, db)
				q := dbfail.Watch(t, db)
				var g got
				q.EachAloneOf(t, part, parts, func() { g = b.follows(ada, p.back) }, func(refused string) {
					q.Unwatched(func() {
						switch {
						case g.code == http.StatusSeeOther && g.to == thePlan, g.code >= 500:
						case g.code == http.StatusOK && (g.says(beingConfirmed) || g.says("on the Small plan")):
						default:
							t.Errorf("PAY-AC8 paid, and %s she is answered %d, to %q: %s", refused, g.code, g.to, g.words)
						}
						b.goes(10 * time.Second) // for what goes on beside it
						if g.code >= 500 {       // then she loads the page again
							b.follows(ada, p.back)
						}
						b.opens(ada, thePlan)
						if after := b.opens(ada, thePlan); after.code != http.StatusOK || !after.says("is on the Small plan.") || after.says(beingConfirmed) {
							t.Errorf("PAY-AC8 after it went on %s the page is answered %d: %s", refused, after.code, after.words)
						}
						b.is("PAY-R7 after it went on "+refused+" it has", b.gets(0), smallAndAll)
						b.is("PAY-R7 after it went on "+refused+" there is", b.where(0), "m1 in, m2 in")
						b.is("PAY-AC15 paid is", b.money(b.standing(0).Customer), "1 taken, 0 back")
						kept.Back()
						ofIts.Back()
						clear(b.jars[ada])
					})
				})
			})
		})
	}
}

// TestAnAdminHearsNothingOfAPayment, and Stripe isn't asked for one: by the address that a payment
// page leads back to it is said who can change the plan, and no more.
func TestAnAdminHearsNothingOfAPayment(t *testing.T) { // PAY-AC11, PAY-R5, plan.usage.admin
	t.Parallel()
	atTheTill(t, func(t *testing.T, b *buyer) {
		p := b.ofStripe("PAY-AC11", b.goesOn(ada, "small"))
		b.paysOn(p)
		b.unheard()
		asked := b.askedOfStripe()
		g := b.follows(omar, p.back)
		if g.code != http.StatusOK || !g.says("can change the plan.") || g.says(beingConfirmed) || g.says("plan now") || strings.Contains(g.body, thePlans) {
			t.Errorf("PAY-AC11 an admin is answered %d: %s", g.code, g.words)
		}
		b.goes(time.Minute)
		if n := b.askedOfStripe() - asked; n != 0 {
			t.Errorf("PAY-AC11 for an admin Stripe is asked %d times", n)
		}
	})
}

// TestStripeSaysNothingWhenSomebodyIsBack: the page says that the payment is being confirmed, and
// that nobody has to wait there. Once Stripe answers, the plan is there with no page open.
func TestStripeSaysNothingWhenSomebodyIsBack(t *testing.T) { // PAY-AC8, PAY-AC10, design E2, E7, plan.pay.waits
	t.Parallel()
	for what, isPaid := range map[string]bool{"it was paid": true, "it was not": false} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			atTheTill(t, func(t *testing.T, b *buyer) {
				p := b.ofStripe("PAY-AC8", b.goesOn(ada, "small"))
				if isPaid {
					b.paysOn(p)
				}
				b.unheard()
				mended := b.stripe.Breaks("* *", stripetest.Away)
				if g := b.follows(ada, p.back); g.code != http.StatusOK || !g.says(beingConfirmed) || !g.says("you can leave this page") || g.says(nothingWasPaid) || g.says("Small plan") {
					t.Errorf("plan.pay.waits Stripe is away, and she is answered %d: %s", g.code, g.words)
				}
				b.is("PAY-AC10 while Stripe is away it has", b.gets(0), onStart)
				mended()
				b.goes(30 * time.Second)
				want := map[bool]string{true: onSmall, false: onStart}[isPaid]
				b.is("PAY-AC8 half a minute later, with no page open, it has", b.gets(0), want)
				b.goes(25 * time.Hour) // the page has had its time
				b.r.LookAtStripe(context.Background())
				b.goes(time.Second)
				b.opens(ada, thePlan)
				for _, who := range []string{ada, mia} {
					if g := b.opens(who, thePlan); g.code != http.StatusOK || g.says(beingConfirmed) {
						t.Errorf("PAY-AC8 a day later %s is answered %d: %s", who, g.code, g.words)
					}
				}
				b.is("PAY-AC8 a day later it has", b.gets(0), want)
				b.onlyOpen("a day later", "")
			})
		})
	}
}

// TestWhatIsSaidToWhoeverLeft goes by Stripe's word alone.
func TestWhatIsSaidToWhoeverLeft(t *testing.T) { // PAY-AC9, PAY-AC10, plan.pay.nothing
	t.Parallel()
	for what, tt := range map[string]struct {
		before func(b *buyer, p atStripe)
		says   bool
	}{
		"nothing was paid":           {func(*buyer, atStripe) {}, true},
		"it was paid in another tab": {func(b *buyer, p atStripe) { b.paysOn(p) }, false},
		"paid, and it is known": {func(b *buyer, p atStripe) {
			b.paysOn(p)
			b.hears(b.r)
			b.r.LookAtStripe(context.Background())
			b.goes(time.Second)
		}, false},
		"Stripe is away":                           {func(b *buyer, _ atStripe) { b.stripe.Breaks("* *", stripetest.Fails) }, false},
		"Stripe doesn't have that page any more":   {func(b *buyer, p atStripe) { b.stripe.Forgets(p.id) }, true},
		"paid, and what began there can't be read": {func(b *buyer, p atStripe) { b.paysOn(p); b.stripe.Breaks("* /v1/subscriptions*", stripetest.Fails) }, false},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			atTheTill(t, func(t *testing.T, b *buyer) {
				p := b.ofStripe("PAY-AC9", b.goesOn(ada, "small"))
				tt.before(b, p)
				g := b.follows(ada, p.left)
				if g.code == http.StatusSeeOther { // to the plan
					g = b.opens(ada, g.to)
				}
				if g.code == http.StatusSeeOther {
					g = b.opens(ada, g.to)
				}
				if is := g.says(nothingWasPaid); g.code != http.StatusOK || is != tt.says {
					t.Errorf("PAY-AC9 %s, and she is answered %d, and reads that nothing was: %v: %s", what, g.code, is, g.words)
				}
			})
		})
	}
	// Whoever never went there, by an address that somebody made up.
	t.Run("no page was ever open", func(t *testing.T) {
		t.Parallel()
		atTheTill(t, func(t *testing.T, b *buyer) {
			asked := b.askedOfStripe()
			for _, path := range []string{thePlans + "?left=0123456789abcdef", thePlan + "?paid=1"} {
				if g := b.opens(ada, path); g.code != http.StatusOK || g.says(nothingWasPaid) || g.says(beingConfirmed) {
					t.Errorf("PAY-AC9 with no payment page %s is answered %d: %s", path, g.code, g.words)
				}
			}
			if n := b.askedOfStripe() - asked; n != 0 {
				t.Errorf("PAY-R7 with no payment page Stripe is asked %d times", n)
			}
		})
	})
}
