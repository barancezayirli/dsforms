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

	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/stripepay"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// The card that pays, and where the receipts go (T26 of phase 3), also once whoever chose them
// has left. A card is typed at Stripe alone. On the real one it was found that a card which is
// only added there pays nothing: it has to be chosen for the plan and saved, and the test Stripe
// does it the same way (Picks and Adds). The driver is in hosted_counter_test.go and
// hosted_billing_test.go.

// toTheCard presses the button for Stripe's page of the card, and gives its address.
func (c *counter) toTheCard(v *visitor) string {
	c.t.Helper()
	a := v.press(c.bill(v), changeCard, nil)
	if a.status != http.StatusSeeOther || !strings.HasPrefix(a.to, "https://card.example/p/") {
		c.t.Fatalf("PAY-AC24 %q is answered %d, to %q, want to Stripe's page of the card by 303: %.500s", changeCard, a.status, a.to, mainOf(a).words)
	}
	return a.to
}

// leadsBackFrom is where the last page of the card leads back to.
func (c *counter) leadsBackFrom(string) string {
	c.t.Helper()
	back := c.cardLeadsTo()
	if !strings.HasPrefix(back, c.site+"/o/") || !strings.Contains(back, "/admin"+billingAt) {
		c.t.Fatalf("PAY-AC24 Stripe's page leads back to %q, want to the page of the payment", back)
	}
	return back
}

// cardLeadsTo is the address that Stripe was given for the way back from its last page of a card.
func (c *counter) cardLeadsTo() string {
	c.t.Helper()
	for _, one := range slices.Backward(c.stripe.Asked()) {
		if one.Method == "POST" && one.Path == "/v1/billing_portal/sessions" {
			return one.Form.Get("return_url")
		}
	}
	c.t.Fatal("no page of the card was opened")
	return ""
}

// comesBack follows that link to the page at the end.
func (c *counter) comesBack(v *visitor) answer {
	c.t.Helper()
	return plainly(mainOf(must(c.t, v.lands(v.get(strings.TrimPrefix(c.leadsBackFrom(""), c.site))), http.StatusOK)))
}

// chargedTo are the ends of the cards that were asked for money, the oldest first, with "no"
// where the bank refused.
func (c *counter) chargedTo() (all []string) {
	c.t.Helper()
	rows, _ := c.inStripe("GET", "charges", "limit", "100")["data"].([]any)
	for _, one := range slices.Backward(rows) {
		is := one.(map[string]any)
		card, _ := is["payment_method_details"].(map[string]any)["card"].(map[string]any)
		says := fmt.Sprint(card["last4"])
		if is["paid"] != true {
			says += " no"
		}
		all = append(all, says)
	}
	return all
}

// aside is a second client of the same Stripe, for what another page does there meanwhile.
func (c *counter) aside() *stripepay.Client {
	c.t.Helper()
	client, err := stripepay.New(stripepay.Options{Key: stripetest.Key, Secret: stripetest.Secret, URL: "https://stripe.invalid", Direct: c.stripe.Transport(), Now: c.now})
	c.must(err)
	return client
}

// saysWhatToDo is that the card has to be chosen for the plan there, and saved.
var saysWhatToDo = regexp.MustCompile(`(?i)\bchoose\b[^.]*\bplan\b[^.]*\bsave\b`)

// neverChanged fails where a page says of the card what only Stripe can know.
func (a answer) neverChanged(t *testing.T, what string) {
	t.Helper()
	for _, one := range []string{"changed", "was saved", "new card is", "updated", "from now on", "is paid with your new"} {
		if strings.Contains(strings.ToLower(mainOfOr(a).words), one) {
			t.Errorf("PAY-AC24 %s the page says %q: %.500s", what, one, a.words)
		}
	}
}

// mainOfOr is mainOf for a whole page, and a piece of one as it is.
func mainOfOr(a answer) answer {
	if strings.Contains(a.body, "<html") {
		return mainOf(a)
	}
	return a
}

// TestTheNewCardPaysFromThenOn: whoever chose it on Stripe's page sees it as soon as they are
// back, before any news of Stripe, and the next month, a change and another try charge that one.
func TestTheNewCardPaysFromThenOn(t *testing.T) { // PAY-AC24, PAY-R6, design E8
	t.Parallel()
	c := aCounter(t, aMarchDay)
	_, subscription := c.beginsToPay(stripetest.Good, "small")
	ada := c.forYears(c.ada)
	a := c.bill(ada)
	c.is("plan.billing.extra the card is", a.said(t, "Card"), "Visa ending in 4242")
	if !saysWhatToDo.MatchString(a.reads()) {
		t.Errorf("PAY-AC24 nobody is told that the card has to be chosen for the plan there and saved: %.700s", a.reads())
	}
	c.stripe.Picks(c.toTheCard(ada), stripetest.Slow)
	a = c.comesBack(ada) // with no news yet
	c.is("PAY-AC24 back from Stripe the card is", a.said(t, "Card"), "Visa ending in 7726")
	a.saysNone(t, "PAY-AC24 back from Stripe", "4242")
	c.is("PAY-AC24 on the next page it is", c.bill(c.owner()).said(t, "Card"), "Visa ending in 7726")

	_, err := c.aside().Change(t.Context(), "zz-a-change", subscription, []string{c.price["big"]}, c.now())
	c.must(err)
	c.takesOver()
	c.turnsTo(utc(time.April, 1, 12, 0))
	if got, want := c.chargedTo(), []string{"4242", "7726", "7726"}; !slices.Equal(got, want) {
		t.Errorf("PAY-AC24 the first days, the change and the next month are charged to %q, want %q", got, want)
	}

	// A card that the bank refuses is chosen, and after the month was not paid another one.
	c.stripe.Picks(c.toTheCard(ada), stripetest.Refused)
	c.comesBack(ada)
	c.turnsTo(utc(time.May, 1, 12, 0))
	a = c.bill(ada)
	if rows := a.invoiceRows(); len(rows) == 0 || rows[0].says != "May 1, 2027 $33.00 not paid" {
		t.Fatalf("PAY-AC23 a month that was refused is %q", saidOf(rows))
	}
	c.is("PAY-AC24 the card is", a.said(t, "Card"), "Visa ending in 0341")
	c.stripe.Picks(c.toTheCard(ada), stripetest.Good)
	c.is("PAY-AC24 back from Stripe the card is", c.comesBack(ada).said(t, "Card"), "Visa ending in 4242")
	// What is open goes to that card: by the service, which tries a new one itself (T27), or else by
	// a try that is made at Stripe.
	for _, open := range c.inStripe("GET", "invoices", "subscription", subscription, "status", "open")["data"].([]any) {
		if got, err := c.aside().PayAgain(t.Context(), "zz-again", open.(map[string]any)["id"].(string)); err != nil || got.Outcome != pay.Done {
			t.Fatalf("PAY-AC24 another try ends with %+v, %v", got, err)
		}
	}
	if got, want := c.chargedTo(), []string{"4242", "7726", "7726", "0341 no", "4242"}; !slices.Equal(got, want) {
		t.Errorf("PAY-AC24 in all it is charged to %q, want %q", got, want)
	}
}

// TestBackWithoutANewCard: the old one pays, the page says so, and nothing says that anything was
// changed. A card that was only added there is none for the plan, and what to do is still said.
func TestBackWithoutANewCard(t *testing.T) { // PAY-AC24, PAY-R6
	t.Parallel()
	for what, does := range map[string]func(c *counter, page string){
		"after nothing at all":           func(*counter, string) {},
		"with a card that is only added": func(c *counter, page string) { c.stripe.Adds(page, stripetest.Slow) },
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			c := aPayingOne(t, aMarchDay, "small")
			ada := c.forYears(c.ada)
			does(c, c.toTheCard(ada))
			for _, when := range []string{"back", "back by the same link again", "a minute later"} {
				a := c.comesBack(ada)
				c.is("PAY-AC24 "+what+" "+when+" the card is", a.said(t, "Card"), "Visa ending in 4242")
				a.neverChanged(t, what+" "+when)
				a.saysNone(t, "PAY-AC24", "7726")
				if !saysWhatToDo.MatchString(a.reads()) {
					t.Errorf("PAY-AC24 %s %s it isn't said that the card has to be chosen for the plan there and saved: %.700s", what, when, a.reads())
				}
				c.passes(30 * time.Second)
			}
			c.takesOver()
			c.turnsTo(utc(time.April, 1, 12, 0))
			if got := c.chargedTo(); !slices.Equal(got, []string{"4242", "4242"}) {
				t.Errorf("PAY-AC24 %s the next month is charged to %q", what, got)
			}
			// Then it is chosen, and that is all it takes.
			c.stripe.Picks(c.toTheCard(ada), stripetest.Slow)
			c.is("PAY-AC24 once it is chosen the card is", c.comesBack(ada).said(t, "Card"), "Visa ending in 7726")
		})
	}
}

// TestTheWordOfANewCardComesLate: Stripe can't be asked when somebody is back. The old card stays
// on the page, nothing says that it was changed or that it wasn't, and once Stripe has told of
// the new one it is there without a second try. The link by itself does nothing.
func TestTheWordOfANewCardComesLate(t *testing.T) { // PAY-AC24, design E1, E2, E7
	t.Parallel()
	for how, trouble := range awayFor {
		t.Run(how, func(t *testing.T) {
			t.Parallel()
			c := aPayingOne(t, aMarchDay, "small")
			ada := c.forYears(c.ada)
			c.stripe.Picks(c.toTheCard(ada), stripetest.Slow)
			mended := c.stripe.Breaks("* *", trouble)
			a := c.comesBack(ada)
			c.is("PAY-AC24 before Stripe's word the card is", a.said(t, "Card"), "Visa ending in 4242")
			a.neverChanged(t, "before Stripe's word")
			a.claims(t, "PAY-AC24 before Stripe's word")
			mended()
			c.takesOver() // the news
			c.settled()
			a = c.bill(ada)
			c.is("PAY-AC24 after Stripe's word the card is", a.said(t, "Card"), "Visa ending in 7726")
			opened := 0
			for _, one := range c.stripe.Asked() {
				if one.Path == "/v1/billing_portal/sessions" {
					opened++
				}
			}
			if opened != 1 {
				t.Errorf("PAY-AC24 Stripe's page was opened %d times, want once", opened)
			}
		})
	}
}

// TestAnotherWayOfPayingIsCalledByItsName: what has no last four digits has no "ending in".
func TestAnotherWayOfPayingIsCalledByItsName(t *testing.T) { // PAY-AC24, PAY-R6
	t.Parallel()
	c := aCounter(t, aMarchDay)
	c.beginsToPay(stripetest.ByLink, "small")
	ada := c.forYears(c.ada)
	a := c.bill(ada)
	a.saysNone(t, "PAY-AC24", "ending in")
	if !strings.Contains(a.reads(), "Link") {
		t.Errorf("PAY-AC24 it doesn't say that it is paid by Link: %.500s", a.reads())
	}
	for _, one := range []struct {
		card        pay.Card
		says, never string
	}{
		{pay.Card{Kind: "card", Brand: "mastercard", Last4: "4444"}, "Mastercard ending in 4444", "mastercard"},
		{pay.Card{Kind: "card", Brand: "amex", Last4: "0005"}, "ending in 0005", "amex"},
		{pay.Card{Kind: "card", Brand: "visa"}, "Visa", "ending in"},
		{pay.Card{Kind: "us_bank_account"}, "", "us_bank_account"},
		{pay.Card{Kind: "a_new_word"}, "", "ending in"},
		{pay.Card{}, "", "ending in"},
		{pay.Card{Kind: "card", Brand: `<b id="zz">`, Last4: "1111"}, "ending in 1111", `<b id="zz">`},
	} {
		s, err := c.main.Standing(c.acme)
		c.must(err)
		c.passes(time.Second)
		s.Card, s.Asked = one.card, c.now()
		c.must(c.main.Settle(c.acme, s))
		a := c.bill(ada)
		if !strings.Contains(a.reads(), one.says) || strings.Contains(a.body, one.never) {
			t.Errorf("PAY-AC24 paid by %+v it says %.600s", one.card, a.reads())
		}
		if one.card.Kind != "" && strings.TrimSpace(a.said(t, "Card")) == "" {
			t.Errorf("PAY-AC24 paid by %+v the page has an empty place for it, or none", one.card)
		}
		c.is("PAY-AC24 the next payment is", a.said(t, "Next payment"), "April 1, 2027")
	}
}

// TestThePageOfTheCardDoesNotOpen: Stripe can't be asked, and nothing is changed. Nobody who has
// nothing to pay is led there.
func TestThePageOfTheCardDoesNotOpen(t *testing.T) { // PAY-AC24, PAY-R16, design E7
	t.Parallel()
	c := aPayingOne(t, aMarchDay, "small")
	ada := c.forYears(c.ada)
	page := c.bill(ada)
	for how, trouble := range awayFor {
		mended := c.stripe.Breaks("* *", trouble)
		a := c.notToStripe("design E7 "+how, ada.press(page, changeCard, nil))
		a = plainly(mainOf(ada.lands(a)))
		a.saysAll(t, "design E7 "+how, "does not open right now")
		a.neverChanged(t, how)
		c.is("design E7 "+how+" the card is", a.said(t, "Card"), "Visa ending in 4242")
		mended()
	}
	c.toTheCard(ada)
	opened := len(c.stripe.Asked())
	ben := c.as(c.ben, c.box)
	for _, path := range []string{cardAt, receiptsAt, stayAt, cancelAt} {
		a := c.notToStripe("PAY-R4 "+path, ben.post(ben.root+"/admin"+path, nil))
		if a = ben.lands(a); a.status != http.StatusOK {
			t.Errorf("PAY-R4 where nothing is paid %s ends at %s (%d)", path, a.path, a.status)
		}
		mainOf(a).claims(t, "PAY-R4 "+path)
	}
	if n := len(c.stripe.Asked()) - opened; n != 0 {
		t.Errorf("PAY-R4 for one that never paid Stripe is asked %d times", n)
	}
}

// TestTheWayBackFromTheCardIsOurs, whatever host or address a form or a browser names.
func TestTheWayBackFromTheCardIsOurs(t *testing.T) { // PAY-AC24, PAY-R9
	t.Parallel()
	c := aPayingOne(t, aMarchDay, "small")
	other, _ := c.stripe.Bought(c.box, stripetest.Good, c.price["big"])
	ada := c.forYears(c.ada)
	a := ada.post(ada.root+"/admin"+cardAt, url.Values{"back": {"https://evil.example"}, "return_url": {"https://evil.example"}, "customer": {other}, "organization": {c.box}})
	if !strings.HasPrefix(a.to, "https://card.example/p/") {
		t.Fatalf("PAY-AC24 it leads to %q", a.to)
	}
	back := c.leadsBackFrom(a.to)
	if !strings.HasPrefix(back, c.site+rootOf(c.acme)+"/admin"+billingAt) || strings.Contains(back, "evil") {
		t.Errorf("PAY-AC24 it leads back to %q", back)
	}
	c.stripe.Picks(a.to, stripetest.Slow)
	c.takesOver()
	c.is("PAY-AC24 the card is", c.bill(ada).said(t, "Card"), "Visa ending in 7726")
	for _, one := range c.stripe.Asked() {
		if one.Path == "/v1/billing_portal/sessions" && one.Form.Get("customer") == other {
			t.Error("PAY-R5 the page of another organization's card was opened")
		}
	}
}

// ---- whoever chose the card is gone ----

// TestTheOneWhoPaysIsGone: the organization goes on paying with that card. The other owners see
// which it is and where the receipts go, and change both. Whoever left opens nothing any more.
func TestTheOneWhoPaysIsGone(t *testing.T) { // PAY-R11, PAY-R5, design E17
	t.Parallel()
	for what, goes := range map[string]func(c *counter){
		"left":        func(c *counter) { c.must(c.main.RemoveMember(c.acme, c.ada.ID, c.ada.ID)) },
		"an admin":    func(c *counter) { c.becomes(c.ada, c.acme, roles.Admin) },
		"was removed": func(c *counter) { c.must(c.main.RemoveMember(c.acme, c.ada.ID, c.mia.ID)) },
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			c := aCounter(t, aMarchDay)
			ada := c.forYears(c.ada)
			customer, _ := c.beginsToPay(stripetest.Good, "small")
			c.inStripe("POST", "customers/"+customer, "email", c.ada.Username)
			file := c.bill(ada).invoiceRows()[0].file
			card := c.toTheCard(ada) // still open in her browser
			mia := c.anotherForYears()
			goes(c)

			c.turnsTo(utc(time.April, 1, 12, 0))
			c.is("design E17 the organization has", c.has(c.acme), onSmall)
			if got := c.chargedTo(); !slices.Equal(got, []string{"4242", "4242"}) {
				t.Errorf("design E17 the next month is charged to %q", got)
			}
			a := c.bill(mia)
			c.is("design E17 the other owner sees the card", a.said(t, "Card"), "Visa ending in 4242")
			c.is("design E17 and where the receipts go", a.said(t, "Receipts to"), c.ada.Username)

			// Ada: nothing, by any address, also by the link back from Stripe's page.
			asked := len(c.stripe.Asked())
			back := strings.TrimPrefix(c.leadsBackFrom(card), c.site)
			for name, path := range c.waysToPay() {
				path = rootOf(c.acme) + path
				var got answer
				if strings.HasPrefix(name, "POST") {
					got = ada.post(path, nil)
				} else {
					got = ada.get(path)
				}
				if got.status == http.StatusOK || strings.Contains(got.to, ".example") {
					t.Errorf("design E17 who %s is answered %d at %s, to %q", what, got.status, name, got.to)
				}
			}
			for _, path := range []string{back, file} {
				got := ada.get(path)
				if got.status == http.StatusOK || strings.Contains(got.to, "invoice.example") {
					t.Errorf("design E17 who %s is answered %d at %s, to %q", what, got.status, path, got.to)
				}
				// Anywhere on the page, also where nobody sees it, but for the hash in the address of a stylesheet.
				if ownprocess.Says(strings.ReplaceAll(got.body, assetVersion(), ""), "4242") {
					t.Errorf("design E17 who %s has the card on the page at %s: %.600s", what, got.path, got.body)
				}
			}
			if n := len(c.stripe.Asked()) - asked; n != 0 {
				t.Errorf("design E17 for who %s Stripe is asked %d times", what, n)
			}

			// Mia: both.
			a = plainly(mainOf(mia.lands(mia.press(a, sendToMe, nil))))
			c.is("design E17 then the receipts go", a.said(t, "Receipts to"), c.mia.Username)
			if got := c.inStripe("GET", "customers/"+customer)["email"]; got != c.mia.Username {
				t.Errorf("design E17 at Stripe the receipts go to %v", got)
			}
			if a.buttonOf(sendToMe) != nil {
				t.Errorf("design E17 they are hers, and she is still asked: %q", buttonsOf(a))
			}
			c.stripe.Picks(c.toTheCard(mia), stripetest.Slow)
			c.is("design E17 with her card it is", c.comesBack(mia).said(t, "Card"), "Visa ending in 7726")
			c.turnsTo(utc(time.May, 1, 12, 0))
			if got := c.chargedTo(); !slices.Equal(got, []string{"4242", "4242", "7726"}) {
				t.Errorf("design E17 the month after is charged to %q", got)
			}
			c.is("design E17 it has", c.has(c.acme), onSmall)
		})
	}
}

// TestTheReceiptsGoToWhoeverAsks, and nowhere that a form names.
func TestTheReceiptsGoToWhoeverAsks(t *testing.T) { // PAY-R11, PAY-R5, design E17, E7
	t.Parallel()
	c := aCounter(t, aMarchDay)
	customer, _ := c.beginsToPay(stripetest.Good, "small")
	other, _ := c.stripe.Bought(c.box, stripetest.Good, c.price["big"])
	theirs := c.inStripe("GET", "customers/"+other)["email"]
	ada := c.forYears(c.ada)
	page := c.bill(ada)
	c.is("plan.billing.extra the receipts go", page.said(t, "Receipts to"), "owner@example.com")
	path, _ := ada.fills(page, sendToMe, nil)
	form := url.Values{"email": {"evil@elsewhere.example"}, "to": {"evil@elsewhere.example"}, "customer": {other}, "organization": {c.box}}

	goes := func() any { return c.inStripe("GET", "customers/"+customer)["email"] }
	for how, trouble := range awayFor {
		mended := c.stripe.Breaks("* *", trouble)
		a := plainly(mainOf(ada.lands(ada.post(path, form))))
		a.saysAll(t, "design E7 "+how, "right now")
		a.saysNone(t, "design E7 "+how, c.ada.Username, "othing was changed", "othing changed", "still go to")
		mended()
		if trouble != stripetest.Garbled && goes() != "owner@example.com" { // which does what it was asked
			t.Fatalf("Stripe %s, and the receipts go to %v", how, goes())
		}
		c.inStripe("POST", "customers/"+customer, "email", "owner@example.com")
	}
	// It is done, and its answer is lost.
	c.stripe.Meets("POST /v1/customers/*", stripetest.Lost)
	a := plainly(mainOf(ada.lands(ada.post(path, form))))
	a.saysNone(t, "design E7 with the answer lost", "Nothing was changed", "nothing changed", "still go to")
	c.is("design E7 on the next page the receipts go", c.bill(ada).said(t, "Receipts to"), c.ada.Username)
	for range 2 {
		ada.lands(ada.post(path, form))
	}
	if goes() != c.ada.Username || c.inStripe("GET", "customers/"+other)["email"] != theirs {
		t.Errorf("PAY-R5 the receipts go to %v, and those of the other organization to %v", goes(), c.inStripe("GET", "customers/"+other)["email"])
	}
	if c.customers() != 2 {
		t.Errorf("PAY-R11 there are %d customers, want one for each organization", c.customers())
	}
}
