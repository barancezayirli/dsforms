package stripepay_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/stripepay"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// The calls to Stripe, against a Stripe that answers what the real one was recorded to
// (stripetest). What is expected comes from the epic's T18, the design's §3 to §6 and
// planning/research/phase-3-stripe.md. The sums are those that the real one took for the
// same prices at the same moments.

// shop is a Stripe with what is sold there, and our client that asks it.
type shop struct {
	*stripetest.Stripe
	client            *stripepay.Client
	between           *between
	small, big, extra string // prices: 1000, 3000 and 500 a month
	middle            string // 2000, where a test sells it

	customer, subscription, invoice, page string // what a call needs, where it was set up
	at                                    time.Time
}

// given is the address that the client is told, where nobody answers.
const given = "https://stripe.invalid"

func opened(t *testing.T) *shop {
	t.Helper()
	s := &shop{Stripe: stripetest.New(t)}
	settings := func(what, place string) map[string]string {
		return map[string]string{"formward": what, "place": place}
	}
	_, s.small = s.Sells("Small (made up)", 1000, settings("plan", "1"))
	_, s.big = s.Sells("Big (made up)", 3000, settings("plan", "2"))
	_, s.extra = s.Sells("Email (made up)", 500, settings("extra", "1"))
	s.between = &between{to: s.Transport()}
	s.client = asking(t, stripepay.Options{Key: stripetest.Key, Secret: stripetest.Secret, URL: given, Direct: s.between, Now: s.Now})
	return s
}

func asking(t *testing.T, o stripepay.Options) *stripepay.Client {
	t.Helper()
	c, err := stripepay.New(o)
	if err != nil {
		t.Fatalf("there is no client: %v", err)
	}
	return c
}

// day is a moment of 2027. The test Stripe begins on 20 January at 12:00.
func day(month time.Month, day, hour, minute int) time.Time {
	return time.Date(2027, month, day, hour, minute, 0, 0, time.UTC)
}

func usd(cents int64) pay.Money { return pay.Money{Amount: cents, Currency: "usd"} }

func ids(prices []pay.Price) (out []string) {
	for _, one := range prices {
		out = append(out, one.ID)
	}
	slices.Sort(out)
	return out
}

func sorted(prices ...string) []string { slices.Sort(prices); return prices }

// bought sets up an organization that pays.
func (s *shop) bought(with stripetest.Card, prices ...string) *shop {
	s.customer, s.subscription = s.Bought("org-1", with, prices...)
	s.at = s.Now()
	return s
}

// owes is one whose card was refused, or whose bank asks, on 1 February.
func (s *shop) owes(t *testing.T, with stripetest.Card) *shop {
	t.Helper()
	s.bought(stripetest.Good, s.small)
	s.picks(with)
	s.Advance(day(time.February, 1, 12, 0))
	s.at = s.Now()
	open := s.Does("GET", "invoices", "subscription", s.subscription, "status", "open")["data"].([]any)
	if len(open) != 1 {
		t.Fatalf("%d invoices are open, want one", len(open))
	}
	s.invoice = open[0].(map[string]any)["id"].(string)
	return s
}

// isPaused has the subscription be paused, as somebody does it at Stripe.
func (s *shop) isPaused() {
	s.Does("POST", "subscriptions/"+s.subscription, "pause_collection[behavior]", "void")
}

// picks changes the card on Stripe's own page.
func (s *shop) picks(with stripetest.Card) {
	by := s.Does("POST", "billing_portal/configurations", "features[payment_method_update][enabled]", "true")["id"].(string)
	s.Picks(s.Does("POST", "billing_portal/sessions", "customer", s.customer, "configuration", by)["url"].(string), with)
}

func (s *shop) stands(t *testing.T) pay.Subscription {
	t.Helper()
	got, err := s.client.Subscription(t.Context(), s.subscription)
	if err != nil {
		t.Fatalf("the subscription: %v", err)
	}
	return got
}

// subscriptions walks through all pages of the list.
func (s *shop) subscriptions(ctx context.Context, customer string) (all []pay.Subscription, err error) {
	for after := ""; ; {
		some, next, err := s.client.Subscriptions(ctx, customer, after)
		if err != nil {
			return nil, err
		}
		if all = append(all, some...); next == "" {
			return all, nil
		}
		if next == after {
			return nil, fmt.Errorf("after %q it goes on at the same place", after)
		}
		after = next
	}
}

// between stands between the client and Stripe, counts the requests, and can answer them.
type between struct {
	to http.RoundTripper

	mu    sync.Mutex
	came  []*http.Request
	meets func(n int, r *http.Request) (answer *http.Response, err error, own bool) // n is 1 for the first
}

func (b *between) RoundTrip(r *http.Request) (*http.Response, error) {
	b.mu.Lock()
	b.came = append(b.came, r)
	n, meets := len(b.came), b.meets
	b.mu.Unlock()
	if meets != nil {
		if answer, err, own := meets(n, r); own {
			if r.Body != nil {
				r.Body.Close()
			}
			if answer != nil && answer.Request == nil {
				answer.Request = r // as every real one has it
			}
			return answer, err
		}
	}
	return b.to.RoundTrip(r)
}

func (b *between) requests() []*http.Request {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Clone(b.came)
}

// from is what answers from now on, counted anew.
func (b *between) from(meets func(n int, r *http.Request) (*http.Response, error, bool)) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.came, b.meets = nil, meets
}

// answers is one made-up answer.
func answers(status int, kind, body string, more ...string) *http.Response {
	h := http.Header{"Content-Type": {kind}}
	for n := 0; n+1 < len(more); n += 2 {
		h.Set(more[n], more[n+1])
	}
	return &http.Response{StatusCode: status, Status: fmt.Sprint(status), Proto: "HTTP/1.1", ProtoMajor: 1, ProtoMinor: 1, Header: h, Body: io.NopCloser(strings.NewReader(body)), ContentLength: int64(len(body))}
}

// call is one of the client's, asked for so that it does what it is for.
type call struct {
	name    string
	begin   func(t *testing.T, s *shop)
	do      func(ctx context.Context, s *shop) (any, error)
	changes bool // it takes a key, or changes something without one
}

const aKey = "what-somebody-wants-1"

var errCut = errors.New("the connection was cut")

// everyCall is each call of the client. TestEveryCallIsTried keeps it whole.
func everyCall() []call {
	paying := func(_ *testing.T, s *shop) { s.bought(stripetest.Good, s.small, s.extra) }
	owing := func(t *testing.T, s *shop) { s.owes(t, stripetest.Refused) }
	mended := func(t *testing.T, s *shop) { owing(t, s); s.picks(stripetest.Good) }
	noted := func(t *testing.T, s *shop) {
		paying(t, s)
		s.notes(s.small)
	}
	none := func(*testing.T, *shop) {}
	nothing := func(err error) (any, error) { return nil, err }
	return []call{
		{"Catalogue", none, func(ctx context.Context, s *shop) (any, error) { return s.client.Catalogue(ctx) }, false},
		{"Customer", none, func(ctx context.Context, s *shop) (any, error) {
			return s.client.Customer(ctx, aKey, "org-new", "new@example.com")
		}, true},
		{"Checkout", func(_ *testing.T, s *shop) {
			s.customer = s.Does("POST", "customers", "metadata[organization]", "org-1")["id"].(string)
		}, func(ctx context.Context, s *shop) (any, error) { return s.client.Checkout(ctx, aKey, s.order(s.small)) }, true},
		{"EndCheckout", func(t *testing.T, s *shop) {
			s.customer = s.Does("POST", "customers", "metadata[organization]", "org-1")["id"].(string)
			s.page = s.opens(t, s.small).ID
		}, func(ctx context.Context, s *shop) (any, error) { return s.client.EndCheckout(ctx, s.page) }, true},
		{"ReadCheckout", func(t *testing.T, s *shop) {
			s.customer = s.Does("POST", "customers", "metadata[organization]", "org-1")["id"].(string)
			s.page = s.opens(t, s.small).ID
		}, func(ctx context.Context, s *shop) (any, error) { return s.client.ReadCheckout(ctx, s.page) }, false},
		{"Subscription", paying, func(ctx context.Context, s *shop) (any, error) { return s.client.Subscription(ctx, s.subscription) }, false},
		{"Subscriptions", paying, func(ctx context.Context, s *shop) (any, error) { return s.subscriptions(ctx, "") }, false},
		{"Unnamed", paying, func(ctx context.Context, s *shop) (any, error) { return s.client.Unnamed(ctx, s.customer) }, false},
		{"Preview", paying, func(ctx context.Context, s *shop) (any, error) {
			return s.client.Preview(ctx, s.subscription, []string{s.big, s.extra})
		}, false},
		{"Change", paying, func(ctx context.Context, s *shop) (any, error) {
			return s.client.Change(ctx, aKey, s.subscription, []string{s.big, s.extra}, s.at)
		}, true},
		{"ChangeLater", paying, func(ctx context.Context, s *shop) (any, error) {
			return nothing(s.client.ChangeLater(ctx, aKey, s.subscription, []string{s.small}))
		}, true},
		{"CancelAtEnd", noted, func(ctx context.Context, s *shop) (any, error) {
			return nothing(s.client.CancelAtEnd(ctx, aKey, s.subscription))
		}, true},
		{"KeepAsIs", noted, func(ctx context.Context, s *shop) (any, error) {
			return nothing(s.client.KeepAsIs(ctx, aKey, s.subscription))
		}, true},
		{"DropWaiting", func(t *testing.T, s *shop) { // a bigger plan waits for the bank
			s.bought(stripetest.Good, s.small)
			s.picks(stripetest.Asks)
			if _, err := s.client.Change(t.Context(), "zz-waits", s.subscription, []string{s.big}, s.at); err != nil {
				t.Fatal(err)
			}
		}, func(ctx context.Context, s *shop) (any, error) {
			return nothing(s.client.DropWaiting(ctx, s.subscription, "zz-waits"))
		}, true},
		{"PutBack", func(t *testing.T, s *shop) { // a change that went back
			s.bought(stripetest.Good, s.small)
			if _, err := s.client.Change(t.Context(), "zz-change", s.subscription, []string{s.big}, s.at); err != nil {
				t.Fatal(err)
			}
		}, func(ctx context.Context, s *shop) (any, error) {
			return nothing(s.client.PutBack(ctx, aKey, s.subscription, []string{s.small}))
		}, true},
		{"EndNow", owing, func(ctx context.Context, s *shop) (any, error) {
			return nothing(s.client.EndNow(ctx, aKey, s.subscription))
		}, true},
		{"Pause", paying, func(ctx context.Context, s *shop) (any, error) {
			return nothing(s.client.Pause(ctx, s.subscription, time.Time{}))
		}, true},
		{"GoOn", func(t *testing.T, s *shop) {
			paying(t, s)
			s.isPaused()
		}, func(ctx context.Context, s *shop) (any, error) {
			return nothing(s.client.GoOn(ctx, s.subscription))
		}, true},
		{"PayAgain", mended, func(ctx context.Context, s *shop) (any, error) { return s.client.PayAgain(ctx, aKey, s.invoice) }, true},
		{"StopTries", owing, func(ctx context.Context, s *shop) (any, error) {
			return nothing(s.client.StopTries(ctx, aKey, s.invoice))
		}, true},
		{"CardPage", paying, func(ctx context.Context, s *shop) (any, error) {
			return s.client.CardPage(ctx, s.customer, "https://forms.example/o/1/admin/plan")
		}, false},
		{"GoneBack", func(t *testing.T, s *shop) { // only what tells of money that went back answers anything
			s.bought(stripetest.Disputed, s.small)
		}, func(ctx context.Context, s *shop) (any, error) { return s.client.GoneBack(ctx, time.Time{}) }, false},
		{"PaidSince", paying, func(ctx context.Context, s *shop) (any, error) {
			some, _, err := s.client.PaidSince(ctx, time.Time{}, "")
			return some, err
		}, false},
		{"Invoices", paying, func(ctx context.Context, s *shop) (any, error) { return s.client.Invoices(ctx, s.customer) }, false},
		{"Receipts", paying, func(ctx context.Context, s *shop) (any, error) { return s.client.Receipts(ctx, s.customer) }, false},
		{"SendReceipts", paying, func(ctx context.Context, s *shop) (any, error) {
			return nothing(s.client.SendReceipts(ctx, s.customer, "other@example.com"))
		}, true},
		{"PayBack", func(t *testing.T, s *shop) {
			paying(t, s)
			s.invoice = s.Does("GET", "invoices", "subscription", s.subscription)["data"].([]any)[0].(map[string]any)["id"].(string)
		}, func(ctx context.Context, s *shop) (any, error) {
			return s.client.PayBack(ctx, aKey, s.invoice)
		}, true},
		{"PayBackPart", func(t *testing.T, s *shop) {
			paying(t, s)
			s.invoice = s.Does("GET", "invoices", "subscription", s.subscription)["data"].([]any)[0].(map[string]any)["id"].(string)
		}, func(ctx context.Context, s *shop) (any, error) {
			return s.client.PayBackPart(ctx, aKey, s.invoice, usd(100))
		}, true},
		{"TakeBack", func(t *testing.T, s *shop) {
			paying(t, s)
			s.invoice = s.Does("GET", "invoices", "subscription", s.subscription)["data"].([]any)[0].(map[string]any)["id"].(string)
		}, func(ctx context.Context, s *shop) (any, error) {
			return nothing(s.client.TakeBack(ctx, aKey, s.invoice))
		}, true},
		{"Payer", func(t *testing.T, s *shop) {
			paying(t, s)
			s.invoice = s.Does("GET", "invoices", "subscription", s.subscription)["data"].([]any)[0].(map[string]any)["id"].(string)
		}, func(ctx context.Context, s *shop) (any, error) {
			paid := s.Does("GET", "invoice_payments", "invoice", s.invoice)["data"].([]any)[0].(map[string]any)
			return s.client.Payer(ctx, paid["payment"].(map[string]any)["payment_intent"].(string))
		}, false},
	}
}

// order is what the payment page is for.
func (s *shop) order(prices ...string) pay.Order {
	return pay.Order{Customer: s.customer, Organization: "org-1", Prices: prices, Back: "https://forms.example/paid", Left: "https://forms.example/left"}
}

// opens has the client open a payment page.
func (s *shop) opens(t *testing.T, prices ...string) pay.Page {
	t.Helper()
	page, err := s.client.Checkout(t.Context(), "a page "+s.Now().String(), s.order(prices...))
	if err != nil || page.ID == "" || page.URL == "" {
		t.Fatalf("the payment page is %+v, %v", page, err)
	}
	return page
}

// notes has these prices begin on the 1st, as somebody does it at Stripe.
func (s *shop) notes(prices ...string) {
	k := s.Does("POST", "subscription_schedules", "from_subscription", s.subscription)
	now := k["phases"].([]any)[0].(map[string]any)
	form := []string{"end_behavior", "release", "phases[0][start_date]", fmt.Sprintf("%.0f", now["start_date"]), "phases[0][end_date]", fmt.Sprintf("%.0f", now["end_date"]), "phases[0][proration_behavior]", "none",
		"phases[1][proration_behavior]", "none", "phases[1][duration][interval]", "month", "phases[1][duration][interval_count]", "1"}
	for n, one := range now["items"].([]any) {
		form = append(form, fmt.Sprintf("phases[0][items][%d][price]", n), one.(map[string]any)["price"].(string))
	}
	for n, one := range prices {
		form = append(form, fmt.Sprintf("phases[1][items][%d][price]", n), one)
	}
	s.Does("POST", "subscription_schedules/"+k["id"].(string), form...)
}

// all is every object of a kind, page after page.
func (s *shop) all(where string, form ...string) (out []map[string]any) {
	after := []string{}
	for {
		page := s.Does("GET", where, slices.Concat(form, []string{"limit", "100"}, after)...)
		for _, one := range page["data"].([]any) {
			out = append(out, one.(map[string]any))
		}
		if page["has_more"] != true {
			return out
		}
		after = []string{"starting_after", out[len(out)-1]["id"].(string)}
	}
}

// has is everything at Stripe that somebody could have twice, or half: customers,
// subscriptions with what is noted for them, invoices with what was taken, and what was given back.
func (s *shop) has() string {
	var out []string
	note := func(f string, a ...any) { out = append(out, fmt.Sprintf(f, a...)) }
	note("%d customers", len(s.all("customers")))
	for _, sub := range s.all("subscriptions", "status", "all") {
		var prices []string
		for _, one := range sub["items"].(map[string]any)["data"].([]any) {
			prices = append(prices, one.(map[string]any)["price"].(map[string]any)["id"].(string))
		}
		note("a subscription %v of %v, ends %v", sub["status"], sorted(prices...), sub["cancel_at"])
		if sub["pause_collection"] != nil {
			note("which is paused")
		}
		if id, ok := sub["schedule"].(string); ok {
			phases, _ := json.Marshal(s.Does("GET", "subscription_schedules/"+id)["phases"])
			note("noted is %s", phases)
		}
	}
	for _, one := range s.all("invoices") {
		note("an invoice %v of %v, taken %v, tried by Stripe %v", one["status"], one["total"], one["amount_paid"], one["auto_advance"])
	}
	for _, one := range s.all("refunds") {
		note("%v given back", one["amount"])
	}
	return strings.Join(out, "\n")
}

func (s *shop) openPages() int {
	return len(s.all("checkout/sessions", "status", "open"))
}

func TestEveryCallIsTried(t *testing.T) { // PAY-AC10
	t.Parallel()
	var listed []string
	for _, one := range everyCall() {
		listed = append(listed, one.name)
	}
	slices.Sort(listed)
	var there []string
	of := reflect.TypeFor[*stripepay.Client]()
	for n := range of.NumMethod() {
		if name := of.Method(n).Name; name != "News" { // it asks nobody
			there = append(there, name)
		}
	}
	if !slices.Equal(listed, there) {
		t.Errorf("the client has %q, and tried are %q", there, listed)
	}
}
