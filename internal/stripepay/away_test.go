package stripepay_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/stripepay"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// Stripe is away, slow, or answers what can't be read (PAY-AC10, design E5 and E7). The tests
// that wait do it in a time of their own (testing/synctest), so ten seconds take none.

const most = 10 * time.Second

// well is a call as it goes when nothing is wrong.
type well struct {
	requests []*http.Request
	got      any
	has      string
}

// changing are the numbers of the requests that change something.
func (w well) changing() (out []int) {
	for n, r := range w.requests {
		if r.Method != http.MethodGet {
			out = append(out, n+1)
		}
	}
	return out
}

func goesWell(t *testing.T, one call) (w well) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		s := opened(t)
		one.begin(t, s)
		s.between.from(nil)
		got, err := one.do(t.Context(), s)
		if err != nil {
			t.Fatalf("with nothing wrong it is %v", err)
		}
		w = well{s.between.requests(), got, s.has()}
	})
	if len(w.requests) == 0 {
		t.Fatal("it asked nothing")
	}
	return w
}

// tidies says that a request only lets go of a schedule that notes nothing any more. Where that fails nothing has: the
// schedule goes by itself at the turn, and stops nothing until then (tried on 2026-12-28).
func tidies(one call, r *http.Request) bool {
	return one.name == "KeepAsIs" && strings.HasSuffix(r.URL.Path, "/release")
}

// isKept fails unless it was done to take back what was noted, whatever became of its schedule.
func (s *shop) isKept(t *testing.T, when string, err error) {
	t.Helper()
	s.between.from(nil)
	if is := s.stands(t); err != nil || is.Next != nil || !is.EndsAt.IsZero() {
		t.Errorf("%s: it ends with %v, noted is %v, and the end is %v, want no error and nothing noted", when, err, is.Next, is.EndsAt)
	}
}

// waits is a body that never ends.
type waits struct {
	ctx  context.Context
	text io.Reader
}

func (w waits) Read(p []byte) (int, error) {
	if n, _ := w.text.Read(p); n > 0 {
		return n, nil
	}
	<-w.ctx.Done()
	return 0, w.ctx.Err()
}
func (waits) Close() error { return nil }

// trouble is one way in which Stripe doesn't answer.
type trouble struct {
	name string
	// maybe: what was asked for may be known to be done all the same
	maybe bool
	do    func(r *http.Request, on http.RoundTripper) (*http.Response, error)
}

func says(status int, kind, body string, more ...string) func(*http.Request, http.RoundTripper) (*http.Response, error) {
	return func(*http.Request, http.RoundTripper) (*http.Response, error) {
		return answers(status, kind, body, more...), nil
	}
}

func refusal(kind, code string) string {
	return `{"error":{"type":"` + kind + `","code":"` + code + `","message":"No."}}`
}

const page = "<!doctype html><title>Sorry</title><p>We are working on it"

var troubles = []trouble{
	{"it can't be reached", false, func(*http.Request, http.RoundTripper) (*http.Response, error) { return nil, errCut }},
	{"it never answers", false, func(r *http.Request, _ http.RoundTripper) (*http.Response, error) {
		<-r.Context().Done()
		return nil, r.Context().Err()
	}},
	{"its answer never ends", false, func(r *http.Request, _ http.RoundTripper) (*http.Response, error) {
		a := answers(200, "application/json", "")
		a.Body, a.ContentLength = waits{r.Context(), strings.NewReader(`{"id":"`)}, -1
		return a, nil
	}},
	{"every answer takes four seconds", true, func(r *http.Request, on http.RoundTripper) (*http.Response, error) {
		select {
		case <-time.After(4 * time.Second):
			return on.RoundTrip(r)
		case <-r.Context().Done():
			return nil, r.Context().Err()
		}
	}},
	{"500", false, says(500, "application/json", refusal("api_error", ""))},
	{"503 with a page", false, says(503, "text/html", page)},
	{"too many requests", false, says(429, "application/json", refusal("invalid_request_error", "rate_limit"))},
	{"the key is wrong", false, says(401, "application/json", refusal("invalid_request_error", ""))},
	{"the key may not do it", false, says(403, "application/json", refusal("invalid_request_error", "secret_key_required"))},
	{"the key of the request is in use, for ever", false, says(409, "application/json", refusal("invalid_request_error", "idempotency_key_in_use"))},
	{"a page that isn't there", false, says(404, "text/html", page)},
	{"a page", false, says(200, "text/html", page)},
	{"nothing", false, says(200, "application/json", "")},
	{"half of an object", false, says(200, "application/json", `{"id":"sub_1","object":"subscription","status":"act`)},
	{"sent on to somebody else", false, says(302, "text/html", "", "Location", "https://elsewhere.invalid/v1/subscriptions")},
	{"an empty object", true, says(200, "application/json", "{}")},
	{"null", true, says(200, "application/json", "null")},
	{"a list with nothing in it, and no word of what it is", true, says(200, "application/json", "[]")},
}

// TestEachCallEndsInTenSecondsAndSaysThatStripeIsAway: whichever of its requests it is that
// gets no answer.
func TestEachCallEndsInTenSecondsAndSaysThatStripeIsAway(t *testing.T) { // PAY-AC10, PAY-R16, design E7
	t.Parallel()
	for _, one := range everyCall() {
		t.Run(one.name, func(t *testing.T) {
			t.Parallel()
			healthy := goesWell(t, one)
			for _, bad := range troubles {
				for first := range healthy.requests {
					synctest.Test(t, func(t *testing.T) {
						s := opened(t)
						one.begin(t, s)
						s.between.from(func(n int, r *http.Request) (*http.Response, error, bool) {
							if n <= first {
								return nil, nil, false
							}
							if r.URL.Scheme+"://"+r.URL.Host != given {
								t.Errorf("%s, from request %d on: it asks %s", bad.name, first+1, r.URL)
							}
							a, err := bad.do(r, s.between.to)
							return a, err, true
						})
						began := time.Now()
						got, err := one.do(t.Context(), s)
						if took := time.Since(began); took > most {
							t.Errorf("%s, from request %d on: it takes %v, want 10 seconds at most", bad.name, first+1, took)
						}
						switch {
						case tidies(one, healthy.requests[first]):
							s.isKept(t, bad.name, err)
						case err == nil && bad.maybe:
							if !reflect.DeepEqual(got, healthy.got) {
								t.Errorf("%s, from request %d on: it says %+v, want %+v or that Stripe is away", bad.name, first+1, got, healthy.got)
							}
						case !errors.Is(err, pay.ErrAway) || errors.Is(err, pay.ErrMissing):
							t.Errorf("%s, from request %d on: it ends with %v, want that Stripe is away", bad.name, first+1, err)
						case got != nil && !reflect.ValueOf(got).IsZero():
							t.Errorf("%s, from request %d on: it says %+v beside %v, want nothing", bad.name, first+1, got, err)
						}
					})
				}
			}
		})
	}
}

// TestWhoeverGivesUpIsNotKeptWaiting: the 10 seconds are the most, and not a must.
func TestWhoeverGivesUpIsNotKeptWaiting(t *testing.T) { // PAY-AC10
	t.Parallel()
	for _, one := range everyCall() {
		t.Run(one.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				s := opened(t)
				one.begin(t, s)
				s.between.from(func(_ int, r *http.Request) (*http.Response, error, bool) {
					<-r.Context().Done()
					return nil, r.Context().Err(), true
				})
				ctx, cancel := context.WithTimeout(t.Context(), time.Second)
				defer cancel()
				began := time.Now()
				if _, err := one.do(ctx, s); err == nil || time.Since(began) > time.Second {
					t.Errorf("it ends after %v with %v, want an error after a second", time.Since(began), err)
				}
			})
		})
	}
}

// TestWhatWasDoneIsNotDoneTwice: an answer is lost, or the first try has failed and Stripe
// keeps that for the key, and the same is asked for once more: at once, after an hour, and a day
// later, when Stripe has forgotten the key. Only a change that wasn't made is too old by then.
func TestWhatWasDoneIsNotDoneTwice(t *testing.T) { // PAY-AC10, design E5
	t.Parallel()
	for _, one := range everyCall() {
		if !one.changes {
			continue
		}
		t.Run(one.name, func(t *testing.T) {
			t.Parallel()
			healthy := goesWell(t, one)
			if len(healthy.changing()) == 0 {
				t.Fatal("it changes nothing at Stripe")
			}
			for _, how := range []struct {
				name string
				is   stripetest.Trouble
			}{{"the answer is lost", stripetest.Lost}, {"Stripe fails, and keeps that for the key", stripetest.Fails}} {
				for _, at := range healthy.changing() {
					for _, later := range []time.Duration{0, time.Hour, 25 * time.Hour} {
						synctest.Test(t, func(t *testing.T) {
							what := fmt.Sprintf("%s at request %d, once more after %v", how.name, at, later)
							s := opened(t)
							one.begin(t, s)
							s.between.from(func(n int, r *http.Request) (*http.Response, error, bool) {
								if n == at {
									s.Meets("* *", how.is)
								}
								return nil, nil, false
							})
							if _, err := one.do(t.Context(), s); err != nil && !errors.Is(err, pay.ErrAway) {
								t.Errorf("%s: the first try ends with %v, want that Stripe is away", what, err)
							}
							s.Advance(s.Now().Add(later))
							if one.name == "Change" && how.is == stripetest.Fails && later > time.Hour {
								before := s.has()
								if _, err := one.do(t.Context(), s); !errors.Is(err, pay.ErrChanged) {
									t.Errorf("%s: it ends with %v, want that things have changed", what, err)
								}
								if got := s.has(); got != before || got == healthy.has {
									t.Errorf("%s: Stripe has\n%s\nwant what it had:\n%s", what, got, before)
								}
								return
							}
							if _, err := one.do(t.Context(), s); err != nil {
								t.Errorf("%s: it ends with %v", what, err)
							}
							if got := s.has(); got != healthy.has {
								t.Errorf("%s: Stripe has\n%s\nwant what one try leaves:\n%s", what, got, healthy.has)
							}
							if got := s.openPages(); got > 1 {
								t.Errorf("%s: %d payment pages are open", what, got)
							}
						})
					}
				}
			}
		})
	}
}

// TestTwoAtOnceGetTheSame: the second asks while Stripe still works on the first.
func TestTwoAtOnceGetTheSame(t *testing.T) { // PAY-AC10, design E5
	t.Parallel()
	for _, one := range everyCall() {
		if !one.changes {
			continue
		}
		t.Run(one.name, func(t *testing.T) {
			t.Parallel()
			healthy := goesWell(t, one)
			at := healthy.changing()
			if len(at) == 0 {
				t.Fatal("it changes nothing at Stripe")
			}
			synctest.Test(t, func(t *testing.T) {
				s := opened(t)
				one.begin(t, s)
				done, letGo := s.Holds(healthy.requests[at[0]-1].Method + " *")
				var both [2]any
				var all sync.WaitGroup
				ask := func(n int) {
					all.Go(func() {
						got, err := one.do(t.Context(), s)
						if err != nil {
							t.Errorf("number %d of two ends with %v", n+1, err)
						}
						both[n] = got
					})
				}
				ask(0)
				<-done
				ask(1)
				time.Sleep(2 * time.Second)
				letGo()
				all.Wait()
				if !reflect.DeepEqual(both[0], both[1]) {
					t.Errorf("one gets %+v and the other %+v", both[0], both[1])
				}
				if got := s.has(); got != healthy.has {
					t.Errorf("Stripe has\n%s\nwant what one leaves:\n%s", got, healthy.has)
				}
				if got := s.openPages(); got > 1 {
					t.Errorf("%d payment pages are open", got)
				}
			})
		})
	}
}

// TestALongListIsWholeOrAnError: Stripe answers a hundred at most.
func TestALongListIsWholeOrAnError(t *testing.T) { // PAY-R16
	t.Parallel()
	const many = 230
	made := func(where string, form ...string) func(s *shop) {
		return func(s *shop) {
			for range many {
				s.Does("POST", where, form...)
			}
		}
	}
	for _, one := range []struct {
		name  string
		begin func(s *shop)
		do    func(ctx context.Context, s *shop) (count int, err error)
		want  int
	}{
		{"products", made("products", "name", "One more (made up)", "metadata[formward]", "plan"), func(ctx context.Context, s *shop) (int, error) {
			got, err := s.client.Catalogue(ctx)
			return len(got), err
		}, many + 3},
		{"prices", func(s *shop) {
			product := s.Does("GET", "prices/"+s.small)["product"].(string)
			made("prices", "product", product, "currency", "usd", "unit_amount", "700", "recurring[interval]", "year")(s)
		}, func(ctx context.Context, s *shop) (n int, err error) {
			got, err := s.client.Catalogue(ctx)
			for _, one := range got {
				n += len(one.Prices)
			}
			return n, err
		}, many + 3},
		{"subscriptions", func(s *shop) {
			for n := range many {
				_, sub := s.Bought(fmt.Sprint("org-", n), stripetest.Good, s.small)
				if n%2 == 0 {
					s.Does("DELETE", "subscriptions/"+sub)
				}
			}
		}, func(ctx context.Context, s *shop) (int, error) {
			got, err := s.subscriptions(ctx, "")
			return len(got), err
		}, many},
		{"invoices", func(s *shop) {
			s.bought(stripetest.Good, s.small)
			s.Advance(s.Now().AddDate(0, many-1, 0))
		}, func(ctx context.Context, s *shop) (int, error) {
			got, err := s.client.Invoices(ctx, s.customer)
			return len(got), err
		}, many},
	} {
		t.Run(one.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				s := opened(t)
				one.begin(s)
				s.between.from(nil)
				got, err := one.do(t.Context(), s)
				if err != nil || got != one.want {
					t.Fatalf("there are %d, %v, want %d", got, err, one.want)
				}
				all := len(s.between.requests())
				for bad := 2; bad <= all; bad++ {
					s.between.from(func(n int, _ *http.Request) (*http.Response, error, bool) {
						if n < bad {
							return nil, nil, false
						}
						return answers(500, "application/json", refusal("api_error", "")), nil, true
					})
					if got, err := one.do(t.Context(), s); !errors.Is(err, pay.ErrAway) || got != 0 {
						t.Errorf("without answer %d of %d it says %d and %v, want none and that Stripe is away", bad, all, got, err)
					}
				}
			})
		})
	}
}

// TestItAsksOnlyTheAddressItIsGiven, over the network, and there is no other by itself.
func TestItAsksOnlyTheAddressItIsGiven(t *testing.T) { // PAY-R15, design §5
	t.Parallel()
	for _, one := range everyCall() {
		t.Run(one.name, func(t *testing.T) {
			t.Parallel()
			s := opened(t)
			s.Serve()
			s.client = asking(t, stripepay.Options{Key: stripetest.Key, Secret: stripetest.Secret, URL: s.URL, Now: s.Now})
			one.begin(t, s)
			before := len(s.Asked())
			if _, err := one.do(t.Context(), s); err != nil {
				t.Errorf("it ends with %v", err)
			}
			if len(s.Asked()) == before {
				t.Error("the address it was given was not asked")
			}
		})
	}
	whole := stripepay.Options{Key: stripetest.Key, Secret: stripetest.Secret, URL: given}
	for _, one := range []struct {
		name string
		with func(o *stripepay.Options)
	}{
		{"no address", func(o *stripepay.Options) { o.URL = "" }},
		{"no key", func(o *stripepay.Options) { o.Key = "" }},
		{"no secret", func(o *stripepay.Options) { o.Secret = "" }},
	} {
		t.Run(one.name, func(t *testing.T) {
			t.Parallel()
			o := whole
			one.with(&o)
			if c, err := stripepay.New(o); err == nil || c != nil {
				t.Errorf("there is a client, %v", err)
			}
		})
	}
}

// TestTheGuardStandsBeforeTheNetworkToo: the program gives no way out of its own, as the tests
// above do, and its answers are judged all the same. Nobody is followed to another address.
func TestTheGuardStandsBeforeTheNetworkToo(t *testing.T) { // PAY-AC10, PAY-R15, ORG-AC28
	t.Parallel()
	for _, one := range []struct {
		name    string
		answers func(w http.ResponseWriter, elsewhere string)
	}{
		{"sent on to another address", func(w http.ResponseWriter, elsewhere string) {
			w.Header().Set("Location", elsewhere)
			w.WriteHeader(http.StatusTemporaryRedirect)
		}},
		{"an empty object", func(w http.ResponseWriter, _ string) { fmt.Fprint(w, "{}") }},
	} {
		t.Run(one.name, func(t *testing.T) {
			t.Parallel()
			var asked, followed atomic.Int32
			elsewhere := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				followed.Add(1)
				fmt.Fprint(w, `{"id":"cus_1","object":"customer"}`)
			}))
			t.Cleanup(elsewhere.Close)
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				asked.Add(1)
				one.answers(w, elsewhere.URL)
			}))
			t.Cleanup(srv.Close)
			c := asking(t, stripepay.Options{Key: stripetest.Key, Secret: stripetest.Secret, URL: srv.URL})
			if got, err := c.Subscription(t.Context(), "sub_1"); !errors.Is(err, pay.ErrAway) || got.ID != "" {
				t.Errorf("a question ends with %+v, %v, want that Stripe is away", got, err)
			}
			if got, err := c.Customer(t.Context(), aKey, "org-1", "ada@example.com"); !errors.Is(err, pay.ErrAway) || got != "" {
				t.Errorf("a change ends with %q, %v, want that Stripe is away", got, err)
			}
			if asked.Load() < 2 || followed.Load() != 0 {
				t.Errorf("it was asked %d times, and somebody else %d times", asked.Load(), followed.Load())
			}
		})
	}
}

// TestTheRealAddressIsStripes: what the program gives the client.
func TestTheRealAddressIsStripes(t *testing.T) { // PAY-R15
	t.Parallel()
	const address = stripepay.Address // a constant, so that nothing can change it
	at, err := url.Parse(address)
	if err != nil || at.Scheme != "https" || at.Host != "api."+"stripe.com" || at.Path != "" {
		t.Errorf("it is %q, %v", stripepay.Address, err)
	}
}

// asNetwork is what stands in the place of the network, and answers nobody.
type asNetwork struct{ asked []*http.Request }

func (n *asNetwork) RoundTrip(r *http.Request) (*http.Response, error) {
	n.asked = append(n.asked, r)
	return nil, errCut
}

// TestRealAsksTheRealStripe, over https and with the key it is given, and needs both of its
// settings. The network is another one for the whole process, so this has one of its own.
func TestRealAsksTheRealStripe(t *testing.T) { // PAY-R15, review S1
	t.Parallel()
	if !ownprocess.Is(t) {
		return
	}
	network := new(asNetwork)
	http.DefaultTransport = network
	http.DefaultClient = &http.Client{Transport: network}
	c, err := stripepay.Real(stripetest.Key, stripetest.Secret)
	if err != nil || c == nil {
		t.Fatalf("with both settings there is no client: %v", err)
	}
	if _, err := c.Catalogue(t.Context()); !errors.Is(err, pay.ErrAway) {
		t.Errorf("without a network it says %v, want that Stripe is away", err)
	}
	if len(network.asked) == 0 {
		t.Fatal("nobody was asked")
	}
	for _, r := range network.asked {
		if r.URL.Scheme != "https" || r.URL.Host != "api."+"stripe.com" || r.Header.Get("Authorization") != "Bearer "+stripetest.Key {
			t.Errorf("it asks %s://%s, and with our key: %v", r.URL.Scheme, r.URL.Host, r.Header.Get("Authorization") == "Bearer "+stripetest.Key)
		}
	}
	body := []byte("{\"id\":\"evt_1\",\"object\":\"event\",\"type\":\"product.updated\",\"livemode\":false}")
	if got, err := c.News(bytes.NewReader(body), stripetest.Proof(body, stripetest.Secret, time.Now())); err != nil || got.ID != "evt_1" {
		t.Errorf("news with the proof of its secret is %+v, %v", got, err)
	}
	for what, one := range map[string][2]string{"no key": {"", stripetest.Secret}, "no secret": {stripetest.Key, ""}} {
		if c, err := stripepay.Real(one[0], one[1]); err == nil || c != nil {
			t.Errorf("with %s there is a client, %v", what, err)
		}
	}
}

// TestOnlyTheThingItselfIsMissing: whoever is told that a subscription isn't there takes its
// plan away. So nothing else that is missing may say it (review I5).
func TestOnlyTheThingItselfIsMissing(t *testing.T) { // PAY-AC10, PAY-R16
	t.Parallel()
	about := map[string]func(s *shop) string{}
	for _, name := range []string{"Subscription", "Preview", "Change", "ChangeLater", "CancelAtEnd", "KeepAsIs", "DropWaiting", "EndNow"} {
		about[name] = func(s *shop) string { return "/v1/subscriptions/" + s.subscription }
	}
	for _, name := range []string{"PayAgain", "StopTries", "PayBack", "PayBackPart"} {
		about[name] = func(s *shop) string { return "/v1/invoices/" + s.invoice }
	}
	for _, name := range []string{"EndCheckout", "ReadCheckout"} {
		about[name] = func(s *shop) string { return "/v1/checkout/sessions/" + s.page }
	}
	for _, one := range everyCall() {
		t.Run(one.name, func(t *testing.T) {
			t.Parallel()
			itself, named := about[one.name]
			if named {
				s := opened(t)
				one.begin(t, s)
				s.subscription, s.invoice, s.page = "sub_never_was", "in_never_was", "cs_test_never_was"
				before := s.has()
				got, err := one.do(t.Context(), s)
				if !errors.Is(err, pay.ErrMissing) || errors.Is(err, pay.ErrAway) || got != nil && !reflect.ValueOf(got).IsZero() {
					t.Errorf("of one that never was it says %+v, %v, want that there is none", got, err)
				}
				if after := s.has(); after != before {
					t.Errorf("Stripe has\n%s\nwant what it had:\n%s", after, before)
				}
			}
			if one.name == "Payer" { // it reads one thing, the payment
				itself = func(*shop) string { return "" }
			}
			healthy := goesWell(t, one)
			for first, asked := range healthy.requests {
				synctest.Test(t, func(t *testing.T) {
					s := opened(t)
					one.begin(t, s)
					if itself != nil && asked.Method == http.MethodGet && (asked.URL.Path == itself(s) || itself(s) == "") {
						return // that is the thing
					}
					s.between.from(func(n int, r *http.Request) (*http.Response, error, bool) {
						if n <= first || r.Method != asked.Method || r.URL.Path != asked.URL.Path {
							return nil, nil, false
						}
						return answers(400, "application/json", `{"error":{"type":"invalid_request_error","code":"resource_missing","param":"items[0][price]","message":"No such price"}}`), nil, true
					})
					got, err := one.do(t.Context(), s)
					if tidies(one, asked) {
						s.isKept(t, "it is missing", err)
						return
					}
					if !errors.Is(err, pay.ErrAway) || errors.Is(err, pay.ErrMissing) || got != nil && !reflect.ValueOf(got).IsZero() {
						t.Errorf("where %s %s misses something it says %+v, %v, want that Stripe is away", asked.Method, asked.URL.Path, got, err)
					}
				})
			}
		})
	}
	t.Run("a price that never was", func(t *testing.T) {
		t.Parallel()
		s := opened(t)
		s.bought(stripetest.Good, s.small)
		for name, do := range map[string]func() error{
			"a preview": func() error {
				_, err := s.client.Preview(t.Context(), s.subscription, []string{s.small, "price_never_was"})
				return err
			},
			"a change": func() error {
				_, err := s.client.Change(t.Context(), "1", s.subscription, []string{s.small, "price_never_was"}, s.at)
				return err
			},
			"a note": func() error {
				return s.client.ChangeLater(t.Context(), "2", s.subscription, []string{"price_never_was"})
			},
			"a page": func() error {
				_, err := s.client.Checkout(t.Context(), "3", s.order("price_never_was"))
				return err
			},
		} {
			if err := do(); !errors.Is(err, pay.ErrAway) || errors.Is(err, pay.ErrMissing) {
				t.Errorf("%s ends with %v, want that Stripe is away", name, err)
			}
		}
	})
}

// TestARequestThatIsWrongSaysWhere: it is our own mistake, which nobody finds in "Stripe
// doesn't answer". Of Stripe's answer only names go into the log.
func TestARequestThatIsWrongSaysWhere(t *testing.T) { // PAY-AC10, PAY-R15, review M7
	t.Parallel()
	refuses := func(status int, code, param string) *http.Response {
		body, err := json.Marshal(map[string]any{"error": map[string]string{"type": "invalid_request_error", "code": code, "param": param, "message": "Somebody at Stripe wrote this sentence"}})
		if err != nil {
			t.Error(err)
		}
		return answers(status, "application/json", string(body))
	}
	for _, one := range everyCall() {
		t.Run(one.name, func(t *testing.T) {
			t.Parallel()
			healthy := goesWell(t, one)
			for first, asked := range healthy.requests {
				synctest.Test(t, func(t *testing.T) {
					s := opened(t)
					one.begin(t, s)
					s.between.from(func(n int, _ *http.Request) (*http.Response, error, bool) {
						return refuses(400, "parameter_invalid_empty", "items[0][price]"), nil, n > first
					})
					got, err := one.do(t.Context(), s)
					if tidies(one, asked) {
						s.isKept(t, "it is refused", err)
						return
					}
					if !errors.Is(err, pay.ErrRequest) || errors.Is(err, pay.ErrAway) || errors.Is(err, pay.ErrMissing) || got != nil && !reflect.ValueOf(got).IsZero() {
						t.Errorf("from request %d on it says %+v, %v, want that the request is wrong", first+1, got, err)
						return
					}
					if text := err.Error(); !strings.Contains(text, "items[0][price]") || !strings.Contains(text, "parameter_invalid_empty") || strings.Contains(text, "sentence") {
						t.Errorf("from request %d on it says %q, want the field and the code alone", first+1, text)
					}
				})
			}
		})
	}
	t.Run("a name that is none", func(t *testing.T) {
		t.Parallel()
		for _, bad := range []string{"items <b>", "a\nline of its own", "price?key=x", "straße", "../v1", strings.Repeat("long", 200)} {
			for name, a := range map[string]func() *http.Response{
				"field": func() *http.Response { return refuses(400, "parameter_missing", bad) },
				"code":  func() *http.Response { return refuses(400, bad, "price") },
			} {
				s := opened(t)
				s.bought(stripetest.Good, s.small)
				s.between.from(func(int, *http.Request) (*http.Response, error, bool) { return a(), nil, true })
				_, err := s.client.Subscription(t.Context(), s.subscription)
				if !errors.Is(err, pay.ErrRequest) || strings.Contains(err.Error(), bad) || strings.ContainsAny(err.Error(), "<\n?ß") || len(err.Error()) > 300 {
					t.Errorf("with %q as the %s it says %.400v", bad, name, err)
				}
			}
		}
	})
}

// TestWhatIsMissingBesideIsNamedInTheLog: a price that is gone is still "away" to whoever asks,
// but "answer 400" alone would tell nobody which one to look for. The change itself is the one
// request where no field is named for another reason: there is no card (card_removed_test.go).
func TestWhatIsMissingBesideIsNamedInTheLog(t *testing.T) { // PAY-AC10, PAY-R15
	t.Parallel()
	missing := func(param string) *http.Response {
		body, err := json.Marshal(map[string]any{"error": map[string]string{"type": "invalid_request_error", "code": "resource_missing", "param": param,
			"message": "No such price: 'price_gone'; somebody at Stripe wrote this sentence for " + stripetest.Key}})
		if err != nil {
			t.Error(err)
		}
		return answers(400, "application/json", string(body))
	}
	part := stripetest.Key[:12] // as Stripe shows one, with the rest starred out
	tried := 0
	for _, one := range everyCall() {
		field := map[string]string{"Checkout": "line_items[0][price]", "Change": "items[0][price]"}[one.name]
		if field == "" {
			continue
		}
		tried++
		healthy := goesWell(t, one)
		for first, asked := range healthy.requests {
			for _, param := range []string{field, part + "********cdef", "price " + part, "items\n[0]", ""} {
				t.Run(fmt.Sprintf("%s, request %d, field %q", one.name, first+1, param), func(t *testing.T) {
					synctest.Test(t, func(t *testing.T) {
						s := opened(t)
						one.begin(t, s)
						if asked.Method == http.MethodGet && asked.URL.Path == "/v1/subscriptions/"+s.subscription {
							return // that is the thing itself
						}
						s.between.from(func(n int, r *http.Request) (*http.Response, error, bool) {
							return missing(param), nil, n > first
						})
						got, err := one.do(t.Context(), s)
						if param == "" && asked.Method == http.MethodPost && asked.URL.Path == "/v1/subscriptions/"+s.subscription {
							if err != nil || !reflect.DeepEqual(got, pay.Result{Outcome: pay.Refused}) {
								t.Errorf("it says %+v, %v, want that it is refused", got, err)
							}
							return
						}
						if !errors.Is(err, pay.ErrAway) || errors.Is(err, pay.ErrMissing) || errors.Is(err, pay.ErrRequest) || !reflect.ValueOf(got).IsZero() {
							t.Fatalf("it says %+v, %v, want that Stripe is away", got, err)
						}
						text := err.Error()
						if !strings.Contains(text, "resource_missing") || param == field && !strings.Contains(text, field) {
							t.Errorf("it says %q, want the field %q and Stripe's code", text, field)
						}
						for _, never := range []string{part, "cdef", "price_gone", "sentence", "No such", "\n"} {
							if strings.Contains(text, never) {
								t.Errorf("it says %q, with %q in it", text, never)
							}
						}
					})
				})
			}
		}
	}
	if tried != 2 {
		t.Errorf("%d calls were tried, want Checkout and Change", tried)
	}
}

// TestTheListOfAllIsWalkedPageByPage: ten seconds are for each page, and whoever was stopped
// goes on where they were (review I6).
func TestTheListOfAllIsWalkedPageByPage(t *testing.T) { // PAY-R16, design E24
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		s := opened(t)
		const ours, others = 1100, 150 // Stripe lists a hundred at a time, so one page is of others alone
		want := map[string]bool{}
		for n := range ours + others {
			organization := fmt.Sprint("org-", n)
			if n >= 500 && n < 500+others {
				organization = ""
			}
			_, sub := s.Bought(organization, stripetest.Good, s.small)
			if organization != "" {
				want[sub] = true
			}
		}
		fails := 6 // the request that gets no answer, once
		s.between.from(func(n int, r *http.Request) (*http.Response, error, bool) {
			select {
			case <-time.After(time.Second):
			case <-r.Context().Done():
				return nil, r.Context().Err(), true
			}
			return answers(500, "application/json", refusal("api_error", "")), nil, n == fails
		})
		calls, failed, empty := 0, 0, 0
		for after := ""; calls < 30 && failed < 2; calls++ {
			began := time.Now()
			some, next, err := s.client.Subscriptions(t.Context(), "", after)
			if took := time.Since(began); took > most {
				t.Errorf("one page takes %v", took)
			}
			if err != nil {
				if failed++; !errors.Is(err, pay.ErrAway) || some != nil || next != "" {
					t.Errorf("without an answer it says %v, %q, %v", some, next, err)
				}
				continue // on from the same place
			}
			for _, one := range some {
				if !want[one.ID] {
					t.Errorf("%s of %q is there twice, or isn't ours", one.ID, one.Organization)
				}
				delete(want, one.ID)
			}
			if len(some) == 0 {
				empty++
			}
			if after = next; next == "" {
				break
			}
		}
		if len(want) != 0 || failed != 1 || empty == 0 {
			t.Errorf("%d are missing after %d calls, of which %d failed and %d had none of ours, want all, one and at least one", len(want), calls+1, failed, empty)
		}
	})
}

// cut leaves one row in each list inside an answer, and says that there are more, as Stripe
// does it with lists that are long (stripetest/testdata/many.json).
func cut(t *testing.T, a *http.Response) *http.Response {
	t.Helper()
	body, err := io.ReadAll(a.Body)
	if err != nil {
		t.Error(err)
	}
	a.Body.Close()
	in := json.NewDecoder(bytes.NewReader(body))
	in.UseNumber()
	var said any
	if err := in.Decode(&said); err != nil {
		t.Error(err)
	}
	var within func(v any, top bool)
	within = func(v any, top bool) {
		switch v := v.(type) {
		case map[string]any:
			if rows, ok := v["data"].([]any); ok && !top && v["object"] == "list" && len(rows) > 1 {
				v["data"], v["has_more"] = rows[:1], true
			}
			for _, one := range v {
				within(one, false)
			}
		case []any:
			for _, one := range v {
				within(one, false)
			}
		}
	}
	within(said, true)
	if body, err = json.Marshal(said); err != nil {
		t.Error(err)
	}
	a.Body, a.ContentLength = io.NopCloser(bytes.NewReader(body)), int64(len(body))
	return a
}

// TestAListInsideAnAnswerIsWholeOrAnError: half of what a customer has bought is not it.
func TestAListInsideAnAnswerIsWholeOrAnError(t *testing.T) { // PAY-R16, review M8
	t.Parallel()
	for _, one := range everyCall() {
		t.Run(one.name, func(t *testing.T) {
			t.Parallel()
			healthy := goesWell(t, one)
			synctest.Test(t, func(t *testing.T) {
				s := opened(t)
				one.begin(t, s)
				before := s.has()
				s.between.from(func(_ int, r *http.Request) (*http.Response, error, bool) {
					a, err := s.between.to.RoundTrip(r)
					if err == nil {
						a = cut(t, a)
					}
					return a, err, true
				})
				got, err := one.do(t.Context(), s)
				has := s.has()
				if err == nil && (!reflect.DeepEqual(got, healthy.got) || has != healthy.has) {
					t.Errorf("it says\n%+v\nwant\n%+v\nand Stripe has\n%s\nwant\n%s", got, healthy.got, has, healthy.has)
				}
				if err != nil && (!errors.Is(err, pay.ErrAway) || errors.Is(err, pay.ErrMissing) || has != before && has != healthy.has) {
					t.Errorf("it ends with %v, and Stripe has\n%s", err, has)
				}
			})
		})
	}
	t.Run("twelve things in one payment", func(t *testing.T) { // Stripe puts ten lines into an invoice
		t.Parallel()
		s := opened(t)
		all := []string{s.small}
		for n := range 11 {
			_, price := s.Sells(fmt.Sprint("Extra ", n, " (made up)"), 500, map[string]string{"formward": "extra"})
			all = append(all, price)
		}
		s.bought(stripetest.Good, all...)
		if got := s.stands(t); !slices.Equal(ids(got.Prices), sorted(all...)) || len(got.Payments) != 1 || !slices.Equal(ids(got.Payments[0].Prices), sorted(all...)) {
			t.Errorf("it is for %d prices, and paid with %+v, want all %d", len(got.Prices), got.Payments, len(all))
		}
	})
}
