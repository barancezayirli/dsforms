// Package stripetest is a Stripe that runs in a test, on this computer. It answers over HTTP
// what the real one answered to the same requests, which is recorded in testdata and held to
// it by the tests here, also where that is unexpected: a payment that was paid back leaves the
// subscription active, one that ended leaves its invoice open, and a sum too small to take waits
// on the customer's balance.
//
// What was not tried with the real one fails the test that asks for it, so that nothing is built
// on a guess. Try it there first (planning/research/phase-3-stripe.md), then add it.
package stripetest

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/astcheck"
)

// Key and Secret are what a Stripe of the tests is asked with, and what it signs its news with.
const (
	Key    = "sk_" + "test_made_up_0123456789abcdef"
	Secret = "whsec_" + "made_up_0123456789abcdef"
)

// Card is how somebody pays. The four digits are those of the cards that Stripe gives for tests.
type Card string

const (
	Good     Card = "4242" // is always charged
	Refused  Card = "0341" // can be kept, and is refused at each payment
	Asks     Card = "3184" // the bank wants a confirmation of each payment
	Disputed Card = "0259" // is charged, and then disputed
	ByLink   Card = "link" // no card: it has neither a brand nor last four digits
	Slow     Card = "7726" // is charged, and what is paid back is on its way for days

	// These were good when they were kept, and are refused at each payment since.
	Poor     Card = "9995"      // has too little money
	Expired  Card = "0069"      // has run out
	Broken   Card = "0119"      // fails on its way
	WrongCVC Card = "0127"      // has another code
	Strange  Card = "0000"      // for a reason that Stripe has no word for yet: made up, not recorded
	PoorLink Card = "link-poor" // no card, as ByLink. That it is refused with the same words is made up
)

// refusals are the cards that the bank says no to, each with Stripe's codes for it.
var refusals = map[Card]struct{ code, decline, message string }{
	Refused:  {"card_declined", "generic_decline", "Your card was declined."},
	Poor:     {"card_declined", "insufficient_funds", "Your card has insufficient funds."},
	Expired:  {"expired_card", "expired_card", "Your card has expired."},
	Broken:   {"processing_error", "processing_error", "The card couldn't be processed."},
	WrongCVC: {"incorrect_cvc", "incorrect_cvc", "Your card's security code is incorrect."},
	PoorLink: {"card_declined", "insufficient_funds", "Your payment was declined."},
	Strange:  {"made_up_reason", "made_up_reason", "Your card was refused for a reason of its own."},
}

// ErrRefused is a payment that the bank refused.
var ErrRefused = errors.New("the card was refused")

// Trouble is what goes wrong with a request.
type Trouble int

const (
	Away    Trouble = iota // no answer at all, and nothing is done
	Never                  // no answer until whoever asked gives up, and nothing is done
	Lost                   // it is done, and the answer is lost
	Fails                  // 500, nothing is done, and the same key gets the same 500 for a day
	Busy                   // 429, and nothing is done
	Garbled                // it is done, and half of the answer comes
	Refuses                // 400, as for a request that is wrong, however often it comes, and nothing is done
	Forbids                // 403, as for a key that may not ask this, and nothing is done
	Names                  // Refuses, and the answer names the field that is wrong, as it doesn't of what isn't sold
)

// Asked is one request that came.
type Asked struct {
	Method, Path, Key string
	Form              url.Values
	Status            int       // 0 where no answer went out
	At                time.Time // by the clock of whoever asks, which goes on by itself
}

// News is one thing that Stripe tells. It is sent by the test: once, twice, late or never.
type News struct {
	ID, Kind string
	Body     []byte
}

// Stripe is one account in test mode.
type Stripe struct {
	URL string // where it answers

	t    testing.TB
	over chan struct{} // the test has ended

	mu       sync.Mutex
	now      time.Time
	made     int
	objects  map[string]obj
	order    []string      // the ids, in the order they were made
	kinds    map[any][]obj // the same by what they are, since most is asked for one kind
	news     []News
	asked    []Asked
	kept     map[string]kept // answers by their key
	underWay map[string]bool // keys whose request is being worked on
	troubles []*trouble
	smallest int64  // the smallest sum it takes. Less waits on the balance
	later    string // when a question may come again, as a 429 says it, "" for no word of it
}

type kept struct {
	of     string // the request
	status int
	body   []byte
	at     time.Time
}

type trouble struct {
	match string
	how   Trouble
	once  bool
	holds func()      // instead of how
	field string      // that the request has to have, "" for any
	late  chan func() // instead of how: gets what does the request
	met   bool
	over  bool
}

// New is a Stripe with nothing in it. Its clock stands still, on a day in the middle of a month.
func New(t testing.TB) *Stripe {
	t.Helper()
	s := &Stripe{t: t, over: make(chan struct{}), now: time.Date(2027, 1, 20, 12, 0, 0, 0, time.UTC),
		smallest: 50, objects: map[string]obj{}, kinds: map[any][]obj{}, kept: map[string]kept{}, underWay: map[string]bool{}}
	t.Cleanup(func() {
		close(s.over)
		for _, one := range s.troubles {
			if !one.met {
				t.Errorf("stripetest: nothing asked %q, which was to go wrong", one.match)
			}
		}
	})
	return s
}

// Copied is the same account once more, for another test: from now on neither knows of the other. What
// went wrong with requests of the first one isn't in it.
func (s *Stripe) Copied(t testing.TB) *Stripe {
	t.Helper()
	c := New(t)
	s.mu.Lock()
	defer s.mu.Unlock()
	// An object is in more than one place, and is one object in the copy too.
	done := map[uintptr]obj{}
	var same func(any) any
	object := func(o obj) obj {
		if o == nil {
			return nil
		}
		at := reflect.ValueOf(o).Pointer()
		if done[at] == nil {
			done[at] = make(obj, len(o))
			for name, value := range o {
				done[at][name] = same(value)
			}
		}
		return done[at]
	}
	same = func(value any) any {
		switch v := value.(type) {
		case obj:
			return object(v)
		case []obj:
			all := make([]obj, len(v))
			for n, one := range v {
				all[n] = object(one)
			}
			return all
		case []any:
			all := make([]any, len(v))
			for n, one := range v {
				all[n] = same(one)
			}
			return all
		case []string:
			return slices.Clone(v)
		case time.Time, func(time.Time) time.Duration: // which holds nothing
			return v
		}
		switch reflect.ValueOf(value).Kind() {
		case reflect.Map, reflect.Slice, reflect.Pointer, reflect.Func, reflect.Chan, reflect.Struct:
			t.Fatalf("stripetest: a copy would share this %T with the first one: %v", value, value)
		}
		return value
	}
	c.URL, c.now, c.made, c.smallest = s.URL, s.now, s.made, s.smallest
	c.order, c.news, c.asked, c.kept = slices.Clone(s.order), slices.Clone(s.news), slices.Clone(s.asked), maps.Clone(s.kept)
	for id, o := range s.objects {
		c.objects[id] = object(o)
	}
	for kind, all := range s.kinds {
		c.kinds[kind] = same(all).([]obj)
	}
	return c
}

// Serve has it answer at URL too, for a program or a browser, with the pages of browser.go.
// Transport is the way without a network, which also works while a test holds the clock
// (testing/synctest).
func (s *Stripe) Serve() *Stripe {
	var all http.Handler
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { all.ServeHTTP(w, r) }))
	all = s.At("http://" + server.Listener.Addr().String())
	server.Start()
	s.t.Cleanup(server.Close)
	return s
}

type direct struct{ s *Stripe }

func (d direct) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Body != nil {
		defer r.Body.Close()
	}
	return d.s.answer(r)
}

// Transport answers every request by itself, whatever address it is for.
func (s *Stripe) Transport() http.RoundTripper { return direct{s} }

// Now is its time.
func (s *Stripe) Now() time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.now
}

// Advance moves its time forward, and does on the way what falls due: months are charged,
// what was noted begins, pages run out.
func (s *Stripe) Advance(to time.Time) {
	s.t.Helper()
	to = to.UTC() // Stripe counts its months there, wherever a test runs
	s.mu.Lock()
	defer s.mu.Unlock()
	if to.Before(s.now) {
		s.t.Fatalf("stripetest: it is %v, and %v is before", s.now, to)
	}
	for {
		at, do := s.nextDue()
		if do == nil || at.After(to) {
			break
		}
		if at.After(s.now) {
			s.now = at
		}
		do()
	}
	s.now = to
}

// Sells makes a product with a price for each month, tax included, as somebody does in Stripe. It
// has the tax code Taxed, but one that costs nothing has none, which nobody ever pays for.
func (s *Stripe) Sells(name string, cents int, settings map[string]string) (product, price string) {
	s.t.Helper()
	form := []string{"name", name}
	if cents > 0 {
		form = append(form, "tax_code", Taxed)
	}
	for k, v := range settings {
		form = append(form, "metadata["+k+"]", v)
	}
	product, _ = s.Does("POST", "products", form...)["id"].(string)
	price, _ = s.Does("POST", "prices", "product", product, "currency", "usd", "unit_amount", fmt.Sprint(cents), "recurring[interval]", "month", "tax_behavior", "inclusive")["id"].(string)
	return product, price
}

// NeverTaxed has a product be one that was made without a tax code. That it is taken off one that
// had it was not tried with the real Stripe, so no request does that here.
func (s *Stripe) NeverTaxed(product string) {
	s.t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	o, no := s.one("product", product, "product")
	if no != nil {
		s.t.Fatalf("stripetest: there is no %q", product)
	}
	if s.wasSold(o) {
		s.t.Errorf("stripetest: %q was sold, and Stripe sells nothing that never had a tax code", product)
	}
	o["tax_code"] = nil
}

// Takes sets the smallest sum it takes. That is no property of a price: it depends on the
// currency of the bank account that is paid out to.
func (s *Stripe) Takes(cents int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.smallest = cents
}

// Bought is an organization that has paid for the days left on a payment page, as our own opens it.
func (s *Stripe) Bought(organization string, with Card, prices ...string) (customer, subscription string) {
	s.t.Helper()
	customer, _ = s.Does("POST", "customers", "email", "owner@example.com", "metadata[organization]", organization)["id"].(string)
	const more = "subscription_data"
	form := []string{"mode", "subscription", "customer", customer, "managed_payments[enabled]", "true",
		more + "[billing_cycle_anchor_config][day_of_month]", "1", more + "[billing_cycle_anchor_config][hour]", "10", more + "[billing_cycle_anchor_config][minute]", "0", more + "[billing_cycle_anchor_config][second]", "0", more + "[proration_behavior]", "create_prorations",
		more + "[metadata][organization]", organization, "metadata[organization]", organization, "success_url", "https://forms.example/ok"}
	for n, price := range prices {
		form = append(form, fmt.Sprintf("line_items[%d][price]", n), price, fmt.Sprintf("line_items[%d][quantity]", n), "1")
	}
	page := s.Does("POST", "checkout/sessions", form...)
	at, _ := page["url"].(string)
	if err := s.Pays(at, with); err != nil {
		s.t.Fatalf("stripetest: %v, for %v", err, page)
	}
	id, _ := page["id"].(string)
	subscription, _ = s.Does("GET", "checkout/sessions/"+id)["subscription"].(string)
	return customer, subscription
}

// Does is one request of somebody who works in Stripe itself, or of a customer at Link: a
// product is changed, a payment paid back, a subscription ended. No trouble meets it, and
// it isn't among what was Asked. It gives the answer, which has "error" where it was refused: a test
// that doesn't look at that fails.
func (s *Stripe) Does(method, where string, form ...string) map[string]any {
	s.t.Helper()
	if len(form)%2 != 0 {
		s.t.Fatalf("stripetest: a name without its value: %q", form)
	}
	all := url.Values{}
	for n := 0; n < len(form); n += 2 {
		all.Add(form[n], form[n+1])
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	_, body, _ := s.does(method, "/v1/"+where, all)
	var out map[string]any
	if err := json.Unmarshal(body, &out); err != nil {
		s.t.Fatal(err)
	}
	if refused, is := out["error"].(obj); is {
		astcheck.Seen(s.t, 0, method+" "+where, "is refused: "+text(refused["message"]))
	}
	return out
}

// Forgets has these be no more, as if they had never been here. The real Stripe does that to
// nothing that was paid: it is what somebody sees who asks with the key of another account.
func (s *Stripe) Forgets(ids ...string) {
	s.t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, id := range ids {
		o := s.objects[id]
		if o == nil {
			s.t.Fatalf("stripetest: there is no %q to forget", id)
		}
		s.drop(o)
	}
}

func (s *Stripe) drop(o obj) {
	id := text(o["id"])
	delete(s.objects, id)
	s.order = slices.DeleteFunc(s.order, func(one string) bool { return one == id })
	s.kinds[o["object"]] = slices.DeleteFunc(s.kinds[o["object"]], func(one obj) bool { return one["id"] == id })
}

// Deletes is somebody who works in Stripe and deletes a customer: what they paid for ends, and
// their lists are empty from then on.
func (s *Stripe) Deletes(customer string) {
	s.t.Helper()
	all, _ := s.Does("GET", "subscriptions", "customer", customer, "limit", "100")["data"].([]any)
	for _, one := range all {
		s.Does("DELETE", "subscriptions/"+text(one.(obj)["id"]))
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	c, no := s.one("customer", customer, "customer")
	if no != nil {
		s.t.Fatalf("stripetest: there is no %q to delete", customer)
	}
	c["deleted"] = true
}

// Meets has one request go wrong: the next that matches, such as "POST /v1/refunds" or
// "GET /v1/invoices/*". A test fails where none came.
func (s *Stripe) Meets(match string, how Trouble) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.troubles = append(s.troubles, &trouble{match: match, how: how, once: true})
}

// Breaks has every request that matches go wrong until mended is called. "* *" is all.
func (s *Stripe) Breaks(match string, how Trouble) (mended func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	one := &trouble{match: match, how: how}
	s.troubles = append(s.troubles, one)
	return func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		one.over = true
	}
}

// Holds does the next request that matches and keeps its answer back until letGo is called.
// done is closed once it is done.
func (s *Stripe) Holds(match string) (done <-chan struct{}, letGo func()) {
	is, free := make(chan struct{}), make(chan struct{})
	s.mu.Lock()
	defer s.mu.Unlock()
	s.troubles = append(s.troubles, &trouble{match: match, once: true, holds: func() {
		close(is)
		select {
		case <-free:
		case <-s.over:
		}
	}})
	return is, sync.OnceFunc(func() { close(free) })
}

// Late is still working on the next request that matches and has this field when whoever asked gives up.
// lands has it done then, as Stripe does with a request that takes long. Until then its key is in use.
func (s *Stripe) Late(match, field string) (lands func()) {
	s.t.Helper()
	late := make(chan func(), 1)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.troubles = append(s.troubles, &trouble{match: match, field: field, once: true, late: late})
	return func() {
		s.t.Helper()
		select {
		case does := <-late:
			does()
		default:
			s.t.Fatalf("stripetest: %q with %q isn't being worked on", match, field)
		}
	}
}

// SaysWhen has each 429 from now on say when to ask again, in the header "Retry-After": "7" is seven
// seconds. "" has it say nothing, as at first.
func (s *Stripe) SaysWhen(after string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.later = after
}

// Asked is every request that came so far.
func (s *Stripe) Asked() []Asked {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.asked)
}

// News is everything it had to tell so far, in the order it happened.
func (s *Stripe) News() []News {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.news)
}

// Proof is the header "Stripe-Signature" of news that is sent at a moment.
func Proof(body []byte, secret string, at time.Time) string {
	sum := hmac.New(sha256.New, []byte(secret))
	fmt.Fprintf(sum, "%d.%s", at.Unix(), body)
	return fmt.Sprintf("t=%d,v1=%s", at.Unix(), hex.EncodeToString(sum.Sum(nil)))
}

// meets is the trouble of a request, if there is any.
func (s *Stripe) meets(what string, form url.Values) *trouble {
	for _, one := range s.troubles {
		method, where, _ := strings.Cut(one.match, " ")
		gotMethod, got, _ := strings.Cut(what, " ")
		if one.over || method != "*" && method != gotMethod || one.field != "" && !form.Has(one.field) {
			continue
		}
		if ok, err := path.Match(where, got); where != "*" && (err != nil || !ok) {
			continue
		}
		one.met, one.over = true, one.once
		return one
	}
	return nil
}

var errCut = errors.New("the connection was cut")

// answer is what a request gets, and an error where it gets nothing.
func (s *Stripe) answer(r *http.Request) (*http.Response, error) {
	form := r.URL.Query()
	if r.Body != nil {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			return nil, err
		}
		if form, err = url.ParseQuery(string(body)); err != nil {
			return nil, err
		}
		for name, all := range r.URL.Query() {
			form[name] = append(form[name], all...)
		}
	}
	key := r.Header.Get("Idempotency-Key")
	if r.Method != http.MethodPost {
		key = ""
	}
	s.mu.Lock()
	one := s.meets(r.Method+" "+r.URL.Path, form)
	mine := len(s.asked)
	s.asked = append(s.asked, Asked{Method: r.Method, Path: r.URL.Path, Key: key, Form: form, At: time.Now()})
	how := Trouble(-1)
	if one != nil && one.holds == nil && one.late == nil {
		how = one.how
	}
	respond := func(status int, body []byte, again bool) *http.Response {
		s.asked[mine].Status = status
		h := http.Header{"Content-Type": {"application/json"}, "Request-Id": {fmt.Sprint("req_", mine)}}
		if again {
			h.Set("Idempotent-Replayed", "true")
		}
		if status == http.StatusTooManyRequests && s.later != "" {
			h.Set("Retry-After", s.later)
		}
		return &http.Response{StatusCode: status, Status: fmt.Sprint(status, " ", http.StatusText(status)), Proto: "HTTP/1.1", ProtoMajor: 1, ProtoMinor: 1,
			Header: h, Body: io.NopCloser(strings.NewReader(string(body))), ContentLength: int64(len(body)), Request: r}
	}
	defer s.mu.Unlock()

	switch how {
	case Away:
		return nil, errCut
	case Never:
		s.mu.Unlock()
		defer s.mu.Lock()
		select {
		case <-r.Context().Done():
			return nil, context.Cause(r.Context())
		case <-s.over:
			return nil, errCut
		}
	case Refuses:
		return respond(bad("This can't be done as it was asked.").json(false)), nil
	case Names:
		no := bad("This can't be done as it was asked.")
		no.param = "phases[1][items][0][price]"
		return respond(no.json(false)), nil
	case Busy:
		return respond(refuse(429, "invalid_request_error", "rate_limit", "Too many requests hit the API too quickly.").json(false)), nil
	case Forbids:
		return respond(refuse(403, "invalid_request_error", "", "The provided key does not have the required permissions for this endpoint.").json(false)), nil
	}
	if got := r.Header.Get("Authorization"); got != "Bearer "+Key {
		return respond(wrongKey(strings.TrimPrefix(got, "Bearer ")).json(false)), nil
	}
	if v := r.Header.Get("Stripe-Version"); !strings.HasSuffix(v, ".endive") {
		s.t.Errorf("stripetest: asked with version %q, and the answers were recorded with another", v)
	}
	of := r.Method + " " + r.URL.Path + "?" + form.Encode()
	if key != "" {
		if s.underWay[key] {
			return respond(refuse(409, "invalid_request_error", "idempotency_key_in_use", "There is currently another in-progress request using this Idempotent Key.").json(false)), nil
		}
		if was, ok := s.kept[key]; ok && s.now.Sub(was.at) < 24*time.Hour {
			if was.of != of {
				return respond(refuse(400, "idempotency_error", "", "Keys for idempotent requests can only be used with the same parameters they were first used with.").json(false)), nil
			}
			return respond(was.status, was.body, true), nil
		}
		s.underWay[key] = true
		if one == nil || one.late == nil {
			defer delete(s.underWay, key)
		}
	}
	if one != nil && one.late != nil {
		one.late <- func() {
			s.mu.Lock()
			defer s.mu.Unlock()
			delete(s.underWay, key)
			if status, body, keeps := s.does(r.Method, r.URL.Path, form); keeps {
				s.kept[key] = kept{of, status, body, s.now}
			}
		}
		s.mu.Unlock()
		defer s.mu.Lock()
		select {
		case <-r.Context().Done():
			return nil, context.Cause(r.Context())
		case <-s.over:
			return nil, errCut
		}
	}
	var status int
	var body []byte
	keeps := true
	if how == Fails {
		status, body, _ = refuse(500, "api_error", "", "An unknown error occurred.").json(false)
	} else {
		status, body, keeps = s.does(r.Method, r.URL.Path, form)
	}
	if key != "" && keeps {
		s.kept[key] = kept{of, status, body, s.now}
	}
	if one != nil && one.holds != nil {
		s.mu.Unlock()
		one.holds()
		s.mu.Lock()
	}
	switch how {
	case Lost:
		return nil, errCut
	case Garbled:
		return respond(status, body[:len(body)/2], false), nil
	}
	return respond(status, body, false), nil
}

func wrongKey(got string) *refusal {
	shown := got
	if n := len(got); n > 12 {
		shown = got[:8] + strings.Repeat("*", n-12) + got[n-4:] // not tried: taken as the worst it could show
	}
	return refuse(401, "invalid_request_error", "", "Invalid API Key provided: "+shown)
}
