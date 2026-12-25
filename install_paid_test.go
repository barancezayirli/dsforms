package main

import (
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/auth"
	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// Whoever runs Formward on a server of their own pays nobody, so nothing there knows of Stripe,
// also where its two settings are set (PAY-AC42). What an install says is searched for its words
// in install_words_test.go, and its pages in e2e/pages.spec.ts.

// ofEachAnswer is what no two answers have the same: a value made for one form, and the time at
// which the start sent an email.
var ofEachAnswer = regexp.MustCompile(`name="(?:csrf|token)" value="[^"]*"|\d\d:\d\d(?::\d\d)?|\d+ (?:second|minute)s? ago|just now`)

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
	if _, err := db.Exec("INSERT INTO sessions (token_hash, user_id, expires_at) SELECT ?, id, datetime('now', '+1 hour') FROM users WHERE username = 'admin'",
		fmt.Sprintf("%x", sha256.Sum256([]byte("open")))); err != nil {
		t.Fatal(err)
	}
	inOneFile(t, db)

	c := aCounter(t, aMarchDay)
	var paying []string
	for name := range c.addressesOfPaying() {
		paying = append(paying, name)
	}
	if len(paying) < 3 {
		t.Fatalf("PAY-AC42 only %q are addresses of paying", paying)
	}

	run := func(t *testing.T, set ...string) (pages map[string]string, tables map[string][]string) {
		p := newProgram(t, sells.path(t))
		box := postbox.Open(t)
		as := asOwned(t, box)
		p.env, p.last = as.env, append(as.last, set...)
		if err := os.WriteFile(p.data(oldData), []byte(contentOf(t, before)), 0o600); err != nil {
			t.Fatal(err)
		}
		addr := p.startOld(t, old)
		to := &httputil.ReverseProxy{Rewrite: func(r *httputil.ProxyRequest) {
			r.SetURL(&url.URL{Scheme: "http", Host: addr})
			r.Out.Host = r.In.Host
		}}
		v := newVisitor(t, to)
		v.hold(auth.CookieName, "open")
		pages = map[string]string{}
		seen := map[string]bool{}
		one := func(path string) bool { // of many messages one, and no file of the look
			route := inAnyList.ReplaceAllString(path, "*")
			first := !seen[route] && !strings.HasPrefix(path, "/static/")
			seen[route] = true
			return first
		}
		eachPageOf(t, v, one, func(path, _ string, a answer) {
			pages[path] = fmt.Sprint(a.status, " ", a.to)
			if a.elements != nil { // a file that is downloaded has the time in it
				pages[path] += ofEachAnswer.ReplaceAllString(a.body, "")
			}
		})
		for _, name := range append(paying, "POST "+newsAt) {
			method, path, _ := strings.Cut(name, " ")
			path = strings.NewReplacer("{plan}", c.product["small"], "/*", "/any").Replace(path)
			is, never := v.send(httptest.NewRequest(method, site+path, nil)), v.send(httptest.NewRequest(method, site+"/admin/never", nil))
			if is.status != http.StatusNotFound || sameAnswer(is, never) != "" {
				t.Errorf("PAY-AC42 an install with %d settings of Stripe answers %s with %d, to %q; and what never was with %d", len(set), name, is.status, is.to, never.status)
			}
		}
		said := p.logged()
		for _, word := range []string{"Stripe", "STRIPE", stripetest.Key, stripetest.Secret} {
			if strings.Contains(said, word) {
				t.Errorf("PAY-AC42 the log of an install with %d settings of Stripe speaks of it:\n%s", len(set), said)
				break
			}
		}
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

// fromWhere is a text from where it differs from another one, with a little of what stands before.
func fromWhere(text, other string) string {
	at := 0
	for at < min(len(text), len(other)) && text[at] == other[at] {
		at++
	}
	return text[max(0, at-60):]
}
