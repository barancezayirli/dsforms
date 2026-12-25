package stripepay_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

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
// keeps that for the key, and the same is asked for once more: at once, and a day later, when
// Stripe has forgotten the key.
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
					for _, later := range []time.Duration{0, 25 * time.Hour} {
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
			got, err := s.client.Subscriptions(ctx, "")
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

// TestTheRealAddressIsStripes: what the program gives the client.
func TestTheRealAddressIsStripes(t *testing.T) { // PAY-R15
	t.Parallel()
	at, err := url.Parse(stripepay.Address)
	if err != nil || at.Scheme != "https" || at.Host != "api."+"stripe.com" || at.Path != "" {
		t.Errorf("it is %q, %v", stripepay.Address, err)
	}
}
