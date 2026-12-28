package main

import (
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// The buttons of a payment that is missing, while Stripe takes long (T27 of phase 3, I6), and every
// page of a change while one that went back is put back. The pages that only read are in
// hosted_look_late_test.go. What is expected comes from planning/specs/payments.md (PAY-R5, PAY-R11,
// PAY-AC11, PAY-AC29), and the design's §3, E11, E18 and E28.

// TestAButtonThatWaitedForStripeAsksAnewWhoIsThere: whoever is taken out, or is no owner any more,
// while the last answer of Stripe is awaited is answered as on their next press. They aren't told
// that it was paid, nor led to a page at Stripe.
func TestAButtonThatWaitedForStripeAsksAnewWhoIsThere(t *testing.T) { // PAY-AC11, PAY-R5, PAY-R11, design §3, E11, E18, T27 I6
	t.Parallel()
	unpaid := func(at string, then stripetest.Card) latePage {
		return latePage{paid: []string{"small"}, opens: func(c *counter, v *visitor) string {
			c.aMonthIsUnpaid()
			c.picksUnseen(then)
			return v.root + "/admin" + at
		}}
	}
	becomes := func(is roles.Role) func(c *counter) error {
		return func(c *counter) error { c.becomes(c.mia, c.acme, is); return nil }
	}
	for what, one := range map[string]struct {
		latePage
		leads string
	}{
		"the same card, and it pays":        {unpaid(fixAt, stripetest.Good), billingAt},
		"the same card, and it is refused":  {unpaid(fixAt, stripetest.Refused), fixAt},
		"the same card, and the bank asks":  {unpaid(fixAt, stripetest.Asks), "https://"},
		"to Stripe's page for another card": {unpaid(otherCardAt, stripetest.Refused), "https://card.example/"},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			_, s, mia, path := one.slow(t)
			s.begins(0, false)
			a := mia.post(path, url.Values{})
			last := s.ends()
			if last == 0 || a.status != http.StatusSeeOther || !strings.Contains(a.to, one.leads) {
				t.Fatalf("PAY-AC11 nothing happens meanwhile: Stripe is asked %d times, and it is answered %d, to %q, want to %q: %.300s", last, a.status, a.to, one.leads, mainOf(a).words)
			}
			for happens, do := range map[string]func(c *counter) error{
				"she is taken out":           func(c *counter) error { return c.main.RemoveMember(c.acme, c.mia.ID, c.ada.ID) },
				"she is made a plain member": becomes(roles.Member),
				"she is made an admin":       becomes(roles.Admin),
			} {
				for ends, away := range map[string]bool{"Stripe answers": false, "Stripe has no answer": true} {
					t.Run(happens+", and "+ends, func(t *testing.T) {
						t.Parallel()
						c, s, mia, path := one.slow(t)
						s.begins(last, away)
						answers := make(chan answer, 1)
						go func() { answers <- mia.post(path, url.Values{}) }()
						support.Comes(t, "the last question to Stripe", func() (any, bool) {
							return len(answers), len(s.asked) > 0 || len(answers) > 0
						})
						if len(answers) > 0 {
							t.Fatalf("it is answered before question %d to Stripe, so this tests nothing", last)
						}
						c.must(do(c))
						close(s.free)
						a := support.Within(t, support.Hangs, answers, "the answer to the press")
						next := mia.post(path, url.Values{})
						if a.status != next.status || a.to != next.to || mainOf(a).words != mainOf(next).words {
							t.Errorf("PAY-AC11 it is answered %d, to %q: %.300s\nand the next one %d, to %q: %.300s", a.status, a.to, mainOf(a).words, next.status, next.to, mainOf(next).words)
						}
						if next.status == http.StatusSeeOther && strings.Contains(next.to, "https://") {
							t.Errorf("PAY-AC11 %s is led to %q all the same afterwards", happens, next.to)
						}
					})
				}
			}
		})
	}
}

// waitsForThePutBack says of each address that only an owner may ask for whether it is held back
// while a change is put back at Stripe, or held for the 1st, since it shows a sum or asks for a
// change. A task that adds one (T25) adds its line here; until then the test below names it. Of one
// that isn't held back it says why.
var waitsForThePutBack = map[string]string{
	"GET /admin/plan/choose/{plan}":       "",
	"POST /admin/plan/choose/{plan}":      "",
	"GET /admin/plan/choose":              "the prices of all plans, and no sum that is to be paid",
	"POST /admin/plan/choose/{plan}/card": "leads to Stripe's page of the card, which charges nothing",
	"GET /admin/plan/payment":             "the invoices and the card. Its next sum is checked on its own",
	"GET /admin/plan/invoices/{invoice}":  "a file that Stripe has",
	"POST /admin/plan/card":               "leads to Stripe's page of the card, which charges nothing",
	"POST /admin/plan/receipts":           "who has the receipts",
	"POST /admin/plan/cancel":             "whoever wants to stop may always say so, or they would pay the next month",
	"POST /admin/plan/keep":               "it takes an end back, and changes no plan",
	"GET /admin/plan/fix":                 "nothing is missing then, and it leads on",
	"POST /admin/plan/fix":                "nothing is missing then, and it leads on",
	"POST /admin/plan/fix/card":           "nothing is missing then, and it leads on",
	// An extra (T25): to add one names a sum and asks for it.
	"GET /admin/plan/extras/{extra}":       "",
	"POST /admin/plan/extras/{extra}":      "",
	"POST /admin/plan/extras/{extra}/stop": "whoever wants to stop may always say so, or they would pay the next month",
	"POST /admin/plan/extras/{extra}/keep": "it takes a stop back, and changes no plan",
	"POST /admin/plan/extras/{extra}/card": "leads to Stripe's page of the card, which charges nothing",
}

// givenBack is Acme with Small, who bought Big, and has that money back. held is that Small isn't
// sold any more, so that it is noted for the 1st, and else Stripe takes no change at all.
func givenBack(t *testing.T, held bool) *counter {
	t.Helper()
	c := aPayer(t, utc(time.March, 5, 12, 0), "small")
	at, sub := c.there()
	_, err := at.Change(t.Context(), "zz-big", sub, c.priced("big"), c.now())
	c.must(err)
	c.takesOver()
	c.settled()
	if held {
		c.inStripe("POST", "products/"+c.product["small"], "active", "false")
	} else {
		t.Cleanup(c.stripe.Breaks("POST /v1/subscriptions/*", stripetest.Away))
	}
	c.itIs(utc(time.March, 10, 12, 0))
	rows := c.inStripe("GET", "charges", "limit", "100")["data"].([]any)
	c.inStripe("POST", "refunds", "payment_intent", rows[0].(map[string]any)["payment_intent"].(string))
	c.takesOver()
	c.settled()
	return c
}

// TestEveryPageOfAChangeWaitsWhileOneIsPutBack: until it is, Stripe would name a wrong sum. So none
// is asked for on any of them, each press that asks for a change is told that it can't be done, a page
// that is only opened says when to look again (phase 3 end, P4), and the page of the payments never names the sum of the plan that went back.
func TestEveryPageOfAChangeWaitsWhileOneIsPutBack(t *testing.T) { // PAY-AC11, PAY-AC29, design E28, T27 I6
	t.Parallel()
	for name, held := range map[string]bool{"while it is put back": false, "while it is held for the 1st": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			says := "That could not be done"
			if held {
				says = "You can change the plan again from April 1."
			}
			first := givenBack(t, held)
			routes := asksOf(t, first.table(first.acme), rootOf(first.acme))
			seen := 0
			for route, is := range routes {
				if is.action != roles.ChangePlan || strings.HasSuffix(route, "/*") { // which is nothing
					continue
				}
				seen++
				why, known := waitsForThePutBack[route]
				if !known {
					t.Errorf("T27 I6 nobody said whether %s waits while a change is put back: add it to waitsForThePutBack", route)
					continue
				}
				t.Run(route, func(t *testing.T) {
					t.Parallel()
					c := givenBack(t, held)
					ada := c.owner()
					method, path, _ := strings.Cut(route, " ")
					path = ada.root + strings.NewReplacer("{plan}", strings.TrimPrefix(c.payFor("big"), "/plan/choose/"), "{invoice}", "in_zz", "{extra}", c.product["mail"]).Replace(path)
					before := len(c.stripe.Asked())
					var a answer
					if method == "GET" {
						a = ada.get(path)
					} else {
						a = ada.post(path, url.Values{"confirm": {"yes"}, "asked": {"yes"}})
					}
					if n := slices.ContainsFunc(c.stripe.Asked()[before:], func(one stripetest.Asked) bool { return strings.Contains(one.Path, "create_preview") }); n {
						t.Errorf("T27 I6 %s has Stripe asked for a sum", route)
					}
					if why != "" {
						return
					}
					if strings.HasPrefix(a.to, "/") {
						a = ada.lands(a)
					}
					says := says
					if method == "GET" && !held {
						says = "in a few minutes"
						a.saysNone(t, "phase 3 end P4 nothing was pressed, and "+route, "could not be done")
					}
					if page := plainly(a); !strings.Contains(page.words, says) {
						t.Errorf("T27 I6 %s is answered %d with %.400s, want %q", route, a.status, mainOf(page).words, says)
					}
				})
			}
			if seen < 10 {
				t.Errorf("only %d addresses were found", seen)
			}
			t.Run("the next sum", func(t *testing.T) {
				t.Parallel()
				c := givenBack(t, held)
				bill := c.bill(c.owner())
				if next, _, _ := strings.Cut(bill.words, "Invoices"); strings.Contains(next, "$33.00") {
					t.Errorf("T27 I6 the page of the payments names the sum of the plan that went back: %.400s", next)
				}
			})
		})
	}
}

// TestCancellingWhileTheFormerPlanIsHeld: what was noted for the 1st gives way to the end. Nothing is
// charged in April.
func TestCancellingWhileTheFormerPlanIsHeld(t *testing.T) { // PAY-AC16, PAY-AC29, design E9, E28, T27 I6
	t.Parallel()
	c := givenBack(t, true)
	ada := c.owner()
	paid := c.chargedTo()
	c.cancels(ada)
	c.turnsTo(utc(time.April, 2, 12, 0))
	if got := c.chargedTo(); !slices.Equal(got, paid) {
		t.Errorf("PAY-AC16 cancelled while the former plan was held the cards were charged %q, before %q", got, paid)
	}
	if left := c.subscriptions(); len(left) != 0 {
		t.Errorf("PAY-AC16 it goes on at Stripe: %v", left[0]["status"])
	}
}
