package main

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// What a press says that did nothing: once, on the page that it leads to, in the notice of every press.

const (
	refusedOnce  = "The bank said no. Nothing was charged."
	refusedAgain = "The bank said no again. Nothing was charged."
	notOpenNow   = "The payment page does not open right now. Try again in a few minutes."
	nothingElse  = "A payment is missing. Until it is paid, nothing else can be chosen."
)

// saidOnce fails unless a page says something in one notice, and neither the page opened again nor another says it.
func saidOnce(t *testing.T, item string, v *visitor, a answer, words string) {
	t.Helper()
	notice(t, a, words)
	if n := strings.Count(plainly(a).words, words); n != 1 {
		t.Errorf("%s %s says %q %d times, want once", item, a.path, words, n)
	}
	for _, again := range []string{a.path, v.root + "/admin/plan"} {
		plainly(v.lands(v.get(again))).saysNone(t, item+" opened after it", words)
	}
}

// TestTheSameCardIsRefusedAgain: whatever the reason of the bank, the page says once that it said no again, at each
// press of a page that was opened anew. The day in its first sentence is that of the first time.
func TestTheSameCardIsRefusedAgain(t *testing.T) { // PAY-AC28, PAY-R14, plan.failed.pay, Q1
	t.Parallel()
	for name, card := range map[string]stripetest.Card{"no reason given": stripetest.Refused, "too little money": stripetest.Poor, "a card that has run out": stripetest.Expired,
		"a failure on the way": stripetest.Broken, "a reason that has no word yet": stripetest.Strange} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c, ada := aFailedOne(t, card, "small")
			c.fix(ada).saysNone(t, "Q1 before any press", refusedAgain)
			for _, day := range []int{3, 4} {
				c.goesTo(utc(time.February, day, 12, 0))
				before := c.tries()
				a := plainly(must(t, ada.lands(ada.press(c.fix(ada), sameCard, nil)), http.StatusOK))
				if a.path != ada.root+"/admin"+fixAt {
					t.Errorf("Q1 refused again, they end on %s", a.path)
				}
				saidOnce(t, "Q1 refused again", ada, a, refusedAgain)
				mainOf(a).saysAll(t, "Q1 refused again", "The bank said no to Visa ending in "+string(card)+" on February 1.")
				if got := c.tries() - before; got != 1 {
					t.Errorf("Q1 the bank was asked %d times, want once", got)
				}
			}
			c.anotherForYears().at(fixAt).saysNone(t, "Q1 the other owner, who pressed nothing", refusedAgain)
		})
	}
}

// TestTheNewCardIsRefusedToo: whoever chose it at Stripe reads once, when they are back, that the bank said no again,
// also where the news of the card was first. The page then names that card, with the day on which it was refused.
func TestTheNewCardIsRefusedToo(t *testing.T) { // PAY-AC26, PAY-AC28, PAY-R14, plan.failed.pay, Q1
	t.Parallel()
	for name, card := range map[string]stripetest.Card{"too little money": stripetest.Poor, "a card that has run out": stripetest.Expired, "a reason that has no word yet": stripetest.Strange} {
		for _, how := range []string{"owner first", "news first", "at once"} {
			t.Run(name+", "+how, func(t *testing.T) {
				t.Parallel()
				c, ada := aFailedOne(t, stripetest.Refused, "small")
				mia := c.anotherForYears()
				c.goesTo(utc(time.February, 5, 12, 0))
				page, back := c.toAnotherCard(ada)
				before := c.tries()
				c.stripe.Picks(page, card)
				comes := func() answer { return ada.get(strings.TrimPrefix(back, c.site)) }
				var a answer
				switch how {
				case "owner first":
					a = comes()
				case "news first":
					c.takesOver()
					c.settled()
					a = comes()
				case "at once":
					a = atOnce(comes, func() answer { c.takesOver(); return answer{} })[0]
				}
				a = plainly(must(t, ada.lands(a), http.StatusOK))
				if a.path != ada.root+"/admin"+fixAt {
					t.Errorf("design E11 refused, they end on %s", a.path)
				}
				saidOnce(t, "Q1 the new card", ada, a, refusedAgain)
				c.settled()
				says := "The bank said no to Visa ending in " + string(card) + " on February 5."
				mainOf(a).saysAll(t, "Q1 the new card", says)
				c.is("Q1 the card shown is", mainOf(a).said(t, "Card"), "Visa ending in "+string(card))
				plainly(ada.lands(comes())).saysNone(t, "Q1 back a second time by the same link", refusedAgain)
				if got := c.tries() - before; got != 1 {
					t.Errorf("PAY-R14 the bank was asked %d times, want once", got)
				}
				other := c.fix(mia)
				other.saysAll(t, "Q1 the other owner", says)
				plainly(mia.at(fixAt)).saysNone(t, "Q1 the other owner, who pressed nothing", refusedAgain)

				c.goesTo(utc(time.February, 6, 12, 0))
				a = plainly(must(t, ada.lands(ada.press(c.fix(ada), sameCard, nil)), http.StatusOK))
				saidOnce(t, "Q1 the new card a day later", ada, a, refusedAgain)
				mainOf(a).saysAll(t, "Q1 the new card a day later", says)
			})
		}
	}
}

// noTo is what the page says of a card that the bank said no to on a day of February.
func noTo(card stripetest.Card, day int) string {
	return fmt.Sprintf("The bank said no to Visa ending in %s on February %d.", card, day)
}

// TestTheFirstRefusalIsNoSecondOne: where the month found no card, or the bank wants a confirmation, no bank has said
// no yet. The first card that is refused then is said without "again", with its own day, and the next one with it.
func TestTheFirstRefusalIsNoSecondOne(t *testing.T) { // PAY-AC26, PAY-AC28, PAY-R14, design E11, E33, plan.failed.pay, Q1
	t.Parallel()
	for why, makes := range map[string]func(t *testing.T) (*counter, *visitor){
		"the card was removed": func(t *testing.T) (*counter, *visitor) {
			c := aCounter(t, utc(time.January, 22, 12, 0))
			customer, _ := c.beginsToPay(stripetest.Good, "small")
			c.stripe.Removes(customer)
			c.turnsTo(utc(time.February, 1, 12, 0))
			return c, c.forYears(c.ada)
		},
		"the bank wants a confirmation": func(t *testing.T) (*counter, *visitor) { return aFailedOne(t, stripetest.Asks, "small") },
	} {
		for _, newsFirst := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, news first %v", why, newsFirst), func(t *testing.T) {
				t.Parallel()
				c, ada := makes(t)
				c.fix(ada).saysNone(t, "Q1 before any card was refused", "said no")
				gives := func(card stripetest.Card) answer {
					page, back := c.toAnotherCard(ada)
					before := c.tries()
					c.stripe.Picks(page, card)
					if newsFirst {
						c.takesOver()
						c.settled()
					}
					a := c.comes(ada, back)
					if got := c.tries() - before; got != 1 {
						t.Errorf("PAY-R14 the bank was asked about %s %d times, want once", card, got)
					}
					return a
				}
				c.goesTo(utc(time.February, 5, 12, 0))
				a := gives(stripetest.Poor)
				a.saysNone(t, "Q1 the first refusal", refusedAgain)
				saidOnce(t, "Q1 the first refusal", ada, a, refusedOnce)
				mainOf(a).saysAll(t, "Q1 the first refusal", noTo(stripetest.Poor, 5))

				c.goesTo(utc(time.February, 6, 12, 0))
				a = plainly(must(t, ada.lands(ada.press(c.fix(ada), sameCard, nil)), http.StatusOK))
				saidOnce(t, "Q1 the same card a day later", ada, a, refusedAgain)
				mainOf(a).saysAll(t, "Q1 the same card a day later", noTo(stripetest.Poor, 5))

				c.goesTo(utc(time.February, 7, 12, 0))
				a = gives(stripetest.Expired)
				saidOnce(t, "Q1 one more card", ada, a, refusedAgain)
				mainOf(a).saysAll(t, "Q1 one more card", noTo(stripetest.Expired, 7))
			})
		}
	}
}

// TestTheDayIsTheOneOnWhichTheBankSaidNo, and not the one on which the service looked: Stripe tries by itself every 46
// hours, up to four times, and refuses the card of February 6 on February 7. The service was off until February 10.
func TestTheDayIsTheOneOnWhichTheBankSaidNo(t *testing.T) { // PAY-AC26, PAY-R14, plan.failed.pay, Q1
	t.Parallel()
	for name, tc := range map[string]struct {
		seen, another bool
		says          []string // each of them is true
	}{
		"off since the first refusal was seen": {true, true, []string{noTo(stripetest.Poor, 7)}},
		"off since before it":                  {false, true, []string{noTo(stripetest.Poor, 7)}},
		"off, and it was one card all along":   {false, false, []string{noTo(stripetest.Refused, 1), noTo(stripetest.Refused, 7)}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c := aCounter(t, utc(time.January, 22, 12, 0))
			c.beginsToPay(stripetest.Good, "small")
			c.paysNextWith(stripetest.Refused)
			c.itIs(utc(time.February, 1, 12, 0))
			if tc.seen {
				mended := c.stripe.Breaks("POST /v1/invoices/*", stripetest.Refuses) // so that Stripe goes on trying
				c.takesOver()
				c.settled()
				mended()
			}
			c.itIs(utc(time.February, 6, 12, 0))
			if tc.another {
				c.picksUnseen(stripetest.Poor)
			}
			c.itIs(utc(time.February, 10, 12, 0))
			rows, _ := c.inStripe("GET", "charges", "limit", "100")["data"].([]any)
			last := rows[0].(map[string]any)
			if at := time.Unix(int64(last["created"].(float64)), 0).UTC(); at.Format(time.DateOnly) != "2027-02-07" || last["status"] != "failed" {
				t.Fatalf("the last charge is of %s and %v, want a failed one of February 7, or this tests nothing", at, last["status"])
			}
			ada := c.forYears(c.ada)
			for _, when := range []string{"at the first look", "a night later"} {
				if when == "a night later" {
					c.goesTo(utc(time.February, 11, 12, 0))
				} else {
					c.takesOver()
					c.settled()
				}
				a := c.fix(ada)
				if !slices.ContainsFunc(tc.says, func(one string) bool { return strings.Contains(a.words, one) }) {
					t.Errorf("Q1 %s the page says %q, want one of %q", when, sentenceOfTheBank(a), tc.says)
				}
			}
		})
	}
}

// sentenceOfTheBank is what a page says that the bank did.
func sentenceOfTheBank(a answer) string {
	return regexp.MustCompile(`The bank said no[^.]*\.`).FindString(a.words)
}

// TestARefusalThatAnOlderBuildWroteHasNoWrongDay: one that knows nothing of the day was put back for a while. It named
// another card, and left the day of the one before. Until Stripe was asked again no day is said, or the right one.
func TestARefusalThatAnOlderBuildWroteHasNoWrongDay(t *testing.T) { // PAY-AC26, plan.failed.pay, Q1
	t.Parallel()
	c, ada := aFailedOne(t, stripetest.Refused, "small")
	c.goesTo(utc(time.February, 5, 12, 0))
	page, back := c.toAnotherCard(ada)
	c.stripe.Picks(page, stripetest.Poor)
	mainOf(c.comes(ada, back)).saysAll(t, "Q1 before the older build", noTo(stripetest.Poor, 5))

	c.itIs(utc(time.February, 8, 12, 0))
	c.picksUnseen(stripetest.Expired)
	kept, err := c.main.Missing(c.acme)
	c.must(err)
	if a := c.stripe.Does("POST", "invoices/"+kept.Invoice+"/pay"); !strings.Contains(fmt.Sprint(a["error"]), "expired") { // as the older build did
		t.Fatalf("the bank was to refuse it, and Stripe answers %v", a)
	}
	way := fmt.Sprint(c.subscription()["default_payment_method"])
	_, err = c.main.DB().Exec("UPDATE missing_payments SET refused_kind = 'card', refused_brand = 'visa', refused_last4 = ?, method = ?, tried = ? WHERE organization_id = ?",
		string(stripetest.Expired), way, way, c.acme)
	c.must(err)

	c.startsAgain(c.asBefore)
	says := sentenceOfTheBank(c.fix(ada))
	if right, without := noTo(stripetest.Expired, 8), "The bank said no to Visa ending in 0069."; says != right && says != without {
		t.Errorf("Q1 after the older build the page says %q, want %q, or no day", says, right)
	}
	c.takesOver()
	c.goesTo(utc(time.February, 8, 14, 0))
	c.fix(ada).saysAll(t, "Q1 once Stripe was asked", noTo(stripetest.Expired, 8))
}

// TestBackFromTheCardWithNothingRefused: the bank wasn't asked about a new card, wants a confirmation, or nobody knows
// what it said.
func TestBackFromTheCardWithNothingRefused(t *testing.T) { // PAY-AC26, PAY-AC28, PAY-R14, PAY-R16, design E11, E33, Q1
	t.Parallel()
	const ofTheFirst = "The bank said no to Visa ending in 0341 on February 1."
	for what, one := range map[string]struct {
		does func(c *counter, page string)
		says []string
	}{
		"no other card was chosen, and ours was tried meanwhile": {func(c *counter, _ string) { c.goesTo(utc(time.February, 9, 12, 0)) }, []string{ofTheFirst}},
		"a confirmation is wanted":                               {func(c *counter, page string) { c.stripe.Picks(page, stripetest.Asks) }, []string{"Your bank wants you to confirm the payment of February 1."}},
		"Stripe can't be reached": {func(c *counter, page string) {
			c.stripe.Picks(page, stripetest.Poor)
			c.stripe.Breaks("POST /v1/invoices/*/pay", stripetest.Away)
		}, []string{ofTheFirst, "right now"}},
		"Stripe fails": {func(c *counter, page string) {
			c.stripe.Picks(page, stripetest.Poor)
			c.stripe.Breaks("POST /v1/invoices/*/pay", stripetest.Fails)
		}, []string{ofTheFirst, "right now"}},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			c, ada := aFailedOne(t, stripetest.Refused, "small")
			c.goesTo(utc(time.February, 5, 12, 0))
			page, back := c.toAnotherCard(ada)
			one.does(c, page)
			a := c.comes(ada, back)
			a.saysAll(t, "Q1 "+what, one.says...)
			a.saysNone(t, "Q1 "+what, refusedAgain, "Nothing was charged")
		})
	}
}

// TestARefusalThatIsHeardOfLater: the answer about the new card was lost, and the service hears of it from Stripe on the
// next day. The day that is said is the one of the refusal.
func TestARefusalThatIsHeardOfLater(t *testing.T) { // PAY-AC28, PAY-R16, plan.failed.pay, Q1
	t.Parallel()
	c, ada := aFailedOne(t, stripetest.Refused, "small")
	c.goesTo(utc(time.February, 5, 12, 0))
	page, back := c.toAnotherCard(ada)
	c.stripe.Picks(page, stripetest.Poor)
	mended := c.stripe.Breaks("POST /v1/invoices/*/pay", stripetest.Lost)
	c.comes(ada, back).saysAll(t, "Q1 the answer is lost", "We could not reach our payment provider right now.")
	mended()
	for _, day := range []int{6, 7} {
		c.goesTo(utc(time.February, day, 18, 0))
		c.fix(ada).saysAll(t, "Q1 heard of later", "The bank said no to Visa ending in "+string(stripetest.Poor)+" on February 5.")
	}
}

// TestAPressThatArrivesTwiceSaysItOnce: two clicks, of which the browser shows what the last one leads to.
func TestAPressThatArrivesTwiceSaysItOnce(t *testing.T) { // PAY-AC28, PAY-R14, plan.failed.pay, Q1
	t.Parallel()
	c, ada := aFailedOne(t, stripetest.Refused, "small")
	path, form := ada.fills(c.fix(ada), sameCard, nil)
	press := func() answer { return ada.post(path, form) }
	before := c.tries()
	all := atOnce(press, press)
	saidOnce(t, "Q1 pressed twice", ada, plainly(must(t, ada.lands(all[1]), http.StatusOK)), refusedAgain)
	if got := c.tries() - before; got != 1 {
		t.Errorf("Q1 the bank was asked %d times, want once", got)
	}
}

// TestWhatIsNoRefusalIsNotSaidToBeOne: the bank wants a confirmation, says yes, or nobody knows what it said.
func TestWhatIsNoRefusalIsNotSaidToBeOne(t *testing.T) { // PAY-AC28, PAY-R16, design E33, Q1
	t.Parallel()
	t.Run("a confirmation is wanted", func(t *testing.T) {
		t.Parallel()
		c, ada := aFailedOne(t, stripetest.Asks, "small")
		if a := ada.press(c.fix(ada), "Confirm the payment", nil); !strings.HasPrefix(a.to, "https://invoice.example/") {
			t.Errorf("design E33 it is answered %d, to %q", a.status, a.to)
		}
		a := plainly(ada.at(fixAt)) // back without having confirmed it
		a.saysNone(t, "Q1 a confirmation is wanted", "said no", "Nothing was charged")
		a.saysAll(t, "design E33", "Your bank wants you to confirm the payment of February 1.")
	})
	t.Run("the bank says yes", func(t *testing.T) {
		t.Parallel()
		c, ada := aFailedOne(t, stripetest.Refused, "small")
		c.stripe.Picks(c.toTheCard(ada), stripetest.Good)
		a := plainly(ada.lands(ada.press(c.fix(ada), sameCard, nil)))
		notice(t, a, itWasReceived)
		a.saysNone(t, "Q1 paid", "said no", "Nothing was charged")
	})
	for how, trouble := range awayFor {
		for _, of := range []string{"* *", "POST /v1/invoices/*/pay"} {
			t.Run("Stripe "+how+" for "+of, func(t *testing.T) {
				t.Parallel()
				c, ada := aFailedOne(t, stripetest.Refused, "small")
				open := c.fix(ada)
				defer c.stripe.Breaks(of, trouble)()
				a := plainly(must(t, ada.lands(ada.press(open, sameCard, nil)), http.StatusOK))
				notice(t, a, "We could not reach our payment provider right now. Try again in a few minutes.")
				a.saysNone(t, "PAY-R16", refusedAgain, "Nothing was charged")
			})
		}
	}
}

// TestThePageOfTheCardDoesNotOpenFromAnother: from the page of a plan and of an extra it is said as from the page of
// the payment.
func TestThePageOfTheCardDoesNotOpenFromAnother(t *testing.T) { // PAY-AC24, PAY-R16, design E7, Q1
	t.Parallel()
	for from, at := range map[string]func(c *counter) string{
		"a plan":   func(c *counter) string { return c.payFor("big") },
		"an extra": func(c *counter) string { return c.extraAt("mail") },
	} {
		for how, trouble := range awayFor {
			t.Run(from+", Stripe "+how, func(t *testing.T) {
				t.Parallel()
				c := aPayer(t, midMarch(), "small")
				ada := c.owner()
				mended := c.stripe.Breaks("POST /v1/billing_portal/sessions", trouble)
				a := plainly(must(t, ada.lands(c.notToStripe("design E7", ada.post(ada.root+"/admin"+at(c)+"/card", nil))), http.StatusOK))
				if a.path != ada.root+"/admin"+at(c) {
					t.Errorf("design E7 they end on %s, want on the page that they pressed on", a.path)
				}
				saidOnce(t, "Q1 to another card", ada, a, notOpenNow)
				mended()
				if a := ada.post(ada.root+"/admin"+at(c)+"/card", nil); !strings.HasPrefix(a.to, "https://card.example/p/") {
					t.Errorf("PAY-AC24 with Stripe back it leads to %q", a.to)
				}
				plainly(ada.at("/plan")).saysNone(t, "Q1 with Stripe back", notOpenNow)
			})
		}
	}
}

// TestThePageOfTheCardDoesNotGetItsTurn while a look of the service is under way: that is said too.
func TestThePageOfTheCardDoesNotGetItsTurn(t *testing.T) { // PAY-AC24, design E4, E7, Q1
	t.Parallel()
	for from, at := range map[string]func(c *counter) string{
		"a plan":   func(c *counter) string { return c.payFor("big") },
		"an extra": func(c *counter) string { return c.extraAt("mail") },
	} {
		t.Run(from, func(t *testing.T) {
			t.Parallel()
			c := aPayer(t, midMarch(), "small")
			slow := &slowTill{}
			c.startsAgain(func(d *hostedDeps) {
				c.asBefore(d)
				slow.Till, d.till = d.till, slow
			})
			ada := c.owner()
			asked, letGo := slow.holds("a look")
			defer letGo()
			over := make(chan struct{})
			go func() { defer close(over); _ = c.behind.Look(context.WithoutCancel(t.Context()), c.acme) }()
			c.awaitsIt("Stripe to be asked", asked)
			got := make(chan answer, 1)
			go func() { got <- ada.post(ada.root+"/admin"+at(c)+"/card", nil) }()
			var a answer
			select {
			case a = <-got:
			case <-time.After(20 * time.Second):
				t.Fatal("design E7 after 20 seconds it is not answered")
			}
			letGo()
			c.awaitsIt("the look", over)
			saidOnce(t, "Q1 without its turn", ada, plainly(must(t, ada.lands(c.notToStripe("design E7", a)), http.StatusOK)), couldNotBe)
		})
	}
}

// TestNoExtraIsStoppedWhileAPaymentIsMissing: the button and the yes, on pages of before, say why, as a press for
// another plan does.
func TestNoExtraIsStoppedWhileAPaymentIsMissing(t *testing.T) { // PAY-AC16, PAY-R12, design E11, Q1
	t.Parallel()
	c := aCounter(t, utc(time.January, 22, 12, 0))
	c.beginsToPay(stripetest.Good, "small", "mail")
	ada := c.forYears(c.ada)
	presses := map[string]func() answer{}
	for what, page := range map[string]func() (string, url.Values){
		"the button": func() (string, url.Values) {
			return ada.fills(plainly(ada.at("/plan")).rowOf(t, "Email"), stopsIt, nil)
		},
		"the yes": func() (string, url.Values) { return c.saysYes(ada, c.asksToStop(ada, "Email")) },
	} {
		path, form := page()
		presses[what] = func() answer { return ada.post(path, form) }
	}
	c.paysNextWith(stripetest.Refused)
	c.turnsTo(utc(time.February, 1, 12, 0))
	was := c.saidThere()
	for what, press := range presses {
		a := plainly(must(t, ada.lands(c.notToStripe("design E11 "+what, press())), http.StatusOK))
		c.is("design E11 after "+what+" Stripe has", c.saidThere(), was)
		saidOnce(t, "Q1 "+what, ada, a, nothingElse)
	}
}

// TestNoExtraIsKeptWhileAPaymentIsMissing: "Keep it" on a page of before says why, whatever became of the extra. Once
// the plan has ended no payment is missing, and none is said to be.
func TestNoExtraIsKeptWhileAPaymentIsMissing(t *testing.T) { // PAY-AC16, PAY-R12, design E11, Q1
	t.Parallel()
	nothing := func(*counter, *visitor) {}
	for what, one := range map[string]struct {
		before, late func(c *counter, ada *visitor)
	}{
		"it has ended with its month": {nothing, nothing},
		"it was kept already":         {func(c *counter, ada *visitor) { c.keepsExtra(ada, "Email") }, nothing},
		"it still ends":               {func(c *counter, ada *visitor) { c.keepsExtra(ada, "Email") }, func(c *counter, _ *visitor) { c.notes("small") }},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			c := aCounter(t, utc(time.January, 22, 12, 0))
			c.beginsToPay(stripetest.Good, "small", "mail")
			ada := c.forYears(c.ada)
			c.stops(ada, "Email")
			path, form := ada.fills(plainly(ada.at("/plan")).rowOf(t, "Email"), keepsIt, nil)
			one.before(c, ada)
			c.paysNextWith(stripetest.Refused)
			c.turnsTo(utc(time.February, 1, 12, 0))
			one.late(c, ada)
			was := c.saidThere()
			press := func(when string) answer {
				return plainly(must(t, ada.lands(c.notToStripe("design E11 "+when, ada.post(path, form))), http.StatusOK))
			}
			a := press("while it is missing")
			c.is("design E11 Stripe has", c.saidThere(), was)
			saidOnce(t, "Q1 to keep it", ada, a, nothingElse)

			c.turnsTo(utc(time.February, 20, 12, 0))
			press("after the plan has ended").saysNone(t, "PAY-AC28 to keep it after the plan has ended", nothingElse)
		})
	}
}

// TestAPlanThatIsOverMissesNoPayment: it was cancelled, the bank took a payment back, and its month ended a few minutes
// ago. Stripe hasn't ended it yet, and nobody could ask. An extra is not stopped or kept, and no payment is said to be
// missing, which would name a way that is closed.
func TestAPlanThatIsOverMissesNoPayment(t *testing.T) { // PAY-AC16, PAY-AC25, PAY-R12, design E11, E32, Q1
	t.Parallel()
	for what, form := range map[string]func(c *counter, ada *visitor) (string, url.Values){
		"the button that stops": func(c *counter, ada *visitor) (string, url.Values) {
			return ada.fills(plainly(ada.at("/plan")).rowOf(c.t, "Email"), stopsIt, nil)
		},
		"the yes to it": func(c *counter, ada *visitor) (string, url.Values) { return c.saysYes(ada, c.asksToStop(ada, "Email")) },
		"the one that keeps": func(c *counter, ada *visitor) (string, url.Values) {
			c.stops(ada, "Email")
			return ada.fills(plainly(ada.at("/plan")).rowOf(c.t, "Email"), keepsIt, nil)
		},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			c := aCounter(t, utc(time.January, 22, 12, 0))
			c.beginsToPay(stripetest.Good, "small", "mail")
			ada := c.forYears(c.ada)
			path, fields := form(c, ada)
			c.cancels(ada)
			c.goesTo(utc(time.January, 28, 12, 0))
			c.stripe.Disputes(c.inStripe("GET", "charges")["data"].([]any)[0].(map[string]any)["id"].(string))
			c.takesOver()
			c.settled()
			press := func() answer {
				return plainly(must(t, ada.lands(c.notToStripe("design E11 "+what, ada.post(path, fields))), http.StatusOK))
			}
			saidOnce(t, "Q1 on the last days, "+what, ada, press(), nothingElse)

			c.itIs(utc(time.February, 1, 0, 10))
			defer c.stripe.Breaks("* *", stripetest.Away)()
			if err := c.behind.Look(t.Context(), c.acme); err == nil {
				t.Fatal("Stripe could be asked, so this tests nothing")
			}
			if is, err := c.main.Standing(c.acme); err != nil || is.State != pay.Late || !is.Over(c.now()) {
				t.Fatalf("the plan is %+v (%v), want one that is over with a payment missing, or this tests nothing", is, err)
			}
			a := press()
			if a.path != ada.root+"/admin/plan" {
				t.Errorf("PAY-AC16 %s leads to %s, want to the page of the plan", what, a.path)
			}
			a.saysNone(t, "PAY-AC25 once the plan is over, "+what, nothingElse)
		})
	}
}

// TestAPaymentHasTheIconOfACard: in the notice of one that failed, and on the way to another card.
func TestAPaymentHasTheIconOfACard(t *testing.T) { // PAY-AC26, PAY-AC24, plan.failed.notice, plan.billing.extra, Q3
	t.Parallel()
	_, ada := aFailedOne(t, stripetest.Refused, "small")
	owed, billing := ada.at("/forms"), ada.at(billingAt)
	button := regexp.MustCompile(`<button[^>]*>\s*(?:<svg[^>]*><use[^>]*></svg>)?\s*Change on the payment page`).FindString(billing.body)
	for what, one := range map[string]struct {
		page answer
		part string
	}{"the notice": {owed, notice(t, owed, "did not go through").body}, "the button": {billing, button}} {
		if icon := theIcon.FindStringSubmatch(one.part); icon == nil || icon[1] != "ph-credit-card" {
			t.Errorf("Q3 %s has the icon %q, want that of a card: %s", what, icon, one.part)
		}
		if n := strings.Count(one.page.body, `<symbol id="ph-credit-card"`); n != 1 {
			t.Errorf("Q3 %s has the picture of a card %d times, want once", one.page.path, n)
		}
	}
}
