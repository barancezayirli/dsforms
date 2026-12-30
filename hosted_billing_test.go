package main

import (
	"context"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/auth"
	"github.com/barancezayirli/formward/internal/dbfail"
	ofservice "github.com/barancezayirli/formward/internal/hosted"
	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// The page of payment and invoices (T26 of phase 3): what was asked for and what became of it,
// an invoice as a file, and what is said where nothing was asked for or Stripe is away. The card
// is in hosted_card_test.go, the way out in hosted_cancel_test.go, and the driver begins in
// hosted_counter_test.go. What is expected comes from planning/specs/payments.md, the design's
// §2, §3, E7, E9, E17 and E25, the epic's T26 and the drawings named plan.billing.* in
// planning/design/batch-2 and batch-8. Every name, number and price is made up.

const (
	billingAt  = "/plan/payment"
	invoicesAt = "/plan/invoices/"
	cardAt     = "/plan/card"
	receiptsAt = "/plan/receipts"
	cancelAt   = "/plan/cancel"
	stayAt     = "/plan/keep"

	changeCard = "Change on the payment page"
	sendToMe   = "Send them to me"
	cancelPlan = "Cancel the plan"
	keepPlan   = "Keep the plan"

	notNow     = "can't be shown now"
	noInvoices = "No invoices yet"
	nothingDue = "Nothing to pay"
)

// aPayingOne is the counter on a day on which Acme has just begun to pay for these, with a card
// that is charged.
func aPayingOne(t *testing.T, day time.Time, shorts ...string) *counter {
	t.Helper()
	c := aCounter(t, day)
	c.beginsToPay(stripetest.Good, shorts...)
	return c
}

// beginsToPay is what T22 leads to, without its pages: Acme has paid for these at Stripe.
func (c *counter) beginsToPay(with stripetest.Card, shorts ...string) (customer, subscription string) {
	c.t.Helper()
	customer, subscription = c.stripe.Bought(c.acme, with, c.pricesOf(shorts...)...)
	c.takesOver()
	c.settled()
	return customer, subscription
}

// forYears is somebody in Acme whose browser stays signed in, however far a test moves the clock.
func (c *counter) forYears(who access.User) *visitor {
	c.t.Helper()
	session, err := c.main.CreateSession(who, 5*365*24*time.Hour)
	c.must(err)
	v := newVisitor(c.t, c.hosted)
	v.root = rootOf(c.acme)
	v.hold(auth.CookieName, session)
	return v
}

// anotherForYears is Mia, whom Ada made an owner beside her.
func (c *counter) anotherForYears() *visitor {
	c.t.Helper()
	c.becomes(c.mia, c.acme, roles.Owner)
	return c.forYears(c.mia)
}

func (c *counter) pricesOf(shorts ...string) (all []string) {
	for _, short := range shorts {
		all = append(all, c.price[short])
	}
	return all
}

// turnsTo goes on to a day, by way of each hour at which Stripe does something about a month, and
// has the service hear of it.
func (c *counter) turnsTo(day time.Time) {
	c.t.Helper()
	for first := time.Date(c.now().Year(), c.now().Month()+1, 1, 11, 30, 0, 0, time.UTC); first.Before(day); first = first.AddDate(0, 1, 0) {
		c.itIs(first)
		c.takesOver()
	}
	c.itIs(day)
	c.takesOver()
	c.settled()
}

func utc(month time.Month, day, hour, minute int) time.Time {
	return time.Date(2027, month, day, hour, minute, 0, 0, time.UTC)
}

// bill is the page of payment and invoices.
func (c *counter) bill(v *visitor) answer {
	c.t.Helper()
	return plainly(mainOf(v.at(billingAt)))
}

// anInvoice is a row of the list there: "April 1, 2027 $18.00 paid", and where its file is.
type anInvoice struct{ says, file string }

var aBillCell = regexp.MustCompile(`(?s)<t[dh][\s>].*?</t[dh]>`)

// invoiceRows are those of a page from top to bottom, each by its first three cells.
func (a answer) invoiceRows() (all []anInvoice) {
	for _, body := range strings.Split(a.body, "<tbody")[1:] {
		body, _, _ = strings.Cut(body, "</tbody>")
		for _, row := range strings.Split(body, "<tr")[1:] {
			var one anInvoice
			var says []string
			for _, cell := range aBillCell.FindAllString(row, -1) {
				_, words := readHTML(cell)
				says = append(says, strings.TrimSpace(words))
			}
			one.says = strings.Join(says[:min(3, len(says))], " ")
			inside, _ := readHTML("<table><tr" + row)
			for _, el := range inside {
				if to := el.attr("href"); strings.Contains(to, "/admin"+invoicesAt) {
					one.file = to
				}
			}
			all = append(all, one)
		}
	}
	return all
}

func saidOf(rows []anInvoice) (all []string) {
	for _, one := range rows {
		all = append(all, one.says)
	}
	return all
}

// allInvoices are those of the page and of every other one of the list that its links lead to.
func (c *counter) allInvoices(v *visitor) (all []anInvoice) {
	c.t.Helper()
	first := v.root + "/admin" + billingAt
	been, to := map[string]bool{}, []string{first}
	for len(to) > 0 {
		at := to[0]
		to = to[1:]
		if been[at] {
			continue
		}
		if been[at] = true; len(been) > 100 {
			c.t.Fatal("PAY-AC23 the pages of the invoices go on and on")
		}
		a := mainOf(must(c.t, v.get(at), http.StatusOK))
		rows := a.invoiceRows()
		if len(rows) > 0 && slices.ContainsFunc(all, func(one anInvoice) bool { return one.file == rows[0].file }) {
			continue // the first one by its number
		}
		all = append(all, rows...)
		for _, el := range a.elements {
			if where, err := url.Parse(el.attr("href")); err == nil && el.name == "a" && where.RawQuery != "" && (where.Path == first || where.Path == "") {
				to = append(to, first+"?"+where.RawQuery)
			}
		}
	}
	return all
}

// theInvoices are those that Stripe has of a customer, the newest first.
func (c *counter) theInvoices(customer string) (all []map[string]any) {
	c.t.Helper()
	rows, _ := c.inStripe("GET", "invoices", "customer", customer, "limit", "100")["data"].([]any)
	for _, one := range rows {
		all = append(all, one.(map[string]any))
	}
	return all
}

// paysBack is somebody at Stripe who gives back so many cents of an invoice, or all with 0.
func (c *counter) paysBack(invoice string, cents int) {
	c.t.Helper()
	paid := c.inStripe("GET", "invoice_payments", "invoice", invoice)["data"].([]any)[0].(map[string]any)["payment"].(map[string]any)["payment_intent"].(string)
	form := []string{"payment_intent", paid}
	if cents > 0 {
		form = append(form, "amount", fmt.Sprint(cents))
	}
	c.inStripe("POST", "refunds", form...)
}

// tillBills is asked in the place of the till for what the page of payment needs. before can
// answer with an error of its own, and invoices with a list.
type tillBills struct {
	ofservice.Till
	before   func(ctx context.Context, call string) error
	invoices func() []pay.Invoice
}

func (w tillBills) asks(ctx context.Context, call string) error {
	if w.before == nil {
		return nil
	}
	return w.before(ctx, call)
}

func (w tillBills) Invoices(ctx context.Context, customer string) ([]pay.Invoice, error) {
	if err := w.asks(ctx, "Invoices"); err != nil {
		return nil, err
	}
	if w.invoices != nil {
		return w.invoices(), nil
	}
	return w.Till.Invoices(ctx, customer)
}

func (w tillBills) Receipts(ctx context.Context, customer string) (string, error) {
	if err := w.asks(ctx, "Receipts"); err != nil {
		return "", err
	}
	return w.Till.Receipts(ctx, customer)
}

func (w tillBills) SendReceipts(ctx context.Context, customer, email string) error {
	if err := w.asks(ctx, "SendReceipts"); err != nil {
		return err
	}
	return w.Till.SendReceipts(ctx, customer, email)
}

func (w tillBills) CardPage(ctx context.Context, customer, back string) (string, error) {
	if err := w.asks(ctx, "CardPage"); err != nil {
		return "", err
	}
	return w.Till.CardPage(ctx, customer, back)
}

func (w tillBills) CancelAtEnd(ctx context.Context, key, subscription string) error {
	if err := w.asks(ctx, "CancelAtEnd"); err != nil {
		return err
	}
	return w.Till.CancelAtEnd(ctx, key, subscription)
}

func (w tillBills) KeepAsIs(ctx context.Context, key, subscription string) error {
	if err := w.asks(ctx, "KeepAsIs"); err != nil {
		return err
	}
	return w.Till.KeepAsIs(ctx, key, subscription)
}

// ---- the list ----

// TestEachInvoiceSaysItsDayItsSumAndWhatBecameOfIt, the newest first, over half a year: the days
// of the first month, a whole one, one that was paid back, one of which a part was, one with
// nothing to pay, and one that the bank refused. A month that Stripe still works on isn't there.
func TestEachInvoiceSaysItsDayItsSumAndWhatBecameOfIt(t *testing.T) { // PAY-AC23, PAY-R11, plan.billing.extra
	t.Parallel()
	c := aCounter(t, utc(time.January, 20, 12, 0))
	customer, _ := c.beginsToPay(stripetest.Good, "small", "mail")
	ada := c.forYears(c.ada)
	days := dollars(int64(c.theInvoices(customer)[0]["amount_due"].(float64)))
	c.turnsTo(utc(time.April, 3, 9, 0))
	all := c.theInvoices(customer)
	c.paysBack(all[1]["id"].(string), 0)
	c.paysBack(all[0]["id"].(string), 300)
	c.stripe.Takes(5000) // the next one is below the smallest sum, and goes with the one after it
	c.turnsTo(utc(time.May, 2, 9, 0))
	c.stripe.Takes(50)
	c.paysNextWith(stripetest.Refused)
	want := []string{"May 1, 2027 $0 paid", "April 1, 2027 $18.00 partly paid back", "March 1, 2027 $18.00 paid back", "February 1, 2027 $18.00 paid", "January 20, 2027 " + days + " paid"}

	c.itIs(utc(time.June, 1, 10, 30)) // and takes nothing yet
	if got := c.theInvoices(customer)[0]; got["status"] != "draft" {
		t.Fatalf("the month of June is %v at Stripe, so this tests no draft", got["status"])
	}
	c.takesOver()
	if got := saidOf(c.bill(ada).invoiceRows()); !slices.Equal(got, want) {
		t.Errorf("PAY-AC23 while Stripe works on a month the invoices are\n%q, want\n%q", got, want)
	}
	c.itIs(utc(time.June, 1, 12, 0))
	c.takesOver()
	want = append([]string{"June 1, 2027 $36.00 not paid"}, want...)
	a := c.bill(ada)
	if got := saidOf(a.invoiceRows()); !slices.Equal(got, want) {
		t.Errorf("PAY-AC23 the invoices are\n%q, want\n%q", got, want)
	}
	a.saysAll(t, "plan.billing.extra", "Payment and invoices", "Invoices", "Date", "Amount")
	a.saysNone(t, "PAY-AC23", noInvoices, nothingDue, notNow)
	for n, one := range a.invoiceRows() {
		file := ada.get(one.file)
		if want := c.theInvoices(customer)[n]["invoice_pdf"]; file.to != want {
			t.Errorf("PAY-AC23 the file of %q leads to %q (%d), want %q", one.says, file.to, file.status, want)
		}
	}
}

// paysNextWith has Acme choose a card for the plan on Stripe's page, which our page leads to.
func (c *counter) paysNextWith(card stripetest.Card) {
	c.t.Helper()
	page := c.toTheCard(c.owner())
	c.stripe.Picks(page, card)
	c.takesOver()
}

// TestAnInvoiceInAnotherCurrencyAndAnotherState: what the test Stripe doesn't have, Stripe can.
func TestAnInvoiceInAnotherCurrencyAndAnotherState(t *testing.T) { // PAY-AC23, PAY-D12
	t.Parallel()
	west := time.FixedZone("ten hours behind", -10*60*60)
	in := func(currency string, cents int64) pay.Money { return pay.Money{Amount: cents, Currency: currency} }
	odd := []pay.Invoice{
		{ID: "in_made_up_8", Number: "MADEUP-8", At: time.Date(2027, time.March, 9, 14, 0, 0, 0, west), Sum: in("jpy", 1500), PaidBack: in("jpy", 0), State: pay.InvoicePaid, PDF: "https://invoice.example/i/8/pdf"},
		{ID: "in_made_up_7", Number: "MADEUP-7", At: utc(time.March, 8, 0, 0), Sum: in("eur", 123450), PaidBack: in("eur", 123450), State: pay.InvoicePaid, PDF: "https://invoice.example/i/7/pdf"},
		{ID: "in_made_up_6", Number: "MADEUP-6", At: utc(time.March, 7, 23, 59), Sum: in("sek", 9900), PaidBack: in("sek", 0), State: pay.InvoiceOpen, PDF: "https://invoice.example/i/6/pdf"},
		{ID: "in_made_up_5", Number: "MADEUP-5", At: utc(time.March, 6, 1, 0), Sum: in("usd", 1100), PaidBack: in("usd", 0), State: pay.InvoiceClosed, PDF: "https://invoice.example/i/5/pdf"},
		{ID: "in_made_up_4", At: utc(time.March, 5, 1, 0), Sum: in("usd", 777), PaidBack: in("usd", 0), State: pay.InvoiceUnsure}, // a draft
		{ID: "in_made_up_3", Number: `<b>"3"</b>`, At: time.Date(2026, time.December, 31, 23, 30, 0, 0, time.UTC), Sum: in("usd", 1100), PaidBack: in("usd", 1), State: pay.InvoicePaid, PDF: "https://invoice.example/i/3/pdf"},
		{ID: "in_made_up_2", Number: "MADEUP-2", At: utc(time.January, 1, 0, 0).AddDate(-1, 0, 0), Sum: in("usd", 0), PaidBack: in("usd", 0), State: pay.InvoicePaid}, // without a file
	}
	c := aCounter(t, aMarchDay, func(d *hostedDeps) {
		d.till = tillBills{Till: d.till, invoices: func() []pay.Invoice { return slices.Clone(odd) }}
	})
	c.beginsToPay(stripetest.Good, "small")
	a := c.bill(c.owner())
	rows := a.invoiceRows()
	want := []string{
		"March 10, 2027 " + in("jpy", 1500).Shown() + " paid",
		"March 8, 2027 " + in("eur", 123450).Shown() + " paid back",
		"March 7, 2027 " + in("sek", 9900).Shown() + " not paid",
		"March 6, 2027 $11.00 closed",
		"December 31, 2026 $11.00 partly paid back",
		"January 1, 2026 $0 paid",
	}
	if got := saidOf(rows); !slices.Equal(got, want) {
		t.Errorf("PAY-AC23 the invoices are\n%q, want\n%q", got, want)
	}
	for n, one := range rows {
		if has := one.file != ""; has != (n < len(want)-1) {
			t.Errorf("PAY-AC23 that %q has a file is %v", one.says, has)
		}
	}
	a.saysNone(t, "PAY-AC23 a draft", "$7.77")
	if strings.Contains(a.body, `<b>"3"`) {
		t.Error("PAY-AC23 what Stripe calls an invoice stands on the page as it is typed")
	}
}

// TestOnlyABillThatWasPaidReadsPaid: each state that there is, and more than there are.
func TestOnlyABillThatWasPaidReadsPaid(t *testing.T) { // LCH-R14, PAY-AC23, design E8d
	t.Parallel()
	says := map[pay.InvoiceState]string{pay.InvoiceOpen: "not paid", pay.InvoicePaid: "paid", pay.InvoiceClosed: "closed", pay.InvoiceNotCharged: "not charged"}
	var all []pay.Invoice
	for n := range 12 {
		all = append(all, pay.Invoice{ID: fmt.Sprint("in_made_up_", n), At: utc(time.March, 9, 14, 0), Sum: pay.Money{Amount: int64(1100 + n), Currency: "usd"},
			PaidBack: pay.Money{Currency: "usd"}, State: pay.InvoiceState(n)})
	}
	c := aCounter(t, aMarchDay, func(d *hostedDeps) {
		d.till = tillBills{Till: d.till, invoices: func() []pay.Invoice { return slices.Clone(all) }}
	})
	c.beginsToPay(stripetest.Good, "small")
	rows := saidOf(c.allInvoices(c.owner()))
	for n, one := range all {
		is := slices.IndexFunc(rows, func(row string) bool { return strings.Contains(row, one.Sum.Shown()) })
		word := says[one.State]
		switch {
		case word != "" && (is < 0 || rows[is] != "March 9, 2027 "+one.Sum.Shown()+" "+word):
			t.Errorf("design E8d a bill in state %d is not said to be %q: %q", n, word, rows)
		case word == "" && is >= 0 && !strings.HasSuffix(rows[is], " unknown"):
			t.Errorf("design E8d a bill in state %d, which nobody knows, reads %q", n, rows[is])
		}
	}
}

// TestEveryInvoiceCanBeReached, however many there are, each once and the newest first.
func TestEveryInvoiceCanBeReached(t *testing.T) { // PAY-AC23
	t.Parallel()
	for _, many := range []int{1, 24, 130, 301} {
		t.Run(fmt.Sprint(many), func(t *testing.T) {
			t.Parallel()
			var there []pay.Invoice
			var want []string
			for n := range many {
				at := utc(time.March, 1, 11, 0).AddDate(0, 0, -n)
				id := fmt.Sprintf("in_made_up_%d", many-n)
				there = append(there, pay.Invoice{ID: id, Number: id, At: at, Sum: pay.Money{Amount: int64(1000 + n), Currency: "usd"}, State: pay.InvoicePaid, PDF: "https://invoice.example/i/" + id + "/pdf"})
				want = append(want, at.Format("January 2, 2006")+" "+dollars(int64(1000+n))+" paid")
			}
			c := aCounter(t, aMarchDay, func(d *hostedDeps) {
				d.till = tillBills{Till: d.till, invoices: func() []pay.Invoice { return slices.Clone(there) }}
			})
			c.beginsToPay(stripetest.Good, "small")
			ada := c.forYears(c.ada)
			got := c.allInvoices(ada)
			if said := saidOf(got); !slices.Equal(said, want) {
				t.Fatalf("PAY-AC23 of %d invoices %d are come to, or not once each from the newest on: the first is %q", many, len(said), slices.Concat(said, []string{"none"})[0])
			}
			for _, n := range []int{0, many - 1} {
				if to := ada.get(got[n].file).to; to != there[n].PDF {
					t.Errorf("PAY-AC23 the file of number %d leads to %q, want %q", n+1, to, there[n].PDF)
				}
			}
		})
	}
}

// ---- the file ----

// TestTheFileOfAnInvoiceIsForAnOwnerAlone. Everybody else, and an owner who asks for one that
// isn't theirs, is answered as for an invoice that never was, and Stripe is asked about no other
// customer.
func TestTheFileOfAnInvoiceIsForAnOwnerAlone(t *testing.T) { // PAY-AC23, PAY-R5, PAY-R11, design E17
	t.Parallel()
	c := aCounter(t, utc(time.January, 20, 12, 0))
	customer, _ := c.beginsToPay(stripetest.Good, "small")
	other, _ := c.stripe.Bought(c.box, stripetest.Good, c.price["big"])
	c.itIs(utc(time.February, 1, 10, 30))
	c.takesOver()
	ada := c.forYears(c.ada)
	ours := c.theInvoices(customer)
	if len(ours) != 2 || ours[0]["status"] != "draft" {
		t.Fatalf("this tests no draft: %d invoices", len(ours))
	}
	mine, draft, theirs := ours[1]["id"].(string), ours[0]["id"].(string), c.theInvoices(other)[1]["id"].(string)
	const never = "in_madeupthatneverwas"
	file := func(root, id string) string { return root + "/admin" + invoicesAt + id }

	a := ada.get(file(ada.root, mine))
	if !slices.Contains([]int{http.StatusFound, http.StatusSeeOther, http.StatusTemporaryRedirect}, a.status) || a.to != ours[1]["invoice_pdf"] {
		t.Errorf("PAY-AC23 the owner is answered %d, to %q, want sent on to %v for this once", a.status, a.to, ours[1]["invoice_pdf"])
	}
	if says := a.header.Get("Cache-Control"); !strings.Contains(says, "no-store") {
		t.Errorf("PAY-R11 a browser may keep where the file is: Cache-Control is %q", says)
	}
	alike := func(who, root string, v *visitor, id string) {
		t.Helper()
		got, none := v.get(file(root, id)), v.get(file(root, never))
		out := func(text string) string {
			return strings.NewReplacer(id, "ID", url.PathEscape(id), "ID", never, "ID").Replace(text)
		}
		if got.status != none.status || out(got.to) != out(none.to) || out(got.body) != out(none.body) {
			t.Errorf("PAY-AC23 %s is answered %d, to %q, and for an invoice that never was %d, to %q", who, got.status, got.to, none.status, none.to)
		}
		if got.status == http.StatusOK || strings.Contains(got.to+got.body, "invoice.example") {
			t.Errorf("PAY-AC23 %s is answered %d, to %q", who, got.status, got.to)
		}
	}
	began := len(c.stripe.Asked())
	alike("the owner who asks for another organization's", ada.root, ada, theirs)
	alike("the owner who asks for a draft", ada.root, ada, draft)
	for _, id := range []string{customer, "in_", "..", mine + "x", mine[:len(mine)-1], mine + "%2Fpdf", "%2e%2e%2fcustomers%2f" + customer, "%00", "%22%3Cscript%3E", strings.Repeat("in_", 700)} {
		alike(fmt.Sprintf("the owner who asks for %.40q", id), ada.root, ada, id)
	}
	if status := ada.get(file(ada.root, never)).status; status != http.StatusNotFound {
		t.Errorf("PAY-AC23 an invoice that never was is answered %d, want 404", status)
	}
	for _, one := range c.stripe.Asked()[began:] {
		if asked := one.Form.Get("customer"); asked != "" && asked != customer || strings.Contains(one.Path, other) || strings.Contains(one.Path, theirs) {
			t.Errorf("PAY-AC23 Stripe is asked for %s %s of %q", one.Method, one.Path, asked)
		}
	}

	ben := c.as(c.ben, c.box)
	alike("the owner of another organization, in their own", ben.root, ben, mine)
	c.becomes(c.mia, c.acme, roles.Owner)
	mia := c.as(c.mia, c.acme)
	if a := mia.get(file(mia.root, mine)); a.to != ours[1]["invoice_pdf"] {
		t.Errorf("PAY-AC23 another owner is answered %d, to %q", a.status, a.to)
	}
	began = len(c.stripe.Asked())
	alike("the owner of another organization, in this one", ada.root, ben, mine)
	alike("nobody who is signed in", ada.root, c.browser(), mine)
	for _, role := range []roles.Role{roles.Admin, roles.Member} {
		c.becomes(c.mia, c.acme, role) // who was an owner until now
		alike("a "+string(role)+" who was an owner", ada.root, mia, mine)
	}
	c.must(c.main.RemoveMember(c.acme, c.mia.ID, c.ada.ID))
	alike("an owner who is in it no more", ada.root, mia, mine)
	if n := len(c.stripe.Asked()) - began; n != 0 {
		t.Errorf("PAY-AC23 for those who may not have it Stripe is asked %d times", n)
	}
}

// ---- without an answer of Stripe ----

var awayFor = map[string]stripetest.Trouble{"can't be reached": stripetest.Away, "fails": stripetest.Fails, "is busy": stripetest.Busy, "answers what can't be read": stripetest.Garbled}

// TestTheInvoicesCanNotBeShownNow: all that is known here is there all the same, and nobody is
// told that there are none.
func TestTheInvoicesCanNotBeShownNow(t *testing.T) { // PAY-AC23, PAY-R16, design E7
	t.Parallel()
	for how, trouble := range awayFor {
		t.Run(how, func(t *testing.T) {
			t.Parallel()
			c := aCounter(t, aMarchDay)
			customer, _ := c.beginsToPay(stripetest.Good, "small", "mail")
			ada := c.forYears(c.ada)
			file := c.bill(ada).invoiceRows()[0].file
			mended := c.stripe.Breaks("* *", trouble)
			a := c.bill(ada)
			a.saysAll(t, "design E7", "Payment and invoices", "Small plan and Email, $18.00 every month.", notNow, "You keep the plan and its extras until March 31.")
			a.saysNone(t, "design E7", noInvoices, nothingDue, "PDF", "went wrong", "Stripe", "Receipts to")
			a.claims(t, "design E7")
			c.is("design E7 the card is", a.said(t, "Card"), "Visa ending in 4242")
			c.is("design E7 the next payment is", a.said(t, "Next payment"), "April 1, 2027")
			if a.buttonOf(cancelPlan) == nil || a.buttonOf(changeCard) == nil {
				t.Errorf("design E7 it has the buttons %q", buttonsOf(a))
			}
			// The file isn't there now, which is not the same as one that never was.
			got := ada.get(file)
			if got.status == http.StatusNotFound || got.status == http.StatusOK || got.to != "" && !isIn(ada.root, got.to) {
				t.Errorf("design E7 the file is answered %d, to %q, want a word that it can't be had now", got.status, got.to)
			}
			b := plainly(ada.lands(got))
			b.saysAll(t, "design E7 the file", "can't be")
			b.claims(t, "design E7 the file")
			mended()
			if a := c.bill(ada); len(a.invoiceRows()) != 1 || strings.Contains(a.words, notNow) {
				t.Errorf("design E7 with Stripe back it says %.500s", a.words)
			}
			if to := ada.get(file).to; to != c.theInvoices(customer)[0]["invoice_pdf"] {
				t.Errorf("design E7 with Stripe back the file leads to %q", to)
			}
		})
	}
}

// TestTheReceiptsAloneCanNotBeRead: then their line is left out, and the invoices are there.
func TestTheReceiptsAloneCanNotBeRead(t *testing.T) { // PAY-AC23, design E7
	t.Parallel()
	c := aPayingOne(t, aMarchDay, "small")
	ada := c.forYears(c.ada)
	c.bill(ada).saysAll(t, "plan.billing.extra", "Receipts to owner@example.com")
	defer c.stripe.Breaks("GET /v1/customers/*", stripetest.Fails)()
	a := c.bill(ada)
	a.saysNone(t, "design E7", "Receipts to", sendToMe, notNow)
	if n := len(a.invoiceRows()); n != 1 {
		t.Errorf("design E7 the page has %d invoices, want 1", n)
	}
}

// TestThePageWaitsTenSecondsAtMost for all that it asks of Stripe together, and nobody waits for
// it: the other pages of the organization go on meanwhile.
func TestThePageWaitsTenSecondsAtMost(t *testing.T) { // PAY-AC10, PAY-AC23, design E7
	t.Parallel()
	var mu sync.Mutex
	ends := map[string]time.Time{}
	c := aCounter(t, aMarchDay, func(d *hostedDeps) {
		d.till = tillBills{Till: d.till, before: func(ctx context.Context, call string) error {
			end, is := ctx.Deadline()
			if !is {
				t.Errorf("design E7 %s is asked without an end", call)
			}
			mu.Lock()
			defer mu.Unlock()
			ends[call] = end
			return nil
		}}
	})
	customer, _ := c.beginsToPay(stripetest.Good, "small")
	ada := c.forYears(c.ada)
	within := func(what string, calls ...string) {
		t.Helper()
		over := time.Now()
		mu.Lock()
		defer mu.Unlock()
		for _, call := range calls {
			if ends[call].IsZero() {
				t.Errorf("design E7 for %s nobody asks %s, so this tests nothing", what, call)
			} else if left := ends[call].Sub(over); left > 10*time.Second {
				t.Errorf("design E7 for %s, once it is answered, %s could still take %v", what, call, left)
			}
		}
		for _, end := range ends {
			if !end.Equal(slices.Collect(maps.Values(ends))[0]) {
				t.Errorf("design E7 for %s each question has a time of its own: %v", what, ends)
				break
			}
		}
		clear(ends)
	}
	file := c.bill(ada).invoiceRows()[0].file
	within("the page", "Invoices", "Receipts")
	ada.get(file)
	within("a file", "Invoices")
	ada.post(ada.root+"/admin"+cardAt, nil)
	within("the card", "CardPage")
	ada.post(ada.root+"/admin"+receiptsAt, nil)
	within("the receipts", "SendReceipts")
	ada.post(ada.root+"/admin"+cancelAt, nil)
	within("an end", "CancelAtEnd")
	ada.post(ada.root+"/admin"+stayAt, nil)
	within("going on", "KeepAsIs")

	arrived, letGo := c.stripe.Holds("GET /v1/invoices")
	got := make(chan answer, 1)
	go func() { got <- c.owner().get(ada.root + "/admin" + billingAt) }()
	c.awaitsIt("the question for the invoices", arrived)
	ada.at("/forms")
	plainly(ada.at("/plan")).saysAll(t, "design E7", "is on the Small plan")
	letGo()
	if a := <-got; a.status != http.StatusOK || len(mainOf(a).invoiceRows()) != len(c.theInvoices(customer)) {
		t.Errorf("design E7 the one that waited is answered %d", a.status)
	}
}

// ---- where there is nothing ----

// TestThreeKindsOfNothing: never paid, no invoice yet, and not known now are told apart.
func TestThreeKindsOfNothing(t *testing.T) { // PAY-AC23, plan.billing.free, plan.billing.none, design E7
	t.Parallel()
	words := []string{nothingDue, noInvoices, notNow}
	says := func(what string, a answer, want string) {
		t.Helper()
		for _, one := range words {
			if strings.Contains(a.reads(), one) != (one == want) {
				t.Errorf("PAY-AC23 %s it says, or doesn't say, %q: %.500s", what, one, a.reads())
			}
		}
	}
	c := aCounter(t, aMarchDay)
	ada := c.forYears(c.ada)
	asked := len(c.stripe.Asked())
	a := c.bill(ada)
	says("on the first plan", a, nothingDue)
	a.saysAll(t, "plan.billing.free", "Payment and invoices", "Acme zz-acme is on the Start plan.", "Invoices show here after you upgrade.")
	a.saysNone(t, "plan.billing.free", "$", "Next payment", "Receipts", "ending in", "every month", "until", "PDF")
	if to := a.link(t, "See plans"); to != ada.root+"/admin"+thePlans {
		t.Errorf("plan.billing.free it leads to %q", to)
	}
	if all := buttonsOf(a); len(all) != 0 {
		t.Errorf("plan.billing.free it has the buttons %q", all)
	}
	c.must(c.main.PutOnPlan(c.acme, c.product["small"])) // by hand, as whoever runs the service can
	a = c.bill(ada)
	says("on a plan that nobody pays for", a, nothingDue)
	a.saysAll(t, "PAY-R4", "is on the Small plan.")
	if a.buttonOf(cancelPlan) != nil || a.buttonOf(changeCard) != nil {
		t.Errorf("PAY-AC23 on a plan that nobody pays for it has the buttons %q", buttonsOf(a))
	}
	if n := len(c.stripe.Asked()) - asked; n != 0 {
		t.Errorf("PAY-R4 for one that never paid Stripe is asked %d times", n)
	}
	c.must(c.main.PutOnPlan(c.acme, c.product["start"]))

	// Somebody was at the payment page and left: Stripe knows a customer, who has paid nothing.
	made := c.inStripe("POST", "customers", "metadata[organization]", c.acme, "email", c.ada.Username)
	c.must(c.main.KeepCustomer(c.acme, made["id"].(string)))
	says("after a page that was left", c.bill(ada), nothingDue)
	mended := c.stripe.Breaks("* *", stripetest.Fails)
	says("of one that may have paid, and Stripe is away", c.bill(ada), notNow)
	mended()

	customer, _ := c.beginsToPay(stripetest.Good, "small")
	invoice := c.theInvoices(customer)[0]["id"].(string)
	c.stripe.Forgets(invoice)
	a = c.bill(ada)
	says("with a plan that has none yet", a, noInvoices)
	if len(a.invoiceRows()) != 0 || a.buttonOf(cancelPlan) == nil {
		t.Errorf("plan.billing.none it has %d invoices and the buttons %q", len(a.invoiceRows()), buttonsOf(a))
	}
	c.is("plan.billing.none the next payment is", a.said(t, "Next payment"), "April 1, 2027")
}

// TestTheOldInvoicesStayAfterThePlan: on the first plan they are there, each with its file.
func TestTheOldInvoicesStayAfterThePlan(t *testing.T) { // PAY-AC23, PAY-D16
	t.Parallel()
	c := aCounter(t, utc(time.January, 20, 12, 0))
	customer, subscription := c.beginsToPay(stripetest.Good, "small", "mail")
	c.turnsTo(utc(time.March, 20, 12, 0))
	c.inStripe("DELETE", "subscriptions/"+subscription)
	c.takesOver()
	c.settled()
	c.is("PAY-AC25 it has", c.has(c.acme), onStart)
	ada := c.forYears(c.ada)
	look := func(when string) {
		t.Helper()
		a := c.bill(ada)
		rows := a.invoiceRows()
		if len(rows) != 3 || rows[0].says != "March 1, 2027 $18.00 paid" {
			t.Fatalf("PAY-AC23 %s it has the invoices %q, want three", when, saidOf(rows))
		}
		for n, one := range rows {
			if to := ada.get(one.file).to; to != c.theInvoices(customer)[n]["invoice_pdf"] {
				t.Errorf("PAY-AC23 %s the file of %q leads to %q", when, one.says, to)
			}
		}
		a.saysAll(t, "PAY-AC23 "+when, "Acme zz-acme is on the Start plan.")
		a.saysNone(t, "PAY-AC23 "+when, nothingDue, noInvoices, notNow, "every month", "April 1", "You keep the plan", "Your plan ends")
		if a.buttonOf(cancelPlan) != nil || a.buttonOf(keepPlan) != nil {
			t.Errorf("PAY-AC23 %s it has the buttons %q", when, buttonsOf(a))
		}
		if to := a.link(t, "See plans"); to != ada.root+"/admin"+thePlans {
			t.Errorf("PAY-AC23 %s it leads to %q", when, to)
		}
	}
	look("on the first plan")
	mended := c.stripe.Breaks("* *", stripetest.Away)
	a := c.bill(ada)
	a.saysAll(t, "design E7", notNow, "is on the Start plan.")
	a.saysNone(t, "design E7", nothingDue, noInvoices)
	mended()
	c.passes(400 * 24 * time.Hour)
	look("a year later")
	// Another plan is paid for then, and its invoices stand above the old ones.
	page, err := c.aside().Checkout(t.Context(), "zz-another", pay.Order{Customer: customer, Organization: c.acme, Prices: c.pricesOf("big"), Back: c.site, Left: c.site})
	c.must(err)
	c.must(c.stripe.Pays(page.URL, stripetest.Good))
	c.takesOver()
	c.settled()
	if rows := c.allInvoices(ada); len(rows) < 4 || !strings.HasPrefix(rows[0].says, c.now().UTC().Format("January 2, 2006")) || !slices.ContainsFunc(rows, func(one anInvoice) bool { return one.says == "March 1, 2027 $18.00 paid" }) {
		t.Errorf("PAY-AC23 with a new plan it has the invoices %q", saidOf(rows))
	}
}

// ---- what is paid ----

// TestThePageSaysWhatIsPaidEveryMonth: the sum of this organization, also where the plan costs
// others something else by now, or is no longer sold.
func TestThePageSaysWhatIsPaidEveryMonth(t *testing.T) { // PAY-AC23, PAY-R3, plan.billing.extra
	t.Parallel()
	c := aPayingOne(t, aMarchDay, "small")
	ada := c.forYears(c.ada)
	c.bill(ada).saysAll(t, "PAY-AC23", "Small plan, $11.00 every month.", "You keep the plan until March 31.")
	c.costs("small", 1300)
	c.takesOver()
	c.bill(ada).saysAll(t, "PAY-R3 with another price for others", "Small plan, $11.00 every month.")
	c.inStripe("POST", "products/"+c.product["small"], "active", "false")
	c.takesOver()
	a := c.bill(ada)
	a.saysAll(t, "PAY-R3 with a plan that is no longer sold", "Small plan, $11.00 every month.")
	if a.buttonOf(cancelPlan) == nil {
		t.Errorf("PAY-AC25 a plan that is no longer sold can't be cancelled: %q", buttonsOf(a))
	}
	c.turnsTo(utc(time.April, 1, 12, 0))
	if rows := c.bill(ada).invoiceRows(); len(rows) != 2 || rows[0].says != "April 1, 2027 $11.00 paid" {
		t.Errorf("PAY-R3 it paid %q", saidOf(rows))
	}

	// The extra alone, beside the first plan, has a way out too.
	b := aPayingOne(t, aMarchDay, "mail")
	b.is("PAY-R3 it has", b.has(b.acme), "Start with 430 emails")
	a = b.bill(b.owner())
	a.saysAll(t, "PAY-AC23 with an extra alone", "Email", "$7.00 every month.")
	if a.formTo("/admin"+cancelAt) == nil && !strings.Contains(a.body, "/admin/plan/extra") {
		t.Errorf("PAY-AC25 with an extra alone there is no way out: %.500s", a.words)
	}
}

// TestThePageOfThePlanLeadsToIt, for an owner alone (T22 has what an admin sees).
func TestThePageOfThePlanLeadsToIt(t *testing.T) { // PAY-AC23, plan.usage.far
	t.Parallel()
	c := aCounter(t, aMarchDay)
	ada := c.forYears(c.ada)
	for _, on := range []string{"the first plan", "a paid one"} {
		if to := mainOf(ada.at("/plan")).link(t, "Payment and invoices"); to != ada.root+"/admin"+billingAt {
			t.Errorf("PAY-AC23 on %s it leads to %q", on, to)
		}
		c.beginsToPay(stripetest.Good, "small")
	}
	if !regexp.MustCompile(`class="nav-item on" href="[^"]*/admin/plan"`).MatchString(ada.at(billingAt).body) {
		t.Error("plan.billing.extra the menu doesn't say that one is at the plan")
	}
}

// ---- nothing of Stripe's ----

var ofStripesOwn = regexp.MustCompile(`(?:pay|card|invoice)\.example|\b(?:cus|sub|in|pm|pi|ch|price|cs|bps|bpc)_[A-Za-z0-9]{6,}`)

// TestNothingOfStripesStandsInAPageOrTheLog: no address and no id of its own, but for the ids of
// the invoices in our addresses of their files. What fails while Stripe is away is logged too.
func TestNothingOfStripesStandsInAPageOrTheLog(t *testing.T) { // PAY-R11, PAY-R15, PAY-AC23, PAY-AC12
	t.Parallel()
	if !ownprocess.Is(t) { // it reads the log
		return
	}
	if !ofStripesOwn.MatchString("see https://invoice.example/i/in_1") || !ofStripesOwn.MatchString("of cus_000001") || ofStripesOwn.MatchString("form_edit in_a row") {
		t.Fatal("the test doesn't know what is Stripe's when it sees it")
	}
	log := ownprocess.LogOf(t)
	c := aPayingOne(t, aMarchDay, "small", "mail")
	c.stripe.Bought(c.box, stripetest.Good, c.price["big"])
	ada := c.forYears(c.ada)
	clean := func(what string, a answer) answer {
		t.Helper()
		out := a.body
		for _, one := range a.invoiceRows() {
			out = strings.ReplaceAll(out, one.file, "FILE")
		}
		if found := ofStripesOwn.FindString(out); found != "" {
			t.Errorf("PAY-R11 %s has %q in it", what, found)
		}
		if a.to != "" && isIn(ada.root, a.to) && ofStripesOwn.MatchString(a.to) {
			t.Errorf("PAY-R11 %s leads to %q", what, a.to)
		}
		return a
	}
	file := clean("the page", ada.at(billingAt)).invoiceRows()[0].file
	ada.get(file)
	back := c.leadsBackFrom(c.toTheCard(ada))
	if ofStripesOwn.MatchString(back) {
		t.Errorf("PAY-R11 the way back from the card is %q", back)
	}
	clean("back from the card", ada.lands(ada.get(strings.TrimPrefix(back, c.site))))
	for _, trouble := range awayFor {
		mended := c.stripe.Breaks("* *", trouble)
		clean("the page without Stripe", ada.at(billingAt))
		clean("a file without Stripe", ada.get(file))
		for _, path := range []string{cardAt, receiptsAt, cancelAt, stayAt, fixAt, otherCardAt} {
			a := clean(path+" without Stripe", ada.post(ada.root+"/admin"+path, nil))
			clean("the page after "+path+" without Stripe", ada.lands(a))
		}
		mended()
	}
	for _, path := range []string{cancelAt, stayAt, receiptsAt} {
		clean("the page after "+path, ada.lands(ada.post(ada.root+"/admin"+path, nil)))
	}
	c.takesOver()
	c.settled()
	if found := ofStripesOwn.FindString(log.String()); found != "" {
		t.Errorf("PAY-R15 the log says %q:\n%s", found, log.String())
	}
	for _, one := range []string{c.ada.Username, "owner@example.com", stripetest.Key, "4242"} {
		if ownprocess.Says(log.String(), one) {
			t.Errorf("PAY-R15 the log says %q", one)
		}
	}
}

// ---- without Stripe ----

// TestWithoutStripeThereIsNoPageOfPayments: on an install and on a service that sells nothing its
// addresses answer as ones that never were, no page has a word of it, and the plan's page reads
// nothing that it didn't read before.
func TestWithoutStripeThereIsNoPageOfPayments(t *testing.T) { // PAY-AC5, PAY-R4
	t.Parallel()
	h := theService(t, withContact)
	h.isSoldWith(t, "Small (made up)")
	install, _ := testRouterWith(t, func(*serverDeps) {})
	for what, v := range map[string]*visitor{"the service": h.as(h.ada, h.acme), "an install": admin(t, install)} {
		for _, method := range []string{"GET", "POST"} {
			ask := func(path string) answer {
				if method == "POST" {
					return v.post(v.root+"/admin"+path, nil)
				}
				return v.get(v.root + "/admin" + path)
			}
			for _, path := range []string{billingAt, invoicesAt + "in_1", cardAt, receiptsAt, cancelAt, stayAt, fixAt, otherCardAt} {
				never := "/plan/" + strings.Repeat("never", 2)
				a, b := ask(path), ask(never)
				if a.status != b.status || a.to != b.to || strings.ReplaceAll(a.body, path, never) != b.body || a.status == http.StatusOK {
					t.Errorf("PAY-AC5 without Stripe %s /admin%s answers %d on %s, and one that never was %d", method, path, a.status, what, b.status)
				}
			}
		}
	}
	ada := h.as(h.ada, h.acme)
	for _, path := range []string{"", "/plan", "/organization", "/members"} {
		plainly(ada.at(path)).saysNone(t, "PAY-R4 "+path, "Payment", "Invoices", "invoices", "Receipts", cancelPlan, keepPlan, "Next payment")
	}
	// What is only for whoever pays isn't asked about.
	h.settled()
	asks := dbfail.Watch(t, h.main.DB())
	if n := asks.During(nil, func() { ada.at("/plan") }); n < 5 {
		t.Fatalf("the page of the plan asks %d things, so this tests nothing", n)
	}
	for _, one := range asks.Who() {
		if strings.Contains(one, ").Standing") || strings.Contains(one, ").Checkout") {
			t.Errorf("PAY-R4 without Stripe the page of the plan asks how somebody pays: %s", one)
		}
	}
}

// TestTheDataCanNotBeRead: then the page says that something went wrong, and never that there is
// nothing to pay.
func TestTheDataCanNotBeRead(t *testing.T) { // PAY-AC23, GRD-AC25
	t.Parallel()
	const parts = 3
	for part := range parts {
		t.Run(fmt.Sprintf("part %d of %d", part+1, parts), func(t *testing.T) {
			t.Parallel()
			c := aPayingOne(t, aMarchDay, "small")
			ada := c.forYears(c.ada)
			c.bill(ada)
			c.settled()
			n, q := 0, dbfail.Watch(t, c.main.DB())
			q.EachOf(t, part, parts, func() {
				a := ada.get(ada.root + "/admin" + billingAt)
				n++
				if a.status == http.StatusOK {
					says := mainOf(a).words
					for _, one := range []string{nothingDue, noInvoices, "is on the Start plan"} {
						if strings.Contains(says, one) {
							t.Errorf("PAY-AC23 with its data refused the page says %q: %.300s", one, says)
						}
					}
				}
				if strings.Contains(a.body, dbfail.Word) {
					t.Errorf("GRD-AC25 the page says why its data was refused: %.300s", a.body)
				}
			}, func(string) {})
			if n < 2 {
				t.Errorf("the page was opened %d times, so this tests nothing", n)
			}
		})
	}
}
