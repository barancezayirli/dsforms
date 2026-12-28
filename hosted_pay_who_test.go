package main

import (
	"maps"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/roles"
)

// Who may choose a plan and pay (T22 of phase 3): the owners, and nobody else learns that there
// is an address for it. The addresses are read off the route table, so that one which is added
// later is walked too. The driver is in hosted_counter_test.go.

// waysToPay says how each address of paying is called, with the ids of the counter: a new one is
// named by the test below until it stands here.
func (c *counter) waysToPay() map[string]string {
	return map[string]string{
		"GET /admin/plan/choose":         "/admin" + thePlans,
		"GET /admin/plan/choose/{plan}":  "/admin" + c.payFor("small"),
		"POST /admin/plan/choose/{plan}": "/admin" + c.payFor("small"),
		// To another card on Stripe's page, and back to the plan; and what was noted is taken back.
		"POST /admin/plan/choose/{plan}/card": "/admin" + c.payFor("small") + "/card",
		"POST /admin/plan/keep":               "/admin" + keepAt,
		// Payment and invoices (T26): an id of an invoice is one that never was.
		"GET /admin/plan/payment":            "/admin" + billingAt,
		"GET /admin/plan/invoices/{invoice}": "/admin" + invoicesAt + "in_madeup",
		"POST /admin/plan/card":              "/admin" + cardAt,
		"POST /admin/plan/receipts":          "/admin" + receiptsAt,
		"POST /admin/plan/cancel":            "/admin" + cancelAt,
		// A payment that failed (T27). Back from Stripe's page of the card it is the first one.
		"GET /admin/plan/fix":       "/admin" + fixAt,
		"POST /admin/plan/fix":      "/admin" + fixAt,
		"POST /admin/plan/fix/card": "/admin" + otherCardAt,
		// An extra (T25): added, with another card, stopped, and kept after all.
		"GET /admin/plan/extras/{extra}":       "/admin" + c.extraAt("mail"),
		"POST /admin/plan/extras/{extra}":      "/admin" + c.extraAt("mail"),
		"POST /admin/plan/extras/{extra}/card": "/admin" + c.extraAt("mail") + "/card",
		"POST /admin/plan/extras/{extra}/stop": "/admin" + c.extraAt("mail") + "/stop",
		"POST /admin/plan/extras/{extra}/keep": "/admin" + c.extraAt("mail") + "/keep",
	}
}

// addressesOfPaying are the routes that an organization has with Stripe and not without it.
func (c *counter) addressesOfPaying() map[string]routeAsks {
	c.t.Helper()
	without := theService(c.t, withContact)
	had := asksOf(c.t, without.table(without.acme), rootOf(without.acme))
	all := asksOf(c.t, c.table(c.acme), rootOf(c.acme))
	maps.DeleteFunc(all, func(name string, _ routeAsks) bool { _, before := had[name]; return before })
	return all
}

// onlyWithStripe says that an address below /admin is there where plans are sold alone. Who may
// ask there is held by the tests in this file, so the walks of the organizations leave it out where
// WITH_STRIPE gives each service a Stripe. That all of them are below it is held just below.
func onlyWithStripe(path string) bool { return strings.HasPrefix(path, "/admin/plan/") }

// TestEveryAddressOfPayingAsksForAnOwner: by its route, whatever its page does then.
func TestEveryAddressOfPayingAsksForAnOwner(t *testing.T) { // PAY-AC11, PAY-R5, design §3
	t.Parallel()
	c := aCounter(t, aMarchDay)
	all, known := c.addressesOfPaying(), c.waysToPay()
	for name, asks := range all {
		if asks.action != roles.ChangePlan {
			t.Errorf("PAY-AC11 %s asks for %q (%s), want %q", name, asks.action, asks.none, roles.ChangePlan)
		}
		if _, path, _ := strings.Cut(name, " "); !strings.HasPrefix(path, "/admin/plan/") {
			t.Errorf("design §3 %s is there with Stripe alone, and is not below /admin/plan/", name)
		}
		if known[name] == "" && !strings.HasSuffix(name, "/*") {
			t.Errorf("PAY-AC11 nobody said how %s is called: add it to waysToPay", name)
		}
	}
	for name := range known {
		if _, there := all[name]; !there {
			t.Errorf("PAY-AC11 %s is not there", name)
		}
	}
	for _, role := range roles.All {
		if roles.As(role).Can(roles.ChangePlan) != (role == roles.Owner) {
			t.Errorf("PAY-R5 that the %s may change the plan is %v", role, role != roles.Owner)
		}
	}
}

// TestNobodyButAnOwnerLearnsOfTheAddressesOfPaying. An admin and a member are answered as at one
// that never was, and whoever is not in the organization as at one of an organization that never
// was. Stripe isn't asked and nothing is changed, also with a payment page open.
func TestNobodyButAnOwnerLearnsOfTheAddressesOfPaying(t *testing.T) { // PAY-AC11, PAY-R5
	t.Parallel()
	c := aCounter(t, aMarchDay)
	ada := c.owner()
	p := c.ofStripe("PAY-AC11", c.goesOn(ada, "small"))
	_, form := c.ticks(ada, c.opensPay(ada, "small"), goOn, "mail")
	mia := c.as(c.mia, c.acme)
	outside := map[string]*visitor{"the owner of another one": c.as(c.ben, c.box), "somebody of none": c.as(c.jon, c.box), "nobody who is signed in": c.browser()}
	mia.at("") // it is written down which organization somebody used last
	c.settled()
	main := dbfail.Keep(t, c.main.DB())
	asked := len(c.stripe.Asked())
	never := neverLike(c.acme)

	ask := func(v *visitor, name, path string) (a answer) {
		if strings.HasPrefix(name, "POST") {
			a = v.post(path, form)
		} else {
			a = v.get(path)
		}
		if strings.Contains(a.body+a.to, p.ID) || strings.Contains(a.to, "pay.example") {
			t.Errorf("PAY-AC11 %s tells of the payment page", name)
		}
		return a
	}
	alike := func(who, name string, a, b answer, take ...string) {
		out := strings.NewReplacer(take...).Replace
		if a.status != b.status || out(a.to) != out(b.to) || out(a.body) != out(b.body) {
			t.Errorf("PAY-AC11 %s asks %s and is answered %d, to %q, and at one that never was %d, to %q", who, name, a.status, a.to, b.status, b.to)
		}
	}
	ways := c.waysToPay()
	for name := range c.addressesOfPaying() { // with those that are added later
		if ways[name] == "" && !strings.HasSuffix(name, "/*") {
			t.Errorf("PAY-AC11 nobody said how %s is called", name)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(ways)) {
		path := ways[name]
		method, _, _ := strings.Cut(name, " ")
		for _, role := range []roles.Role{roles.Admin, roles.Member} {
			c.becomes(c.mia, c.acme, role)
			a := ask(mia, name, mia.root+path)
			if is := isRefusal(mia, method, a); is != "" {
				t.Errorf("PAY-AC11 %s by a %s: %s", name, role, is)
			}
			alike("a "+string(role), name, a, ask(mia, name, mia.root+"/admin/plan/never"), path, "PATH", "/admin/plan/never", "PATH", url.QueryEscape(path), "PATH", url.QueryEscape("/admin/plan/never"), "PATH")
		}
		c.becomes(c.mia, c.acme, roles.Member)
		for who, v := range outside {
			a, b := ask(v, name, rootOf(c.acme)+path), ask(v, name, rootOf(never)+path)
			if a.status == http.StatusOK {
				t.Errorf("PAY-AC11 %s is answered 200 at %s", who, name)
			}
			alike(who, name, a, b, c.acme, "ID", never, "ID")
		}
	}
	c.settled()
	if n := len(c.stripe.Asked()) - asked; n != 0 {
		t.Errorf("PAY-AC11 Stripe was asked %d times", n)
	}
	if changed := main.Changed(); changed != "" {
		t.Errorf("PAY-AC11 it changed\n%s", changed)
	}
	c.pays(p) // it is as it was
	c.comes(ada, p.Back)
	c.is("PAY-AC11 it has", c.has(c.acme), onSmall)
}

// TestAnAdminSeesThePlanAndWhoCanChangeIt, with no button, and a member no page at all.
func TestAnAdminSeesThePlanAndWhoCanChangeIt(t *testing.T) { // PAY-AC11, PAY-R5, plan.usage.admin
	t.Parallel()
	c := aCounter(t, aMarchDay)
	c.buys(c.owner(), "small", "mail")
	c.becomes(c.mia, c.acme, roles.Admin)
	mia := c.as(c.mia, c.acme)
	a := plainly(mainOf(mia.at("/plan")))
	a.saysAll(t, "plan.usage.admin", "Acme zz-acme is on the Small plan.", "What you use", "of 1,700", "13 forms", "12 users", "of 470", "40 emails a month", "ada@people.example, the owner, can change the plan.")
	a.saysNone(t, "plan.usage.admin", "Upgrade", "See plans", "Change plan", askUs, "$", "Payment and invoices", "Next payment", "4242")
	for _, el := range a.elements {
		if to := el.attr("href"); strings.Contains(to, "/admin/plan/") || strings.HasPrefix(to, "mailto:") {
			t.Errorf("plan.usage.admin it leads to %q", to)
		}
	}
	if all := buttonsOf(a); len(all) != 0 {
		t.Errorf("plan.usage.admin it has the buttons %q", all)
	}
	c.becomes(c.mia, c.acme, roles.Member)
	if is := isRefusal(mia, "GET", mia.get(mia.root+"/admin/plan")); is != "" {
		t.Errorf("PAY-AC11 a member: %s", is)
	}
}

// TestAnOwnerWhoIsOneNoMorePaysAllTheSame: the organization has what was paid, and she sees the
// plan as an admin does.
func TestAnOwnerWhoIsOneNoMorePaysAllTheSame(t *testing.T) { // PAY-R5, design E17
	t.Parallel()
	c := aCounter(t, aMarchDay)
	mia := c.anotherOwner()
	p := c.ofStripe("PAY-R5", c.goesOn(mia, "small"))
	c.becomes(c.mia, c.acme, roles.Admin)
	c.pays(p)
	a := c.comes(mia, p.Back)
	if a.status != http.StatusOK {
		t.Errorf("design E17 back from the payment page she is answered %d: %.300s", a.status, mainOf(a).words)
	}
	a.claims(t, "design E17 back from the payment page")
	c.takesOver()
	c.is("design E17 the organization has", c.has(c.acme), onSmall)
	b := plainly(mainOf(mia.at("/plan")))
	b.saysAll(t, "design E17", "is on the Small plan", "ada@people.example, the owner, can change the plan.")
	b.saysNone(t, "design E17", "Change plan", "$")
	plainly(c.owner().at("/plan")).saysAll(t, "design E17 the other owner", "is on the Small plan", "Change plan")

	// And one who left the way back open and is in the organization no more.
	c.must(c.main.RemoveMember(c.acme, c.mia.ID, c.ada.ID))
	if gone := mia.get(strings.TrimPrefix(p.Back, site)); gone.status == http.StatusOK {
		t.Errorf("PAY-R6 somebody who is no member any more is shown the plan: %d", gone.status)
	}
}

// TestTwoOrganizationsPayApart: each of an owner of both has its own page, customer and plan.
func TestTwoOrganizationsPayApart(t *testing.T) { // PAY-AC15, PAY-AC11
	t.Parallel()
	c := aCounter(t, aMarchDay)
	c.becomes(c.mia, c.acme, roles.Owner)
	c.becomes(c.mia, c.box, roles.Owner)
	one, other := c.as(c.mia, c.acme), c.as(c.mia, c.box)
	first := c.ofStripe("of Acme", c.goesOn(one, "small"))
	second := c.ofStripe("of Boxworks", c.goesOn(other, "small"))
	if first.ID == second.ID || c.customers() != 2 || len(c.open()) != 2 {
		t.Fatalf("PAY-AC15 two organizations share a page or a customer: %v, %v, %d customers", first.ID, second.ID, c.customers())
	}
	c.pays(second)
	c.comesTo(other, second.Back)
	c.is("PAY-AC15 the one that paid has", c.has(c.box), onSmall)
	c.is("PAY-AC15 the other one has", c.has(c.acme), onStart)
	c.passes(time.Minute)
	plainly(one.at("/plan")).saysNone(t, "PAY-AC15", "Small plan now")
	c.pays(first)
	c.comes(one, first.Back)
	c.is("PAY-AC15 the other one has then", c.has(c.acme), onSmall)
}

// asksForACard are the ways to ask for one in a page of ours.
var asksForACard = regexp.MustCompile(`(?i)autocomplete="cc-|\b(?:name|id|placeholder|aria-label)="[^"]*(?:card.?(?:number|no)\b|cardnumber|\bcvc\b|\bcvv\b|\bcsc\b|\biban\b|exp.?(?:month|year|date)\b|\bexpiry\b|1234 ?1234|mm ?/ ?yy)|<label[^>]*>\s*(?:card number|security code|iban|expir)|js\.stripe\.com|<script[^>]+src="(?:https?:)?//`)

// TestNoFormAsksForACard: it is typed at Stripe alone, so no page of ours has a field for one,
// and none loads a script from elsewhere that could make one.
func TestNoFormAsksForACard(t *testing.T) { // PAY-AC12, PAY-R6
	t.Parallel()
	for text, is := range map[string]bool{
		`<input autocomplete="cc-number">`:               true,
		`<input name="card_number">`:                     true,
		`<label for="x">Card number</label>`:             true,
		`<input name="cvc">`:                             true,
		`<input placeholder="1234 1234 1234 1234">`:      true,
		`<script src="https://js.stripe.com/v3">`:        true,
		`<script src="//pay.example/a.js"></script>`:     true,
		`<div class="card" id="card-title">Card</div>`:   false,
		`<script src="/static/app.js"></script>`:         false,
		`<p>Visa ending in 4242</p>`:                     false,
		`<input name="discard" aria-label="Discard it">`: false,
	} {
		if asksForACard.MatchString(text) != is {
			t.Errorf("that %s asks for a card is %v, want %v", text, !is, is)
		}
	}
	files := 0
	for name, text := range shipped(t).templates {
		files++
		if found := asksForACard.FindString(text); found != "" {
			t.Errorf("PAY-AC12 %s asks for a card: %s", name, found)
		}
	}
	if files < 30 {
		t.Errorf("only %d templates were read", files)
	}
	c := aCounter(t, aMarchDay)
	ada := c.owner()
	c.buys(ada, "small")
	for _, path := range []string{"/plan", thePlans, c.payFor("big")} {
		if a := ada.get(ada.root + "/admin" + path); asksForACard.MatchString(a.body) {
			t.Errorf("PAY-AC12 %s asks for a card: %s", path, asksForACard.FindString(a.body))
		}
	}
}
