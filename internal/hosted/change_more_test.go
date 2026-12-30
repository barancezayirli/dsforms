package hosted_test

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// A bigger plan, which begins at once and is paid at once (T24 of phase 3). The driver is in
// changer_test.go.

// TestABiggerPlanTakesTheSumThatItsPageNames, for the days that are left, and has what waited come
// in. On the 1st the whole price is taken.
func TestABiggerPlanTakesTheSumThatItsPageNames(t *testing.T) { // PAY-AC13, PAY-R8, PAY-R7, PAY-R9, plan.pay.change
	t.Parallel()
	for has, one := range map[string]struct {
		every, now, gets string
		april            int
	}{
		"small":      {"Every month $33.00, tax included", "big", "Big with 410 emails", 3300},
		"small mail": {"Every month $40.00, tax included", "big mail", "Big with 840 emails", 4000},
	} {
		t.Run(has, func(t *testing.T) {
			t.Parallel()
			whoPays(t, has, func(t *testing.T, b *buyer) {
				b.itIs(marchThe(24, 16, 0))
				b.twoWait()
				had := b.paid()
				page, form, button := b.offered(ada, "big")
				// A quarter of the month is left: 33.00 less 11.00, by four.
				b.reads("plan.pay.change", page, "Upgrade to the Big plan", "Today $5.50", one.every, "Next payment April 1, 2027", "Card Visa ending in 4242", "not: Use another card")
				b.is("PAY-AC13 the button says", button, "Upgrade and pay $5.50")
				if page.says("Extras Email") != strings.Contains(has, "mail") {
					t.Errorf("PAY-R9 of %s the page reads %s", has, page.words)
				}
				g := b.sends(ada, "big", form)
				b.is("PAY-AC13 it leads to", g.to, thePlan)
				b.reads("PAY-AC13", g, "zz-name 0 is on the Big plan now.", twoCameIn, "is on the Big plan.")
				b.is("PAY-AC13 Stripe has", b.stripeHas(), one.now)
				b.is("PAY-R8 it has", b.gets(0), one.gets)
				if n := b.paid() - had; n != 550 {
					t.Errorf("PAY-AC13 taken is %d, want the 550 that the page named", n)
				}
				b.reads("PAY-AC13 the next time", b.opens(ada, thePlan), "not: plan now", "is on the Big plan.")
				b.itIs(aprilThe(1, 13, 0))
				if n := b.paid() - had - 550; n != one.april {
					t.Errorf("PAY-R8 on the 1st taken is %d, want %d", n, one.april)
				}
			})
		})
	}
}

// TestAPressThatIsOfNothingThatHoldsAsksAgain: nothing is taken, and the page comes with what holds
// now. Its own button does it.
func TestAPressThatIsOfNothingThatHoldsAsksAgain(t *testing.T) { // PAY-AC13, PAY-R9, design E8, E26, E30
	t.Parallel()
	for what, does := range map[string]func(b *buyer, form url.Values){
		"it is over an hour old": func(b *buyer, _ url.Values) { b.goes(time.Hour + time.Minute) },
		"something was noted":    func(b *buyer, _ url.Values) { b.hasNoted("nothing") },
		"the price was changed": func(b *buyer, _ url.Values) {
			b.changesPrice("big", 4400)()
			b.hearsAll()
		},
		"it is of another plan": func(b *buyer, form url.Values) {
			b.startHasRoom()
			_, other, _ := b.offered(ada, "start")
			form.Set("offer", other.Get("offer"))
		},
		"another signature": func(_ *buyer, form url.Values) {
			payload, _, _ := strings.Cut(form.Get("offer"), ".")
			form.Set("offer", payload+".c2lnbmVk")
		},
		"another text":    func(_ *buyer, form url.Values) { form.Set("offer", "e30"+form.Get("offer")) },
		"no text at all":  func(_ *buyer, form url.Values) { form.Set("offer", "%%%.%%%") },
		"an empty choice": func(_ *buyer, form url.Values) { form.Set("offer", "") },
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			whoPays(t, "small", func(t *testing.T, b *buyer) {
				_, form, _ := b.offered(ada, "big")
				does(b, form)
				had, was := b.paid(), b.stripeHas()
				g := b.asksAt(0, ada, "POST", b.payFor("big"), form)
				if g.code != http.StatusOK {
					t.Fatalf("PAY-AC13 it is answered %d, to %q, want the page again", g.code, g.to)
				}
				b.reads("PAY-AC13 the page comes again", g, "Upgrade to the Big plan", "Upgrade and pay $")
				b.is("PAY-AC13 Stripe has", b.stripeHas(), was)
				if b.paid() != had || b.changing().Key != "" {
					t.Errorf("PAY-AC13 taken is %d, and kept to be done is %+v", b.paid()-had, b.changing())
				}
				b.reads("PAY-AC13 pressed on the new page", b.sends(ada, "big", url.Values{"offer": {anOffer.FindStringSubmatch(g.body)[1]}}), "zz-name 0 is on the Big plan now.")
				b.is("PAY-AC13 pressed on the new page Stripe has", b.stripeHas(), "big")
			})
		})
	}
}

// TestAPageOfAnotherPlanLeadsOnWhereThereIsNoChoice: the plan that is had, and one that isn't sold.
func TestAPageOfAnotherPlanLeadsOnWhereThereIsNoChoice(t *testing.T) { // PAY-AC4, PAY-R9, PAY-R16
	t.Parallel()
	whoPays(t, "small", func(t *testing.T, b *buyer) {
		_, form, _ := b.offered(ada, "big")
		b.isWithdrawn("big")
		for path, to := range map[string]string{b.payFor("small"): thePlan, b.payFor("big"): thePlans, thePlans + "/prod_never": thePlans} {
			for method, sent := range map[string]url.Values{"GET": nil, "POST": form} {
				if g := b.asksAt(0, ada, method, path, sent); g.code != http.StatusSeeOther || g.to != to {
					t.Errorf("PAY-AC4 %s of %s is answered %d, to %q, want to %q", method, path, g.code, g.to, to)
				}
			}
		}
		b.is("PAY-AC4 Stripe has", b.stripeHas(), "small")
	})
}

// TestAnOldTabOfTheFirstPayment, which was opened before a plan was paid, names no sum of a change:
// it is said that the plan is paid. Where something is noted, the page of the change says more, and
// comes in its place.
func TestAnOldTabOfTheFirstPayment(t *testing.T) { // PAY-AC13, PAY-AC15, design E4, E30
	t.Parallel()
	const already = "zz-name 0 already has a paid plan."
	for noted, says := range map[string][]string{
		"":        {already, "zz-name 0 is on the Small plan.", "not: Upgrade and pay"},
		"nothing": {"Upgrade to the Big plan", "Upgrade and pay $", "Your change to the Start plan on April 1 is taken back.", "not: " + already},
	} {
		t.Run("noted is "+noted, func(t *testing.T) {
			t.Parallel()
			atTheTill(t, func(t *testing.T, b *buyer) {
				b.opens(ada, b.payFor("big")) // the tab: a press of it says nothing but the extras
				b.hasPaid("small")
				if noted != "" {
					b.hasNoted(noted)
				}
				had, was := b.paid(), b.stripeHas()
				for _, extras := range [][]string{nil, {"mail"}} {
					b.reads("PAY-AC15 an old tab", b.lands(ada, b.presses(ada, "big", extras...)), says...)
				}
				b.is("PAY-AC15 Stripe has", b.stripeHas(), was)
				if b.paid() != had || b.changing().Key != "" {
					t.Errorf("PAY-AC15 taken is %d, and kept to be done is %+v", b.paid()-had, b.changing())
				}
			})
		})
	}
}

// TestTheBankSaysNoToABiggerPlan: it is said once, all is as it was, with what was noted before, and
// with another card it goes.
func TestTheBankSaysNoToABiggerPlan(t *testing.T) { // PAY-AC13, PAY-AC24, design E8, E30
	t.Parallel()
	for noted, was := range map[string]string{"": "small", "nothing": "small; then nothing"} {
		t.Run("noted is "+noted, func(t *testing.T) {
			t.Parallel()
			whoPays(t, "small", func(t *testing.T, b *buyer) {
				if noted != "" {
					b.hasNoted(noted)
				}
				b.paysWith(b.standing(0).Customer, stripetest.Refused)
				had := b.paid()
				const no = "The bank said no to Visa ending in 0341. You keep the Small plan."
				b.reads("PAY-AC24", b.chooses(ada, "big"), no, "Use another card", "Upgrade to the Big plan")
				b.is("PAY-AC24 Stripe has", b.stripeHas(), was)
				b.is("PAY-AC24 it has", b.gets(0), onSmall)
				if n := b.paid() - had; n != 0 {
					t.Errorf("PAY-AC24 taken is %d", n)
				}
				b.reads("PAY-AC24 it was said once", b.opens(ada, thePlan), "not: The bank said no")
				b.is("PAY-AC24 left to be done is", b.changing().Kind, "")

				g := b.asksAt(0, ada, "POST", b.payFor("big")+"/card", nil)
				if g.code != http.StatusSeeOther || strings.HasPrefix(g.to, "/") {
					t.Fatalf("PAY-AC24 another card leads to %d, %q, want to Stripe's page", g.code, g.to)
				}
				b.stripe.Picks(g.to, stripetest.Good)
				b.reads("PAY-AC24 with another card", b.chooses(ada, "big"), "zz-name 0 is on the Big plan now.")
				b.is("PAY-AC24 with another card Stripe has", b.stripeHas(), "big")
			})
		})
	}
}

// TestThePageOfTheCardIsOfWhoeverPays, and where Stripe doesn't answer the page of the plan comes.
func TestThePageOfTheCardIsOfWhoeverPays(t *testing.T) { // PAY-AC24, PAY-AC10
	t.Parallel()
	whoPays(t, "small", func(t *testing.T, b *buyer) {
		if g := b.asksAt(1, ada, "POST", b.payFor("big")+"/card", nil); g.code != http.StatusSeeOther || g.to != thePlan {
			t.Errorf("PAY-AC24 for one that pays nothing it leads to %d, %q", g.code, g.to)
		}
		b.stripe.Breaks("* *", stripetest.Away)
		if g := b.asksAt(0, ada, "POST", b.payFor("big")+"/card", nil); g.code != http.StatusSeeOther || g.to != b.payFor("big") {
			t.Errorf("PAY-AC10 with Stripe away it leads to %d, %q", g.code, g.to)
		}
	})
}

// TestTheBankWantsAConfirmation: the way to the bank is on both pages with the time that it has,
// which ends with the month. Confirmed, the plan is there. With no word, all is as it was.
func TestTheBankWantsAConfirmation(t *testing.T) { // PAY-AC13, design E33, E30
	t.Parallel()
	for what, one := range map[string]struct {
		at      time.Time
		noted   string
		until   string
		answers bool
		has     string
	}{
		"and has it":                    {marchThe(24, 16, 0), "", "You can do that until March 25, 15:00 UTC.", true, "big"},
		"and hears nothing":             {marchThe(24, 16, 0), "", "You can do that until March 25, 15:00 UTC.", false, "small"},
		"and what was noted comes back": {marchThe(24, 16, 0), "nothing", "You can do that until March 25, 15:00 UTC.", false, "small; then nothing"},
		"on the last day":               {marchThe(31, 12, 0), "", "You can do that until April 1, 00:00 UTC.", true, "big"},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			whoPays(t, "small", func(t *testing.T, b *buyer) {
				b.itIs(one.at)
				if one.noted != "" {
					b.hasNoted(one.noted)
				}
				b.paysWith(b.standing(0).Customer, stripetest.Asks)
				had := b.paid()
				invoice := b.chooses(ada, "big").to
				if !strings.HasPrefix(invoice, "https://invoice.example/") {
					t.Fatalf("design E33 it leads to %q, want to the invoice", invoice)
				}
				b.is("design E33 until then it has", b.gets(0), onSmall)
				for _, path := range []string{thePlan, b.payFor("big")} {
					b.reads("design E33 "+path, b.opens(mia, path), theBank+" "+one.until, "Confirm the payment", "not: Upgrade and pay")
				}
				if one.noted != "" { // which still counts
					b.reads("design E30", b.opens(ada, thePlan), "From April 1 it is the Start plan.")
				}
				if g := b.asksAt(0, mia, "POST", b.payFor("big"), nil); g.to != invoice {
					t.Errorf("design E33 the button leads to %q, want to the same page %q", g.to, invoice)
				}
				if one.answers {
					b.must(b.stripe.Pays(invoice, ""))
					b.hearsAll()
				} else {
					b.itIs(one.at.Add(24 * time.Hour))
				}
				b.lastsUntilDone()
				b.is("design E33 after it Stripe has", b.stripeHas(), one.has)
				b.reads("design E33 after it", b.opens(ada, thePlan), "not: "+theBank)
				if taken := b.paid() > had; taken != one.answers {
					t.Errorf("PAY-AC13 confirmed is %v, and taken is %d", one.answers, b.paid()-had)
				}
				b.is("design E33 left to be done is", b.changing().Kind, "")
			})
		})
	}
}

// TestAnotherChoiceWhileTheBankWaits is the one that holds: the payment that waited can't be made
// any more, and from the 1st on it is what was chosen last.
func TestAnotherChoiceWhileTheBankWaits(t *testing.T) { // PAY-AC14, design E30, E33
	t.Parallel()
	whoPays(t, "small", func(t *testing.T, b *buyer) {
		b.startHasRoom()
		b.paysWith(b.standing(0).Customer, stripetest.Asks)
		had, invoice := b.paid(), b.chooses(ada, "big").to
		b.reads("design E30", b.chooses(mia, "start"), "From April 1 it is the Start plan.", "not: "+theBank)
		b.is("design E30 Stripe has", b.stripeHas(), "small; then nothing")
		if err := b.stripe.Pays(invoice, ""); err == nil {
			t.Error("design E33 the bigger plan can still be paid")
		}
		if n := b.paid() - had; n != 0 {
			t.Errorf("design E33 taken is %d", n)
		}
	})
}

// TestStripeIsAwayForABiggerPlan: nothing is taken, now or once it is back. Where it can't be reached nothing was asked of
// it: no sum is named, and nobody hears of it later. Where it was asked for the plan and didn't answer, that is being
// confirmed for a minute, for whoever comes and whatever is pressed, and the first owner who comes then reads once that it
// could not be done.
func TestStripeIsAwayForABiggerPlan(t *testing.T) { // PAY-AC10, PAY-AC13, design E2, E7
	t.Parallel()
	for what, one := range map[string]struct{ match, says string }{"it can't be reached": {"* *", "not: " + notDone}, "it changes nothing": {"POST *", notDone}} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			whoPays(t, "small", func(t *testing.T, b *buyer) {
				_, form, _ := b.offered(ada, "big")
				had := b.paid()
				mended := b.stripe.Breaks(one.match, stripetest.Away)
				if one.says == notDone {
					for range 2 {
						for _, g := range []got{b.sends(ada, "big", form), b.sends(mia, "big", form), b.opens(ada, thePlan), b.opens(mia, thePlan)} {
							b.reads("design E7 in the first minute", g, payingYet, "not: "+notDone, "not: "+noSumNow, "not: plan now")
						}
						b.goes(20 * time.Second)
					}
				} else {
					for _, g := range []got{b.opens(ada, b.payFor("big")), b.sends(ada, "big", form)} {
						b.reads("design E7", g, "Upgrade to the Big plan", noSumNow, "Try again", "not: Upgrade and pay", "not: plan now")
					}
				}
				b.is("PAY-AC10 it has", b.gets(0), onSmall)
				mended()
				b.goes(2 * time.Minute)
				b.hearsAll()
				b.is("PAY-AC13 with Stripe back it has", b.stripeHas(), "small")
				b.reads("design E7 the first owner who comes", b.opens(mia, thePlan), one.says)
				b.reads("design E7 it was said", b.opens(ada, thePlan), "not: "+notDone)
				if n := b.paid() - had; n != 0 || b.changing().Key != "" {
					t.Errorf("PAY-AC13 taken is %d, and left to be done is %+v", n, b.changing())
				}
			})
		})
	}
}

// TestWhileAMonthIsUnpaidThereIsNoChoice: the page of a plan says so and has no button, and what is
// sent all the same does nothing.
func TestWhileAMonthIsUnpaidThereIsNoChoice(t *testing.T) { // PAY-R12, design E30
	t.Parallel()
	whoPays(t, "small", func(t *testing.T, b *buyer) {
		b.startHasRoom()
		b.paysWith(b.standing(0).Customer, stripetest.Poor)
		b.itIs(aprilThe(2, 12, 0))
		for _, short := range []string{"big", "start"} {
			b.reads("PAY-R12 "+short, b.opens(ada, b.payFor(short)), "A payment is missing. Until it is paid, nothing else can be chosen.", "Cancel", "not: Upgrade and pay", "not: Go down on")
			if g := b.asksAt(0, ada, "POST", b.payFor(short), url.Values{"offer": {"zz"}}); g.to != thePlan {
				t.Errorf("PAY-R12 %s that is sent leads to %d, %q", short, g.code, g.to)
			}
		}
		b.keeps(ada)
		b.is("PAY-R12 Stripe has", b.stripeHas(), "small")
		b.is("PAY-R12 left to be done is", b.changing().Kind, "")
	})
}

// TestAChoiceOutOfACopy is done where nothing newer can hold: within a day of the copy, and while
// Stripe has what it was chosen from, with nothing noted.
func TestAChoiceOutOfACopy(t *testing.T) { // PAY-AC32, design E24, E34
	t.Parallel()
	for what, one := range map[string]struct {
		copied time.Duration // ago
		held   string
		noted  string
		has    string
	}{
		"of this morning":                {23 * time.Hour, "big", "", "big; then small"},
		"of the day before":              {25 * time.Hour, "big", "", "big"},
		"it was chosen from another":     {time.Hour, "small", "", "big"},
		"something else was noted since": {time.Hour, "big", "nothing", "big; then nothing"},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			whoPays(t, "big", func(t *testing.T, b *buyer) {
				if one.noted != "" {
					b.hasNoted(one.noted)
				}
				b.by(func(m *service.Main) error {
					return m.KeepPaidChange(b.ids[0], service.PaidChange{Key: "zz-copy", Kind: service.ChangeLess, Plan: b.product["small"], After: b.pricesOf("small"),
						Held: b.pricesOf(one.held), Turn: aprilThe(1, 10, 0), CopiedAt: b.now().Add(-one.copied)})
				})
				b.r.LookAtStripe(t.Context())
				b.lastsUntilDone()
				b.is("PAY-AC32 Stripe has", b.stripeHas(), one.has)
				b.is("PAY-AC32 left to be done is", b.changing().Kind, "")
			})
		})
	}
}

// TestAPurchaseTakesBackWhatWasNotedInTheSameSecond: what was noted a moment before is
// the older one, and gives way.
func TestAPurchaseTakesBackWhatWasNotedInTheSameSecond(t *testing.T) { // PAY-AC13, PAY-R8, design E30
	t.Parallel()
	for _, one := range []struct{ name, has, noted, then string }{
		{"a bigger plan over an end", "small", "nothing", "big"},
		{"a bigger plan over a stopped extra, which stays stopped", "small mail", "small", "big mail; then big"},
	} {
		t.Run(one.name, func(t *testing.T) {
			t.Parallel()
			whoPays(t, one.has, func(t *testing.T, b *buyer) {
				b.goesTo(b.now().Truncate(time.Second).Add(1100 * time.Millisecond))
				b.hasNoted(one.noted)
				b.goesTo(b.now().Truncate(time.Second).Add(800 * time.Millisecond))
				b.chooses(ada, "big")
				b.is("PAY-AC13 Stripe has", b.stripeHas(), one.then)
			})
		})
	}
}
