package main

import (
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// What one organization pays is nothing to another one, and a service that sells nothing has no
// address of paying (T31 of phase 3). What is expected comes from planning/specs/payments.md
// (PAY-R14, R5, R4, R24) and the epic's T31. The pages are followed by their links, the invoices
// and their files too, and the addresses are read off the program: so the page of a payment that
// failed (T27) is walked here once it is there.

// ofThem is all that Stripe has of one customer which only they may read: the ids, and the number
// and the addresses of each invoice.
func (c *counter) ofThem(id string) (secrets []string, taken []int64) {
	c.t.Helper()
	kept, err := c.main.Standing(id)
	c.must(err)
	secrets = append(secrets, id, kept.Customer, kept.Subscription)
	rows, _ := c.inStripe("GET", "invoices", "customer", kept.Customer, "limit", "100")["data"].([]any)
	for _, one := range slices.Backward(rows) {
		is := one.(map[string]any)
		for _, name := range []string{"id", "number", "hosted_invoice_url", "invoice_pdf"} {
			secrets = append(secrets, fmt.Sprint(is[name]))
		}
		taken = append(taken, int64(is["amount_paid"].(float64)))
	}
	return secrets, taken
}

// pagesOfPaying are the pages of the plan and those that they lead to, by their addresses.
func (v *visitor) pagesOfPaying() map[string]answer {
	v.t.Helper()
	all := map[string]answer{}
	eachPageOf(v.t, v, func(path string) bool { return strings.HasPrefix(path, v.root+"/admin/plan") }, func(path, _ string, a answer) {
		if strings.HasPrefix(path, v.root+"/admin/plan") {
			all[path] = a
		}
	})
	return all
}

// TestWhatOnePaysIsNothingToAnother: two organizations pay different sums on different days. The
// invoices of each are of its own customer, no page of one has anything of the other, and an
// address, a way back from Stripe or a form of one does nothing in the session of the other.
func TestWhatOnePaysIsNothingToAnother(t *testing.T) { // PAY-R14, PAY-R5, PAY-AC11, PAY-AC13, ORG-R6
	t.Parallel()
	c := aCounter(t, aMarchDay)
	c.sellsHuge()
	ada, ben := c.owner(), c.as(c.ben, c.box)
	first := c.ofStripe("of Acme", c.goesOn(ada, "small"))
	c.pays(first)
	c.comes(ada, first.Back)
	c.passes(72 * time.Hour)
	second := c.ofStripe("of Boxworks", c.goesOn(ben, "small"))
	c.pays(second)
	c.comesTo(ben, second.Back)
	c.passes(24 * time.Hour)
	more := c.offers(ada, "big")
	if done, _ := c.presses("Acme to Big", ada, more); !done {
		t.Fatal("PAY-AC13 Acme gets no bigger plan, so this tests less")
	}
	c.takesOver()

	of := map[string]*struct {
		v       *visitor
		secrets []string
		taken   []int64
		pages   map[string]answer
	}{c.acme: {v: ada}, c.box: {v: ben}}
	for id, one := range of {
		one.secrets, one.taken = c.ofThem(id)
		one.secrets = append(one.secrets, c.nameOf(id))
		one.pages = one.v.pagesOfPaying()
	}
	if got, want := fmt.Sprint(of[c.acme].taken, of[c.box].taken), fmt.Sprint([]int64{first.Cents, more.today}, []int64{second.Cents}); got != want {
		t.Errorf("PAY-R14 the invoices of the two are %s, want %s", got, want)
	}
	other := map[string]string{c.acme: c.box, c.box: c.acme}
	for id, one := range of {
		if len(one.pages) < 4 {
			t.Errorf("PAY-R5 %s has only the pages %v, so this tests little", c.nameOf(id), slices.Sorted(maps.Keys(one.pages)))
		}
		for path, a := range one.pages {
			for _, secret := range of[other[id]].secrets {
				if strings.Contains(a.body+a.to, secret) {
					t.Errorf("PAY-R14 %s has %q of the other one", path, secret)
				}
			}
		}
		files := 0
		for path, a := range one.pages {
			if strings.HasPrefix(path, one.v.root+"/admin"+invoicesAt) && slices.Contains(one.secrets, a.to) {
				files++
			}
		}
		if files != len(one.taken) {
			t.Errorf("PAY-AC23 %s was charged %d times, and its pages lead to %d files of its invoices", c.nameOf(id), len(one.taken), files)
		}
	}

	// The same addresses in the session of the other: as they are, and below the other's own root.
	was, has := of[c.acme].pages, c.saidThere()+", "+c.has(c.acme)+", "+c.has(c.box)
	links := slices.Collect(maps.Keys(was))
	for _, back := range []string{first.Back, first.Left} {
		links = append(links, strings.TrimPrefix(back, c.site))
	}
	for _, one := range of[c.acme].secrets[1:3] { // as somebody would try who knows the ids
		links = append(links, ada.root+"/admin/plan?paid="+one, ada.root+"/admin/plan?customer="+one)
	}
	ben.at("/plan") // which one he used last is written down
	c.settled()
	kept, asked := dbfail.Keep(t, c.main.DB()), c.writes()
	for _, link := range links {
		if is := sameAnswer(asIfAt(ben.get(link), c.acme), asIfAt(ben.get(strings.Replace(link, c.acme, neverWas, 1)), neverWas)); is != "" {
			t.Errorf("PAY-R5 in the session of another %s is told from one that never was: %s", link, is)
		}
		a := ben.get(strings.Replace(link, ada.root, ben.root, 1))
		if strings.Contains(a.to, "://") {
			t.Errorf("PAY-R5 %s below the other's own root leads to %q", link, a.to)
			continue
		}
		a = ben.lands(a)
		for _, secret := range of[c.acme].secrets {
			if strings.Contains(a.body, secret) && !strings.Contains(link, secret) {
				t.Errorf("PAY-R14 %s below the other's own root has %q", link, secret)
			}
		}
	}

	// And a form: that of a sum which was named to somebody else takes nothing.
	huge := c.offers(ada, "huge")
	own := c.offers(ben, "huge")
	if own.today == huge.today {
		t.Fatal("both are asked for the same sum, so this tests nothing")
	}
	c.settled()
	billed := len(c.billed())
	if is := sameAnswer(asIfAt(ben.post(huge.path, huge.form), c.acme), asIfAt(ben.post(strings.Replace(huge.path, c.acme, neverWas, 1), huge.form), neverWas)); is != "" {
		t.Errorf("PAY-R5 the button of one, pressed by the owner of the other, is told from one that never was: %s", is)
	}
	must(t, ben.post(strings.Replace(huge.path, ada.root, ben.root, 1), huge.form), http.StatusOK).saysAll(t, "PAY-AC13 asked again, for what it costs him", dollars(own.today))
	c.settled()
	if got := c.billed()[billed:]; len(got) != 0 {
		t.Errorf("PAY-AC13 with a form that named %d to another, there was taken %v", huge.today, got)
	}
	if n := c.writes() - asked; n != 0 {
		t.Errorf("PAY-R5 Stripe was asked %d times to change something", n)
	}
	if is := kept.Changed(); is != "" {
		t.Errorf("PAY-R5 it changed\n%s", is)
	}
	c.takesOver()
	c.is("PAY-R14 after all that they have", c.saidThere()+", "+c.has(c.acme)+", "+c.has(c.box), has)
}

// TestAServiceThatSellsNothingHasNoAddressOfPaying: each address below the plan that a service
// with Stripe has, and that of Stripe's news, is as one that never was on a service without
// Stripe, on one that has none any more, with a plan that somebody paid for, and on an install.
func TestAServiceThatSellsNothingHasNoAddressOfPaying(t *testing.T) { // PAY-R24, PAY-R4, PAY-AC5, PAY-AC42
	t.Parallel()
	c := aCounter(t, aMarchDay)
	c.paysFor(stripetest.Good, "small")
	rows := c.bill(c.owner()).invoiceRows()
	if len(rows) != 1 {
		t.Fatalf("PAY-AC23 there are the invoices %q, want one", saidOf(rows))
	}
	_, invoice, _ := strings.Cut(rows[0].file, invoicesAt)
	ids := strings.NewReplacer("{plan}", c.product["big"], "{invoice}", invoice, "{extra}", c.product["mail"], "/*", "/any")
	all := []string{"POST " + newsAt}
	for _, name := range c.everyRoute() { // and not those alone that a service without Stripe lacks
		if method, path, _ := strings.Cut(name, " "); strings.HasPrefix(path, "/admin/plan/") && method != "*" {
			all = append(all, ids.Replace(name))
		}
	}
	if len(all) < 6 {
		t.Fatalf("PAY-R24 the addresses of paying are only %q", all)
	}
	for _, name := range all { // each is there with Stripe, or this tests nothing
		if method, path, _ := strings.Cut(name, " "); method == "GET" && strings.HasPrefix(path, "/admin") && !strings.HasSuffix(path, "/any") {
			want := http.StatusOK
			if strings.HasPrefix(path, "/admin"+invoicesAt) || path == "/admin"+fixAt { // which leads on to the file, and where nothing is missing to the payments
				want = http.StatusSeeOther
			}
			must(t, c.owner().get(rootOf(c.acme)+path), want)
		}
	}
	c.startsAgain(withContact)
	without := theService(t, withContact)
	r, _ := testRouterWith(t, func(*serverDeps) {})
	for what, v := range map[string]*visitor{
		"a service without Stripe": without.as(without.ada, without.acme), "a service that has Stripe no more": c.owner(), "an install": admin(t, r),
	} {
		if what != "an install" {
			mainOf(plainly(v.at("/plan"))).saysNone(t, "PAY-R4 on "+what, "See plans", "Change plan", "$", keepMine)
		}
		for _, name := range all {
			method, path, _ := strings.Cut(name, " ")
			never := "/stripe/never"
			if strings.HasPrefix(path, "/admin") {
				path, never = v.root+path, v.root+"/admin/plan/never"
			}
			ask := func(at string) answer {
				if method == "POST" {
					return asIfAt(v.post(at, url.Values{}), at)
				}
				return asIfAt(v.get(at), at)
			}
			if is, no := ask(path), ask(never); is.status != http.StatusNotFound || sameAnswer(is, no) != "" {
				t.Errorf("PAY-R24 %s answers %s with %d, to %q; and what never was with %d", what, name, is.status, is.to, no.status)
			}
		}
	}
}
