package hosted_test

import (
	"context"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/astcheck"
	"github.com/barancezayirli/formward/internal/auth"
	"github.com/barancezayirli/formward/internal/flash"
	"github.com/barancezayirli/formward/internal/handler"
	"github.com/barancezayirli/formward/internal/hosted"
	"github.com/barancezayirli/formward/internal/orgs"
	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// The pages on which a plan is chosen and paid for (T22 of phase 3), beside a service that runs
// and a Stripe of the tests: the shop of till_test.go with somebody in it. The tests are in
// buyer_*_test.go. What is expected comes from planning/specs/payments.md, the design's E2, E5,
// E7, E26, E29, and what was decided after the review of T22. That each address asks for its role
// is a matter of the routes, which hosted_pay_who_test.go looks at.

// buyer is a shop on a day in March whose clock goes on by itself, with two organizations on the
// plan that costs nothing. Ada owns both. Mia owns the first one too, and Omar is an admin of it.
type buyer struct {
	*shop
	r      *running
	till   *mayRefuse
	people map[string]access.User
	jars   map[string]map[string]string
	frames handler.Base
}

const (
	ada, mia, omar = "zz-ada@people.example", "zz-mia@people.example", "zz-omar@people.example"

	thePlan, thePlans = "/plan", "/plan/choose"
	noPageNow         = "The payment page does not open right now."
	nothingWasPaid    = "Nothing was paid"
	beingConfirmed    = "being confirmed"
)

func atTheTill(t *testing.T, do func(t *testing.T, b *buyer)) {
	t.Helper()
	atTheTillOf(t, func(is hosted.Till) hosted.Till { return is }, do)
}

// atTheTillOf is atTheTill where the service asks Stripe by way of something else.
func atTheTillOf(t *testing.T, by func(hosted.Till) hosted.Till, do func(t *testing.T, b *buyer)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		s := newShop(t, 2)
		s.from(march)
		s.goes(0)
		b := &buyer{shop: s, people: map[string]access.User{}, jars: map[string]map[string]string{ada: {}, mia: {}, omar: {}},
			frames: handler.Base{SecretKey: "zz-secret", BaseURL: "https://forms.example/", Templates: hosted.Frames(t), Hosted: true}}
		b.till = &mayRefuse{Till: by(s.client)}
		b.r = s.starts(setup{till: b.till, polls: day, clock: time.Now})
		b.r.LookAtStripe(context.Background())
		s.goes(time.Second)
		s.by(func(m *service.Main) error {
			for _, one := range []struct {
				email string
				role  service.Role
			}{{email: ada}, {mia, service.Owner}, {omar, service.Admin}} {
				email, role := one.email, one.role
				if role != "" { // the folder has ada
					who, err := m.CreateAccount(email, "a long passphrase", "2027-01")
					s.must(err)
					raw, _, err := m.CreateInvite(service.Invite{Organization: s.ids[0], Email: email, Role: role, By: b.people[ada].ID, Until: s.now().Add(time.Hour)})
					s.must(err)
					_, err = m.Join(raw, who.ID)
					s.must(err)
				}
				who, err := m.GetUserByUsername(email)
				s.must(err)
				b.people[email] = who
			}
			return nil
		})
		s.sql(-1, "UPDATE organizations SET made_by = '' WHERE id = '"+s.ids[1]+"'") // or one of the two can't be free
		s.pays(0, "Start")
		s.pays(1, "Start")
		s.goes(2 * time.Second)
		do(t, b)
		s.goes(time.Second)
		b.r.stops()
	})
}

// mayRefuse is Stripe, which refuses to note anything for the 1st as long as the test says so.
type mayRefuse struct {
	hosted.Till
	no atomic.Bool
}

func (m *mayRefuse) noting(does func() error) error {
	if m.no.Load() {
		return fmt.Errorf("zz: %w", pay.ErrRequest)
	}
	return does()
}

func (m *mayRefuse) ChangeLater(ctx context.Context, key, subscription string, prices []string) error {
	return m.noting(func() error { return m.Till.ChangeLater(ctx, key, subscription, prices) })
}

func (m *mayRefuse) CancelAtEnd(ctx context.Context, key, subscription string) error {
	return m.noting(func() error { return m.Till.CancelAtEnd(ctx, key, subscription) })
}

func (m *mayRefuse) KeepAsIs(ctx context.Context, key, subscription string) error {
	return m.noting(func() error { return m.Till.KeepAsIs(ctx, key, subscription) })
}

// got is an answer: its page as it is read, and where it leads.
type got struct {
	code        int
	to          string // below /o/<id>/admin, or the whole address where that is elsewhere
	body, words string
	told        string // the notice for the next page, where it says that something was not done
}

func (g got) says(words string) bool { return strings.Contains(g.words, words) }

// asksAt is a request to a page of organization n, by somebody who is signed in there.
func (b *buyer) asksAt(n int, who, method, path string, form url.Values) got {
	b.t.Helper()
	return b.sendsAt(n, who, method, path, strings.NewReader(form.Encode()))
}

// sendsAt is asksAt with a form that comes as slowly as body gives it.
func (b *buyer) sendsAt(n int, who, method, path string, body io.Reader) (g got) {
	b.t.Helper()
	id, role := b.ids[n], roles.Owner
	if who == omar {
		role = roles.Admin
	}
	req := httptest.NewRequest(method, "/o/"+id+"/admin"+path, body)
	req.Host = "another.example" // which says nothing about where the service is
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	for name, value := range b.jars[who] {
		req.AddCookie(&http.Cookie{Name: name, Value: value})
	}
	req = req.WithContext(roles.With(auth.WithUser(req.Context(), b.people[who]), roles.As(role)))
	w := httptest.NewRecorder()
	b.must(b.r.orgs.Use(context.Background(), id, func(o *orgs.Org) error {
		base := b.frames
		base.Root, base.Nav = "/o/"+id, o.Store
		base.Owed = b.r.Owed(id)
		base.Plan = hosted.AgentPages{Main: b.r.base, ID: id, Contact: runner, Clock: time.Now, Sells: true}
		page := &hosted.Organization{Base: base, ID: id, Accounts: b.accountsOf(b.r), Main: b.r.base, Store: o.Store, Behind: b.r.Background}
		r := chi.NewRouter()
		r.Route("/o/{org}/admin/plan", func(r chi.Router) {
			r.Get("/", page.Plan)
			r.Get("/payment", page.Billing)
			r.Get("/fix", page.Fix)
			r.Post("/fix", page.Press)
			r.Post("/fix/card", page.FixCard)
			r.Get("/choose", page.ChoosePlan)
			r.Get("/choose/{plan}", page.PayPage)
			r.Post("/choose/{plan}", page.Pay)
			r.Post("/choose/{plan}/card", page.Card)
			r.Get("/extras/{extra}", page.Extra)
			r.Post("/extras/{extra}", page.Extra)
			r.Post("/extras/{extra}/card", page.ExtraCard)
			r.Post("/extras/{extra}/stop", page.StopExtra)
			r.Post("/extras/{extra}/keep", page.KeepExtra)
			r.Get("/payment", page.Billing)
			r.Get("/invoices/{invoice}", page.Invoice)
			r.Post("/card", page.BillCard)
			r.Post("/receipts", page.SendReceipts)
			r.Post("/cancel", page.Cancel)
			r.Post("/keep", page.Keep)
		})
		r.ServeHTTP(w, req)
		return nil
	}))
	told := ""
	for _, c := range w.Result().Cookies() {
		if text, ok := flash.Unseal(b.frames.SecretKey, c.Value); ok && c.Name == flash.CookieName && strings.HasPrefix(text, "error:") {
			told = strings.TrimPrefix(text, "error:")
		}
		if c.MaxAge < 0 {
			delete(b.jars[who], c.Name)
		} else {
			b.jars[who][c.Name] = c.Value
		}
	}
	g = got{code: w.Code, to: w.Header().Get("Location"), body: w.Body.String(), told: told}
	g.to = strings.TrimPrefix(g.to, "/o/"+id+"/admin")
	g.words = hosted.Reads(g.body)
	astcheck.Seen(b.t, 0, method+" "+path, g.wentWrong(method))
	return g
}

// wentWrong says in what an answer is not the one that somebody who takes a step waits for, or "".
// Each press here leads on: one that is answered with a page did nothing.
func (g got) wentWrong(method string) string {
	switch {
	case g.code >= 400:
		return fmt.Sprintf("is answered %d", g.code)
	case g.told != "":
		return "is told " + g.told
	case method == "POST" && g.code == http.StatusOK:
		return "is the page again: " + g.words
	}
	return ""
}

func (b *buyer) opens(who, path string) got { b.t.Helper(); return b.asksAt(0, who, "GET", path, nil) }

// payFor is the page before the payment page of a plan.
func (b *buyer) payFor(short string) string { return thePlans + "/" + b.product[short] }

func (b *buyer) ticked(extras ...string) url.Values {
	form := url.Values{}
	for _, one := range extras {
		form.Add("extra", b.product[one])
	}
	return form
}

// presses is "Go on to payment", with the extras that are ticked, by whoever has the page open.
func (b *buyer) presses(who, short string, extras ...string) got {
	b.t.Helper()
	return b.asksAt(0, who, "POST", b.payFor(short), b.ticked(extras...))
}

// goesOn opens the page and presses it.
func (b *buyer) goesOn(who, short string, extras ...string) got {
	b.t.Helper()
	if g := b.opens(who, b.payFor(short)); g.code != http.StatusOK {
		b.t.Fatalf("the page before the payment of %s is answered %d, to %q", short, g.code, g.to)
	}
	return b.presses(who, short, extras...)
}

// atStripe is a payment page as Stripe has it.
type atStripe struct {
	id, status, back, left string
	cents                  int
}

// ofStripe is the payment page that an answer leads to.
func (b *buyer) ofStripe(what string, g got) atStripe {
	b.t.Helper()
	_, id, is := strings.Cut(g.to, "/c/")
	if g.code != http.StatusSeeOther || !is {
		b.t.Fatalf("%s it is answered %d, to %q, want to the payment page: %s", what, g.code, g.to, g.words)
	}
	return b.pageOf(id)
}

func (b *buyer) pageOf(id string) atStripe {
	b.t.Helper()
	is := b.stripe.Does("GET", "checkout/sessions/"+id)
	cents, _ := is["amount_total"].(float64)
	return atStripe{id: id, status: fmt.Sprint(is["status"]), back: fmt.Sprint(is["success_url"]), left: fmt.Sprint(is["cancel_url"]), cents: int(cents)}
}

// canBePaid are the payment pages that are open, the oldest first.
func (b *buyer) canBePaid() (ids []string) {
	b.t.Helper()
	all, _ := b.stripe.Does("GET", "checkout/sessions", "limit", "100")["data"].([]any)
	for _, one := range slices.Backward(all) {
		if is := one.(map[string]any); is["status"] == "open" {
			ids = append(ids, is["id"].(string))
		}
	}
	return ids
}

// onlyOpen fails unless this page is the one that can be paid; "" is that there is none.
func (b *buyer) onlyOpen(what, id string) {
	b.t.Helper()
	if got := strings.Join(b.canBePaid(), ", "); got != id {
		b.t.Errorf("PAY-AC15 %s these payment pages can be paid: %q, want %q", what, got, id)
	}
}

func (b *buyer) paysOn(p atStripe) {
	b.t.Helper()
	b.must(b.stripe.Pays("/c/"+p.id, stripetest.Good))
}

// follows is a link that leads back from Stripe, for whoever is signed in.
func (b *buyer) follows(who, link string) got {
	b.t.Helper()
	path, ours := strings.CutPrefix(link, "https://forms.example/o/"+b.ids[0]+"/admin")
	if !ours {
		b.t.Fatalf("PAY-R9 Stripe leads back to %q", link)
	}
	return b.opens(who, path)
}

// way is what is kept of the way to the payment page.
func (b *buyer) way() service.Checkout {
	b.t.Helper()
	is, err := b.reading().Checkout(b.ids[0])
	b.must(err)
	return is
}

func (b *buyer) askedOfStripe() int { return len(b.stripe.Asked()) }

var ofToday = regexp.MustCompile(`Today \$([\d,]+)\.(\d\d)\b`)

// today is the sum of the plan that a page names for today, in cents.
func (b *buyer) today(g got) (cents int) {
	b.t.Helper()
	m := ofToday.FindStringSubmatch(g.words)
	if m == nil {
		b.t.Fatalf("plan.pay.first the page names no sum of today: %s", g.words)
	}
	if _, err := fmt.Sscan(strings.ReplaceAll(m[1], ",", "")+m[2], &cents); err != nil {
		b.t.Fatal(err)
	}
	return cents
}

var aPlanCard = regexp.MustCompile(`(?s)<div data-plan="([^"]*)" class="card.*?</ul>(.*?)</div>`)

// card is one plan of the page of the plans.
type card struct{ id, reads, leads string }

func cardsOf(g got) (all []card) {
	for _, m := range aPlanCard.FindAllStringSubmatch(g.body, -1) {
		one := card{id: html.UnescapeString(m[1]), reads: hosted.Reads("<main>" + m[0] + "</main>")}
		if to := regexp.MustCompile(`href="([^"]*)"`).FindStringSubmatch(m[2]); to != nil {
			one.leads = html.UnescapeString(to[1])
		}
		all = append(all, one)
	}
	return all
}
