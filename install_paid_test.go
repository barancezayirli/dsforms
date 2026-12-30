package main

import (
	"bufio"
	"crypto/sha256"
	"database/sql"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/auth"
	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// Whoever runs Formward on a server of their own pays nobody, so nothing there knows of Stripe,
// also where its two settings are set (PAY-AC42). What an install says is searched for its words
// in install_words_test.go, and its pages in e2e/pages.spec.ts.

// ofEachAnswer is what no two answers have the same: a value made for one form (_sent is the key of a filled-in one), the id of a step
// that the update made of an old setting, and the time at
// which the start sent an email.
var ofEachAnswer = regexp.MustCompile(`name="(?:csrf|token|_sent)" value="[^"]*"|\d\d:\d\d(?::\d\d)?|\d+ (?:second|minute)s? ago|just now|/after/[0-9a-f-]{36}`)

// inAnyList is what tells apart two addresses of one kind: an id and what is asked for.
var inAnyList = regexp.MustCompile(`[0-9a-f]{8}-[0-9a-f-]{27}|\?.*$`)

// TestAnInstallIsTheSameWithTheSettingsOfStripe: it has the data of the last release, whose first
// start does the work of a night too: what was held for too long goes, and an email that was cut
// off is finished. With both settings and without them every page is the same, the data file holds
// the same, nothing of it speaks of Stripe, and Stripe is never asked.
func TestAnInstallIsTheSameWithTheSettingsOfStripe(t *testing.T) { // PAY-AC42, PAY-R24, design §2
	t.Parallel()
	stripe, _ := aStripe(t)
	stripe.Serve()
	asked := len(stripe.Asked())
	sells := &build{name: "an-install-that-could-sell", set: map[string]string{"stripeAt": stripe.URL}}
	old, before, _ := upgraded(t)
	db := openOld(t, before)
	signsIn(t, db)
	inOneFile(t, db)

	paying := addressesOnlyTheServiceHas(t)
	run := func(t *testing.T, set ...string) (pages map[string]string, tables map[string][]string) {
		p := newProgram(t, sells.path(t))
		box := postbox.Open(t)
		as := asOwned(t, box)
		p.env, p.last = as.env, append(as.last, set...)
		if err := os.WriteFile(p.data(oldData), []byte(contentOf(t, before)), 0o600); err != nil {
			t.Fatal(err)
		}
		addr := p.startOld(t, old)
		v := signedInAt(t, addr)
		pages = map[string]string{}
		seen := map[string]bool{}
		one := func(path string) bool { // of many messages one, and no file of the look
			route := inAnyList.ReplaceAllString(path, "*")
			first := !seen[route] && !strings.HasPrefix(path, "/static/")
			seen[route] = true
			return first
		}
		eachPageOf(t, v, one, func(path, _ string, a answer) {
			path = ofEachAnswer.ReplaceAllString(path, "/after/<step>")
			pages[path] = fmt.Sprint(a.status, " ", a.to)
			if a.elements != nil { // a file that is downloaded has the time in it
				pages[path] += ofEachAnswer.ReplaceAllString(withoutAges(a.body), "")
			}
		})
		what := fmt.Sprintf("an install with %d settings of Stripe", len(set))
		noneAnswer(t, what, v, paying)
		saysNothingOfStripe(t, what, p.logged())
		if got := len(box.Got()); got == 0 {
			t.Error("PAY-AC42 the email that was cut off is not finished")
		}
		return pages, allRows(t, p.data(oldData))
	}
	var without, with map[string]string
	var held, holds map[string][]string
	t.Run("both", func(t *testing.T) {
		t.Run("without them", func(t *testing.T) {
			t.Parallel()
			without, held = run(t)
		})
		t.Run("with them", func(t *testing.T) {
			t.Parallel()
			with, holds = run(t, "STRIPE_KEY="+stripetest.Key, "STRIPE_WEBHOOK_SECRET="+stripetest.Secret)
		})
	})
	if without == nil || with == nil {
		return // one of the two was left out, or has failed
	}

	if len(without) < 25 || len(with) != len(without) {
		t.Errorf("PAY-AC42 with the settings %d pages can be opened, and without them %d", len(with), len(without))
	}
	for path, was := range without {
		if with[path] != was {
			t.Errorf("PAY-AC42 with the settings %s is\n%.300s\nand without them\n%.300s", path, fromWhere(with[path], was), fromWhere(was, with[path]))
		}
	}
	for table, rows := range held {
		if len(holds[table]) != len(rows) {
			t.Errorf("PAY-AC42 with the settings %s has %d rows, and without them %d", table, len(holds[table]), len(rows))
		}
	}
	for table := range holds {
		if _, was := held[table]; !was {
			t.Errorf("PAY-AC42 with the settings there is a table %s", table)
		}
	}
	if n := stripe.Asked()[asked:]; len(n) != 0 {
		t.Errorf("PAY-AC42 an install asked Stripe %d times, first %+v", len(n), n[0])
	}
}

// signsIn has the admin of an old install signed in, for months.
func signsIn(t *testing.T, db *sql.DB) {
	t.Helper()
	if _, err := db.Exec("INSERT INTO sessions (token_hash, user_id, expires_at) SELECT ?, id, datetime('now', '+200 days') FROM users WHERE username = 'admin'",
		fmt.Sprintf("%x", sha256.Sum256([]byte("open")))); err != nil {
		t.Fatal(err)
	}
}

// signedInAt is that admin, at a program that runs there.
func signedInAt(t *testing.T, addr string) *visitor {
	t.Helper()
	through := &httputil.ReverseProxy{Rewrite: func(r *httputil.ProxyRequest) {
		r.SetURL(&url.URL{Scheme: "http", Host: addr})
		r.Out.Host = r.In.Host
	}}
	v := newVisitor(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodConnect { // which a proxy answers by itself, and passes on to nobody
			askedAlone(t, addr, w, r)
			return
		}
		through.ServeHTTP(w, r)
	}))
	v.hold(auth.CookieName, "open")
	return v
}

// askedAlone makes a request on a connection of its own, and writes what the program there answers.
func askedAlone(t *testing.T, addr string, w http.ResponseWriter, r *http.Request) {
	t.Helper()
	conn := dial(t, addr)
	defer conn.Close()
	if err := conn.SetDeadline(time.Now().Add(longest)); err != nil {
		t.Fatal(err)
	}
	if err := r.Write(conn); err != nil {
		t.Fatalf("%s %s is not taken: %v", r.Method, r.URL, err)
	}
	resp, err := http.ReadResponse(bufio.NewReader(conn), r)
	if err != nil {
		t.Fatalf("%s %s has no answer: %v", r.Method, r.URL, err)
	}
	defer resp.Body.Close()
	maps.Copy(w.Header(), resp.Header)
	w.WriteHeader(resp.StatusCode)
	if _, err := io.Copy(w, resp.Body); err != nil {
		t.Fatalf("%s %s has half an answer, %s: %v", r.Method, r.URL, resp.Status, err)
	}
}

// addressesOnlyTheServiceHas are those of paying, and the one that Stripe sends its news to.
func addressesOnlyTheServiceHas(t *testing.T) (all []string) {
	t.Helper()
	c := aCounter(t, aMarchDay)
	for name := range c.addressesOfPaying() {
		all = append(all, strings.NewReplacer("{plan}", c.product["small"], "/*", "/any").Replace(name))
	}
	if len(all) < 3 {
		t.Fatalf("PAY-AC42 only %q are addresses of paying", all)
	}
	return append(all, "POST "+newsAt)
}

// noneAnswer holds that each of these addresses is as one that never was.
func noneAnswer(t *testing.T, what string, v *visitor, addresses []string) {
	t.Helper()
	for _, name := range addresses {
		method, path, _ := strings.Cut(name, " ")
		// The path alone: with a server before it, a CONNECT names another address than this one.
		is, never := v.send(httptest.NewRequest(method, path, nil)), v.send(httptest.NewRequest(method, "/admin/never", nil))
		if is.status != http.StatusNotFound || sameAnswer(is, never) != "" {
			t.Errorf("PAY-AC42 %s answers %s with %d, to %q; and what never was with %d", what, name, is.status, is.to, never.status)
		}
	}
}

func saysNothingOfStripe(t *testing.T, what, said string) {
	t.Helper()
	for _, word := range []string{"Stripe", "STRIPE", stripetest.Key, stripetest.Secret} {
		if strings.Contains(said, word) {
			t.Errorf("PAY-AC42 the log of %s speaks of Stripe:\n%s", what, said)
			return
		}
	}
}

// fromWhere is a text from where it differs from another one, with a little of what stands before.
func fromWhere(text, other string) string {
	at := 0
	for at < min(len(text), len(other)) && text[at] == other[at] {
		at++
	}
	return text[max(0, at-60):]
}
