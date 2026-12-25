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
// The steps of T25 (an extra), T26 (the card and the invoices) and T27 (a payment that fails) have
// their places in livesHere, at the words "comes here".

const (
	nora     = "nora@people.example"
	harbour  = "Harbour & Söhne"
	herWords = "zz-harbour asks for a quote"
)

// customer is somebody who came by the sign-up, and what is known of them outside.
type customer struct {
	*counter
	v     *visitor
	form  string
	named []int64 // each sum that a page named, in the order in which it was due
	at    struct{ customer, subscription string }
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

// collects has a form made on its page, and a visitor write to it.
func (c *customer) collects() {
	c.t.Helper()
	if a := c.v.post(c.v.root+"/admin/forms/new", url.Values{"name": {"Harbour quotes"}}); a.status != http.StatusFound && a.status != http.StatusSeeOther {
		c.t.Fatalf("a form is answered %d: %.300s", a.status, mainOf(a).words)
	}
	c.in(c.acme, func(s *store.Store) {
		forms, err := s.Forms(access.AllForms())
		c.must(err)
		if len(forms) != 1 {
			c.t.Fatalf("there are %d forms, want one", len(forms))
		}
		c.form = forms[0].ID
	})
	thanked(c.t, "a visitor of the harbour", writes(c.t, c.hosted, 7, "/f/"+c.form, chrome, "message="+url.QueryEscape(herWords)))
}

// shows is the page of the plan, which has to agree with Stripe.
func (c *customer) shows(when, plan string) {
	c.t.Helper()
	c.agrees("PAY-R14 "+when, c.v)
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

// taken are the sums that Stripe took of them, the oldest first.
func (c *customer) taken() (all []int64) {
	c.t.Helper()
	rows, _ := c.inStripe("GET", "charges", "limit", "100")["data"].([]any)
	for _, one := range slices.Backward(rows) {
		if is := one.(map[string]any); is["customer"] == c.at.customer && is["paid"] == true {
			all = append(all, int64(is["amount"].(float64)-is["amount_refunded"].(float64)))
		}
	}
	return all
}

// paysAsNamed fails unless Stripe took each sum that a page named, once, and no other.
func (c *customer) paysAsNamed(when string) {
	c.t.Helper()
	if got := c.taken(); !slices.Equal(got, c.named) {
		c.t.Fatalf("PAY-R14 %s there was taken %v, and the pages named %v", when, got, c.named)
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

	// The first payment.
	page := who.opensPay(who.v, "small")
	path, form := who.ticks(who.v, page, goOn)
	today, monthly := centsOf(t, strings.Split(page.said(t, "Today"), ",")[0]), centsOf(t, strings.Split(page.said(t, "Every month"), ",")[0])
	p := who.ofStripe("PAY-AC7", who.v.post(path, form))
	who.is("PAY-R9 the payment page asks for", fmt.Sprint(p.Cents), fmt.Sprint(today))
	who.pays(p)
	who.comes(who.v, p.Back).saysAll(t, "PAY-AC8", "is on the Small plan now")
	who.takesOver()
	is := who.subscription()
	who.at.customer, who.at.subscription = fmt.Sprint(is["customer"]), fmt.Sprint(is["id"])
	who.named = append(who.named, today)
	who.paysAsNamed("with the first payment")
	who.shows("paid", "Small")
	// T25 comes here: they add the emails and pay for them.

	who.turns(time.April)
	who.named = append(who.named, monthly)
	who.paysAsNamed("a month later")

	// A bigger plan, at once.
	who.itIs(at(2027, 4, 10, 9, 0))
	o := who.offers(who.v, "big")
	if done, a := who.presses("PAY-AC13 to Big", who.v, o); !done {
		t.Fatalf("PAY-AC13 to Big nothing was done: %.500s", mainOf(a).words)
	}
	who.takesOver()
	who.named = append(who.named, o.today)
	who.paysAsNamed("with the bigger plan")
	who.shows("with the bigger plan", "Big")

	// A smaller one for the 1st, and then they stay after all.
	who.passes(48 * time.Hour)
	who.goesDown(who.v, "small")
	who.is("PAY-AC14 noted Stripe has", who.saidThere(), "Big; then Small")
	who.shows("with a smaller one noted", "Big")
	who.passes(time.Hour)
	who.keeps(who.v)
	who.is("PAY-AC14 taken back Stripe has", who.saidThere(), "Big")
	who.shows("with that taken back", "Big")
	// T27 comes here: on the 1st the card is refused, the page says so, and they pay after it.
	// T26 comes here: another card, and the list of the invoices with these sums.

	who.turns(time.May)
	who.named = append(who.named, o.monthly)
	who.paysAsNamed("after the month in which they stayed")
	who.shows("after the month in which they stayed", "Big")

	// Everything along.
	who.itIs(at(2027, 5, 11, 9, 0))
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
	mailTo(t, letters, nora, 2).Says(t, "Your export is ready", harbour)
	who.settled()
	return who
}

// leaves cancels the plan, deletes the organization and then the account.
func (c *customer) leaves() {
	c.t.Helper()
	t := c.t
	c.v.asksToRemove().saysAll(t, "PAY-R21 with a plan that goes on", payFirst)
	c.goesDown(c.v, "start")
	c.is("PAY-AC14 cancelled Stripe has", c.saidThere(), "Big; then nothing")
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
	return []string{c.acme, harbour, "Harbour quotes", nora, c.ada.ID, c.form, "zz-harbour", c.at.customer, c.at.subscription}
}

// noFileHas fails where a file of an organization, or one that was made for an owner, is theirs or
// has something of them in it. The main database is asked by its tables.
func (c *customer) noFileHas(when string) {
	c.t.Helper()
	c.closesAll() // what each holds is in its file then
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

	is := &customer{counter: c.putBack(folder), form: c.form, named: c.named, at: c.at}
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
