package main

import (
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/service"
)

// The page of the plans that are sold (T22 of phase 3, plan.choose.three). The driver is in
// hosted_counter_test.go, and how it looks is tested in e2e/pay.spec.ts.

// cardOf is the card of a plan on that page, by its name.
func (a answer) cardOf(t *testing.T, name string) answer {
	t.Helper()
	return a.marked(t, "data-plan", name)
}

// marked is the piece of a page that has this mark and begins with a name, up to the next one.
func (a answer) marked(t *testing.T, mark, name string) answer {
	t.Helper()
	for _, one := range strings.Split(a.body, mark+`="`)[1:] {
		found := plainly(piece(a, "that of "+name, "<div "+mark+`="`+one))
		if strings.HasPrefix(strings.TrimSpace(found.words), name) {
			found.path = a.path // so that its forms and links lead where those of the page do
			return found
		}
	}
	t.Fatalf("%s has nothing with %s that begins with %q: %.600s", a.path, mark, name, mainOf(a).words)
	return answer{}
}

// plansOn are the names of the cards, as they stand.
func (a answer) plansOn(names ...string) (all []string) {
	for _, one := range strings.Split(a.body, `data-plan="`)[1:] {
		_, words := readHTML(`<div data-plan="` + one)
		for _, name := range names {
			if strings.HasPrefix(strings.TrimSpace(plainly(answer{words: words}).words), name) {
				all = append(all, name)
			}
		}
	}
	return all
}

// TestThePlansOnSaleAreShownAsTheyAreInStripe: the name, the price and what each has, the one
// they have marked, and the extras under them. A change there is on the page with the next look.
func TestThePlansOnSaleAreShownAsTheyAreInStripe(t *testing.T) { // PAY-AC1, PAY-R1, plan.choose.three
	t.Parallel()
	c := aCounter(t, aMarchDay)
	ada := c.owner()
	own := plainly(ada.at("/plan"))
	own.saysAll(t, "PAY-AC1", "Acme zz-acme is on the Start plan.")
	mainOf(own).saysNone(t, "PAY-AC1", askUs)
	if to := own.link(t, "See plans"); to != ada.root+"/admin"+thePlans {
		t.Fatalf("PAY-AC1 the page of the plan leads to %q, want %s", to, thePlans)
	}
	a := plainly(ada.at(thePlans))
	a.saysAll(t, "plan.choose.three", "Choose a plan", "Change it at any time.", "Extras", "Added to any plan.")
	if got := a.plansOn("Start", "Small", "Big"); !slices.Equal(got, []string{"Start", "Small", "Big"}) {
		t.Errorf("PAY-AC1 the plans are %q, want them in the order that is set in Stripe", got)
	}
	a.cardOf(t, "Start").saysAll(t, "plan.choose.three", "your plan", "$0", "3 forms", "4 users", "70 submissions a month")
	a.cardOf(t, "Small").saysAll(t, "plan.choose.three", "$11.00", "a month", "13 forms", "12 users", "1,700 submissions a month")
	a.cardOf(t, "Big").saysAll(t, "plan.choose.three", "$33.00", "a month", "31 forms", "21 users", "7,100 submissions a month")
	if n := strings.Count(mainOf(a).words, "your plan"); n != 1 {
		t.Errorf("plan.choose.three %d plans are marked as theirs, want one", n)
	}
	mainOf(a).saysAll(t, "plan.choose.three", "Email", "430 emails for $7.00 a month")
	for _, short := range []string{"small", "big"} {
		card := a.cardOf(t, map[string]string{"small": "Small", "big": "Big"}[short])
		if to := card.link(t, "Upgrade"); to != ada.root+"/admin"+c.payFor(short) {
			t.Errorf("PAY-AC7 the button of %s leads to %q, want %s", short, to, c.payFor(short))
		}
	}

	c.inStripe("POST", "products/"+c.product["small"], "name", "Little", "metadata[forms]", "17")
	c.costs("small", 1250)
	c.inStripe("POST", "products/"+c.product["mail"], "active", "false")
	c.takesOver()
	a = plainly(ada.at(thePlans))
	a.cardOf(t, "Little").saysAll(t, "PAY-AC1 after a change in Stripe", "$12.50", "17 forms")
	mainOf(a).saysNone(t, "PAY-AC1 with no extra on sale", "$11.00", "Small", "Extras", "430 emails")
	c.opensPay(ada, "small").saysAll(t, "PAY-AC1 after a change in Stripe", "Little", "$12.50")
}

// TestHoweverManyPlansThereAre: with a name in another script that tries to be more than a name.
func TestHoweverManyPlansThereAre(t *testing.T) { // PAY-AC1, PAY-AC7
	t.Parallel()
	long := `<b>خطة</b> كبيرة جدا "x" ` + strings.Repeat("ab", 20)
	for _, many := range []int{1, 2, 5} {
		t.Run(fmt.Sprint(many), func(t *testing.T) {
			t.Parallel()
			c := aCounter(t, aMarchDay)
			if many == 1 {
				c.inStripe("POST", "products/"+c.product["small"], "active", "false")
			}
			if many < 3 {
				c.inStripe("POST", "products/"+c.product["big"], "active", "false")
			}
			names := []string{"Start", "Small", "Big"}[:min(many, 3)]
			if many == 5 {
				c.product["long"], _ = c.stripe.Sells(long, 5500, stripeSettings("formward=plan place=4 forms=40 users=30 submissions=9000 held_days=29 emails=0 agents=no"))
				c.product["last"], _ = c.stripe.Sells("Last", 99_999_999, stripeSettings("formward=plan place=5 forms=1000000 users=30 submissions=9000 held_days=29 emails=0 agents=yes"))
				names = append(names, long, "Last")
			}
			c.takesOver()
			ada := c.owner()
			a := plainly(ada.at(thePlans))
			if got := a.plansOn(names...); !slices.Equal(got, names) {
				t.Fatalf("PAY-AC1 the plans are %q, want %q", got, names)
			}
			if n := strings.Count(a.body, `data-plan="`); n != many {
				t.Errorf("PAY-AC1 there are %d cards, want %d", n, many)
			}
			if many == 5 {
				a.cardOf(t, long).saysAll(t, "PAY-AC1", "$55.00", "40 forms")
				a.cardOf(t, "Last").saysAll(t, "PAY-AC1", "$999,999.99", "1,000,000 forms")
				if strings.Contains(a.body, "<b>خطة") {
					t.Error("PAY-AC1 the page obeys the name of a plan")
				}
				// Whether it has agents is told as on the page of the plan.
				agents := regexp.MustCompile(`Agents: (not )?included`)
				if without, with := agents.FindString(a.cardOf(t, long).reads()), agents.FindString(a.cardOf(t, "Last").reads()); without != "Agents: not included" || with != "Agents: included" {
					t.Errorf("PAY-AC7 one plan has no agents and one has, and the page says %q and %q", without, with)
				}
				c.opensPay(ada, "long").saysAll(t, "PAY-AC7", long, "$55.00")
			}
		})
	}
}

// TestWhoHasAPlanThatIsNoLongerSoldKeepsIt: it is among theirs alone, and nobody pays for it anew.
func TestWhoHasAPlanThatIsNoLongerSoldKeepsIt(t *testing.T) { // PAY-AC4, PAY-R3
	t.Parallel()
	c := aCounter(t, aMarchDay)
	c.product["old"], _ = c.stripe.Sells("Old", 500, stripeSettings("formward=plan place=2 forms=8 users=7 submissions=600 held_days=9 emails=0 agents=no"))
	c.takesOver()
	c.must(c.main.PutOnPlan(c.acme, c.product["old"]))
	c.inStripe("POST", "products/"+c.product["old"], "active", "false")
	c.takesOver()
	ada, ben := c.owner(), c.as(c.ben, c.box)
	a := plainly(ada.at(thePlans))
	a.cardOf(t, "Old").saysAll(t, "PAY-AC4", "your plan", "8 forms", "7 users")
	if card := a.cardOf(t, "Old"); strings.Contains(card.body, `href="`+ada.root+"/admin"+thePlans+"/") {
		t.Errorf("PAY-AC4 one that isn't sold any more can be chosen: %s", card.words)
	}
	plainly(mainOf(ben.at(thePlans))).saysNone(t, "PAY-AC4", "Old")
	for who, v := range map[string]*visitor{"who has it": ada, "somebody else": ben} {
		asked := len(c.stripe.Asked())
		if b := v.get(v.root + "/admin" + c.payFor("old")); b.status == http.StatusOK && b.buttonOf(goOn) != nil {
			t.Errorf("PAY-AC4 %s can go on to pay for one that isn't sold any more", who)
		}
		b := v.post(v.root+"/admin"+c.payFor("old"), nil)
		if b.status >= 500 || strings.Contains(b.to, "pay.example") {
			t.Errorf("PAY-AC4 %s asks to pay for it, and is answered %d, to %q", who, b.status, b.to)
		}
		if n := len(c.stripe.Asked()) - asked; n != 0 {
			t.Errorf("PAY-AC4 for %s Stripe is asked %d times", who, n)
		}
	}
	c.is("PAY-AC4 Acme has", c.has(c.acme), "Old with 0 emails")
}

// TestWithoutStripeNobodyComesToThePlans: the addresses answer as one that never was, on the
// service and on an install, and no page has a word of them.
func TestWithoutStripeNobodyComesToThePlans(t *testing.T) { // PAY-AC5, PAY-R4
	t.Parallel()
	h := theService(t, withContact)
	h.isSoldWith(t, "Small (made up)")
	r, _ := testRouterWith(t, func(*serverDeps) {})
	for what, v := range map[string]*visitor{"the service": h.as(h.ada, h.acme), "an install": admin(t, r)} {
		for _, method := range []string{"GET", "POST"} {
			ask := func(path string) answer {
				if method == "POST" {
					return v.post(v.root+"/admin/plan"+path, nil)
				}
				return v.get(v.root + "/admin/plan" + path)
			}
			never := ask("/never")
			for _, path := range []string{"/choose", "/choose/prod_b", "/choose/prod_b/card", "/keep", "/extras", "/extras/prod_b", "/extras/prod_b/card", "/extras/prod_b/stop", "/extras/prod_b/keep"} {
				if a := ask(path); a.status != never.status || a.to != never.to || strings.ReplaceAll(a.body, path, "/never") != never.body || a.status == http.StatusOK {
					t.Errorf("PAY-AC5 without Stripe %s /admin/plan%s answers %d on %s, and one that never was %d", method, path, a.status, what, never.status)
				}
			}
		}
	}
	ada := h.as(h.ada, h.acme)
	plainly(mainOf(ada.at("/plan"))).asksUs(t, "PAY-R4", true)
	plainly(ada.at("/plan")).saysNone(t, "PAY-R4", "See plans", "Change plan", "Extras", "$")
	plainly(ada.at("/plan?paid=1")).saysNone(t, "PAY-R4", "being confirmed", "Nothing was paid")
}

// TestWhoeverRunsTheServiceSellsNothingYet: Stripe is set up, and its list was never taken over.
func TestWhoeverRunsTheServiceSellsNothingYet(t *testing.T) { // PAY-AC1, PAY-R16
	t.Parallel()
	s, _ := aStripe(t)
	h := theService(t, func(d *hostedDeps) { withContact(d); d.paidAt(t, s) })
	ada := h.as(h.ada, h.acme)
	a := ada.get(ada.root + "/admin" + thePlans)
	if a.status != http.StatusOK {
		t.Errorf("PAY-AC1 with nothing on sale the page of the plans answers %d", a.status)
	}
	a.saysNone(t, "PAY-AC1 with nothing on sale", "Upgrade", "$")
	var none service.Checkout
	if got, err := h.main.Checkout(h.acme); err != nil || got.Key != none.Key {
		t.Errorf("PAY-AC1 a payment page is noted: %+v, %v", got, err)
	}
}
