package hosted_test

import (
	"context"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// The page of an extra, and stopping and keeping it (T25 of phase 3), with the shop of
// buyer_test.go. What the sums are and what else holds at once is asked by hosted_extras*_test.go.

func (b *buyer) extraPage() string { return "/plan/extras/" + b.product["mail"] }

var offered = regexp.MustCompile(`name="offer" value="([^"]+)"`)

// adds opens the page of the extra and presses its button.
func (b *buyer) adds() got {
	b.t.Helper()
	g := b.opens(ada, b.extraPage())
	m := offered.FindStringSubmatch(g.body)
	if m == nil {
		b.t.Fatalf("the page of the extra has no offer: %d %q %s", g.code, g.to, g.words)
	}
	return b.asksAt(0, ada, "POST", b.extraPage(), url.Values{"offer": {m[1]}})
}

func (b *buyer) presses1(path string, form url.Values) got {
	b.t.Helper()
	return b.asksAt(0, ada, "POST", path, form)
}

func (b *buyer) paidFor(short string) {
	b.t.Helper()
	p := b.ofStripe("buying "+short, b.goesOn(ada, short))
	b.paysOn(p)
	b.follows(ada, p.back)
	b.follows(ada, p.back)
}

func (b *buyer) says1(what string, g got, words ...string) {
	b.t.Helper()
	for _, w := range words {
		if !g.says(w) {
			b.t.Errorf("%s it does not say %q: %d %q %.600s", what, w, g.code, g.to, g.words)
		}
	}
}

func TestAnExtraOnTheFirstPlanIsPaidOnThePaymentPage(t *testing.T) { // PAY-AC16, PAY-D6
	t.Parallel()
	atTheTill(t, func(t *testing.T, b *buyer) {
		b.says1("the page", b.opens(ada, b.extraPage()), "Add email", "Go on to payment")
		away := b.stripe.Breaks("* *", stripetest.Away)
		b.says1("Stripe away", b.presses1(b.extraPage(), nil), "Try again")
		away()
		p := b.ofStripe("an extra alone", b.presses1(b.extraPage(), nil))
		b.paysOn(p)
		b.follows(ada, p.back)
		b.says1("back", b.follows(ada, p.back), "Email is on.")
		if g := b.opens(ada, b.extraPage()); g.code != http.StatusSeeOther || g.to != thePlan {
			t.Errorf("the page of an extra that is on is answered %d, to %q", g.code, g.to)
		}
		if g := b.opens(ada, "/plan/extras/prod_never"); g.to != thePlan {
			t.Errorf("an extra that is none leads to %q", g.to)
		}
		b.says1("the plan", b.opens(ada, thePlan), "Extras", "Stop")
		b.says1("the plans", b.opens(ada, thePlans), "Extras", "Stop")

		stop, keep := b.extraPage()+"/stop", b.extraPage()+"/keep"
		b.says1("the question", b.presses1(stop, url.Values{"ask": {"first"}}), "Stop email?", "no emails go out")
		if g := b.presses1(stop, nil); g.to != thePlan {
			t.Errorf("stop is answered %d, to %q", g.code, g.to)
		}
		b.says1("stopped", b.opens(ada, thePlan), "until March 31", "Keep it")
		b.says1("its page", b.opens(ada, b.extraPage()), "works until March 31", "Keep it")
		if g := b.presses1(stop, url.Values{"ask": {"first"}}); g.to != thePlan {
			t.Errorf("to ask about a stop that is noted is answered to %q", g.to)
		}
		b.presses1(keep, nil)
		b.says1("kept", b.opens(ada, thePlan), "Stop")
		b.presses1(stop, nil)
		b.presses1(b.extraPage(), nil) // to add one that ends is to keep it
		if g := b.opens(ada, thePlan); g.says("until March 31") {
			t.Errorf("added again, it still ends: %s", g.words)
		}
	})
}

func TestAnExtraBesideAPlanIsPaidAtOnce(t *testing.T) { // PAY-AC16, PAY-R9, design E8, E33
	t.Parallel()
	atTheTill(t, func(t *testing.T, b *buyer) {
		b.paidFor("small")
		g := b.opens(ada, b.extraPage())
		b.says1("the page", g, "Add and pay $", "Visa ending in 4242", "in all")
		b.says1("a page that is out of date", b.presses1(b.extraPage(), url.Values{"offer": {"zz"}}), "Add and pay $")

		away := b.stripe.Breaks("* *", stripetest.Away)
		b.says1("Stripe away", b.opens(ada, b.extraPage()), "right now")
		away()

		if card := b.presses1(b.extraPage()+"/card", nil); card.code != http.StatusSeeOther {
			t.Errorf("another card is answered %d", card.code)
		}
		if card := b.presses1("/plan/extras/prod_never/card", nil); card.to != thePlan {
			t.Errorf("the card of no extra leads to %q", card.to)
		}
		b.paysWith(b.standing(0).Customer, stripetest.Refused)
		b.says1("the bank says no", b.adds(), "The bank said no", "Use another card")
		b.paysWith(b.standing(0).Customer, stripetest.Asks)
		confirm := b.adds()
		if confirm.code != http.StatusSeeOther {
			t.Fatalf("the bank wants it confirmed, and it is answered %d: %s", confirm.code, confirm.words)
		}
		b.says1("waiting for the bank", b.opens(ada, b.extraPage()), "Confirm the payment")
		b.says1("the plan says so", b.opens(ada, thePlan), "Confirm the payment")
		if again := b.presses1(b.extraPage(), nil); again.to != confirm.to {
			t.Errorf("pressed again it leads to %q, want %q", again.to, confirm.to)
		}
		b.goes(24 * time.Hour)
		b.r.LookAtStripe(context.Background())
		b.paysWith(b.standing(0).Customer, stripetest.Good)
		if g := b.adds(); g.to != thePlan {
			t.Errorf("paid, and it is answered %d, to %q: %s", g.code, g.to, g.words)
		}
		b.says1("paid", b.opens(ada, thePlan), "Email is on.")
	})
}

func TestNothingIsAddedToAPlanThatEnds(t *testing.T) { // design E30
	t.Parallel()
	atTheTill(t, func(t *testing.T, b *buyer) {
		b.paidFor("small")
		b.cancels(b.standing(0).Subscription)
		b.r.LookAtStripe(context.Background())
		g := b.opens(ada, b.extraPage())
		b.says1("a plan that ends", g, "Your plan ends on March 31.", "Keep my plan")
		if rows := b.opens(ada, thePlan); strings.Contains(rows.body, `href="`+"/o/"+b.ids[0]+"/admin"+b.extraPage()+`"`) {
			t.Error("a plan that ends offers to add")
		}
	})
}
