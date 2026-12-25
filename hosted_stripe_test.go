package main

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/stripepay"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// Plans that are sold in Stripe, in the whole program (T20 of phase 3): the address for its
// news, the pages and emails that show a name from there, and the program as it is started. What
// the service does with what it reads is tested in internal/hosted (till_test.go). What is
// expected comes from planning/specs/payments.md, the design's §2 and §3, and the epic's T20.
// Every name, number and price is made up.

const newsAt = "/stripe/news"

// aStripe has a first plan, another plan and an extra that are set up rightly.
func aStripe(t *testing.T) (s *stripetest.Stripe, small string) {
	t.Helper()
	s = stripetest.New(t)
	s.Sells("Start", 0, map[string]string{"formward": "plan", "first": "yes", "place": "1", "forms": "3", "users": "2", "submissions": "70", "held_days": "9", "emails": "0", "agents": "no"})
	small, _ = s.Sells("Small", 1100, map[string]string{"formward": "plan", "place": "2", "forms": "13", "users": "12", "submissions": "170", "held_days": "19", "emails": "40", "agents": "yes"})
	s.Sells("Email", 700, map[string]string{"formward": "extra", "place": "1", "emails": "430"})
	return s, small
}

// paidAt has the service sell what is set up in a Stripe of the test's.
func (d *hostedDeps) paidAt(t *testing.T, s *stripetest.Stripe) {
	t.Helper()
	client, err := stripepay.New(stripepay.Options{Key: stripetest.Key, Secret: stripetest.Secret, URL: "https://stripe.invalid", Direct: s.Transport(), Now: d.now})
	if err != nil {
		t.Fatal(err)
	}
	d.till = client
}

// hearsOf sends news as Stripe does: a program from elsewhere, with a proof in a header.
func (h *hosted) hearsOf(body []byte, proof string, says map[string]string) answer {
	h.t.Helper()
	req := httptest.NewRequest("POST", site+newsAt, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	req.Header.Set("User-Agent", "Stripe/1.0 (+https://stripe.com/docs/webhooks)")
	req.Header.Set("Stripe-Signature", proof)
	for name, value := range says {
		if name == "Host" {
			req.Host = value
			continue
		}
		req.Header.Set(name, value)
	}
	return newVisitor(h.t, h).send(req)
}

// TestTheNewsOfStripeIsNotBehindWhatGuardsForms: not where it comes from, not how fast a visitor
// may send, and not how long a form may be. What it proves is its only way in.
func TestTheNewsOfStripeIsNotBehindWhatGuardsForms(t *testing.T) { // PAY-R14, PAY-R15, PAY-AC31, design §3
	t.Parallel()
	s, small := aStripe(t)
	h := theService(t, func(d *hostedDeps) {
		d.paidAt(t, s)
		d.cfg.RateBurst, d.cfg.RatePerMinute = 1, 1
	})
	began := len(s.News())
	for range 8 {
		s.Does("POST", "products/"+small, "metadata[forms]", "14")
		s.Does("POST", "products/"+small, "metadata[forms]", "15")
	}
	news := s.News()[began:]
	if len(news) < 8 {
		t.Fatalf("there are %d news, so this tests nothing", len(news))
	}
	n := 0
	for from, says := range fromElsewhere {
		body := news[n].Body
		n++
		long := append(slices.Clone(body), bytes.Repeat([]byte("\n"), 200<<10)...)
		for what, sent := range map[string][]byte{"news": body, "news of 200 KB": long} {
			if a := h.hearsOf(sent, stripetest.Proof(sent, stripetest.Secret, h.now()), says); a.status != http.StatusOK || a.to != "" || len(a.cookies) > 0 {
				t.Errorf("PAY-R14 genuine %s from %s is answered %d, to %q, with %v; want 200", what, from, a.status, a.to, a.cookies)
			}
		}
	}
	for what, a := range map[string]answer{
		"of nobody":  h.hearsOf(news[0].Body, "", nil),
		"of another": h.hearsOf(news[0].Body, stripetest.Proof(news[0].Body, "whsec_"+"another", h.now()), nil),
	} {
		if a.status < 400 || a.status > 499 || a.status == http.StatusNotFound {
			t.Errorf("PAY-AC31 news %s is answered %d, want a refusal", what, a.status)
		}
		if strings.Contains(a.body, stripetest.Secret) || strings.Contains(a.body, stripetest.Key) {
			t.Error("PAY-R15 the refusal has a secret in it")
		}
	}
	h.behind.LookAtStripe(context.Background())
	h.settled()
	plans, _, err := h.main.OnSale()
	if err != nil || len(plans) != 2 || plans[1].Forms != 15 {
		t.Errorf("PAY-AC1 on sale are %+v, %v", plans, err)
	}
	// Reading it there does nothing: it is told, and not asked for.
	if a := newVisitor(t, h).get(newsAt); a.status == http.StatusOK {
		t.Errorf("design §3 opened in a browser the address answers %d", a.status)
	}
}

// TestWithoutStripeThereIsNoAddressForItsNews: it answers as one that never was, on the service
// and on an install.
func TestWithoutStripeThereIsNoAddressForItsNews(t *testing.T) { // PAY-AC5, PAY-R4
	t.Parallel()
	h := theService(t, withContact)
	s, small := aStripe(t)
	began := len(s.News())
	s.Does("POST", "products/"+small, "metadata[forms]", "14")
	body := s.News()[began].Body
	asked := func(r http.Handler, path string) answer {
		req := httptest.NewRequest("POST", site+path, bytes.NewReader(body))
		req.Header.Set("Stripe-Signature", stripetest.Proof(body, stripetest.Secret, h.now()))
		return newVisitor(t, r).send(req)
	}
	install, _ := testRouterWith(t, func(*serverDeps) {})
	for what, r := range map[string]http.Handler{"the service": h, "an install": install} {
		a, never := asked(r, newsAt), asked(r, "/stripe/never")
		if a.status != http.StatusNotFound || a.status != never.status || a.body != never.body {
			t.Errorf("PAY-AC5 without Stripe the address answers %d on %s, and one that never was %d", a.status, what, never.status)
		}
	}
}

// TestWithoutStripeNoPageHasAPrice, also where plans were sold before.
func TestWithoutStripeNoPageHasAPrice(t *testing.T) { // PAY-AC5, PAY-R4
	t.Parallel()
	h := theService(t, withContact)
	h.isSoldWith(t, "Small (made up)")
	ada := h.as(h.ada, h.acme)
	for _, path := range []string{"", "/plan", "/forms", "/members"} {
		a := must(t, ada.get(ada.root+"/admin"+path), http.StatusOK)
		a.saysNone(t, "PAY-AC5 without Stripe "+path, "See plans", "$", "USD", "a month for", "Upgrade")
	}
	mainOf(plainly(ada.at("/plan"))).asksUs(t, "PAY-R4", true)
}

// isSoldWith takes over a list in which a plan has this name, and puts Acme on that.
func (h *hosted) isSoldWith(t *testing.T, name string) {
	t.Helper()
	offer := func(id string, cents int64, place int) pay.Offer {
		return pay.Offer{Product: id, Price: "price_" + id, Sum: pay.Money{Amount: cents, Currency: "usd"}, Place: place, OnSale: true}
	}
	if err := h.main.TakeCatalogue(pay.Catalogue{Plans: []pay.Plan{
		{Offer: offer("prod_a", 0, 1), Name: "Start (made up)", First: true, Forms: 3, Users: 3, Submissions: 3, HeldDays: 3},
		{Offer: offer("prod_b", 1100, 2), Name: name, Forms: 13, Users: 13, Submissions: 13, HeldDays: 13},
	}}); err != nil {
		t.Fatal(err)
	}
	plans, _, err := h.main.OnSale()
	if err != nil || len(plans) != 2 {
		t.Fatalf("on sale are %+v, %v", plans, err)
	}
	if err := h.main.PutOnPlan(h.acme, plans[1].ID); err != nil {
		t.Fatal(err)
	}
}

// oddNames are what somebody may call a product in Stripe, by what is shown of it.
var oddNames = map[string]string{
	`<b>Small</b> & "co" 'x'`:     `<b>Small</b> & "co" 'x'`,
	"Small {{.Secret}} %s %d":     "Small {{.Secret}} %s %d",
	strings.Repeat("漢字", 30):      strings.Repeat("漢字", 30),
	"خطة صغيرة":                   "خطة صغيرة",
	"Small\r\nBcc: eve@x.example": "Small Bcc: eve@x.example",
}

// TestANameFromStripeIsShownAsItWasTyped, on the page of the plan.
func TestANameFromStripeIsShownAsItWasTyped(t *testing.T) { // PAY-AC1
	t.Parallel()
	h := theService(t, withContact)
	for name, shown := range oddNames {
		h.isSoldWith(t, name)
		a := h.as(h.ada, h.acme).at("/plan")
		if page := plainly(must(t, a, http.StatusOK)); !strings.Contains(page.words, shown) {
			t.Errorf("PAY-AC1 the page of the plan doesn't show %q as it was typed:\n%.400s", name, page.words)
		}
		if strings.Contains(a.body, "<b>Small") {
			t.Errorf("PAY-AC1 the page of the plan obeys the name %q", name)
		}
	}
}

// TestTheEmailAboutAMistakeShowsANameAsItWasTyped, and goes to whoever runs the service alone.
func TestTheEmailAboutAMistakeShowsANameAsItWasTyped(t *testing.T) { // PAY-AC1, PAY-AC3
	t.Parallel()
	s, small := aStripe(t)
	h, box := withMail(t)
	h.starts(func(d *hostedDeps) {
		d.sendsTo(box)
		withContact(d)
		d.paidAt(t, s)
	})
	n := 0
	for name, shown := range oddNames {
		n++
		s.Does("POST", "products/"+small, "name", name, "metadata[forms]", "1,000 <i>")
		h.behind.Round(context.Background())
		h.settled()
		email := mailTo(t, box, contact, n)
		said := strings.Join(strings.Fields(email.Text), " ")
		for _, part := range []string{shown, "forms", "1,000 <i>"} {
			if !strings.Contains(said, part) {
				t.Errorf("PAY-AC3 the email about a mistake doesn't show %q:\n%s", part, email.Text)
			}
		}
		if strings.Contains(email.HTML, "<b>Small") || strings.Contains(email.HTML, "1,000 <i>") {
			t.Errorf("PAY-AC1 the email obeys what was typed:\n%s", email.HTML)
		}
		sent := lettersTo(box, contact)[n-1]
		if head, _, _ := strings.Cut(postText(sent.Raw), "\n\n"); len(sent.To) != 1 || regexp.MustCompile(`(?mi)^Bcc:`).MatchString(head) {
			t.Errorf("PAY-AC1 with the name %q the email goes to %q", name, sent.To)
		}
	}
}

// postText is a raw email with its line ends as "\n".
func postText(raw string) string { return strings.ReplaceAll(raw, "\r\n", "\n") }

// TestTheProgramSellsWhatIsSetUpInStripe: started with the two settings, in an empty folder.
func TestTheProgramSellsWhatIsSetUpInStripe(t *testing.T) { // PAY-AC1, PAY-R15, design §3
	t.Parallel()
	s, small := aStripe(t)
	s.Serve()
	sells := &build{name: "with-stripe", set: map[string]string{"stripeAt": s.URL}}
	p := newProgram(t, sells.path(t))
	p.last = append(p.hosting(), "STRIPE_KEY="+stripetest.Key, "STRIPE_WEBHOOK_SECRET="+stripetest.Secret)
	at := p.start(t)

	beside, err := service.Open(p.data())
	if err != nil {
		t.Fatal(err)
	}
	defer beside.Close()
	if err := support.Until("the plans of Stripe to be on sale", func() (bool, string, error) {
		plans, extras, err := beside.OnSale()
		return len(plans) == 2 && len(extras) == 1, "on sale is less", err
	}); err != nil {
		t.Fatalf("PAY-AC1 at once after a start: %v", err)
	}
	began := len(s.News())
	s.Does("POST", "products/"+small, "metadata[forms]", "14")
	body := s.News()[began].Body
	req, err := http.NewRequest("POST", at+newsAt, bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Stripe-Signature", stripetest.Proof(body, stripetest.Secret, time.Now()))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Errorf("PAY-R14 the program answers genuine news with %d, want 200", resp.StatusCode)
	}
	said := p.logged()
	if strings.Contains(said, "formward plan set") {
		t.Errorf("PAY-AC5 where plans are sold in Stripe it says to make one by command:\n%s", said)
	}
	if strings.Contains(said, stripetest.Key) || strings.Contains(said, stripetest.Secret) {
		t.Error("PAY-R15 the log has a secret")
	}
}

// TestAnInstallKnowsNothingOfStripe, also with the two settings.
func TestAnInstallKnowsNothingOfStripe(t *testing.T) { // PAY-AC5, PAY-R4
	t.Parallel()
	s, _ := aStripe(t)
	s.Serve()
	asked := len(s.Asked())
	sells := &build{name: "an-install-with-stripe", set: map[string]string{"stripeAt": s.URL}}
	p := newProgram(t, sells.path(t))
	p.last = []string{"STRIPE_KEY=" + stripetest.Key, "STRIPE_WEBHOOK_SECRET=" + stripetest.Secret}
	at := p.start(t)
	resp, err := http.Post(at+newsAt, "application/json", strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("PAY-AC5 the address answers %d on an install, want 404", resp.StatusCode)
	}
	if said := p.logged(); strings.Contains(said, "Stripe") {
		t.Errorf("PAY-AC5 an install speaks of Stripe:\n%s", said)
	}
	if n := len(s.Asked()) - asked; n != 0 {
		t.Errorf("PAY-AC5 an install asked Stripe %d times", n)
	}
}

// TestTheGuideNamesEverySettingOfAPlan: what isn't in it nobody can know, since a wrong word is
// a mistake that holds up the whole list.
func TestTheGuideNamesEverySettingOfAPlan(t *testing.T) { // PAY-AC3, design §2
	t.Parallel()
	raw, err := os.ReadFile("docs/hosted.md")
	if err != nil {
		t.Fatal(err)
	}
	var guide string
	for _, part := range strings.Split(string(raw), "\n## ") {
		if title, _, _ := strings.Cut(part, "\n"); strings.Contains(title, "Stripe") {
			guide += part
		}
	}
	if guide == "" {
		t.Fatal("PAY-AC3 docs/hosted.md has no part with Stripe in its title")
	}
	words := []string{"STRIPE_KEY", "STRIPE_WEBHOOK_SECRET", newsAt, "formward plan check"}
	for _, kind := range []string{"plan", "extra"} {
		for _, setting := range pay.Settings(kind) {
			words = append(words, "`"+setting+"`")
		}
	}
	for _, word := range words {
		if !strings.Contains(guide, word) {
			t.Errorf("PAY-AC3 the guide in docs/hosted.md doesn't name %s", word)
		}
	}
}
