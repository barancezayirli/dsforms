package main

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/plan"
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
	return sellsHere(stripetest.New(t))
}

// aStripeOfToday is one whose clock begins now, for a program of its own, which goes by today: the two have to agree
// on when the month turns.
func aStripeOfToday(t *testing.T) (s *stripetest.Stripe, small string) {
	t.Helper()
	s = stripetest.New(t)
	s.Begins(time.Now())
	return sellsHere(s)
}

func sellsHere(s *stripetest.Stripe) (_ *stripetest.Stripe, small string) {
	s.Sells("Start", 0, map[string]string{"formward": "plan", "first": "yes", "place": "1", "forms": "3", "users": "2", "submissions": "70", "held_days": "9", "emails": "0", "agents": "no"})
	small, _ = s.Sells("Small", 1100, map[string]string{"formward": "plan", "place": "2", "forms": "13", "users": "12", "submissions": "170", "held_days": "19", "emails": "40", "agents": "yes"})
	s.Sells("Email", 700, map[string]string{"formward": "extra", "place": "1", "emails": "430"})
	return s, small
}

// hearsFrom gives what has Stripe tell what it has not told yet, and the service do all that follows.
func (h *hosted) hearsFrom(shop *stripetest.Stripe) (hears func()) {
	told := 0
	return func() {
		h.t.Helper()
		all := shop.News()
		for _, n := range all[told:] {
			if a := h.hearsOf(n.Body, stripetest.Proof(n.Body, stripetest.Secret, h.now()), nil); a.status != http.StatusOK {
				h.t.Fatalf("news of Stripe are answered %d", a.status)
			}
		}
		told = len(all)
		h.behind.LookAtStripe(context.Background())
		h.settled()
	}
}

// paidAt has the service sell what is set up in a Stripe of the test's.
func (d *hostedDeps) paidAt(t *testing.T, s *stripetest.Stripe) {
	t.Helper()
	d.paidThrough(t, s.Transport())
}

// paidThrough is paidAt where every request to Stripe takes this way.
func (d *hostedDeps) paidThrough(t *testing.T, way http.RoundTripper) {
	t.Helper()
	client, err := stripepay.New(stripepay.Options{Key: stripetest.Key, Secret: stripetest.Secret, URL: "https://stripe.invalid", Direct: way, Now: d.now})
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

// TestTheNewsOfStripeIsNotBehindTheGuardsOfForms: not where it comes from, not how fast a visitor
// may send, and not how long a form may be. What it proves is its only way in.
func TestTheNewsOfStripeIsNotBehindTheGuardsOfForms(t *testing.T) { // PAY-R14, PAY-R15, PAY-AC31, design §3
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

// How many news may be open at one moment, of all places together and from one, and how long each
// has for its body. Stripe sends again what finds no place.
const (
	newsAtOnce, newsFromOnePlace = 64, 4
	newsHasFor                   = 5 * time.Second
)

// looksLikeNews is a header that only the body can show to be false.
func (h *hosted) looksLikeNews() string {
	return fmt.Sprintf("t=%d,v1=%s", h.now().Unix(), strings.Repeat("0f", 32))
}

// genuine is news that is right, another one each time, with its proof.
func (h *hosted) genuine(s *stripetest.Stripe, product string) (body []byte, proof string) {
	h.t.Helper()
	began := len(s.News())
	s.Does("POST", "products/"+product, "name", fmt.Sprint("Small, made up ", began))
	body = s.News()[began].Body
	return body, stripetest.Proof(body, stripetest.Secret, h.now())
}

// newsFrom sends news from a place.
func (h *hosted) newsFrom(ip string, body io.Reader, proof string) answer {
	req := httptest.NewRequest("POST", site+newsAt, body)
	req.ContentLength = -1
	req.Header.Set("X-Forwarded-For", ip)
	req.Header.Set("Stripe-Signature", proof)
	return newVisitor(h.t, h).send(req)
}

// untouched is a body, and says whether anybody has begun to read it.
type untouched struct {
	io.Reader
	read bool
}

func (u *untouched) Read(p []byte) (int, error) { u.read = true; return u.Reader.Read(p) }

// TestOnlySoManyNewsAreOpenAtOnce, and fewer from one place: whoever sends some and doesn't end
// keeps nobody else's out. The next is told at once to come again, and nothing of it is read.
func TestOnlySoManyNewsAreOpenAtOnce(t *testing.T) { // PAY-AC31, PAY-R14, design E23, review I1
	t.Parallel()
	s, small := aStripe(t)
	h := theService(t, func(d *hostedDeps) { d.paidAt(t, s) })
	from := func(place, n int) string { return fmt.Sprintf("2001:db8:%x::%x", place, n+1) } // one connection has them all
	begins := func(place, n int) *partSent {
		return sendsPart(t, fmt.Sprintf("news %d of place %d", n, place), strings.NewReader(`{"id":`), strings.NewReader("1}"), func(body io.Reader) answer {
			return h.newsFrom(from(place, n), body, h.looksLikeNews())
		})
	}
	full := func(when string, place int) {
		t.Helper()
		body, proof := h.genuine(s, small)
		sent := &untouched{Reader: bytes.NewReader(body)}
		a := soonAnswered(t, "news "+when, func() answer { return h.newsFrom(from(place, 99), sent, proof) })
		if a.status != http.StatusServiceUnavailable {
			t.Errorf("PAY-AC31 %s the next is answered %d, want 503 so that Stripe sends it again", when, a.status)
		}
		if sent.read {
			t.Errorf("PAY-AC31 %s the next is read", when)
		}
	}
	taken := func(when string, place int) {
		t.Helper()
		body, proof := h.genuine(s, small)
		if a := h.newsFrom(from(place, 99), bytes.NewReader(body), proof); a.status != http.StatusOK {
			t.Errorf("PAY-R14 %s genuine news is answered %d, want 200", when, a.status)
		}
	}
	var open []*partSent
	for n := range newsFromOnePlace {
		open = append(open, begins(0, n))
	}
	full("with 4 of one place open", 0)
	taken("with 4 of another place open", 1)
	for place := 1; len(open) < newsAtOnce; place++ {
		for n := range newsFromOnePlace {
			open = append(open, begins(place, n))
		}
	}
	full("with 64 open", 77)
	thanked(t, "a visitor, with 64 news open", newVisitor(t, h).sendsFrom("203.0.113.77", "/f/zz-acme-f", chrome, urlencoded, strings.NewReader("message=zz")))
	for n, how := range []error{io.ErrUnexpectedEOF, nil} { // it breaks off, or comes whole and is false
		if a := open[n].ends(how); a.status < 400 || a.status > 499 {
			t.Errorf("PAY-AC31 false news that ends with %v is answered %d, want a refusal", how, a.status)
		}
		taken("with one that has ended", 77)
		open[n] = begins(0, n)
		full("with 64 open again", 77)
	}
	for _, one := range open {
		one.ends(io.ErrUnexpectedEOF)
	}
	for range 2 * newsAtOnce { // one after another, none is open
		taken("one after another", 0)
	}
}

// TestAFloodOfNewsKeepsLittle: what it costs is how many bodies are read at one moment, each of
// up to 1 MB. Three hundred come at once, and none of them ends.
func TestAFloodOfNewsKeepsLittle(t *testing.T) { // PAY-AC31, PAY-R15, review I1
	t.Parallel()
	const places, each = 30, 10
	s, small := aStripe(t)
	h := theService(t, func(d *hostedDeps) { d.paidAt(t, s) })
	proof := h.looksLikeNews()
	var of [places]atomic.Int32
	reads, answers, goes := make(chan struct{}, places*each), make(chan int, places*each), make(chan struct{})
	for n := range places * each {
		body := &slowly{first: strings.NewReader("{"), began: make(chan struct{}), goes: make(chan error)}
		go func() { answers <- h.newsFrom(fmt.Sprintf("203.0.113.%d", n%places), body, proof).status }()
		go func() {
			select {
			case <-body.began:
				of[n%places].Add(1)
				reads <- struct{}{}
				<-goes
				body.goes <- io.ErrUnexpectedEOF
			case <-goes:
			}
		}()
	}
	open, over := 0, map[int]int{}
	for deadline := time.After(support.Hangs); open+over[0] < places*each; {
		select {
		case <-reads:
			open++
		case status := <-answers:
			over[status]++
			over[0]++
		case <-deadline:
			t.Fatalf("PAY-AC31 after %v of %d news %d are read and %v are answered", support.Hangs, places*each, open, over)
		}
	}
	if open > newsAtOnce {
		t.Errorf("PAY-AC31 of %d news that don't end %d are read at one moment, want %d at most", places*each, open, newsAtOnce)
	}
	for place := range of {
		if n := of[place].Load(); n > newsFromOnePlace {
			t.Errorf("PAY-AC31 from one place %d are read at one moment, want %d at most", n, newsFromOnePlace)
			break
		}
	}
	if over[http.StatusServiceUnavailable] != over[0] {
		t.Errorf("PAY-AC31 those that find no place are answered %v, want 503", over)
	}
	close(goes)
	for range open {
		support.Within(t, support.Hangs, answers, "the answer to one that broke off")
	}
	body, right := h.genuine(s, small)
	if a := h.newsFrom("203.0.113.1", bytes.NewReader(body), right); a.status != http.StatusOK {
		t.Errorf("PAY-R14 after the flood genuine news is answered %d, want 200", a.status)
	}
}

// TestNewsHasFiveSecondsForItsBody: whoever sends a byte now and then keeps a place no longer than
// that. Genuine news that comes slowly, in less, is taken.
func TestNewsHasFiveSecondsForItsBody(t *testing.T) { // PAY-AC31, PAY-R14, review I1
	t.Parallel()
	aFolderOfTwo(t, t.TempDir()) // what every test shares is made by the real clock
	shippedTemplates(t)
	now := time.Now()
	synctest.Test(t, func(t *testing.T) {
		time.Sleep(time.Until(now)) // it begins in another year
		s, small := aStripe(t)
		h := theService(t, func(d *hostedDeps) { d.paidAt(t, s) })
		connect := overPipes(t, h)
		// comes sends the body in so many parts, one each second, and gives the answer's status
		// with how long that took. 0 is that the connection was ended without one.
		type over struct {
			status int
			after  time.Duration
		}
		comes := func(ip string, body []byte, proof string, parts int) <-chan over {
			mine := connect()
			ended, began := make(chan over, 1), time.Now()
			go func() {
				defer mine.Close()
				resp, err := http.ReadResponse(bufio.NewReader(mine), nil)
				if err != nil {
					ended <- over{0, time.Since(began)}
					return
				}
				resp.Body.Close()
				ended <- over{resp.StatusCode, time.Since(began)}
			}()
			go func() { // a write ends with an error once nobody reads it any more
				if _, err := fmt.Fprintf(mine, "POST %s HTTP/1.1\r\nHost: example.com\r\nX-Forwarded-For: %s\r\nStripe-Signature: %s\r\nContent-Length: %d\r\n\r\n", newsAt, ip, proof, len(body)); err != nil {
					return
				}
				for n := range parts {
					if n > 0 {
						time.Sleep(time.Second)
					}
					if _, err := mine.Write(body[n*len(body)/parts : (n+1)*len(body)/parts]); err != nil {
						return
					}
				}
			}()
			return ended
		}
		var strangers []<-chan over
		for n := range newsAtOnce - 1 {
			strangers = append(strangers, comes(fmt.Sprintf("203.0.113.%d", n/newsFromOnePlace), bytes.Repeat([]byte(" "), 600), h.looksLikeNews(), 600))
		}
		body, proof := h.genuine(s, small)
		slow := comes("203.0.113.50", body, proof, 5) // the last part comes after four seconds
		support.Passes(3 * time.Second)
		body, proof = h.genuine(s, small)
		if a := <-comes("203.0.113.51", body, proof, 1); a.status != http.StatusServiceUnavailable {
			t.Errorf("PAY-AC31 with 64 open the next is answered %d, want 503", a.status)
		}
		if a := <-slow; a.status != http.StatusOK {
			t.Errorf("PAY-R14 genuine news that takes four seconds is answered %d after %v, want 200", a.status, a.after)
		}
		support.Passes(3 * time.Second)
		for n, one := range strangers {
			select {
			case a := <-one:
				if a.status == http.StatusOK || a.after < newsHasFor || a.after > newsHasFor+time.Second {
					t.Errorf("PAY-AC31 stranger %d, who sends a byte each second, is answered %d after %v, want no thanks after %v", n, a.status, a.after, newsHasFor)
				}
			default:
				t.Fatalf("PAY-AC31 after 7 seconds stranger %d, who sends a byte each second, still has a place", n)
			}
		}
		for n := range newsAtOnce {
			body, proof = h.genuine(s, small)
			if a := <-comes("203.0.113.1", body, proof, 1); a.status != http.StatusOK {
				t.Fatalf("PAY-R14 once their time is over, genuine news %d is answered %d, want 200", n, a.status)
			}
		}
	})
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
		for range 2 { // it is told once it is still there at the second
			h.behind.Round(context.Background())
			h.settled()
		}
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

// TestTheProgramSellsWhatIsSetUpInStripe: started with the two settings, in an empty folder. What
// it is told by Stripe it has noted when it answers. That this is sold within a minute, by the
// look that the start begins too, is held by TestWhatIsMadeInStripeIsSoldWithinAMinute in
// internal/hosted, on a clock of its own: nobody waits a minute here.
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
	waits, err := beside.NewsToLookAt(pay.TheProducts)
	if err != nil {
		t.Fatal(err)
	}
	if plans, _, err := beside.OnSale(); err != nil || len(waits) != 1 && (len(plans) != 2 || plans[1].Forms != 14) {
		t.Errorf("PAY-AC1 the program has answered its news, and %d wait to be looked at while on sale are %+v, %v", len(waits), plans, err)
	}
	said := p.logged()
	if strings.Contains(said, "nobody can sign up") {
		t.Errorf("PAY-AC1 at a first start with all set up rightly it says that nobody can sign up:\n%s", said)
	}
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
	// Stripe never changes a price. Archived first, the plan would have none for a while.
	steps := regexp.MustCompile(`(?is)(?:^|\n)[^\n]*chang\w* a price\b.*?\b(?:add|make|create)\b.*?\bnew\b.*?\barchive\b`)
	if said := steps.FindString(guide); said == "" || len(said) > 600 {
		t.Error("PAY-AC3 the guide in docs/hosted.md doesn't say how to change a price: add the new one, then archive the old one")
	}
}

// TestTheGuideSaysToUpdateBeforeTheNewSettings: a version from before the three settings refuses a
// list with one of them, so they are set after the update. The commands of the guide have them too, and
// it says what the update and a way back leave to be looked at.
func TestTheGuideSaysToUpdateBeforeTheNewSettings(t *testing.T) { // ACT-R23, design §3, E72
	t.Parallel()
	raw, err := os.ReadFile("docs/hosted.md")
	if err != nil {
		t.Fatal(err)
	}
	guide := string(raw)
	first := regexp.MustCompile(`(?i)\bupdate\b[^.]*\bservice\b[^.]*\bfirst\b|\bfirst\b[^.]*\bupdate\b[^.]*\bservice\b`)
	said := slices.ContainsFunc(strings.Split(guide, "\n\n"), func(piece string) bool {
		piece = strings.Join(strings.Fields(piece), " ")
		return first.MatchString(piece) && strings.Contains(piece, "`twenty`") && strings.Contains(piece, "`freebie`") && strings.Contains(piece, "`own_name`")
	})
	if !said {
		t.Error("ACT-R23 the guide in docs/hosted.md has no paragraph that names `twenty`, `freebie` and `own_name` and says to update the service first")
	}
	// What an update, or a way back to the version before, leaves to be looked at (review M4 of T43).
	for what, words := range map[string][]string{
		"to look at the exceptions after going back to the version before and forward again": {`\bformward org list\b`, `(?i)\bexceptions?\b`, `(?i)\b(?:version before|older version|older one|went back|go(?:ing)? back)\b`},
		"that a plan made by command has the three as no until they are set":                 {"`(?:formward )?plan set`", `(?i)\bno\b`, `(?i)\bupdat`, `(?i)\buntil\b`},
	} {
		if !slices.ContainsFunc(strings.Split(guide, "\n\n"), func(piece string) bool {
			piece = strings.Join(strings.Fields(piece), " ")
			return !slices.ContainsFunc(words, func(one string) bool { return !regexp.MustCompile(one).MatchString(piece) })
		}) {
			t.Errorf("ACT-R23 the guide in docs/hosted.md has no paragraph that says %s", what)
		}
	}
	_, begins, _ := strings.Cut(guide, "\n## The first start\n")
	_, begins, _ = strings.Cut(begins, "formward plan set start ")
	begins, _, _ = strings.Cut(begins, "```")
	_, commands, _ := strings.Cut(guide, "\n## Plans and exceptions\n")
	commands, _, _ = strings.Cut(commands, "\n## ")
	for _, f := range plan.AllFeatures {
		typed := strings.ReplaceAll(string(f), "_", "-")
		if !strings.Contains(begins, typed+"=") {
			t.Errorf("ACT-R23 the first plan of the guide is made without %s, and a new plan needs every setting: %q", typed, begins)
		}
		if !strings.Contains(commands, "| `"+typed+"`") {
			t.Errorf("ACT-R23 the settings of the commands in the guide have no line for %s", typed)
		}
	}
}

// TestTheGuideSaysWhatOfACardIsInACopy: whoever keeps the copies has to know that it is there
// (review M5 of T21).
func TestTheGuideSaysWhatOfACardIsInACopy(t *testing.T) { // PAY-R14, design §2
	t.Parallel()
	raw, err := os.ReadFile("docs/hosted.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, part := range strings.Split(string(raw), "\n## ") {
		if title, _, _ := strings.Cut(part, "\n"); strings.Contains(title, "copying the service") {
			guide := strings.Join(strings.Fields(part), " ")
			if !regexp.MustCompile(`(?i)\bcard\b[^.:]*\bbrand\b[^.:]*\blast four digits\b`).MatchString(guide) {
				t.Error("PAY-R14 the guide's part on copies doesn't say that the card's kind, brand and last four digits are in one")
			}
			return
		}
	}
	t.Fatal("docs/hosted.md has no part on copying the service")
}
