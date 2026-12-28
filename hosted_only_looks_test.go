package main

import (
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// A page that waits for something asks for itself every few seconds, by its script and with a header,
// and is loaded anew where it says something else (T26 of phase 3; static/start.js). Nobody reads the
// answer to that look, so what is said once is still to be said by the page that is loaded then. What a
// browser makes of it is in e2e/pay.spec.ts and e2e/billing.spec.ts.

// onlyLooks is what the script of a page that waits sends.
func (v *visitor) onlyLooks(path string) answer {
	v.t.Helper()
	req := asBrowser("GET", path)
	for name, value := range map[string]string{"X-Formward-Look": "1", "Sec-Fetch-Dest": "empty", "Sec-Fetch-Mode": "cors", "Sec-Fetch-Site": "same-origin"} {
		req.Header.Set(name, value)
	}
	return v.send(req)
}

// aWait is a page that waits, and what comes meanwhile.
type aWait struct {
	page string // which template shows it, by its file or the name it is defined with
	// begins brings somebody to where the page waits, and gives its address and what comes then.
	begins func(c *counter, v *visitor) (path string, comes func())
	says   string // what the page that is loaded anew says
	stays  bool   // that is said each time, and not once
	whole  bool   // the page is whole then: it says that each time, and waits for nothing more
	paid   []string
}

// theWaits has a line for each thing that a page waits for or says once after it. A page that is given
// data-again adds its line here; until then the test below names it.
var theWaits = map[string]aWait{
	"the payment, at the address that Stripe leads back to": {page: "plan.html", says: "Acme zz-acme is on the Small plan now. Your 3 waiting messages are in the inbox.",
		begins: func(c *counter, v *visitor) (string, func()) { return c.paysUnheard(v) }},
	"the payment, on the plain page": {page: "plan.html", says: "Acme zz-acme is on the Small plan now. Your 3 waiting messages are in the inbox.",
		begins: func(c *counter, v *visitor) (string, func()) {
			back, comes := c.paysUnheard(v)
			v.get(back)
			return v.root + "/admin/plan", comes
		}},
	"an end, and the bank says no to a bigger plan in another tab": {page: "plan.html", paid: []string{"small"}, says: bankSaidNo + " to Visa ending in 0341. You keep the Small plan.",
		begins: func(c *counter, v *visitor) (string, func()) {
			c.picks(stripetest.Refused)
			w := c.asksBy(&tillThat{away: true})
			toCancel(v)
			return v.root + "/admin/plan", func() {
				w.is(func() { w.away = false })
				c.takesOver()
				o := c.offers(v, "big")
				w.is(func() { w.leaves = true }) // so that the answer to the press can't say it
				c.notToStripe("design E8", v.post(o.path, o.form))
				w.is(func() { w.leaves, w.away = false, false })
			}
		}},
	"an end, and Stripe refuses it": {page: "plan.html", paid: []string{"small"}, says: couldNotBe,
		begins: func(c *counter, v *visitor) (string, func()) {
			w := c.asksBy(&tillThat{away: true})
			toCancel(v)
			return v.root + "/admin/plan", func() { w.is(func() { w.away, w.notes = false, pay.ErrRequest }) }
		}},
	"an end, and something else is said once": {page: "plan_billing.html", paid: []string{"small"}, says: "We can't reach our payment provider right now. Look again in a few minutes.",
		begins: func(c *counter, v *visitor) (string, func()) {
			w := c.asksBy(&tillThat{away: true})
			toCancel(v)
			return v.root + "/admin" + billingAt, func() {
				// In another tab, and it is said on whichever page comes next.
				mended := c.stripe.Breaks("* *", stripetest.Away)
				_ = v.post(v.root+"/admin"+receiptsAt, nil)
				mended()
				w.is(func() { w.away = false })
			}
		}},
	"the bank, and it has not answered": {page: "bank-waits", paid: []string{"small"}, says: "Your bank wants you to confirm the payment.", stays: true,
		begins: func(c *counter, v *visitor) (string, func()) {
			c.picks(stripetest.Asks)
			o := c.offers(v, "big")
			v.post(o.path, o.form)
			return v.root + "/admin/plan", func() {}
		}},
	"the bank, on the page of a bigger plan": {page: "bank-waits", paid: []string{"small"}, says: "Your bank wants you to confirm the payment.", stays: true,
		begins: func(c *counter, v *visitor) (string, func()) {
			c.picks(stripetest.Asks)
			o := c.offers(v, "big")
			v.post(o.path, o.form)
			return o.path, func() {}
		}},
	"the bank, on the page of an extra": {page: "bank-waits", paid: []string{"small"}, says: "Your bank wants you to confirm the payment.", stays: true,
		begins: func(c *counter, v *visitor) (string, func()) {
			c.picks(stripetest.Asks)
			o := c.offersExtra(v, "mail")
			v.post(o.path, o.form)
			return o.path, func() {}
		}},
	"its turn to ask Stripe, on the page of payment": {page: "plan_billing.html", paid: []string{"small"}, says: "PDF", whole: true,
		begins: func(c *counter, v *visitor) (string, func()) { return c.opensOften(v, v.root+"/admin"+billingAt) }},
	"its turn to ask Stripe, on the page of a bigger plan": {page: "plan_change.html", paid: []string{"small"}, says: "Upgrade and pay", whole: true,
		begins: func(c *counter, v *visitor) (string, func()) { return c.opensOften(v, c.offers(v, "big").path) }},
	"its turn to ask Stripe, on the page of an extra": {page: "plan_extra.html", paid: []string{"small"}, says: "Add and pay", whole: true,
		begins: func(c *counter, v *visitor) (string, func()) { return c.opensOften(v, c.offersExtra(v, "mail").path) }},
	"its turn to ask Stripe, on the page of the plans": {page: "plan_choose.html", says: "Nothing was paid, and nothing changed.", whole: true,
		begins: func(c *counter, v *visitor) (string, func()) {
			left := strings.TrimPrefix(c.ofStripe("PAY-AC9", c.goesOn(v, "small")).Left, c.site)
			for range 60 {
				v.get(left)
			}
			return left, func() {}
		}},
}

// opensOften opens the page of payment more often at one moment than the pages of one organization may ask
// Stripe (phase 3 end, P2), and leaves path to be opened. What comes is the time that goes by.
func (c *counter) opensOften(v *visitor, path string) (string, func()) {
	c.t.Helper()
	for range 60 {
		v.get(v.root + "/admin" + billingAt)
	}
	return path, func() {}
}

// paysUnheard is somebody who is back from the payment page before Stripe's word, while 3 messages wait.
func (c *counter) paysUnheard(v *visitor) (back string, comes func()) {
	c.t.Helper()
	c.waitsSince(1, "zz-acme-f", "", 3)
	p := c.ofStripe("PAY-AC8", c.goesOn(v, "small"))
	c.pays(p)
	return strings.TrimPrefix(p.Back, c.site), c.stripe.Breaks("GET *", stripetest.Away)
}

// waits brings somebody to the page, which waits, and has come what comes then.
func (one aWait) waits(t *testing.T) (c *counter, mia *visitor, path string) {
	t.Helper()
	if one.paid == nil {
		c = aCounter(t, midMarch())
	} else {
		c = aPayer(t, midMarch(), one.paid...)
	}
	mia = c.anotherOwner()
	path, comes := one.begins(c, mia)
	if a := must(t, mia.get(path), http.StatusOK); a.again() == 0 || !one.stays && strings.Contains(plainly(a).words, one.says) {
		t.Fatalf("the page waits for nothing, or says it already, so this tests nothing: %.500s", mainOf(a).words)
	}
	comes()
	c.passes(time.Minute)
	c.takesOver()
	c.behind.LookAtChanges(t.Context()) // what is done beside a page is done by now
	c.settled()
	return c, mia, path
}

// TestALookOfAWaitingPageLeavesWhatIsSaidOnce: the look has what is new, or the page would never be
// loaded anew. It writes nothing down and takes no cookie, however often it is asked, and no browser may
// keep it. The page that is loaded then says it, and the one after that doesn't.
func TestALookOfAWaitingPageLeavesWhatIsSaidOnce(t *testing.T) { // PAY-AC7, PAY-AC8, PAY-AC13, plan.choose.done, design E2, E8
	t.Parallel()
	for what, one := range theWaits {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			c, mia, path := one.waits(t)
			if one.whole { // it asks Stripe itself again, and when it did is noted
				mia.onlyLooks(path)
			}
			main, holds := dbfail.Keep(t, c.main.DB()), mia.cookies()
			for range 2 {
				a := mia.onlyLooks(path)
				if a.status != http.StatusOK || (a.again() > 0) != one.stays {
					t.Errorf("PAY-AC8 a look is answered %d, and what it sees waits: %v, want %v: %.400s", a.status, a.again() > 0, one.stays, mainOf(a).words)
				}
				if says := a.header.Get("Cache-Control"); says != "no-store" {
					t.Errorf("PAY-AC8 a browser may keep the answer to a look for the page itself: Cache-Control is %q", says)
				}
				if len(a.cookies) > 0 || mia.cookies() != holds {
					t.Errorf("PAY-AC8 a look sets the cookies %v", a.cookies)
				}
			}
			c.settled()
			if changed := main.Changed(); changed != "" {
				t.Errorf("PAY-AC8 a look writes down\n%s", changed)
			}
			for n, want := range []bool{true, one.stays || one.whole} {
				a := plainly(mia.lands(mia.get(path)))
				if strings.Contains(a.words, one.says) != want {
					t.Errorf("plan.choose.done loaded anew %d times the page says %q: %v, want %v: %.500s", n+1, one.says, !want, want, mainOf(a).words)
				}
			}
		})
	}
	pages, err := filepath.Glob("templates/*.html")
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range pages {
		text, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		waits := strings.Contains(string(text), "data-again=")
		lines := slices.DeleteFunc(slices.Collect(maps.Values(theWaits)), func(one aWait) bool {
			return one.page != filepath.Base(file) && !strings.Contains(string(text), `{{define "`+one.page+`"}}`)
		})
		// One that is only whole a little later may ask for itself by a part that others have too.
		onlyWhole := !slices.ContainsFunc(lines, func(one aWait) bool { return !one.whole })
		if has := len(lines) > 0; has != waits && !onlyWhole {
			t.Errorf("%s has a page that asks for itself: %v, and theWaits has a line for it: %v", file, waits, has)
		}
	}
}

// TestALookIsAnsweredAsTheirPageWouldBe: whoever was taken out, or is no owner any more, while the page
// waited has by a look what they have by opening it, and nothing of what was to be said to an owner.
func TestALookIsAnsweredAsTheirPageWouldBe(t *testing.T) { // PAY-AC11, PAY-R5
	t.Parallel()
	meanwhile := map[string]func(c *counter) error{
		"she is taken out":           func(c *counter) error { return c.main.RemoveMember(c.acme, c.mia.ID, c.ada.ID) },
		"she is made a plain member": func(c *counter) error { c.becomes(c.mia, c.acme, roles.Member); return nil },
		"she is made an admin":       func(c *counter) error { c.becomes(c.mia, c.acme, roles.Admin); return nil },
	}
	for what, one := range theWaits {
		for happens, do := range meanwhile {
			t.Run(what+", and "+happens, func(t *testing.T) {
				t.Parallel()
				c, mia, path := one.waits(t)
				c.must(do(c))
				main := dbfail.Keep(t, c.main.DB())
				a := mia.onlyLooks(path)
				c.settled()
				if changed := main.Changed(); changed != "" {
					t.Errorf("PAY-AC11 the look writes down\n%s", changed)
				}
				next := mia.get(path)
				if a.status != next.status || a.to != next.to || mainOf(a).words != mainOf(next).words {
					t.Errorf("PAY-AC11 a look is answered %d, to %q: %.300s\nand the page %d, to %q: %.300s", a.status, a.to, mainOf(a).words, next.status, next.to, mainOf(next).words)
				}
				if happens != "she is made an admin" && a.status == http.StatusOK {
					t.Errorf("PAY-AC11 %s has the page by a look: %.300s", happens, mainOf(a).words)
				}
			})
		}
	}
}
