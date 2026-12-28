package main

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// The last words of the payment pages: without a card, where nothing can be chosen, and of a payment
// that is disputed (T31 of phase 3). The driver is in hosted_counter_test.go. Every sum is made up.

const (
	backToPlan        = "Back to the plan"
	mainOne, otherOne = "btn btn-primary", "btn btn-secondary"
)

// pressable is a button, or a link that looks like one.
type pressable struct{ says, look, to string }

// clusters are the rows of buttons in <main>, each as it stands.
func (a answer) clusters() (all [][]pressable) {
	for _, piece := range strings.Split(mainOf(a).body, `<div class="cluster"`)[1:] {
		piece, _, _ = strings.Cut(piece, "</div>")
		var row []pressable
		for _, one := range regexp.MustCompile(`(?s)<a\s.*?</a>|<button\b.*?</button>`).FindAllString(piece, -1) {
			els, says := readHTML(one)
			row = append(row, pressable{plainWords(says), els[0].attr("class"), els[0].attr("href")})
		}
		all = append(all, row)
	}
	return all
}

// TestWithoutACardAnotherOneIsTheWayOn: "Use another card" is the main button of a bigger plan and of
// an extra, and nothing is offered to pay. With a card again all is as before.
func TestWithoutACardAnotherOneIsTheWayOn(t *testing.T) { // T31 W3, PAY-AC13, PAY-AC16, PAY-AC24, design E8
	t.Parallel()
	for what, one := range map[string]struct {
		at    func(c *counter) string
		pay   string
		leads string // "Cancel"
	}{
		"a bigger plan": {func(c *counter) string { return c.payFor("big") }, upgradeFor, thePlans},
		"an extra":      {func(c *counter) string { return c.extraAt("mail") }, addFor, "/plan"},
	} {
		for when, removes := range map[string]func(c *counter, customer string){
			"it was heard":          func(c *counter, customer string) { c.stripe.Removes(customer); c.takesOver(); c.settled() },
			"Stripe still names it": func(c *counter, customer string) { c.stripe.Detaches(customer) },
		} {
			t.Run(what+", "+when, func(t *testing.T) {
				t.Parallel()
				c := aCounter(t, utc(time.March, 16, 22, 0))
				customer, _ := c.beginsToPay(stripetest.Good, "small")
				ada := c.owner()
				cancel := pressable{"Cancel", otherOne, ada.root + "/admin" + one.leads}
				before := plainly(ada.at(one.at(c)))
				pays := func(a answer, says string) {
					t.Helper()
					rows := a.clusters()
					if len(rows) != 1 || len(rows[0]) != 2 || !strings.HasPrefix(rows[0][0].says, one.pay) || rows[0][0].look != mainOne || rows[0][1] != cancel {
						t.Errorf("PAY-AC13 %s the buttons are %q, want %q and %q", says, rows, one.pay, "Cancel")
					}
					mainOf(a).saysNone(t, "PAY-AC13 "+says, noCardAny)
				}
				pays(before, "with a card")

				removes(c, customer)
				a := plainly(ada.at(one.at(c)))
				if when == "Stripe still names it" { // so nobody knows before the bank is asked
					for _, button := range buttonsOf(mainOf(a)) {
						if strings.HasPrefix(button, one.pay) {
							a = plainly(ada.lands(c.notToStripe("design E8", ada.press(a, button, nil))))
						}
					}
				}
				mainOf(a).saysAll(t, "design E8 without a card", noCardAny)
				if rows, want := a.clusters(), []pressable{{otherCard, mainOne, ""}, cancel}; len(rows) != 1 || !slices.Equal(rows[0], want) {
					t.Errorf("design E8 without a card the buttons are %q, want %q", rows, want)
				}

				to := ada.press(a, otherCard, nil)
				c.stripe.Picks(to.to, stripetest.Slow)
				pays(c.comes(ada, c.cardLeadsTo()), "with a card again")
			})
		}
	}
}

// TestWhereNothingCanBeChosenTheButtonLeadsBack, and says so: "Cancel" would be read there as
// cancelling the plan.
func TestWhereNothingCanBeChosenTheButtonLeadsBack(t *testing.T) { // T31 W4, PAY-R9, PAY-AC29, PAY-D14, design E22, E28
	t.Parallel()
	const bigger, smaller, extra = "big", "start", "mail"
	for what, one := range map[string]struct {
		there func(t *testing.T) *counter
		says  string
		pages []string
	}{
		"the plan is being put back": {func(t *testing.T) *counter {
			c, _, _ := aChangeGoesBack(t, func(c *counter) { c.stripe.Breaks("POST /v1/subscriptions/*", stripetest.Away) })
			return c
		}, "Your plan is being put back. Try again in a few minutes.", []string{bigger, smaller, extra}},
		"the former price is off sale": {func(t *testing.T) *counter {
			c, _, _ := aChangeGoesBack(t, func(c *counter) { c.inStripe("POST", "products/"+c.product["small"], "active", "false") })
			return c
		}, "You can change the plan again from April 1.", []string{bigger, smaller, extra}},
		"the month is just beginning": {func(t *testing.T) *counter {
			c := aPayer(t, theLastEvening(), "big")
			c.notes("small")
			c.itIs(theFirst(0, 10))
			return c
		}, justBeginning, []string{bigger, smaller, extra}},
		"a payment is missing": {func(t *testing.T) *counter {
			c, _ := aFailedOne(t, stripetest.Refused, "small")
			return c
		}, nothingElse, []string{extra}},
		"a dearer plan does not fit": {func(t *testing.T) *counter {
			c := aPayer(t, midMarch(), "small")
			c.alsoSells("odd", "Odd", 5500, "formward=plan place=4 forms=2 users=90 submissions=9900 held_days=29 emails=900 agents=yes")
			c.hasForms(c.owner(), 3)
			return c
		}, "This does not fit in the Odd plan yet.", []string{"odd"}},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			c := one.there(t)
			ada := c.owner()
			for _, short := range one.pages {
				at := c.payFor(short)
				if short == extra {
					at = c.extraAt(short)
				}
				a := plainly(ada.at(at))
				mainOf(a).saysAll(t, "PAY-R9 the page of "+short, one.says)
				if rows, want := a.clusters(), []pressable{{backToPlan, otherOne, ada.root + "/admin/plan"}}; len(rows) != 1 || !slices.Equal(rows[0], want) {
					t.Errorf("W4 on the page of %s the buttons are %q, want %q", short, rows, want)
				}
				mainOf(a).saysNone(t, "W4 the page of "+short, "Cancel")
			}
		})
	}
}

// TestAnInvoiceSaysThatItsPaymentIsDisputed while the bank decides, and nothing of it once it was won.
// A bank that only asks has taken nothing. The label looks like every other one.
func TestAnInvoiceSaysThatItsPaymentIsDisputed(t *testing.T) { // T31 W5, PAY-AC23, PAY-D10, design E32
	t.Parallel()
	type step struct{ says, state string } // what the bank says of it, and what stands there then
	for what, one := range map[string]struct {
		back  int // cents that were paid back before
		steps []step
	}{
		"never disputed":            {0, []step{{"", "paid"}}},
		"won":                       {0, []step{{"needs_response", "disputed"}, {"under_review", "disputed"}, {"won", "paid"}}},
		"lost":                      {0, []step{{"needs_response", "disputed"}, {"lost", "paid back"}}},
		"the bank asked first":      {0, []step{{"warning_needs_response", "paid"}, {"needs_response", "disputed"}}},
		"a part went back, and won": {300, []step{{"", "partly paid back"}, {"needs_response", "disputed"}, {"won", "partly paid back"}}},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			c, ada := aFailedOne(t, stripetest.Good, "small")
			if one.back > 0 {
				c.paysBack(c.lastInvoice(), one.back)
			}
			charge := c.inStripe("GET", "charges", "limit", "1")["data"].([]any)[0].(map[string]any)
			if charge["amount"] != 1100.0 {
				t.Fatalf("the last payment is of %v, want that of February", charge["amount"])
			}
			id, disputed := fmt.Sprint(charge["id"]), false
			for _, now := range one.steps {
				if now.says != "" && !disputed {
					c.stripe.Disputes(id)
					disputed = true
				}
				if now.says != "" {
					c.stripe.DecidesOf(id, now.says)
				}
				c.takesOver()
				c.settled()
				page := c.bill(ada)
				rows := page.invoiceRows()
				if len(rows) != 2 || rows[0].says != "February 1, 2027 $11.00 "+now.state || !strings.HasPrefix(rows[1].says, "January 22, 2027 ") || !strings.HasSuffix(rows[1].says, " paid") {
					t.Errorf("PAY-AC23 after the bank said %q the invoices are %q, want February %q and January paid", now.says, saidOf(rows), now.state)
				}
				if label := `<span class="tag nowrap">` + now.state + `</span>`; !strings.Contains(page.body, label) {
					t.Errorf("PAY-AC23 after the bank said %q there is no label %s", now.says, label)
				}
			}
		})
	}
}
