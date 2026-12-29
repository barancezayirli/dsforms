package main

import (
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// A payment that failed, as its owners see it (T27 of phase 3): the notice on every page, the page
// on which it is put right, and what is said once it is. When Stripe is asked, and the emails, are
// in internal/hosted/failed_test.go. What is expected comes from planning/specs/payments.md, the
// design's E11, E22, E28, E32 and E33, the epic's T27 and the drawings named plan.failed.* in
// planning/design/batch-2 and batch-8. What a page says of a dispute, and of a payment that the
// bank wants confirmed, isn't drawn: of those the tests want what it has to say, not its words.
// The driver begins in hosted_counter_test.go. Every name, number and price is made up.

const (
	fixAt       = "/plan/fix"      // the page. Sent to, it has the bank asked again
	otherCardAt = "/plan/fix/card" // leads to Stripe's page of the card, and from there back to fixAt

	fixIt       = "Fix payment"
	sameCard    = "Try this card again"
	anotherCard = "Pay with another card"

	itWasReceived = "Payment received. Thank you, nothing else to do."
	ofFebruary    = "The payment of February 1 did not go through. Fix it before February 15."
)

// aFailedOne is the counter an hour after the bank said no to the payment of February 1, and Ada.
func aFailedOne(t *testing.T, with stripetest.Card, shorts ...string) (*counter, *visitor) {
	t.Helper()
	c := aCounter(t, utc(time.January, 22, 12, 0))
	c.beginsToPay(stripetest.Good, shorts...)
	c.paysNextWith(with)
	c.turnsTo(utc(time.February, 1, 12, 0))
	return c, c.forYears(c.ada)
}

// goesTo is the service at a later moment, with the night before it.
func (c *counter) goesTo(day time.Time) {
	c.t.Helper()
	c.turnsTo(day)
	c.behind.Round(c.t.Context())
	c.settled()
}

// fix is the page on which a payment is put right.
func (c *counter) fix(v *visitor) answer {
	c.t.Helper()
	return plainly(mainOf(must(c.t, v.at(fixAt), http.StatusOK)))
}

// warned is whether a page has the notice that leads there, and fails where it has two.
func warned(t *testing.T, a answer) bool {
	t.Helper()
	n := 0
	for _, one := range strings.Split(notices(a), " | ") {
		if strings.Contains(one, fixIt) || strings.Contains(one, "did not go through") {
			n++
		}
	}
	if n > 1 {
		t.Errorf("plan.failed.notice %s has it %d times", a.path, n)
	}
	return n > 0
}

// toAnotherCard presses the button for it, and gives Stripe's page and the way back from it.
func (c *counter) toAnotherCard(v *visitor) (page, back string) {
	c.t.Helper()
	a := v.press(c.fix(v), anotherCard, nil)
	if a.status != http.StatusSeeOther || !strings.HasPrefix(a.to, "https://card.example/p/") {
		c.t.Fatalf("design E11 %q is answered %d, to %q, want to Stripe's page of the card by 303", anotherCard, a.status, a.to)
	}
	back = c.cardLeadsTo()
	if !strings.HasPrefix(back, c.site+rootOf(c.acme)+"/admin"+fixAt) {
		c.t.Fatalf("design E11 Stripe's page leads back to %q, want to the page that this began on", back)
	}
	return a.to, back
}

// tries are how often the bank was asked for money.
func (c *counter) tries() int { c.t.Helper(); return len(c.chargedTo()) }

// isRight fails unless the payment is made, once, and nothing is left of its trouble.
func (c *counter) isRight(what string, cards []string, all ...*visitor) {
	c.t.Helper()
	if got := c.chargedTo(); !slices.Equal(got, cards) {
		c.t.Errorf("PAY-R14 %s the cards were asked %q, want %q", what, got, cards)
	}
	for _, v := range all {
		if a := v.at("/forms"); warned(c.t, a) {
			c.t.Errorf("PAY-AC28 %s an owner still has the notice: %q", what, notices(a))
		}
	}
	if rows := c.bill(all[0]).invoiceRows(); len(rows) == 0 || !strings.HasPrefix(rows[0].says, "February 1, 2027 ") || !strings.HasSuffix(rows[0].says, " paid") || strings.HasSuffix(rows[0].says, "not paid") {
		c.t.Errorf("PAY-AC28 %s the invoices are %q, want February paid", what, saidOf(rows))
	}
}

// ---- the notice ----

// TestEveryPageTellsTheOwnersOfAFailedPayment, and no page an admin or a member. The other
// organization that Ada owns has none, and once it is paid nobody has one.
func TestEveryPageTellsTheOwnersOfAFailedPayment(t *testing.T) { // PAY-AC26, PAY-AC28, plan.failed.notice
	t.Parallel()
	c, ada := aFailedOne(t, stripetest.Refused, "small", "mail")
	mia := c.anotherForYears()
	c.joinsAs(c.jon, c.acme, c.ada, roles.Admin)
	c.joinsAs(c.ada, c.box, c.ben, roles.Owner)
	jon, elsewhere := c.forYears(c.jon), c.forYears(c.ada)
	elsewhere.root = rootOf(c.box)
	paths := oneOfEach(t, ada, c.table(c.acme))
	if len(paths) < 20 || !slices.Contains(paths, ada.root+"/admin"+fixAt) {
		t.Fatalf("PAY-AC26 the pages lead to %d of them, and to the one that puts it right: %v", len(paths), slices.Contains(paths, ada.root+"/admin"+fixAt))
	}
	c.settled()
	shown := 0
	for _, path := range paths {
		a := plainly(ada.get(path))
		if strings.HasSuffix(path, fixAt) { // which says it all itself
			if warned(t, a) {
				t.Errorf("plan.failed.pay the page that puts it right leads to itself")
			}
			continue
		}
		if !strings.Contains(a.body, `<aside class="sidebar"`) {
			continue // a file, or a page of nobody's
		}
		shown++
		if !warned(t, a) {
			t.Errorf("PAY-AC26 %s has no notice of it", path)
			continue
		}
		box := notice(t, a, ofFebruary)
		if to := box.link(t, fixIt); to != ada.root+"/admin"+fixAt {
			t.Errorf("plan.failed.notice on %s it leads to %q", path, to)
		}
	}
	if shown < 20 {
		t.Errorf("PAY-AC26 only %d pages were looked at", shown)
	}
	if !warned(t, mia.at("")) {
		t.Error("PAY-AC26 the other owner has no notice of it")
	}
	quiet := func(what string, v *visitor) {
		t.Helper()
		for _, path := range oneOfEach(t, v, c.table(strings.TrimPrefix(v.root, "/o/"))) {
			if a := plainly(v.get(path)); warned(t, a) || strings.Contains(a.words, "February 15") {
				t.Errorf("PAY-AC26 %s has it on %s: %q", what, path, notices(a))
			}
		}
	}
	quiet("an admin", jon)
	c.becomes(c.jon, c.acme, roles.Member)
	quiet("a member", jon)
	quiet("another organization of hers", elsewhere)

	// Who owns it is asked at each page, not kept from the day it failed.
	c.becomes(c.jon, c.acme, roles.Owner)
	c.becomes(c.mia, c.acme, roles.Member)
	if !warned(t, jon.at("/forms")) || warned(t, mia.at("/forms")) {
		t.Error("PAY-AC26 whoever owns it now has no notice, or who doesn't any more has one")
	}

	page, back := c.toAnotherCard(ada)
	c.stripe.Picks(page, stripetest.Slow)
	c.comes(ada, back)
	quiet("Ada, with it paid,", ada)
	quiet("Jon, with it paid,", jon)
}

// ---- the page ----

// next are the lines below "What happens next".
func next(t *testing.T, a answer) string {
	t.Helper()
	_, after, is := strings.Cut(a.reads(), "What happens next")
	if !is {
		t.Fatalf("plan.failed.pay nothing is said of what happens next: %.600s", a.reads())
	}
	return after
}

// TestThePageThatPutsAPaymentRight, with the days of UTC, and what has been by then as something
// that has been.
func TestThePageThatPutsAPaymentRight(t *testing.T) { // PAY-AC26, PAY-R12, design E11, E30, plan.failed.pay
	t.Parallel()
	c, ada := aFailedOne(t, stripetest.Refused, "small", "mail")
	c.sets("small", withNone) // so that email alone stops, as in the drawing. What else can: hosted_stops_test.go
	const (
		failed  = "February 1 The payment failed. Everything still works."
		again   = "February 8 We try again."
		theLast = "February 15 Acme zz-acme goes to the Start plan. Email stops. Nothing is deleted."
	)
	a := c.fix(ada)
	a.saysAll(t, "plan.failed.pay", "Fix your payment", "The bank said no to Visa ending in 0341 on February 1.")
	c.is("plan.failed.pay open is", a.said(t, "Open"), "$18.00")
	c.is("plan.failed.pay the card is", a.said(t, "Card"), "Visa ending in 0341")
	if got := buttonsOf(a); !slices.Equal(got, []string{anotherCard, sameCard}) {
		t.Errorf("plan.failed.pay it has the buttons %q", got)
	}
	says := next(t, a)
	if one, two, three := strings.Index(says, failed), strings.Index(says, again), strings.Index(says, theLast); one < 0 || two < one || three < two {
		t.Errorf("plan.failed.pay what happens next is %q, want %q, %q, %q", says, failed, again, theLast)
	}
	c.is("PAY-AC26 all the while it has", c.has(c.acme), "Small with 470 emails")
	if bill := c.bill(ada); bill.buttonOf(cancelPlan) == nil {
		t.Errorf("design E30 while it is unpaid the plan can't be cancelled: %q", buttonsOf(bill))
	}

	c.goesTo(utc(time.February, 9, 12, 0))
	a = c.fix(ada)
	says = next(t, a)
	if !strings.Contains(says, theLast) || strings.Contains(says, "We try again") {
		t.Errorf("design E11 on the ninth, once it was tried again, what happens next is %q", says)
	}
	if got := buttonsOf(a); !slices.Equal(got, []string{anotherCard, sameCard}) {
		t.Errorf("design E11 on the ninth it has the buttons %q", got)
	}
	if !warned(t, ada.at("")) {
		t.Error("PAY-AC26 on the ninth there is no notice")
	}
}

// TestWithNoBrandAndNoDigitsThereIsNoGap, neither on the page nor in the notice.
func TestWithNoBrandAndNoDigitsThereIsNoGap(t *testing.T) { // PAY-AC26, plan.failed.pay
	t.Parallel()
	c, ada := aFailedOne(t, stripetest.PoorLink, "small")
	a := c.fix(ada)
	if !regexp.MustCompile(`The bank said no( to (Link|the payment|your payment|your card))? on February 1\.`).MatchString(a.reads()) {
		t.Errorf("PAY-AC26 it says %.400s", a.reads())
	}
	a.saysNone(t, "PAY-AC26", "ending in", "  ", " .", " ,", "no to on", "unknown", "%!")
	if got := buttonsOf(a); len(got) != 2 || got[0] != anotherCard {
		t.Errorf("plan.failed.pay it has the buttons %q", got)
	}
	notice(t, plainly(ada.at("")), ofFebruary)
}

// TestThereIsNothingToPutRight: with all paid, with nothing ever paid and once the plan has ended
// the page leads on, and what its buttons send does nothing at Stripe.
func TestThereIsNothingToPutRight(t *testing.T) { // PAY-AC28, PAY-R14
	t.Parallel()
	for what, makes := range map[string]func(t *testing.T) (*counter, *visitor){
		"nothing was ever paid": func(t *testing.T) (*counter, *visitor) {
			c := aCounter(t, aMarchDay)
			return c, c.forYears(c.ada)
		},
		"all is paid": func(t *testing.T) (*counter, *visitor) {
			c := aPayingOne(t, aMarchDay, "small")
			return c, c.forYears(c.ada)
		},
		"the plan has ended": func(t *testing.T) (*counter, *visitor) {
			c, ada := aFailedOne(t, stripetest.Refused, "small")
			c.goesTo(utc(time.February, 16, 12, 0))
			return c, ada
		},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			c, ada := makes(t)
			had, changed := c.has(c.acme), c.changesThere()
			for how, a := range map[string]answer{"opened": ada.get(ada.root + "/admin" + fixAt), "the same card": ada.post(ada.root+"/admin"+fixAt, nil), "another card": ada.post(ada.root+"/admin"+otherCardAt, nil)} {
				if a.status != http.StatusSeeOther || !strings.HasPrefix(a.to, ada.root+"/admin/plan") || strings.HasPrefix(a.to, ada.root+"/admin"+fixAt) {
					t.Errorf("PAY-AC28 %s, %s: answered %d, to %q, want on to the plan or its payments", what, how, a.status, a.to)
				}
				plainly(c.lands(ada, a)).saysNone(t, "PAY-AC28 "+what+", "+how, itWasReceived, "said no", "What happens next")
			}
			if n := c.changesThere() - changed; n != 0 || c.has(c.acme) != had {
				t.Errorf("PAY-R14 %s, and Stripe was changed %d times; it has %s", what, n, c.has(c.acme))
			}
		})
	}
}

// ---- putting it right ----

// TestPaidOnTheThirteenthDayWithAnotherCard: they come back to "Payment received", all is as it
// was, and that card pays the next month. It is so with the news of the card before them, and a
// page that is opened again asks nobody for money.
func TestPaidOnTheThirteenthDayWithAnotherCard(t *testing.T) { // PAY-AC28, PAY-R14, design E11, plan.failed.fixed
	t.Parallel()
	for _, told := range []bool{false, true} {
		t.Run(fmt.Sprint("told ", told), func(t *testing.T) {
			t.Parallel()
			c, ada := aFailedOne(t, stripetest.Refused, "small", "mail")
			mia := c.anotherForYears()
			c.goesTo(utc(time.February, 14, 10, 0))
			page, back := c.toAnotherCard(ada)
			c.stripe.Picks(page, stripetest.Slow)
			if told {
				c.takesOver()
				c.settled()
			}
			a := c.comes(ada, back)
			if a.path != ada.root+"/admin"+billingAt {
				t.Errorf("plan.failed.fixed they end on %s, want on the page of the payments", a.path)
			}
			notice(t, a, itWasReceived)
			c.is("plan.failed.fixed the card is", mainOf(a).said(t, "Card"), "Visa ending in 7726")
			cards := []string{"4242", "0341 no", "0341 no", "7726"}
			c.isRight("on the thirteenth", cards, ada, mia)
			again := c.comes(ada, back) // the browser goes back to it, or opens it again
			mainOf(again).saysNone(t, "PAY-AC28 opened again", "said no", "What happens next")
			c.isRight("opened again", cards, ada, mia)
			c.is("PAY-AC28 it has", c.has(c.acme), "Small with 470 emails")

			c.goesTo(utc(time.February, 20, 12, 0))
			c.is("PAY-AC28 past the two weeks it has", c.has(c.acme), "Small with 470 emails")
			c.goesTo(utc(time.March, 1, 12, 0))
			if got := c.chargedTo(); !slices.Equal(got, append(cards, "7726")) {
				t.Errorf("PAY-AC28 with March the cards were asked %q", got)
			}
			if warned(t, ada.at("")) {
				t.Error("PAY-AC28 with March paid there is a notice")
			}
		})
	}
}

// TestTheOtherCardIsRefusedToo: the page says so of that card, everything still works, and the two
// weeks are the same. Back without another card nobody is asked for money.
func TestTheOtherCardIsRefusedToo(t *testing.T) { // PAY-AC26, PAY-R14, design E11
	t.Parallel()
	c, ada := aFailedOne(t, stripetest.Refused, "small", "mail")
	_, back := c.toAnotherCard(ada)
	c.comes(ada, back)
	if got := c.chargedTo(); !slices.Equal(got, []string{"4242", "0341 no"}) {
		t.Errorf("PAY-R14 back without another card the cards were asked %q", got)
	}
	c.fix(ada).saysAll(t, "design E11 back without another card", "The bank said no to Visa ending in 0341 on February 1.")

	c.goesTo(utc(time.February, 5, 12, 0))
	page, back := c.toAnotherCard(ada)
	c.stripe.Picks(page, stripetest.Poor)
	for n := range 3 { // and the page opened again
		a := c.comes(ada, back)
		if a.path != ada.root+"/admin"+fixAt {
			t.Errorf("design E11 refused, they end on %s", a.path)
		}
		a.saysAll(t, "design E11 refused", "The bank said no to Visa ending in 9995")
		a.saysNone(t, "design E11 refused", itWasReceived)
		if got := c.chargedTo(); !slices.Equal(got, []string{"4242", "0341 no", "9995 no"}) {
			t.Errorf("PAY-R14 opened %d times, the cards were asked %q", n+1, got)
		}
	}
	a := c.fix(ada)
	c.is("design E11 the card is", a.said(t, "Card"), "Visa ending in 9995")
	if says := next(t, a); !strings.Contains(says, "February 15 Acme zz-acme goes to the Start plan") {
		t.Errorf("design E11 what happens next is %q", says)
	}
	c.is("PAY-AC26 it has", c.has(c.acme), "Small with 470 emails")
}

// TestTheNewsOfACardAndItsOwner come one after the other, or at once: the bank is asked once in
// all. Whoever comes back reads what became of it, also where the news was first. Who stays away
// has it in the notice, which goes once it is paid.
func TestTheNewsOfACardAndItsOwner(t *testing.T) { // PAY-AC28, PAY-R14, design E11
	t.Parallel()
	for card, says := range map[stripetest.Card]string{stripetest.Slow: "7726", stripetest.Poor: "9995 no"} {
		for _, how := range []string{"news first", "owner first", "at once", "never back"} {
			t.Run(says+", "+how, func(t *testing.T) {
				t.Parallel()
				c, ada := aFailedOne(t, stripetest.Refused, "small")
				mia := c.anotherForYears()
				c.goesTo(utc(time.February, 11, 12, 0))
				page, back := c.toAnotherCard(ada)
				c.stripe.Picks(page, card)
				comes := func() answer { return ada.get(strings.TrimPrefix(back, c.site)) }
				var a answer
				switch how {
				case "news first":
					c.takesOver()
					c.settled()
					a = comes()
				case "owner first":
					a = comes()
					c.takesOver()
				case "at once":
					for _, one := range c.stripe.News() {
						c.hears(one)
					}
					a = atOnce(comes, func() answer { c.behind.LookAtStripe(t.Context()); return answer{} })[0]
				case "never back":
					c.takesOver()
				}
				c.settled()
				if how != "never back" {
					a = plainly(ada.lands(a))
					if card == stripetest.Slow {
						notice(t, a, itWasReceived)
					} else {
						a.saysAll(t, "design E11 "+how, "The bank said no to Visa ending in 9995")
						a.saysNone(t, "design E11 "+how, itWasReceived)
					}
				}
				for day := 12; day <= 13; day++ {
					c.goesTo(utc(time.February, day, 12, 0))
				}
				cards := []string{"4242", "0341 no", "0341 no", says}
				if card == stripetest.Slow {
					c.isRight(how, cards, ada, mia)
					return
				}
				if got := c.chargedTo(); !slices.Equal(got, cards) {
					t.Errorf("PAY-R14 %s the cards were asked %q, want %q", how, got, cards)
				}
				notice(t, plainly(mia.at("/forms")), ofFebruary)
				c.fix(ada).saysAll(t, "design E11 "+how, "The bank said no to Visa ending in 9995")
			})
		}
	}
}

// TestTheSameCardIsTriedAtEachPress: the bank is asked anew by a page that was opened anew, and
// once by two clicks. When it says yes, it is paid.
func TestTheSameCardIsTriedAtEachPress(t *testing.T) { // PAY-AC28, PAY-R14, plan.failed.pay
	t.Parallel()
	c, ada := aFailedOne(t, stripetest.Refused, "small")
	for n := range 3 {
		path, form := ada.fills(c.fix(ada), sameCard, nil)
		press := func() answer { return ada.post(path, form) }
		before := c.tries()
		for _, a := range atOnce(press, press) {
			a = c.lands(ada, a)
			a.saysAll(t, "plan.failed.pay refused again", "The bank said no to Visa ending in 0341")
			a.saysNone(t, "plan.failed.pay refused again", itWasReceived)
		}
		if got := c.tries() - before; got != 1 {
			t.Errorf("plan.failed.pay two clicks on page %d asked the bank %d times, want once", n+1, got)
		}
		c.passes(time.Minute)
	}
	// The bank says yes from now on: another card of the same person, chosen at Stripe.
	page := c.toTheCard(ada)
	c.stripe.Picks(page, stripetest.Good)
	a := plainly(ada.lands(ada.press(c.fix(ada), sameCard, nil)))
	notice(t, a, itWasReceived)
	c.isRight("by the same card", []string{"4242", "0341 no", "0341 no", "0341 no", "0341 no", "4242"}, ada)
}

// TestTwoOwnersPutItRightAtTheSameMoment, one with another card and one with the card there is,
// and beside them our own try of the seventh day: February is paid once, and nobody is told that
// it failed.
func TestTwoOwnersPutItRightAtTheSameMoment(t *testing.T) { // PAY-AC28, PAY-R14
	t.Parallel()
	for _, day := range []time.Time{utc(time.February, 3, 12, 0), utc(time.February, 8, 11, 30)} {
		t.Run(day.Format("January 2"), func(t *testing.T) {
			t.Parallel()
			c, ada := aFailedOne(t, stripetest.Refused, "small")
			mia := c.anotherForYears()
			path, form := mia.fills(c.fix(mia), sameCard, nil)
			page, back := c.toAnotherCard(ada)
			c.stripe.Picks(page, stripetest.Good)
			c.itIs(day)
			got := atOnce(
				func() answer { return ada.get(strings.TrimPrefix(back, c.site)) },
				func() answer { return mia.post(path, form) },
				func() answer { return mia.post(path, form) },
				func() answer { c.behind.LookAtStripe(t.Context()); return answer{} },
			)
			for n, v := range []*visitor{ada, mia, mia} {
				a := c.lands(v, got[n])
				a.claims(t, "PAY-AC28 with two owners at once")
				a.saysNone(t, "PAY-AC28 with two owners at once", "said no")
			}
			c.takesOver()
			c.settled()
			c.isRight("by two at once", []string{"4242", "0341 no", "4242"}, ada, mia)
		})
	}
}

// TestStripeIsAwayWhileItIsPutRight: the page says what is known here, and of a press only what is
// true. What was taken with its answer lost is not taken again. Coming back asks Stripe once, so
// where that was in vain it is the news of the card that puts it right.
func TestStripeIsAwayWhileItIsPutRight(t *testing.T) { // PAY-AC28, PAY-R14, PAY-R16
	t.Parallel()
	for how, trouble := range awayFor {
		t.Run(how, func(t *testing.T) {
			t.Parallel()
			c, ada := aFailedOne(t, stripetest.Refused, "small")
			page, back := c.toAnotherCard(ada)
			open := c.fix(ada)
			mended := c.stripe.Breaks("* *", trouble)
			a := c.fix(ada)
			a.saysAll(t, "plan.failed.pay", "Fix your payment", "The bank said no to Visa ending in 0341 on February 1.", "February 15")
			for _, press := range []func() answer{
				func() answer { return ada.press(open, sameCard, nil) },
				func() answer { return ada.press(open, anotherCard, nil) },
				func() answer { return ada.get(strings.TrimPrefix(back, c.site)) },
			} {
				a := plainly(must(t, ada.lands(press()), http.StatusOK))
				a.saysNone(t, "PAY-R16", itWasReceived, "said no to Visa ending in 4242", "Nothing was paid", "was not paid", "Stripe")
				a.saysAll(t, "PAY-R16", "right now")
			}
			mended()
			c.stripe.Picks(page, stripetest.Good)
			c.takesOver() // the news of the card
			c.settled()
			a = c.comes(ada, back)
			a.saysNone(t, "PAY-AC28 with Stripe back", "said no", "right now", "What happens next")
			if warned(t, a) || warned(t, ada.at("/forms")) {
				t.Errorf("PAY-AC28 with Stripe back there is still a notice: %q", notices(a))
			}
			if got := c.chargedTo(); got[len(got)-1] != "4242" || slices.Contains(got[2:len(got)-1], "4242") {
				t.Errorf("PAY-R14 the cards were asked %q, want the new one once", got)
			}
		})
	}
	// Stripe answers, but for the one request that takes the money.
	for how, trouble := range awayFor {
		t.Run("to pay "+how, func(t *testing.T) {
			t.Parallel()
			c, ada := aFailedOne(t, stripetest.Refused, "small")
			page, back := c.toAnotherCard(ada)
			c.stripe.Picks(page, stripetest.Good)
			mended := c.stripe.Breaks("POST /v1/invoices/*/pay", trouble)
			a := c.lands(ada, ada.get(strings.TrimPrefix(back, c.site)))
			if trouble != stripetest.Garbled { // which does what it was asked
				a.saysAll(t, "PAY-R16", "right now")
				a.saysNone(t, "PAY-R16", itWasReceived, "said no to Visa ending in 4242")
			}
			mended()
			c.takesOver() // the news of the card
			c.settled()
			a = plainly(ada.lands(ada.get(strings.TrimPrefix(back, c.site))))
			a.saysNone(t, "PAY-AC28 opened again", "said no", "right now")
			c.isRight("opened again", []string{"4242", "0341 no", "4242"}, ada)
		})
	}
	t.Run("the answer is lost", func(t *testing.T) {
		t.Parallel()
		c, ada := aFailedOne(t, stripetest.Refused, "small")
		c.stripe.Picks(c.toTheCard(ada), stripetest.Good)
		open := c.fix(ada)
		c.stripe.Meets("POST /v1/invoices/*/pay", stripetest.Lost)
		a := c.lands(ada, ada.press(open, sameCard, nil))
		a.saysNone(t, "PAY-R14 with the answer lost", "said no", "Nothing was paid", "was not paid", "not paid")
		ada.lands(ada.press(open, sameCard, nil)) // pressed again on the page they had
		c.isRight("with the answer lost", []string{"4242", "0341 no", "4242"}, ada)
	})
}

// ---- when nobody did ----

// TestAfterTheTwoWeeksEverythingStays: the first plan, with more forms than it allows, which all
// stay and work. The notice is gone, and nothing is charged for March.
func TestAfterTheTwoWeeksEverythingStays(t *testing.T) { // PAY-AC27, PAY-R12, PAY-R14
	t.Parallel()
	c, ada := aFailedOne(t, stripetest.Refused, "small", "mail")
	for n := range 6 { // the first plan has three
		c.addsForm(c.acme, store.Form{ID: fmt.Sprint("zz-more-", n), Name: "More"})
	}
	c.goesTo(utc(time.February, 15, 10, 58))
	c.is("PAY-AC27 two minutes before it has", c.has(c.acme), "Small with 470 emails")
	before := c.holds(ada)
	if !warned(t, ada.at("")) {
		t.Error("PAY-AC26 two minutes before there is no notice")
	}
	c.goesTo(utc(time.February, 15, 11, 2))
	c.is("PAY-AC27 with the two weeks over it has", c.has(c.acme), onStart)
	c.is("PAY-AC27 of its own it has", c.holds(ada), before)
	if a := ada.at(""); warned(t, a) {
		t.Errorf("PAY-AC27 with the two weeks over there is a notice: %q", notices(a))
	}
	bill := c.bill(ada)
	bill.saysAll(t, "PAY-AC27", "is on the Start plan.")
	bill.saysNone(t, "PAY-AC27", "every month", "Next payment", itWasReceived)
	c.is("PAY-AC27 February is", bill.invoiceRows()[0].says, "February 1, 2027 $18.00 closed")
	for n := range 6 {
		if a := c.browser().post("/f/"+fmt.Sprint("zz-more-", n), url.Values{"email": {"lead@people.example"}, "message": {"hello"}}); a.status >= 400 {
			t.Errorf("PAY-R12 form %d answers %d", n, a.status)
		}
	}
	c.settled()
	c.goesTo(utc(time.March, 2, 12, 0))
	if got := c.chargedTo(); !slices.Equal(got, []string{"4242", "0341 no", "0341 no"}) {
		t.Errorf("PAY-AC27 the cards were asked %q", got)
	}
}

// ---- what isn't like the others ----

// TestTheBankWantsItConfirmed: the button leads to Stripe's page of that invoice, no card is said
// to be refused, and confirmed there it is right.
func TestTheBankWantsItConfirmed(t *testing.T) { // PAY-AC26, PAY-AC28, design E33
	t.Parallel()
	c, ada := aFailedOne(t, stripetest.Asks, "small", "mail")
	if !warned(t, ada.at("")) {
		t.Error("PAY-AC26 there is no notice of it")
	}
	a := c.fix(ada)
	a.saysAll(t, "design E33", "Fix your payment", "February 15", "Nothing is deleted")
	a.saysNone(t, "design E33", "said no", sameCard, "invoice.example")
	c.is("design E33 open is", a.said(t, "Open"), "$18.00")
	f := a.formTo("/admin" + fixAt)
	if f == nil || !regexp.MustCompile(`(?i)\bconfirm\b`).MatchString(a.reads()) {
		t.Fatalf("design E33 nobody is asked to confirm it: %q, %.500s", buttonsOf(a), a.reads())
	}
	got := ada.post(ada.root+"/admin"+fixAt, nil)
	if got.status != http.StatusSeeOther || !strings.HasPrefix(got.to, "https://invoice.example/") {
		t.Fatalf("design E33 it is answered %d, to %q, want to Stripe's page of the invoice by 303", got.status, got.to)
	}
	c.must(c.stripe.Pays(got.to, "")) // confirmed at the bank
	c.takesOver()
	c.settled()
	c.is("design E33 confirmed, it has", c.has(c.acme), "Small with 470 emails")
	if a := ada.at(""); warned(t, a) {
		t.Errorf("design E33 confirmed, and there is a notice: %q", notices(a))
	}
	if to := ada.get(ada.root + "/admin" + fixAt).to; to == "" {
		t.Error("design E33 confirmed, and the page asks for it still")
	}
}

// TestADisputeIsSaidAsOne: the owners read of it on every page and until when all works. Nothing
// is to be paid, so there is no button for it.
func TestADisputeIsSaidAsOne(t *testing.T) { // PAY-R13, PAY-D10, design E32
	t.Parallel()
	c, ada := aFailedOne(t, stripetest.Disputed, "small", "mail")
	c.joinsAs(c.jon, c.acme, c.ada, roles.Admin)
	isOne := regexp.MustCompile(`(?i)\bdisputed?\b`)
	ofIt := func(a answer) (all []string) {
		for _, one := range strings.Split(notices(plainly(a)), " | ") {
			if isOne.MatchString(one) {
				all = append(all, one)
			}
		}
		return all
	}
	got := ofIt(ada.at("/forms"))
	if len(got) != 1 || !strings.Contains(got[0], "February 15") || strings.Contains(got[0], "did not go through") {
		t.Errorf("design E32 the notices of it are %q, want one, with the day", got)
	}
	if got := ofIt(c.forYears(c.jon).at("/forms")); len(got) != 0 {
		t.Errorf("PAY-AC26 an admin has %q", got)
	}
	a := c.fix(ada)
	if !isOne.MatchString(a.reads()) {
		t.Errorf("design E32 the page doesn't say what it is: %.500s", a.reads())
	}
	a.saysAll(t, "design E32", "February 15", "Start plan", "Nothing is deleted")
	a.saysNone(t, "design E32", "said no", "We try again", sameCard, anotherCard, "Open")
	asked := c.changesThere()
	c.lands(ada, ada.post(ada.root+"/admin"+fixAt, nil))
	if n := c.changesThere() - asked; n != 0 {
		t.Errorf("PAY-R14 of a payment that is disputed Stripe was changed %d times", n)
	}

	id := c.inStripe("GET", "disputes")["data"].([]any)[0].(map[string]any)["id"].(string)
	c.inStripe("POST", "disputes/"+id, "evidence[uncategorized_text]", "winning_evidence")
	c.goesTo(utc(time.February, 4, 12, 0))
	if got := ofIt(ada.at("/forms")); len(got) != 0 {
		t.Errorf("PAY-D10 it was won, and there is %q", got)
	}
	c.is("PAY-D10 it was won, and it has", c.has(c.acme), "Small with 470 emails")
}

// ---- without Stripe, and without its data ----

// TestWithoutStripeNobodyIsAskedForAPayment: also where something is left of a time with it: no
// word, and not one question to the database more. That there is no page is in hosted_billing_test.go.
func TestWithoutStripeNobodyIsAskedForAPayment(t *testing.T) { // PAY-R4, PAY-AC5
	t.Parallel()
	h := theService(t, withContact)
	h.isSoldWith(t, "Small (made up)")
	left := pay.Standing{Customer: "cus_madeup00000001", Subscription: "sub_madeup00000001", State: pay.Late, Prices: []pay.Price{{ID: "price_prod_b", Product: "prod_b", Sum: pay.Money{Amount: 1100, Currency: "usd"}}}, Failed: h.now().Add(-time.Hour), Asked: h.now()}
	// Cancelled too: the program doesn't start without Stripe where something paid goes on (design E31).
	left.NextAt = h.now().AddDate(0, 1, 0)
	if err := h.main.Settle(h.acme, left); err != nil {
		t.Fatal(err)
	}
	ada := h.as(h.ada, h.acme)
	for _, path := range oneOfEach(t, ada, h.table(h.acme)) {
		if a := plainly(ada.get(path)); warned(t, a) || strings.Contains(a.body, "/admin"+fixAt) {
			t.Errorf("PAY-R4 without Stripe %s tells of a payment: %q", path, notices(a))
		}
	}
	h.settled()
	asks := dbfail.Watch(t, h.main.DB())
	if n := asks.During(nil, func() { ada.at("/forms") }); n < 3 {
		t.Fatalf("a page asks %d things, so this tests nothing", n)
	}
	for _, one := range asks.Who() {
		if regexp.MustCompile(`(?i)\)\.(\w*standing|\w*payments?\w*|\w*subscription\w*|\w*checkout)\b`).MatchString(one) {
			t.Errorf("PAY-R4 without Stripe a page asks about payments: %s", one)
		}
	}
}

// TestTheDataOfAFailedPaymentCanNotBeRead: then no page says that it is paid, or that there is
// nothing to put right, and none is lost for want of the notice.
func TestTheDataOfAFailedPaymentCanNotBeRead(t *testing.T) { // PAY-AC26, GRD-AC25
	t.Parallel()
	c, ada := aFailedOne(t, stripetest.Refused, "small")
	c.settled()
	n := 0
	q := dbfail.Watch(t, c.main.DB())
	q.EachOf(t, 0, 1, func() {
		a := ada.get(ada.root + "/admin" + fixAt)
		n++
		if a.status < 300 && !strings.Contains(plainly(a).words, "The bank said no to Visa ending in 0341") || a.status >= 300 && a.status < 400 && strings.HasPrefix(a.to, ada.root) {
			t.Errorf("PAY-AC26 with its data refused the page is answered %d, to %q: %.300s", a.status, a.to, mainOf(a).words)
		}
		if strings.Contains(a.body, dbfail.Word) {
			t.Errorf("GRD-AC25 the page says why its data was refused: %.300s", a.body)
		}
	}, func(string) {})
	if n < 2 {
		t.Errorf("the page was opened %d times, so this tests nothing", n)
	}
}
