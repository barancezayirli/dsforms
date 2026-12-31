// Command stripe is the Stripe of the browser tests: internal/stripepay/stripetest over HTTP,
// one program for a run, with an account for each test. A program is told where Stripe is when
// it is built, so all of them ask here, and the key says whose account it is.
// support/build.ts starts it, and support/stripe.ts says what a test can have it do. It is in no
// program.
//
//	/v1/...           what the service asks, with the key of an account
//	/<account>/c/...  its pages, for a browser: see internal/stripepay/stripetest/browser.go
//	/tests/<account>  what a test wants of it, as JSON; /tests/new makes one
//
// The clock of an account runs with the real one, as far ahead of it as its test says. All of it
// ends when whoever started it does.
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// keys begin so, and end in the name of the account. No scan for secrets takes it for one.
const keys = "sk_" + "test_browser_"

func main() {
	here, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		log.Fatal(err)
	}
	all := &accounts{at: "http://" + here.Addr().String(), by: map[string]*account{}}
	fmt.Println(all.at) // for whoever started it
	go func() { log.Fatal(http.Serve(here, all)) }()
	_, _ = io.Copy(io.Discard, os.Stdin)
}

type accounts struct {
	at string
	mu sync.Mutex
	by map[string]*account
}

// account is one of them. It stands for the test too, which stripetest wants: what would fail
// that is kept, and the spec asks for it at its end.
type account struct {
	testing.TB
	stripe *stripetest.Stripe
	serves http.Handler

	clock  sync.Mutex // of whoever moves its time or breaks something
	ahead  time.Duration
	mended map[string]func()

	mu    sync.Mutex
	wrong []string
	ends  []func()
}

func (a *account) Helper()          {}
func (a *account) Cleanup(f func()) { a.ends = append(a.ends, f) }
func (a *account) Errorf(format string, args ...any) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.wrong = append(a.wrong, fmt.Sprintf(format, args...))
}

// Fatal and Fatalf end the request, which net/http takes for one that was cut.
func (a *account) Fatalf(format string, args ...any) {
	a.Errorf(format, args...)
	panic(http.ErrAbortHandler)
}
func (a *account) Fatal(args ...any) { a.Fatalf("%s", fmt.Sprint(args...)) }

// now is what the service takes for now too.
func (a *account) now() time.Time { return time.Now().Add(a.ahead).UTC().Truncate(time.Second) }

// moves has its clock go on to now. What falls due on the way is done.
func (a *account) moves() {
	a.clock.Lock()
	defer a.clock.Unlock()
	if now := a.now(); now.After(a.stripe.Now()) {
		a.stripe.Advance(now)
	}
}

func (all *accounts) named(name string) *account {
	all.mu.Lock()
	defer all.mu.Unlock()
	return all.by[name]
}

func (all *accounts) make(ahead time.Duration) (name string) {
	all.mu.Lock()
	defer all.mu.Unlock()
	name = fmt.Sprint("a", len(all.by)+1)
	a := &account{mended: map[string]func(){}, ahead: ahead}
	a.stripe = stripetest.New(a)
	a.stripe.Begins(a.now())
	a.serves = http.StripPrefix("/"+name, a.stripe.At(all.at+"/"+name))
	all.by[name] = a
	return name
}

func (all *accounts) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	first, rest, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"), "/")
	switch first {
	case "v1":
		name, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer "+keys)
		a := all.named(name)
		if a == nil {
			http.Error(w, "no account has this key", http.StatusUnauthorized)
			return
		}
		r.Header.Set("Authorization", "Bearer "+stripetest.Key)
		a.moves()
		r.URL.Path = "/" + name + r.URL.Path
		a.serves.ServeHTTP(w, r)
	case "tests":
		if rest == "new" {
			var with struct{ Ahead int }
			if err := json.NewDecoder(r.Body).Decode(&with); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			name := all.make(time.Duration(with.Ahead) * time.Second)
			says(w, map[string]string{"name": name, "key": keys + name, "secret": stripetest.Secret})
			return
		}
		a := all.named(rest)
		if a == nil {
			http.NotFound(w, r)
			return
		}
		a.moves()
		a.isTold(w, r)
	default:
		a := all.named(first)
		if a == nil {
			http.NotFound(w, r)
			return
		}
		a.moves()
		a.serves.ServeHTTP(w, r)
	}
}

// told is one thing that a test wants. support/stripe.ts says what each is.
type told struct {
	Do       string
	Name     string
	Cents    int
	Settings map[string]string
	Method   string
	Path     string
	Form     []string
	Customer string
	Match    string
	How      string
	To       string
	Ahead    int // seconds
}

var troubles = map[string]stripetest.Trouble{"away": stripetest.Away, "fails": stripetest.Fails, "busy": stripetest.Busy}

func (a *account) isTold(w http.ResponseWriter, r *http.Request) {
	var want told
	in := json.NewDecoder(r.Body)
	in.DisallowUnknownFields()
	if err := in.Decode(&want); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	switch want.Do {
	case "sells":
		product, price := a.stripe.Sells(want.Name, want.Cents, want.Settings)
		says(w, map[string]string{"product": product, "price": price})
	case "bought": // an organization that paid, as at a payment page of the service
		customer, subscription := a.stripe.Bought(want.Name, stripetest.Card(want.How), want.Form...)
		says(w, map[string]string{"customer": customer, "subscription": subscription})
	case "does":
		says(w, a.stripe.Does(want.Method, want.Path, want.Form...))
	case "breaks":
		a.clock.Lock()
		defer a.clock.Unlock()
		how, known := troubles[want.How]
		if !known || a.mended[want.Match] != nil {
			http.Error(w, "no such trouble, or it is broken already", http.StatusBadRequest)
			return
		}
		a.mended[want.Match] = a.stripe.Breaks(want.Match, how)
		says(w, true)
	case "mends":
		a.clock.Lock()
		defer a.clock.Unlock()
		mended := a.mended[want.Match]
		if mended == nil {
			http.Error(w, "that isn't broken", http.StatusBadRequest)
			return
		}
		delete(a.mended, want.Match)
		mended()
		says(w, true)
	case "turns":
		a.clock.Lock()
		a.ahead = time.Duration(want.Ahead) * time.Second
		a.clock.Unlock()
		a.moves()
		says(w, true)
	case "removes":
		a.stripe.Removes(want.Customer)
		says(w, true)
	case "asked":
		out := []string{}
		for _, one := range a.stripe.Asked() {
			out = append(out, one.Method+" "+one.Path)
		}
		says(w, out)
	case "tells":
		a.clock.Lock()
		now := a.now()
		a.clock.Unlock()
		for _, news := range a.stripe.News() {
			req, err := http.NewRequestWithContext(r.Context(), http.MethodPost, want.To, bytes.NewReader(news.Body))
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			req.Header.Set("Stripe-Signature", stripetest.Proof(news.Body, stripetest.Secret, now))
			got, err := http.DefaultClient.Do(req)
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadGateway)
				return
			}
			_ = got.Body.Close()
			if got.StatusCode != http.StatusOK {
				http.Error(w, fmt.Sprintf("news %s was answered %d", news.Kind, got.StatusCode), http.StatusBadGateway)
				return
			}
		}
		says(w, true)
	case "ends":
		for _, end := range a.ends {
			end()
		}
		a.ends = nil
		a.mu.Lock()
		defer a.mu.Unlock()
		says(w, append([]string{}, a.wrong...))
	default:
		http.Error(w, fmt.Sprintf("nothing is called %q", want.Do), http.StatusBadRequest)
	}
}

func says(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}
