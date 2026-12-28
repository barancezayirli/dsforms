package main

import (
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// No press on a page of paying leads back without a word (T26 of phase 3): however the organization
// stands, it did what its button says, or the page says why not. The driver is in
// hosted_billing_test.go and hosted_changing_test.go.

// aPress is something that somebody can send from a page of paying, from one that was opened
// before too.
type aPress struct {
	name string
	send func(v *visitor) answer
	// did says that what the button says is so now, whoever did it. a is the answer to it.
	did func(c *counter, a answer) bool
}

// pressOf is the press of a button with these words, on whatever page it stands.
func pressOf(words string, send func(v *visitor) answer) (aPress, bool) {
	for begins, did := range map[string]func(c *counter, a answer) bool{
		cancelPlan:         func(c *counter, _ answer) bool { there, end := c.unended(); return !there || !end.IsZero() },
		keepPlan:           isKept,
		keepMine:           isKept,
		changeCard:         toTheCardPage,
		"Use another card": toTheCardPage,
		sendToMe: func(c *counter, _ answer) bool {
			rows := c.subscriptions()
			return len(rows) == 1 && c.inStripe("GET", "customers/"+fmt.Sprint(rows[0]["customer"]))["email"] == c.ada.Username
		},
		"Confirm the payment": toTheBank,
		"Stop":                func(c *counter, _ answer) bool { return !strings.Contains(c.staysThere(), "Email") },
		"Keep it":             func(c *counter, _ answer) bool { return strings.Contains(c.staysThere(), "Email") },
		upgradeFor: func(c *counter, a answer) bool {
			return toTheBank(c, a) || toPay(c, a) || strings.Contains(c.saidThere(), "Big")
		},
		"Go down": func(c *counter, _ answer) bool { return !strings.Contains(c.staysThere(), "Small") },
		goOn:      func(_ *counter, a answer) bool { return strings.HasPrefix(a.to, "https://pay.example/c/") },
	} {
		if strings.HasPrefix(words, begins) {
			return aPress{words, send, did}, true
		}
	}
	return aPress{}, false
}

func toTheCardPage(_ *counter, a answer) bool {
	return strings.HasPrefix(a.to, "https://card.example/p/")
}

// toPay is Stripe's page of a first payment, which whoever has nothing any more is led to.
func toPay(_ *counter, a answer) bool { return strings.HasPrefix(a.to, "https://pay.example/c/") }

func toTheBank(_ *counter, a answer) bool {
	return strings.HasPrefix(a.to, "https://invoice.example/i/")
}

// isKept says that something is paid for and the plan goes on, whatever becomes of an extra beside it.
func isKept(c *counter, _ answer) bool {
	now, next, _ := c.stands()
	if len(now) == 0 || next == nil {
		return len(now) > 0
	}
	is, _ := c.gives(now)
	then, _ := c.gives(next)
	return len(next) > 0 && is == then
}

// staysThere is what Stripe has from the next 1st on.
func (c *counter) staysThere() string {
	c.t.Helper()
	now, next, _ := c.stands()
	if next == nil {
		next = now
	}
	return strings.Join(next, ", ")
}

// whyNot are the sentences of a page that say why a press can do nothing now, beside what is said
// once after it.
var whyNot = regexp.MustCompile(`is on the Start plan|has ended|Your bank wants you to confirm the payment|being confirmed|A payment is missing|new month (has begun|is just beginning)`)

// TestNoPressLeadsBackWithoutAWord: every button of the pages of paying, and every press from a page
// that was opened before, in every state that a plan can be in.
func TestNoPressLeadsBackWithoutAWord(t *testing.T) { // PAY-AC25, PAY-R8, PAY-R12, design E9, E30
	t.Parallel()
	unpaid := func(c *counter, _ *visitor) {
		c.paysNextWith(stripetest.Refused)
		c.turnsTo(utc(time.April, 1, 12, 0))
		if owed := c.owed(); len(owed) != 1 {
			c.t.Fatalf("open are %v, so this tests no month that is unpaid", owed)
		}
	}
	cancelled := func(c *counter, v *visitor) { c.cancels(v) }
	bank := func(c *counter, v *visitor) {
		c.picks(stripetest.Asks)
		if a := v.post(c.offers(v, "big").sends()); !toTheBank(c, a) {
			c.t.Fatalf("it leads to %q, so this tests no bank that waits", a.to)
		}
	}
	both, alone := []string{"small", "mail"}, []string{"mail"}
	for state, is := range map[string]struct {
		paid []string // nil for one that never paid
		does []func(c *counter, v *visitor)
	}{
		"never paid":                  {},
		"paid":                        {paid: both},
		"with a smaller plan noted":   {both, []func(*counter, *visitor){func(c *counter, _ *visitor) { c.notes("mail") }}},
		"with an extra that stops":    {both, []func(*counter, *visitor){func(c *counter, _ *visitor) { c.notes("small") }}},
		"cancelled":                   {both, []func(*counter, *visitor){cancelled}},
		"while the bank waits":        {both, []func(*counter, *visitor){bank}},
		"cancelled, while it waits":   {both, []func(*counter, *visitor){cancelled, bank}},
		"with a month unpaid":         {both, []func(*counter, *visitor){unpaid}},
		"unpaid, a smaller one noted": {both, []func(*counter, *visitor){unpaid, func(c *counter, _ *visitor) { c.notes("mail") }}},
		"unpaid, and an extra stops":  {both, []func(*counter, *visitor){unpaid, func(c *counter, _ *visitor) { c.notes("small") }}},
		"cancelled in such a month":   {both, []func(*counter, *visitor){unpaid, cancelled}},
		"an extra alone":              {paid: alone},
		"an extra alone, cancelled":   {alone, []func(*counter, *visitor){cancelled}},
		"in the first hours":          {both, []func(*counter, *visitor){func(c *counter, _ *visitor) { c.itIs(utc(time.April, 1, 5, 0)); c.takesOver() }}},
		"over, and Stripe has it":     {both, []func(*counter, *visitor){cancelled, func(c *counter, _ *visitor) { c.itIs(utc(time.April, 1, 5, 0)); c.takesOver() }}},
		"over, and Stripe ended it":   {both, []func(*counter, *visitor){cancelled, func(c *counter, _ *visitor) { c.turnsTo(utc(time.April, 1, 12, 0)) }}},
		"cancelled, and kept too":     {both, []func(*counter, *visitor){cancelled, func(c *counter, v *visitor) { c.lands(v, v.press(c.bill(v), keepPlan, nil)) }}},
	} {
		t.Run(state, func(t *testing.T) {
			t.Parallel()
			// begins has it stand so, and what can be sent then: by hand first, and then each button.
			begins := func() (c *counter, ada *visitor, all []aPress) {
				c = aCounter(t, aMarchDay)
				if is.paid != nil {
					c.beginsToPay(stripetest.Good, is.paid...)
				}
				ada = c.forYears(c.ada)
				sends := func(words, path string, form url.Values) {
					one, _ := pressOf(words, func(v *visitor) answer { return v.post(path, form) })
					one.name += ", from a page of before"
					all = append(all, one)
				}
				under := ada.root + "/admin"
				if is.paid != nil {
					o := c.offers(ada, "big")
					sends(o.button, o.path, o.form)
				}
				if len(is.paid) > 1 {
					path, form := c.downOn(ada, c.opensPay(ada, "start"))
					sends("Go down", path, form)
				}
				sends(cancelPlan, under+cancelAt, nil)
				sends(keepPlan, under+stayAt, url.Values{"from": {"payment"}})
				sends(keepMine, under+stayAt, nil)
				sends(changeCard, under+cardAt, nil)
				sends(sendToMe, under+receiptsAt, nil)
				for _, one := range is.does {
					one(c, ada)
				}
				for _, path := range []string{billingAt, "/plan", thePlans, c.payFor("big"), c.payFor("small"), c.payFor("start")} {
					page := ada.lands(ada.get(under + path))
					if page.status != 200 {
						t.Fatalf("%s is answered %d", path, page.status)
					}
					at := strings.ReplaceAll(page.path, ada.root, "")
					page = plainly(mainOf(page))
					for _, words := range buttonsOf(page) {
						if f := page.buttonOf(words); f == nil || f.disabled {
							continue
						}
						one, known := pressOf(words, func(v *visitor) answer {
							to, form := v.fills(page, words, nil)
							form.Del("ask") // the yes to the question
							return v.post(to, form)
						})
						if !known {
							t.Fatalf("%s has a button %q, and nobody has said here what it is to do", path, words)
						}
						one.name += ", on " + at
						all = append(all, one)
					}
				}
				return c, ada, all
			}
			c, ada, all := begins()
			stands := func() string { return fmt.Sprint(c.standsThere(), c.bill(ada).words) }
			was := stands()
			for n := range all {
				one := all[n]
				a := one.send(ada)
				if a.status >= 400 {
					t.Errorf("PAY-AC25 %q is answered %d", one.name, a.status)
					continue
				}
				if !strings.Contains(a.to, "://") {
					c.settled()
				}
				if !one.did(c, a) {
					if strings.Contains(a.to, "://") {
						t.Errorf("PAY-AC25 %q leads to %q", one.name, a.to)
					} else {
						came := ada.lands(a)
						lands := plainly(mainOf(came))
						// What is said of the press is said once: the same page a second later has it no more.
						later := plainly(mainOf(ada.get(came.path)))
						// Or the page names it anew, as things changed, and its own button does it.
						anew := func() bool {
							for _, begins := range []string{upgradeFor, "Go down"} {
								for _, words := range buttonsOf(later) {
									if strings.HasPrefix(one.name, begins) && strings.HasPrefix(words, begins) {
										return one.did(c, ada.press(later, words, nil))
									}
								}
							}
							return false
						}
						if lands.words == later.words && !whyNot.MatchString(lands.words) && !anew() {
							t.Errorf("PAY-AC25 %q did nothing, and the page doesn't say why: Stripe has %s: %.500s", one.name, c.standsThere(), lands.words)
						}
					}
				}
				if stands() != was && n+1 < len(all) { // the next one finds it as it was
					c, ada, all = begins()
				}
			}
		})
	}
}

// standsThere is what Stripe has of Acme, whether it is there or not.
func (c *counter) standsThere() string {
	c.t.Helper()
	if len(c.subscriptions()) == 0 {
		return "nothing"
	}
	return fmt.Sprint(c.saidThere(), " ", c.subscription()["status"])
}

// sends is what the button of the page sends.
func (o namedSum) sends() (path string, form url.Values) { return o.path, o.form }

// TestAPlanCancelledInAnUnpaidMonthIsKept: what is taken back is the end alone. Nothing is charged by
// the press, and the month that is unpaid goes on as it did, with its days.
func TestAPlanCancelledInAnUnpaidMonthIsKept(t *testing.T) { // PAY-AC25, PAY-R12, plan.billing.cancelled
	t.Parallel()
	c := aPayingOne(t, aMarchDay, "small", "mail")
	c.paysNextWith(stripetest.Refused)
	c.turnsTo(utc(time.April, 1, 12, 0))
	ada := c.forYears(c.ada)
	stands := func() string {
		t.Helper()
		is, err := c.main.Standing(c.acme)
		c.must(err)
		return fmt.Sprint(is.State, " since ", is.Failed.UTC(), ", open ", c.owed(), ", paid ", c.paidAll(), ", has ", c.has(c.acme))
	}
	// openRow has the sum that is open above what comes after it.
	openRow := func(when, next string) {
		t.Helper()
		page := c.bill(ada)
		c.is("PAY-R12 "+when+" the next payment is", page.said(t, "Next payment"), next)
		if !strings.Contains(page.body, ">Open<") {
			t.Errorf("PAY-R12 %s the page says nothing of the $18.00 that are open: %.500s", when, page.words)
			return
		}
		c.is("PAY-R12 "+when+" open is", page.said(t, "Open"), "$18.00")
		if strings.Index(page.body, ">Open<") > strings.Index(page.body, ">Next payment<") {
			t.Errorf("PAY-R12 %s what is open stands below the next payment", when)
		}
	}
	was := stands()
	openRow("before", "May 1, 2027")
	c.cancels(ada)
	c.saysTheSame("cancelled", ada)
	openRow("cancelled", "None")
	c.is("PAY-AC25 cancelled it stands", stands(), was)
	a := c.lands(ada, ada.press(c.bill(ada), keepPlan, nil))
	if _, end := c.unended(); !end.IsZero() {
		t.Fatalf("PAY-AC25 kept, at Stripe it ends at %v: %.500s", end, a.words)
	}
	c.saysTheSame("kept", ada)
	openRow("kept", "May 1, 2027")
	c.is("PAY-R12 kept it stands", stands(), was)
}

// TestWithNothingOpenNoSumIsOpen, neither where all is paid nor where nothing is.
func TestWithNothingOpenNoSumIsOpen(t *testing.T) { // PAY-R12, plan.billing.extra
	t.Parallel()
	c := aPayingOne(t, aMarchDay, "small")
	ada := c.forYears(c.ada)
	for _, when := range []string{"paid", "cancelled"} {
		if page := c.bill(ada); strings.Contains(page.body, ">Open<") {
			t.Errorf("PAY-R12 %s the page has a sum that is open: %.500s", when, page.words)
		}
		if when == "paid" {
			c.cancels(ada)
		}
	}
}

// TestASmallerPlanThatWaitsIsTakenBackInAnUnpaidMonth: it was chosen while Stripe was away, and is still to be
// noted there. "Keep my plan" is on the page, so it does it, and the month that is unpaid stays as it is.
func TestASmallerPlanThatWaitsIsTakenBackInAnUnpaidMonth(t *testing.T) { // PAY-AC14, PAY-R12, design E9, E30
	t.Parallel()
	c := aPayingOne(t, aMarchDay, "small", "mail")
	c.paysNextWith(stripetest.Refused)
	c.turnsTo(utc(time.April, 1, 12, 0))
	ada := c.forYears(c.ada)
	mended := c.stripe.Breaks("* *", stripetest.Away)
	is, err := c.main.Standing(c.acme)
	c.must(err)
	mail := is.Prices[slices.IndexFunc(is.Prices, func(p pay.Price) bool { return p.ID == c.price["mail"] })]
	c.must(c.main.KeepPaidChange(c.acme, service.PaidChange{Key: "zz-less", Kind: service.ChangeLess, Plan: c.product["start"],
		Turn: utc(time.May, 1, 10, 0), Until: utc(time.May, 1, 0, 0), After: []pay.Price{mail}, Held: is.Prices}))
	page := plainly(mainOf(ada.at("/plan")))
	page.saysAll(t, "design E9", "From May 1 it is the Start plan.")
	c.lands(ada, ada.press(page, keepMine, nil)).saysAll(t, "design E7 while Stripe is away", beingAsked)
	change, err := c.main.PaidChange(c.acme)
	c.must(err)
	if change.Kind != service.ChangeKeep {
		t.Fatalf("PAY-AC14 it was pressed, and what waits is still %q", change.Kind)
	}
	mended()
	c.takesOver()
	c.must(c.behind.Look(t.Context(), c.acme))
	c.is("PAY-AC14 Stripe has", c.standsThere(), "Email, Small past_due")
	if owed := c.owed(); !slices.Equal(owed, []int64{1800}) {
		t.Errorf("PAY-R12 open are %v, want the month alone", owed)
	}
	plainly(mainOf(ada.at("/plan"))).saysNone(t, "PAY-AC14 kept", "From May 1", keepMine)
}
