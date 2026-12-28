package main

import (
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// The driver of the tests of paying (T22 of phase 3 and later): the whole service with a Stripe
// of the test's beside it, and owners who go from page to page as a browser without a script
// does. What is expected comes from planning/specs/payments.md, the design's §2, §3 and E1 to
// E31, the epic and the drawings named plan.* in planning/design/batch-8 and batch-2. Every
// name, number and price is made up.

// counter is the service and Stripe, both on one clock.
type counter struct {
	*hosted
	stripe         *stripetest.Stripe
	product, price map[string]string // the ids in Stripe, by a short name
	letters        *postbox.Box      // where its emails go, nil where it sends none
}

// aMarchDay is one on which things are paid here: there are 11 days and 22 hours left.
var aMarchDay = time.Date(2027, time.March, 20, 12, 0, 0, 0, time.UTC)

const (
	ofStart = "formward=plan first=yes place=1 forms=3 users=4 submissions=70 held_days=9 emails=0 agents=no"
	ofSmall = "formward=plan place=2 forms=13 users=12 submissions=1700 held_days=19 emails=40 agents=yes"
	ofBig   = "formward=plan place=3 forms=31 users=21 submissions=7100 held_days=29 emails=410 agents=yes"
	ofMail  = "formward=extra place=1 emails=430"
)

// aCounter is the service on a day, with both organizations on the first plan, which is free.
func aCounter(t *testing.T, day time.Time, more ...func(*hostedDeps)) *counter {
	t.Helper()
	c := &counter{stripe: stripetest.New(t), product: map[string]string{}, price: map[string]string{}}
	c.stripe.Advance(day)
	for _, one := range []struct {
		short, name string
		cents       int
		settings    string
	}{{"start", "Start", 0, ofStart}, {"small", "Small", 1100, ofSmall}, {"big", "Big", 3300, ofBig}, {"mail", "Email", 700, ofMail}} {
		c.product[one.short], c.price[one.short] = c.stripe.Sells(one.name, one.cents, stripeSettings(one.settings))
	}
	c.hosted = theService(t, func(d *hostedDeps) {
		withContact(d)
		d.paidAt(t, c.stripe)
		for _, change := range more {
			change(d)
		}
	})
	c.itIs(day)
	c.takesOver()
	for _, id := range []string{c.acme, c.box} {
		c.must(c.main.PutOnPlan(id, c.product["start"]))
	}
	return c
}

func stripeSettings(words string) map[string]string {
	all := map[string]string{}
	for _, one := range strings.Fields(words) {
		name, value, _ := strings.Cut(one, "=")
		all[name] = value
	}
	return all
}

func (c *counter) must(err error) {
	c.t.Helper()
	if err != nil {
		c.t.Fatal(err)
	}
}

// itIs moves the clock of the service and that of Stripe to a moment.
func (c *counter) itIs(at time.Time) {
	c.t.Helper()
	c.clock.Store(at.UnixNano())
	c.stripe.Advance(at)
}

func (c *counter) passes(d time.Duration) { c.t.Helper(); c.itIs(c.now().Add(d)) }

// takesOver has the service read what is sold, as it does within a minute of a change.
func (c *counter) takesOver() {
	c.t.Helper()
	for _, one := range c.stripe.News() {
		c.hears(one)
	}
	c.behind.LookAtStripe(c.t.Context())
}

func (c *counter) hears(one stripetest.News) {
	c.t.Helper()
	if a := c.hearsOf(one.Body, stripetest.Proof(one.Body, stripetest.Secret, c.now()), nil); a.status != http.StatusOK {
		c.t.Fatalf("genuine news %s is answered %d", one.Kind, a.status)
	}
}

// inStripe is one request of somebody who works there.
func (c *counter) inStripe(method, where string, form ...string) map[string]any {
	c.t.Helper()
	got := c.stripe.Does(method, where, form...)
	if got["error"] != nil {
		c.t.Fatalf("%s %s is refused: %v", method, where, got["error"])
	}
	return got
}

// costs gives a product another price in Stripe, in the place of the one it had.
func (c *counter) costs(short string, cents int) {
	c.t.Helper()
	was := c.price[short]
	c.price[short], _ = c.inStripe("POST", "prices", "product", c.product[short], "currency", "usd", "unit_amount", fmt.Sprint(cents), "recurring[interval]", "month", "tax_behavior", "inclusive")["id"].(string)
	c.inStripe("POST", "prices/"+was, "active", "false")
}

// ---- what an owner does ----

// owner is Ada, who owns Acme, in a browser of her own.
func (c *counter) owner() *visitor { c.t.Helper(); return c.as(c.ada, c.acme) }

// anotherOwner is Mia, whom Ada made an owner beside her.
func (c *counter) anotherOwner() *visitor {
	c.t.Helper()
	c.becomes(c.mia, c.acme, "owner")
	return c.as(c.mia, c.acme)
}

const (
	goOn     = "Go on to payment"
	goAgain  = "Try again"
	thePlans = "/plan/choose"
)

// payFor is the page before the payment page, of a plan by its short name.
func (c *counter) payFor(short string) string { return thePlans + "/" + c.product[short] }

// opensPay opens that page.
func (c *counter) opensPay(v *visitor, short string) answer {
	c.t.Helper()
	return plainly(v.at(c.payFor(short)))
}

// ticks is what a page would send by a button, with these extras ticked and no other.
func (c *counter) ticks(v *visitor, page answer, button string, extras ...string) (path string, form url.Values) {
	c.t.Helper()
	path, form = v.fills(page, button, nil)
	for _, short := range extras {
		name := map[string]string{"mail": "Email, 430 a month"}[short]
		box := page.box(name)
		if box == nil {
			c.t.Fatalf("%s has no box to tick for %q: %.600s", page.path, name, page.reads())
		}
		value := box.attr("value")
		if value == "" {
			value = "on"
		}
		if !slices.Contains(form[box.attr("name")], value) {
			form.Add(box.attr("name"), value)
		}
	}
	return path, form
}

// box is the tick box of a page whose label begins with these words, or nil.
func (a answer) box(words string) *element {
	for _, label := range strings.Split(a.body, "<label")[1:] {
		label, _, _ = strings.Cut("<label"+label, "</label")
		inside, says := readHTML(label + "</label>")
		if !strings.HasPrefix(strings.TrimSpace(beforeAMark.ReplaceAllString(says, "$1")), words) {
			continue
		}
		for _, el := range append(inside, a.elements...) {
			if el.name == "input" && el.attr("type") == "checkbox" && (el.attr("id") == inside[0].attr("for") || slices.ContainsFunc(inside, func(one element) bool { return one.name == "input" && one.attr("name") == el.attr("name") })) {
				return &el
			}
		}
	}
	return nil
}

// goesOn presses the button for the payment page, and gives the answer to it.
func (c *counter) goesOn(v *visitor, short string, extras ...string) answer {
	c.t.Helper()
	page := c.opensPay(v, short)
	path, form := c.ticks(v, page, goOn, extras...)
	return v.post(path, form)
}

// page is a payment page at Stripe, as Stripe has it.
type page struct {
	URL, ID, Status string
	Cents           int64
	Back, Left      string // where it leads
	Prices          int    // how many things are on it
}

// ofStripe reads the address of a payment page off an answer, and what Stripe has of it.
func (c *counter) ofStripe(what string, a answer) page {
	c.t.Helper()
	at, id, is := strings.Cut(a.to, "/c/")
	if a.status != http.StatusSeeOther || !is || at != "https://pay.example" {
		c.t.Fatalf("%s it is answered %d, to %q, want to the payment page by 303: %.500s", what, a.status, a.to, mainOf(a).words)
	}
	return c.pageBy(a.to, id)
}

func (c *counter) pageBy(at, id string) page {
	c.t.Helper()
	is := c.inStripe("GET", "checkout/sessions/"+id)
	p := page{URL: at, ID: id, Status: fmt.Sprint(is["status"]), Back: fmt.Sprint(is["success_url"]), Left: fmt.Sprint(is["cancel_url"])}
	cents, _ := is["amount_total"].(float64)
	p.Cents = int64(cents)
	return p
}

// opened are the payment pages that Stripe was ever asked for, the oldest first.
func (c *counter) opened() (all []page) {
	c.t.Helper()
	rows, _ := c.inStripe("GET", "checkout/sessions", "limit", "100")["data"].([]any)
	for _, one := range slices.Backward(rows) {
		is := one.(map[string]any)
		url, _ := is["url"].(string)
		all = append(all, c.pageBy(url, is["id"].(string)))
	}
	return all
}

// open are those of them that can be paid.
func (c *counter) open() []page {
	c.t.Helper()
	return slices.DeleteFunc(c.opened(), func(p page) bool { return p.Status != "open" })
}

// pays is a customer who pays there with a card that is charged.
func (c *counter) pays(p page) {
	c.t.Helper()
	if err := c.stripe.Pays(p.URL, stripetest.Good); err != nil {
		c.t.Fatalf("the payment page can't be paid: %v", err)
	}
}

// comes follows a link that leads back here from Stripe, to the page at the end.
func (c *counter) comes(v *visitor, link string) answer {
	c.t.Helper()
	at, here := strings.CutPrefix(link, c.site)
	if !here || !strings.HasPrefix(at, rootOf(c.acme)+"/admin/plan") {
		c.t.Fatalf("design §3 the payment page leads back to %q, want a page of the plan of its organization", link)
	}
	return plainly(v.lands(v.get(at)))
}

// buys is an owner who goes all the way: the page, the payment page, the card and back.
func (c *counter) buys(v *visitor, short string, extras ...string) answer {
	c.t.Helper()
	p := c.ofStripe("buying "+short, c.goesOn(v, short, extras...))
	c.pays(p)
	return c.comes(v, p.Back)
}

// ---- what came of it ----

// has is the plan of an organization now, with its emails.
func (c *counter) has(id string) string {
	c.t.Helper()
	p, err := c.main.InForce(id)
	c.must(err)
	return fmt.Sprintf("%s with %d emails", p.Name, p.Emails)
}

func (c *counter) is(what, got, want string) {
	c.t.Helper()
	if got != want {
		c.t.Errorf("%s %s, want %s", what, got, want)
	}
}

const (
	onStart = "Start with 0 emails"
	onSmall = "Small with 40 emails"
	onBig   = "Big with 410 emails"
)

// paidAll is how many subscriptions there are, and the payments that were taken, in cents.
func (c *counter) paidAll() string {
	c.t.Helper()
	subscriptions, _ := c.inStripe("GET", "subscriptions", "limit", "100")["data"].([]any)
	var taken []int
	charges, _ := c.inStripe("GET", "charges", "limit", "100")["data"].([]any)
	for _, one := range slices.Backward(charges) {
		if is := one.(map[string]any); is["paid"] == true {
			taken = append(taken, int(is["amount"].(float64)))
		}
	}
	return fmt.Sprint(len(subscriptions), " with ", taken)
}

// dollars is a sum of so many cents as a page shows it.
func dollars(cents int64) string { return pay.Money{Amount: cents, Currency: "usd"}.Shown() }

// said is what stands beside a word of the list on a page: "Today", "Every month".
func (a answer) said(t *testing.T, word string) string {
	t.Helper()
	for _, row := range strings.Split(a.body, `class="field-key"`)[1:] {
		row, _, _ = strings.Cut(row, `class="field-key"`)
		name, value, _ := strings.Cut(row, `class="field-val"`)
		if _, says := readHTML("<div" + name + "></div>"); strings.TrimSpace(says) != word {
			continue
		}
		value, _, _ = strings.Cut(value, "</div>")
		_, says := readHTML("<div" + value + "</div>")
		return strings.TrimSpace(beforeAMark.ReplaceAllString(says, "$1"))
	}
	t.Fatalf("%s has no line %q: %.500s", a.path, word, mainOf(a).words)
	return ""
}

// claims fails where a page says what only Stripe can know: that a payment failed, or that
// nothing was paid.
func (a answer) claims(t *testing.T, what string) {
	t.Helper()
	for _, one := range []string{"failed", "Nothing was paid", "nothing was paid", "went wrong", "refused", "did not go through", "not paid"} {
		if strings.Contains(mainOf(a).words, one) {
			t.Errorf("%s %s says %q, which Stripe never said: %.500s", what, a.path, one, mainOf(a).words)
		}
	}
}
