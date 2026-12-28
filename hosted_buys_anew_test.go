package main

import (
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/barancezayirli/formward/internal/postbox"
)

// Whoever ended their plan with the month has none here from the first moment of the 1st, and
// Stripe ends it ten hours later. In between, and until the night where that news was lost, they
// buy as anybody on the first plan does (T22, found by a journey of T31). What is expected comes
// from planning/specs/payments.md and design §4, E25.

// inJourneys is a counter whose time passes only as the test says, from a day on.
func inJourneys(t *testing.T, day time.Time, do func(c *counter), more ...func(*hostedDeps)) {
	t.Helper()
	aFolderOfTwo(t, t.TempDir()) // what every test shares is made by the real clock
	shippedTemplates(t)
	now := time.Now()
	synctest.Test(t, func(t *testing.T) {
		time.Sleep(time.Until(now))
		do(aCounter(t, day, more...))
	})
}

// aprilComes is when the plan ends here, and tenOClock when Stripe ends it.
var (
	aprilComes = time.Date(2027, time.April, 1, 0, 0, 0, 0, time.UTC)
	tenOClock  = aprilComes.Add(10 * time.Hour)
)

// hasEnded is Acme with Small, paid in March and ended with the month: its subscription.
func (c *counter) hasEnded() (subscription string) {
	c.t.Helper()
	p := c.ofStripe("the first time", c.goesOn(c.owner(), "small"))
	c.pays(p)
	subscription = c.inStripe("GET", "checkout/sessions/"+p.ID)["subscription"].(string)
	c.inStripe("POST", "subscriptions/"+subscription, "cancel_at_period_end", "true")
	c.takesOver()
	c.is("PAY-R7 until the month ends it has", c.has(c.acme), onSmall)
	return subscription
}

// nightOf is the round of the night of a day in April.
func (c *counter) nightOf(day int) {
	c.t.Helper()
	c.itIs(time.Date(2027, time.April, day, 3, 30, 0, 0, time.UTC))
	c.behind.Round(c.t.Context())
	synctest.Wait()
}

// TestWhoeverIsOnNoPaidPlanAnyMoreCanBuy, at the sum that anybody on the first plan is asked for
// then. The news that Stripe has ended the old one comes after that, or never, or the night looks
// between the two. The new plan stands, and the old one runs out by itself: the service doesn't
// end it, nothing is paid back, and nobody is told of two subscriptions.
func TestWhoeverIsOnNoPaidPlanAnyMoreCanBuy(t *testing.T) { // PAY-AC7, PAY-R14, PAY-AC32, design E25; T22, J4
	t.Parallel()
	for what, tc := range map[string]struct {
		at    time.Time
		short string
		lost  bool // the news of the end
		down  bool // in the night of the 1st, so that nobody has looked since March
	}{
		"as the 1st begins, the plan they had": {aprilComes, "small", false, false},
		"as the 1st begins, another one":       {aprilComes, "big", false, false},
		"as it begins, and no news of the end": {aprilComes.Add(time.Second), "big", true, false},
		"after the night":                      {aprilComes.Add(9 * time.Hour), "big", false, false},
		"after the night, the plan they had":   {aprilComes.Add(9 * time.Hour), "small", true, false},
		"after an end that nobody told of":     {aprilComes.Add(16 * time.Hour), "big", true, false},
		"before it ends, and no night":         {aprilComes.Add(9 * time.Hour), "big", false, true},
		"after an end, no news and no night":   {aprilComes.Add(16 * time.Hour), "big", true, true},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			box := postbox.Open(t)
			inJourneys(t, aMarchDay, func(c *counter) {
				t := c.t
				old := c.hasEnded()
				if !tc.down && tc.at.After(aprilComes.Add(4*time.Hour)) {
					c.nightOf(1)
				}
				c.itIs(tc.at)
				c.is("PAY-R14 the month is over, and it has", c.has(c.acme), onStart)

				v := c.owner()
				if a := v.at(thePlans); !strings.Contains(a.body, v.root+"/admin"+c.payFor(tc.short)) {
					t.Errorf("PAY-AC7 the page of the plans doesn't lead to %s: %.400s", tc.short, mainOf(plainly(a)).words)
				}
				if a := v.get(v.root + "/admin" + c.payFor(tc.short)); a.status != http.StatusOK || a.buttonOf(goOn) == nil {
					t.Fatalf("PAY-AC7 it is on no paid plan, and whoever wants %s is answered %d, to %q", tc.short, a.status, a.to)
				}
				ben := c.as(c.ben, c.box) // who never had a paid plan
				path, form := c.ticks(ben, c.opensPay(ben, tc.short), goOn)
				anybody := c.ofStripe("for one on the first plan", ben.post(path, form)).Cents
				told := len(c.stripe.News())
				p := c.ofStripe("PAY-AC7 "+what, c.goesOn(v, tc.short))
				if p.Cents != anybody {
					t.Errorf("PAY-R9 it is asked for %d, and anybody on the first plan for %d", p.Cents, anybody)
				}
				c.pays(p)
				want := map[string]string{"small": onSmall, "big": onBig}[tc.short]
				hears := func(when string) {
					for _, one := range c.stripe.News()[told:] {
						if !tc.lost || !strings.Contains(string(one.Body), old) {
							c.hears(one)
						}
					}
					told = len(c.stripe.News())
					c.behind.LookAtStripe(t.Context())
					synctest.Wait()
					c.is("PAY-R14 "+when+" it has", c.has(c.acme), want)
				}
				hears("paid")
				if tc.at.Before(aprilComes.Add(3 * time.Hour)) {
					c.nightOf(1)
					c.is("PAY-R14 after a night between the two it has", c.has(c.acme), want)
				}
				if tc.at.Before(tenOClock) {
					c.itIs(tenOClock.Add(-time.Minute))
					if is := c.inStripe("GET", "subscriptions/"+old)["status"]; is != "active" {
						t.Errorf("PAY-R14 before its end the old one is %v, want it left to run out", is)
					}
					c.itIs(tenOClock.Add(time.Minute))
					hears("when Stripe has ended the old one")
				}
				for day := 2; day < 10; day++ { // each is looked at in full once a week in any case
					c.nightOf(day)
					c.is(fmt.Sprintf("PAY-R14 after the night to April %d it has", day), c.has(c.acme), want)
				}
				c.settled()
				synctest.Wait()

				plan, _, _ := strings.Cut(want, " ")
				mainOf(plainly(v.at("/plan"))).saysAll(t, "PAY-R14 at the end", "is on the "+plan+" plan", "Next payment on May 1, 2027")
				kept, err := c.main.Standing(c.acme)
				c.must(err)
				alive := 0
				for _, one := range c.inStripe("GET", "subscriptions", "customer", kept.Customer, "status", "all")["data"].([]any) {
					if one.(map[string]any)["status"] == "active" {
						alive++
					}
				}
				if alive != 1 || kept.Subscription == old {
					t.Errorf("PAY-R14 at the end %d go on, and the one that stands is the old one: %v; want one, the new one", alive, kept.Subscription == old)
				}
				for _, one := range c.stripe.Asked() {
					// Each night reads the list of what went back (T27), which gives nothing back.
					if one.Method == "POST" && strings.HasSuffix(one.Path, "/refunds") || one.Method == "DELETE" {
						t.Errorf("PAY-AC32 the service asked %s %s, and there was nothing to end or to pay back", one.Method, one.Path)
					}
				}
				for _, one := range c.inStripe("GET", "charges", "customer", kept.Customer, "limit", "100")["data"].([]any) {
					if back := one.(map[string]any)["amount_refunded"]; back != float64(0) {
						t.Errorf("PAY-AC32 %v of a payment went back", back)
					}
				}
				for _, m := range box.Got() {
					mail, err := postbox.Read(m.Raw)
					c.must(err)
					if strings.Contains(strings.ToLower(mail.Subject+mail.Text), "subscription") {
						t.Errorf("PAY-AC32 %v is told of two subscriptions: %q", m.To, mail.Subject)
					}
				}
			}, func(d *hostedDeps) { d.sendsTo(box) })
		})
	}
}

// oneSentence is a short text with one end.
var oneSentence = regexp.MustCompile(`^[A-Z][^.!?]{9,160}[.!?]$`)

// TestWhoeverStillPaysBuysNoSecondOne: up to the last second of the month where it was ended, and
// at any time where it runs on. An old tab with the form still open leads to no payment page
// either. The page that they come to says why.
func TestWhoeverStillPaysBuysNoSecondOne(t *testing.T) { // PAY-AC15, PAY-R14; T22, J4
	t.Parallel()
	for what, tc := range map[string]struct {
		ends bool
		at   time.Time
	}{
		"ended, long before":           {true, aMarchDay.Add(time.Hour)},
		"ended, a second before":       {true, aprilComes.Add(-time.Second)},
		"it runs on, a second before":  {false, aprilComes.Add(-time.Second)},
		"it runs on, as the 1st comes": {false, aprilComes},
		"it runs on, before ten":       {false, aprilComes.Add(9 * time.Hour)},
		"it runs on, after ten":        {false, aprilComes.Add(11 * time.Hour)},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			inJourneys(t, aMarchDay, func(c *counter) {
				t := c.t
				v := c.owner()
				path, form := c.ticks(v, c.opensPay(v, "big"), goOn) // stays open in a tab
				if tc.ends {
					c.hasEnded()
				} else {
					c.pays(c.ofStripe("buying", c.goesOn(v, "small")))
					c.takesOver()
				}
				c.itIs(tc.at)
				c.is("PAY-R7 it has", c.has(c.acme), onSmall)
				v.at("/plan") // whatever was to be said once is said
				usual := notices(plainly(v.at("/plan")))
				began := len(c.opened())
				for how, ask := range map[string]func() answer{
					"opens the page of Big": func() answer { return v.get(v.root + "/admin" + c.payFor("big")) },
					"presses in an old tab": func() answer { return v.post(path, url.Values(form)) },
				} {
					a := ask()
					if strings.Contains(a.to, "/c/") {
						t.Errorf("PAY-AC15 whoever pays and %s is led to a payment page", how)
						continue
					}
					if a.to != v.root+"/admin/plan" {
						continue // led to the change of a plan, or told there and then
					}
					if why := strings.TrimSpace(strings.Replace(notices(plainly(v.lands(a))), usual, "", 1)); !oneSentence.MatchString(why) {
						t.Errorf("PAY-AC7 whoever pays and %s is sent back to the page of the plan, which says %q; want why, in one sentence", how, why)
					}
				}
				if n := len(c.opened()) - began; n != 0 {
					t.Errorf("PAY-AC15 %d payment pages were opened", n)
				}
				c.is("PAY-R7 after it it has", c.has(c.acme), onSmall)
			})
		})
	}
}
