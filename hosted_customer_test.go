package main

import (
	"fmt"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// One customer from the sign-up to the last click (T31 of phase 3), by the pages alone: what each
// part does is tested where it was built, and here that they hold together. What is expected comes
// from planning/specs/payments.md (PAY-R14, R20 to R22), the epic's T31, and §4 of the design.
// Every name, number and price is made up.
//
// The steps of T27 (a payment that fails) have their place in livesHere, at the words "comes here".

const (
	nora     = "nora@people.example"
	harbour  = "Harbour & Söhne"
	herWords = "zz-harbour asks for a quote"
	herBooks = "books@harbour.example"
)

// customer is somebody who came by the sign-up, and what is known of them outside.
type customer struct {
	*counter
	v          *visitor
	form, list string
	came       int      // how many visitors came by visitorsCome
	unsent     []string // the words and addresses of those of whom no email went out
	named      []int64  // each sum that a page named, in the order in which it was due
	at         struct{ customer, subscription string }
}

// signsUpAnew makes an account and an organization as anybody does. From then on the helpers of the
// counter, which are of Acme and Ada, are of these.
func (c *counter) signsUpAnew() *customer {
	c.t.Helper()
	v, link := c.waiting(c.letters, nora, hers)
	verified := v.confirms(link, "Confirm", hers)
	made := v.lands(v.press(v.lands(v.get(verified.link(c.t, "Go on"))), "Create organization", typing{"Name": harbour}))
	made.saysAll(c.t, "ORG-R3 named", harbour)
	parts := strings.Split(made.path, "/")
	if len(parts) < 4 || !isIn(rootOf(parts[2]), made.path) {
		c.t.Fatalf("ORG-R3 whoever named an organization is led to %q, want into it", made.path)
	}
	c.acme, c.ada = parts[2], access.User{ID: c.account(nora), Username: nora}
	v.root = rootOf(c.acme)
	return &customer{counter: c, v: v}
}

// collects has a form and a waitlist made on their pages, each with an email for whoever comes, and a
// visitor write to the form.
func (c *customer) collects() {
	c.t.Helper()
	for path, fields := range map[string]url.Values{
		"/admin/forms/new":     {"name": {"Harbour quotes"}, "email_to": {nora}},
		"/admin/waitlists/new": {"name": {"Harbour tours"}, "confirm_subject": {"You are on the list"}, "confirm_body": {"zz-harbour writes to {{email}}"}},
	} {
		if a := c.v.post(c.v.root+path, fields); a.status != http.StatusFound && a.status != http.StatusSeeOther {
			c.t.Fatalf("%s is answered %d: %.300s", path, a.status, mainOf(a).words)
		}
	}
	c.in(c.acme, func(s *store.Store) {
		c.must(s.DB().QueryRow("SELECT id FROM forms").Scan(&c.form))
		c.must(s.DB().QueryRow("SELECT id FROM waitlists").Scan(&c.list))
	})
	thanked(c.t, "a visitor of the harbour", writes(c.t, c.hosted, 7, "/f/"+c.form, chrome, "message="+url.QueryEscape(herWords)))
}

// visitorsCome is one who writes and one who joins the list. Both are thanked and are there. An email
// goes out about each where emails are paid for, and else the pages of the form and of the list say so.
func (c *customer) visitorsCome(when string, emails bool) {
	c.t.Helper()
	c.came++
	word, joins := fmt.Sprintf("zz-harbour-word-%d", c.came), fmt.Sprintf("zz-harbour-%d@visitors.example", c.came)
	thanked(c.t, when+", who writes", writes(c.t, c.hosted, 20+c.came, "/f/"+c.form, chrome, "message="+word))
	thanked(c.t, when+", who joins", writes(c.t, c.hosted, 20+c.came, "/w/"+c.list, chrome, "email="+joins))
	c.settled()
	if in := c.fate(c.acme, word); in.In != 1 {
		c.t.Errorf("PAY-R19 %s the message is %+v, want it in the inbox", when, in)
	}
	want := 0
	if emails {
		want = 1
	} else {
		c.unsent = append(c.unsent, word, joins)
	}
	if about, to := emailed(c.letters, word), len(lettersTo(c.letters, joins)); about != want || to != want {
		c.t.Errorf("PAY-R7 %s there go out %d emails about a message and %d to who joined, want %d of each", when, about, to, want)
	}
	for path, title := range map[string]string{"/forms/" + c.form + "/edit": noneAboutMessages, "/waitlists/" + c.list + "/edit": notInYourPlan} {
		a := plainly(mainOf(c.v.at(path)))
		if is := strings.Contains(a.words, title); is == emails || (a.linkOrNone(addEmail) != "") == emails {
			c.t.Errorf("PAY-AC21 %s %s says %q: %v; and it leads on by %q: %v", when, path, title, is, addEmail, a.linkOrNone(addEmail) != "")
		}
	}
}

// shows is the page of the plan, which has to agree with Stripe.
func (c *customer) shows(when, plan string) {
	c.t.Helper()
	c.allAgrees("PAY-R14 "+when, c.v)
	mainOf(plainly(c.v.at("/plan"))).saysAll(c.t, "PAY-R14 "+when, "is on the "+plan+" plan")
}

// turns goes over the turn of a month to the night after it.
func (c *customer) turns(to time.Month) {
	c.t.Helper()
	c.itIs(at(2027, to, 1, 11, 30)) // Stripe turns a month at ten, and takes the money an hour later
	c.takesOver()
	c.itIs(at(2027, to, 2, 3, 30))
	c.behind.Round(c.t.Context())
	c.takesOver()
	c.settled()
}

// paysOn is a payment by whoever has none that goes on, from the page of a plan or of an extra on, and
// what the page says that it leads back to. Today's sum is named, and that of a month is given.
func (c *customer) paysOn(page answer, says string) (monthly int64) {
	c.t.Helper()
	path, form := c.v.fills(page, goOn, nil)
	first := func(row string) int64 { return centsOf(c.t, strings.Split(page.said(c.t, row), ",")[0]) }
	today, monthly := first("Today"), first("Every month")
	p := c.ofStripe("PAY-AC7", c.v.post(path, form))
	c.is("PAY-R9 the payment page asks for", fmt.Sprint(p.Cents), fmt.Sprint(today))
	c.pays(p)
	c.comes(c.v, p.Back).saysAll(c.t, "PAY-AC8", says)
	c.takesOver()
	is := c.subscription()
	c.at.customer, c.at.subscription = fmt.Sprint(is["customer"]), fmt.Sprint(is["id"])
	c.named = append(c.named, today)
	return monthly
}

// takesMore is what is paid at once by whoever pays already: a bigger plan or an extra.
func (c *customer) takesMore(what string, o namedSum) (monthly int64) {
	c.t.Helper()
	if done, a := c.presses(what, c.v, o); !done {
		c.t.Fatalf("%s: nothing was done: %.500s", what, mainOf(a).words)
	}
	c.takesOver()
	c.named = append(c.named, o.today)
	c.paysAsNamed(what)
	return o.monthly
}

// isNoted fails unless Stripe has this, and each page of ours says it.
func (c *customer) isNoted(when, there, plan string) {
	c.t.Helper()
	c.is("PAY-R14 "+when+" Stripe has", c.saidThere(), there)
	c.shows(when, plan)
	c.saysTheSame(when, c.v)
}

// taken are the sums that Stripe took of them, the oldest first, and the card of each.
func (c *customer) taken() (all []int64, cards []string) {
	c.t.Helper()
	rows, _ := c.inStripe("GET", "charges", "limit", "100")["data"].([]any)
	for _, one := range slices.Backward(rows) {
		if is := one.(map[string]any); is["customer"] == c.at.customer && is["paid"] == true {
			all = append(all, int64(is["amount"].(float64)-is["amount_refunded"].(float64)))
			cards = append(cards, fmt.Sprint(is["payment_method_details"].(map[string]any)["card"].(map[string]any)["last4"]))
		}
	}
	return all, cards
}

// paysAsNamed fails unless Stripe took each sum that a page named, once, and no other.
func (c *customer) paysAsNamed(when string) {
	c.t.Helper()
	if got, _ := c.taken(); !slices.Equal(got, c.named) {
		c.t.Fatalf("PAY-R14 %s there was taken %v, and the pages named %v", when, got, c.named)
	}
}

// changesTheCard goes to Stripe's page of it and back, and has the receipts sent to them again after
// somebody at Stripe wrote another address there.
func (c *customer) changesTheCard(from, to stripetest.Card) {
	c.t.Helper()
	a := c.bill(c.v)
	c.is("PAY-AC24 the card is", a.said(c.t, "Card"), "Visa ending in "+string(from))
	c.is("PAY-R11 the receipts go", a.said(c.t, "Receipts to"), nora)
	if a.buttonOf(sendToMe) != nil {
		c.t.Errorf("PAY-R11 the receipts are theirs, and the page has %q", sendToMe)
	}
	c.stripe.Picks(c.toTheCard(c.v), to)
	c.is("PAY-AC24 back from Stripe the card is", c.comesBack(c.v).said(c.t, "Card"), "Visa ending in "+string(to))

	c.inStripe("POST", "customers/"+c.at.customer, "email", herBooks)
	a = c.bill(c.v)
	c.is("PAY-R11 changed at Stripe, the receipts go", a.said(c.t, "Receipts to"), herBooks)
	c.is("PAY-R11 then they go", c.lands(c.v, c.v.press(a, sendToMe, nil)).said(c.t, "Receipts to"), nora)
	c.is("PAY-R11 at Stripe they go", fmt.Sprint(c.inStripe("GET", "customers/"+c.at.customer)["email"]), nora)
}

// hasInvoices fails unless the page of payment lists each sum that a page named, paid on these days,
// the oldest first, and each file is that of its own invoice.
func (c *customer) hasInvoices(when string, days ...string) {
	c.t.Helper()
	if len(days) != len(c.named) {
		c.t.Fatalf("PAY-AC23 %s there are %d days for %d sums", when, len(days), len(c.named))
	}
	var want []string
	for n, day := range slices.Backward(days) {
		want = append(want, day+", 2027 "+dollars(c.named[n])+" paid")
	}
	rows, there := c.bill(c.v).invoiceRows(), c.theInvoices(c.at.customer)
	if got := saidOf(rows); !slices.Equal(got, want) {
		c.t.Fatalf("PAY-AC23, PAY-R14 %s the invoices are\n%q, want\n%q", when, got, want)
	}
	for n, one := range rows {
		if a := c.v.get(one.file); a.to == "" || a.to != there[n]["invoice_pdf"] {
			c.t.Errorf("PAY-AC23 %s the file of %q is answered %d, to %q, want %v", when, one.says, a.status, a.to, there[n]["invoice_pdf"])
		}
	}
}

// livesHere is their time with the service: up to the day before they leave, with a plan that goes on.
func livesHere(t *testing.T) *customer {
	t.Helper()
	letters := postbox.Open(t)
	c := aCounter(t, aMarchDay, func(d *hostedDeps) { d.sendsTo(letters) })
	c.letters = letters
	c.stripe.Bought(c.box, stripetest.Good, c.price["small"]) // somebody else, all the while
	c.takesOver()
	who := c.signsUpAnew()
	who.shows("signed up", "Start")
	who.collects()

	who.visitorsCome("on the first plan", false)

	// The first payment.
	monthly := who.paysOn(who.opensPay(who.v, "small"), "is on the Small plan now")
	who.paysAsNamed("with the first payment")
	who.isNoted("paid", "Small", "Small")
	who.visitorsCome("with the emails of the plan", true)

	// Email beside it.
	who.passes(time.Hour)
	monthly += who.takesMore("PAY-AC16 with email", who.offersExtra(who.v, "mail"))
	who.isNoted("with email", "Email, Small", "Small")

	who.turns(time.April)
	who.named = append(who.named, monthly)
	who.paysAsNamed("a month later")

	// Email is stopped, kept and stopped again. The bigger plan after it leaves that as it is.
	who.passes(24 * time.Hour)
	who.stops(who.v, "Email")
	who.isNoted("with email stopped", "Email, Small; then Small", "Small")
	who.passes(time.Hour)
	who.keepsExtra(who.v, "Email")
	who.isNoted("with email kept", "Email, Small", "Small")
	who.passes(time.Hour)
	who.stops(who.v, "Email")
	who.itIs(at(2027, 4, 10, 9, 0))
	monthly = who.takesMore("PAY-AC13 with the bigger plan", who.offers(who.v, "big"))
	who.isNoted("with the bigger plan", "Big, Email; then Big", "Big")

	// A smaller one for the 1st, and then they stay after all.
	who.passes(48 * time.Hour)
	who.goesDown(who.v, "small")
	who.isNoted("with a smaller one noted", "Big, Email; then Small", "Big")
	who.passes(time.Hour)
	who.keeps(who.v)
	who.isNoted("with that taken back", "Big, Email; then Big", "Big")
	// T27 comes here: on the 1st the card is refused, the page says so, and they pay after it.

	// Another card. Then they cancel, and stay after all: the button is that of the page of payment.
	who.passes(24 * time.Hour)
	who.hasInvoices("in April", "March 20", "March 20", "April 1", "April 10")
	who.changesTheCard(stripetest.Good, stripetest.Slow)
	who.passes(24 * time.Hour)
	who.cancels(who.v)
	who.isNoted("cancelled", "Big, Email; then nothing", "Big")
	who.passes(24 * time.Hour)
	who.lands(who.v, who.v.press(who.bill(who.v), keepPlan, nil))
	who.isNoted("kept", "Big, Email; then Big", "Big")
	who.paysAsNamed("cancelled and kept")

	who.turns(time.May)
	who.named = append(who.named, monthly)
	who.paysAsNamed("after the month in which they stayed")
	who.isNoted("after the month in which they stayed", "Big", "Big")
	who.hasInvoices("in May", "March 20", "March 20", "April 1", "April 10", "May 1")
	who.visitorsCome("without the extra, on a plan with emails", true)
	if _, got := who.taken(); !slices.Equal(got, []string{"4242", "4242", "4242", "4242", "7726"}) {
		t.Errorf("PAY-AC24 the sums were taken from the cards %q, want the last one from the new card", got)
	}

	// Everything along.
	who.itIs(at(2027, 5, 11, 9, 0))
	had := len(lettersTo(letters, nora))
	file := inTheZip(t, who.v.loads(who.v.makesFile(nil)).body)
	for _, want := range []string{"Harbour quotes", herWords, nora} {
		if !strings.Contains(file, want) {
			t.Errorf("PAY-R20 the file has no %q", want)
		}
	}
	for _, no := range []string{"zz-acme", "zz-box", "ben@people.example", who.at.customer, who.at.subscription} {
		if strings.Contains(file, no) {
			t.Errorf("PAY-R20 the file has %q, which isn't theirs", no)
		}
	}
	mailTo(t, letters, nora, had+1).Says(t, "Your export is ready", harbour)
	who.settled()
	return who
}

// leaves cancels the plan, deletes the organization and then the account.
func (c *customer) leaves() {
	c.t.Helper()
	t := c.t
	c.v.asksToRemove().saysAll(t, "PAY-R21 with a plan that goes on", payFirst)
	c.cancels(c.v)
	c.isNoted("cancelled", "Big; then nothing", "Big")
	c.v.removesIt(harbour).saysAll(t, "PAY-AC36", harbour+" is deleted", "Your own account is still here.")
	c.settled()
	c.isLeft(t, "deleted", c.acme, false)
	at := c.v.root
	c.v.root = "" // they are in none
	c.v.lands(c.v.press(plainly(must(t, c.v.get(deletePage), http.StatusOK)), deleteMine, typing{herPassword: hers})).saysAll(t, "PAY-AC38", isDeleted)
	c.v.root = at
	c.settled()
	c.isGone("PAY-R22", nora)
	c.takesOver() // what Stripe has to tell of it, and all the rest once more
	c.settled()
}

// theirs are the words that nobody but they brought.
func (c *customer) theirs() []string {
	return []string{c.acme, harbour, "Harbour quotes", "Harbour tours", nora, herBooks, c.ada.ID, c.form, c.list, "zz-harbour", c.at.customer, c.at.subscription}
}

// noFileHas fails where a file of an organization, or one that was made for an owner, is theirs or
// has something of them in it. The main database is asked by its tables.
func (c *customer) noFileHas(when string) {
	c.t.Helper()
	c.closesAll()                              // what each holds is in its file then
	if left := c.onTheDisk(); len(left) != 0 { // a zip doesn't show its words, and nobody else asked for one
		c.t.Errorf("PAY-AC37 %s %d files with everything are left", when, len(left))
	}
	c.must(filepath.WalkDir(c.dir, func(path string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if strings.Contains(path, c.acme) {
			c.t.Errorf("PAY-AC37 %s there is still %s", when, path)
		}
		if of := filepath.Base(filepath.Dir(path)); !e.Type().IsRegular() || of != "orgs" && of != "exports" {
			return nil
		}
		content, err := os.ReadFile(path)
		for _, word := range c.theirs() {
			if strings.Contains(string(content), word) {
				c.t.Errorf("PAY-AC37 %s %s has %q in it", when, path, word)
			}
		}
		return err
	}))
}

// TestACustomerFromTheSignUpToTheLastClick: each sum is the one that the page named, and once the
// organization and the account are deleted nothing of them is anywhere here, the nights after it
// ask Stripe nothing of them, and nothing more is taken.
func TestACustomerFromTheSignUpToTheLastClick(t *testing.T) { // PAY-R14, PAY-R20, PAY-R21, PAY-R22, PAY-AC37, PAY-AC39, design E18
	t.Parallel()
	c := livesHere(t)
	if those := dbfail.Holding(t, c.main.DB(), c.theirs()...); len(those) < 5 {
		t.Fatalf("while they are here only %q have something of them, so this tests nothing", those)
	}
	c.leaves()

	// What Stripe told is kept for 30 days (design §1), and names them until then.
	if those := slices.DeleteFunc(dbfail.Left(t, c.main.DB(), c.theirs()...), func(column string) bool { return strings.HasPrefix(column, "stripe_news.") }); len(those) > 0 {
		t.Errorf("PAY-AC37, PAY-AC39 at once the main database has something of them in %q", those)
	}
	c.noFileHas("at once")
	letters, asked := len(newLetters(c.letters)), len(c.stripe.Asked())
	for _, night := range []time.Time{at(2027, 5, 12, 3, 30), at(2027, 5, 13, 3, 30), at(2027, 6, 1, 3, 30), at(2027, 6, 1, 11, 30), at(2027, 6, 2, 3, 30), at(2027, 6, 12, 3, 30)} {
		c.itIs(night)
		c.behind.Round(t.Context())
		c.behind.LookAtStripe(t.Context())
		c.settled()
	}
	since := c.stripe.Asked()[asked:]
	if len(since) == 0 {
		t.Error("no night asked Stripe anything, so this tests nothing")
	}
	for _, one := range since {
		if says := one.Path + " " + one.Key + " " + fmt.Sprint(one.Form); slices.ContainsFunc(c.theirs(), func(word string) bool { return strings.Contains(says, word) }) {
			t.Errorf("PAY-AC37 a night after it Stripe is asked %s %s", one.Method, says)
		}
	}
	if n := len(newLetters(c.letters)); n != letters {
		t.Errorf("PAY-AC37, PAY-AC39 in the nights after it %d emails went out, the last to %v", n-letters, newLetters(c.letters)[n-1].To)
	}

	// At Stripe: it has ended, nothing is open, and there was taken what the pages named.
	c.is("PAY-AC37 its subscription is", fmt.Sprint(c.inStripe("GET", "subscriptions/"+c.at.subscription)["status"]), "canceled")
	c.paysAsNamed("a month after the end")
	if open := c.open(); len(open) != 0 {
		t.Errorf("PAY-AC37 %d payment pages can still be paid", len(open))
	}
	if owed := c.owed(); len(owed) != 0 {
		t.Errorf("PAY-AC37 %v is owed", owed)
	}

	// Here: no row, no file and no page.
	if those := dbfail.Left(t, c.main.DB(), c.theirs()...); len(those) > 0 {
		t.Errorf("PAY-AC37, PAY-AC39 the main database has something of them in %q", those)
	}
	c.noFileHas("a month later")
	if is := sameAnswer(asIfAt(writes(t, c.hosted, 8, "/f/"+c.form, chrome, "email=zz-lost@example.org"), c.form), c.neverWasThere("/f/", chrome)); is != "" {
		t.Errorf("PAY-AC37 their form is told from one that never was: %s", is)
	}
	if c.getsIn(nora, hers) {
		t.Error("PAY-AC39 they can still sign in")
	}

	// And whoever else is here has what they had, and paid for each month.
	c.is("PAY-R14 the other one has", c.has(c.box), onSmall)
	c.signsUpAnew().shows("signed up again with the same address", "Start")
}

// TestACustomerWhoStopsPayingStays: the last day that was paid passes, and from its midnight on they are
// on the first plan with all that they have, their invoices too. Nothing more is taken and nobody
// writes to them; messages arrive, and no email goes out about them. Months later they pay for email
// alone, as the same customer, stop that too, and its last day passes as well.
func TestACustomerWhoStopsPayingStays(t *testing.T) { // PAY-AC25, PAY-AC23, PAY-AC16, PAY-AC19, PAY-AC21, PAY-D6, PAY-R7, PAY-R8, PAY-R14, design E9, E22
	t.Parallel()
	c := livesHere(t)
	c.cancels(c.v)
	c.isNoted("cancelled", "Big; then nothing", "Big")
	c.settled()
	changed, letters, customer := c.writes(), len(newLetters(c.letters)), c.at.customer
	c.itIs(at(2027, 5, 31, 23, 59))
	c.takesOver()
	c.is("PAY-R8 in the last minute they have", c.has(c.acme), onBig)
	c.saysTheSame("in the last minute", c.v)
	for _, hour := range []int{0, 9} { // Stripe ends it at ten
		c.itIs(at(2027, 6, 1, hour, 0))
		c.takesOver()
		c.is(fmt.Sprintf("PAY-R8 on June 1 at %d they have", hour), c.has(c.acme), onStart)
		c.saysTheSame(fmt.Sprintf("on June 1 at %d", hour), c.v)
	}
	days := []string{"March 20", "March 20", "April 1", "April 10", "May 1"}
	for _, to := range []time.Month{time.June, time.July} {
		c.turns(to)
		c.paysAsNamed("in " + to.String())
		c.shows("in "+to.String(), "Start")
		c.saysTheSame("in "+to.String(), c.v)
		c.hasInvoices("in "+to.String(), days...)
	}
	if n := c.writes() - changed; n != 0 {
		t.Errorf("PAY-AC25 after the cancellation the service asked Stripe %d times to change something", n)
	}
	for _, one := range newLetters(c.letters)[letters:] {
		t.Errorf("PAY-AC25 they left the plan as they wished, and an email went to %v:\n%.600s", one.To, one.Raw)
	}
	c.in(c.acme, func(s *store.Store) {
		if those := dbfail.Holding(t, s.DB(), herWords); len(those) == 0 {
			t.Error("PAY-R8 the message that they had is not there any more")
		}
	})
	c.visitorsCome("on the first plan again", false)

	monthly := c.paysOn(c.opensExtra(c.v, "mail"), emailIsOn)
	c.is("PAY-R14 it is paid again by the customer", c.at.customer, customer)
	days = append(days, "July 2")
	c.isNoted("with email alone", "Email", "Start")
	c.is("PAY-D6 with email alone they have", c.has(c.acme), mailOnMain)
	c.visitorsCome("with email alone", true)
	c.stops(c.v, "Email")
	c.isNoted("with email alone, and stopped", "Email; then nothing", "Start")
	c.keepsExtra(c.v, "Email")
	c.isNoted("with email alone, and kept", "Email", "Start")
	c.turns(time.August)
	c.named, days = append(c.named, monthly), append(days, "August 1")
	c.stops(c.v, "Email")
	c.itIs(at(2027, 8, 31, 23, 59))
	c.visitorsCome("in the last minute of email", true)
	c.itIs(at(2027, 9, 1, 0, 0))
	c.visitorsCome("in the first minute without", false)
	c.turns(time.September)
	c.shows("without email", "Start")
	c.saysTheSame("without email", c.v)
	c.paysAsNamed("without email")
	c.hasInvoices("without email", days...)
	for _, one := range c.unsent { // the first of them came in March, before anything was paid
		if n := emailed(c.letters, one); n != 0 {
			t.Errorf("PAY-AC19 of %s no email went out then, and %d did later", one, n)
		}
	}
}

// TestACopyFromBeforeSomebodyLeft: the whole service is put back from it. They are there again as
// they were, on the first plan, as Stripe has nothing of theirs that goes on; nothing is taken for
// it and nothing begins there. They can pay again, or delete it again.
func TestACopyFromBeforeSomebodyLeft(t *testing.T) { // PAY-R14, PAY-AC37, PAY-D13, design §2, E24
	t.Parallel()
	c := livesHere(t)
	folder := filepath.Join(t.TempDir(), "before")
	c.must(os.CopyFS(folder, os.DirFS(c.dir)))
	c.passes(time.Hour)
	c.leaves()
	c.passes(24 * time.Hour)

	is := &customer{counter: c.putBack(folder), form: c.form, list: c.list, named: c.named, at: c.at}
	is.v = is.browser()
	is.v.root = rootOf(is.acme)
	is.v.lands(is.v.signsIn(nora, hers))
	is.is("with the copy they have", is.has(is.acme), onBig)
	asked, letters := is.writes(), len(newLetters(is.letters))
	is.itIs(at(2027, 5, 13, 3, 30))
	is.behind.Round(t.Context())
	is.settled()
	is.is("design E24 a day later they have", is.has(is.acme), onStart)
	is.is("design E24 a day later the other one has", is.has(is.box), onSmall)
	mainOf(plainly(is.v.at("/plan"))).saysAll(t, "design E24", "is on the Start plan")
	is.in(is.acme, func(s *store.Store) {
		if those := dbfail.Holding(t, s.DB(), herWords); len(those) == 0 {
			t.Error("PAY-D13 the message that the copy has is not there")
		}
	})
	for _, to := range []time.Month{time.June, time.July} {
		is.turns(to)
		is.paysAsNamed("put back, in " + to.String())
	}
	if n := is.writes() - asked; n != 0 {
		t.Errorf("PAY-AC37 put back, the service asked Stripe %d times to change something", n)
	}
	for _, one := range newLetters(is.letters)[letters:] {
		t.Errorf("PAY-R14 nobody did anything, and an email went to %v:\n%.600s", one.To, one.Raw)
	}

	// They go on, or go again.
	p := is.ofStripe("PAY-AC7 they pay again", is.goesOn(is.v, "small"))
	is.pays(p)
	is.comes(is.v, p.Back)
	is.takesOver()
	is.is("PAY-AC7 paid again they have", is.has(is.acme), onSmall)
	is.goesDown(is.v, "start")
	is.v.removesIt(harbour).saysAll(t, "PAY-AC36 deleted again", harbour+" is deleted")
	is.settled()
	is.isLeft(t, "deleted again", is.acme, false)
	if n := len(is.subscriptions()); n != 0 {
		t.Errorf("PAY-AC37 deleted again, %d subscriptions go on", n)
	}
}
