package main

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/barancezayirli/formward/internal/config"
	"github.com/barancezayirli/formward/internal/store"
)

// A new token is shown one time, to the browser that made it (T13). What Back and
// a reload show is in e2e/back.spec.ts, and how long it can be shown in
// internal/handler/new_token_test.go.

// cantShow is what stands in the place of a token that was shown, or is too old.
var cantShow = regexp.MustCompile(`(?i)can(?:'t|not) be shown`)

// makesToken sends the form for a new token and returns where the browser goes.
func makesToken(t *testing.T, v *visitor, name string) string {
	t.Helper()
	form := filled(t, must(t, v.get(newToken), 200), addToken)
	form.Set("name", name)
	a := v.post(addToken, form)
	if a.status != 302 && a.status != 303 {
		t.Fatalf("GRD-AC28 after a token is made it answers %d, want the way to a page, so that a reload makes no second one", a.status)
	}
	if aToken.MatchString(a.body) || aToken.MatchString(fmt.Sprint(a.header)) {
		t.Errorf("GRD-AC28 the answer that leads to the page has the token in it")
	}
	return a.to
}

// saysItIsOver fails unless a page has no token in it, and says so with what to do.
func saysItIsOver(t *testing.T, where string, a answer) {
	t.Helper()
	must(t, a, 200)
	if aToken.MatchString(a.body) || strings.Contains(a.words, "Copy it now") {
		t.Errorf("GRD-AC28 %s: %s shows the token, or says to copy it", where, a.path)
	}
	says := notices(a)
	if !cantShow.MatchString(says) || !regexp.MustCompile(`(?i)revoke`).MatchString(says) || !regexp.MustCompile(`(?i)another|a new one`).MatchString(says) {
		t.Errorf("GRD-AC28 %s: %s says %q, want that the token can't be shown, and to revoke it and make another", where, a.path, says)
	}
}

func TestANewTokenIsShownOnceAndNeverAgain(t *testing.T) { // GRD-AC28, settings.tokens, just made
	t.Parallel()
	r, s := oauthRouter(t, site, true)
	v := admin(t, r)
	const name = `Morning "summary" <b>`
	to := makesToken(t, v, name)
	made := must(t, v.get(to), 200)
	token := onlyToken(t, made)
	if !strings.Contains(made.words, "Token made. Copy it now, it is shown only once.") || !strings.Contains(made.words, site+"/mcp") || !strings.Contains(made.words, "Authorization: Bearer") {
		t.Errorf("GRD-AC28 the page with the new token does not say that it is shown once, and where and how to use it: %q", mainOf(made).words)
	}
	if n := strings.Count(made.body, token); n != 1 {
		t.Errorf("GRD-AC28 the token stands in the page %d times, want once", n)
	}
	if got := made.header.Get("Cache-Control"); !strings.Contains(got, "no-store") {
		t.Errorf("GRD-AC28 the page with the token is sent with Cache-Control %q, want no-store", got)
	}
	if got, err := s.GetAPIToken(token); err != nil || got.Name != name {
		t.Errorf("GRD-AC28 the token on the page does not work: %+v, %v", got, err)
	}
	for _, again := range []string{"opened again", "and again"} {
		saysItIsOver(t, again, v.get(to))
	}
	for _, path := range []string{"/admin", addToken, addToken} {
		if a := must(t, v.get(path), 200); aToken.MatchString(a.body) || strings.Contains(a.words, "Token made.") || cantShow.MatchString(a.words) {
			t.Errorf("GRD-AC28 %s, opened after it, still speaks of the new token", path)
		}
	}
	if a := must(t, v.get(addToken), 200); !strings.Contains(a.words, name) {
		t.Errorf("GRD-AC28 the new token is not listed by its name: %q", mainOf(a).words)
	}
	if made := tokensOf(t, s); len(made) != 1 {
		t.Errorf("GRD-AC28 there are the tokens %q, want the one", made)
	}
}

func TestANewTokenIsShownOnlyWhereItWasMade(t *testing.T) { // GRD-AC28: another session, another person, signed in again
	t.Parallel()
	r, s := oauthRouter(t, site, true)
	if err := s.CreateUser("omar", "a long password"); err != nil {
		t.Fatal(err)
	}
	v, elsewhere, his := admin(t, r), admin(t, r), newVisitor(t, r)
	must(t, his.signIn(his.get("/admin/login"), "omar", "a long password"), 302)
	to := makesToken(t, v, "Script")
	for who, other := range map[string]*visitor{"the same person on another device": elsewhere, "someone else": his, "signed out": newVisitor(t, r)} {
		if a := other.get(to); aToken.MatchString(a.body) {
			t.Errorf("GRD-AC28 %s sees the token", who)
		}
	}
	onlyToken(t, must(t, v.get(to), 200)) // and that they asked takes nothing from the one who made it

	to = makesToken(t, v, "Second")
	must(t, v.post("/admin/logout", nil), 302)
	must(t, v.signIn(v.get("/admin/login"), "admin", "admin"), 302)
	saysItIsOver(t, "signed out and in again", v.get(to))
}

func TestEachOfTwoNewTokensIsOnItsOwnPage(t *testing.T) { // GRD-AC28: two windows
	t.Parallel()
	r, s := oauthRouter(t, site, true)
	v := admin(t, r)
	names := []string{"First", "Second"}
	to := []string{makesToken(t, v, names[0]), makesToken(t, v, names[1])}
	for i, name := range names {
		a := must(t, v.get(to[i]), 200)
		if got, err := s.GetAPIToken(onlyToken(t, a)); err != nil || got.Name != name {
			t.Errorf("GRD-AC28 the page of %s shows the token of %q (%v)", name, got.Name, err)
		}
	}
}

func TestOfManyRequestsAtOnceOneShowsTheNewToken(t *testing.T) { // GRD-AC28
	t.Parallel()
	r, _ := oauthRouter(t, site, true)
	v := admin(t, r)
	to := makesToken(t, v, "Script")
	var all sync.WaitGroup
	shown := make(chan bool, 8)
	for range cap(shown) {
		all.Go(func() { shown <- aToken.MatchString(v.get(to).body) })
	}
	all.Wait()
	close(shown)
	times := 0
	for one := range shown {
		if one {
			times++
		}
	}
	if times != 1 {
		t.Errorf("GRD-AC28 %d of 8 requests at once got the token, want 1", times)
	}
}

// Not in parallel: it reads the log, which there is one of.
func TestANewTokenIsWrittenNowhereButOnItsPage(t *testing.T) { // GRD-AC28: no cookie, address, log or data file
	var logged bytes.Buffer
	before := log.Writer()
	log.SetOutput(&logged)
	t.Cleanup(func() { log.SetOutput(before) })
	r, s := oauthRouter(t, site, true)
	v := admin(t, r)
	to := makesToken(t, v, "Script")
	var kept []string // while it waits to be shown
	for _, c := range v.jar.Cookies(&url.URL{Scheme: "https", Host: "example.com", Path: "/"}) {
		kept = append(kept, c.Value)
		for _, part := range strings.FieldsFunc(c.Value, func(r rune) bool { return strings.ContainsRune(".|:%", r) }) {
			for _, as := range []*base64.Encoding{base64.StdEncoding, base64.URLEncoding, base64.RawStdEncoding, base64.RawURLEncoding} {
				if text, err := as.DecodeString(part); err == nil {
					kept = append(kept, string(text))
				}
			}
		}
	}
	rows := allText(t, s)
	token := onlyToken(t, must(t, v.get(to), 200))
	v.get(to)
	secret := strings.TrimPrefix(token, store.APITokenPrefix)
	for what, text := range map[string]string{"a cookie": strings.Join(kept, "\n"), "the address": to, "the data file": rows + allText(t, s), "the log": logged.String()} {
		if strings.Contains(text, secret) {
			t.Errorf("GRD-AC28 the token is in %s", what)
		}
	}
	if !strings.Contains(logged.String(), "Script") || !strings.Contains(rows, "Script") {
		t.Error("the log or the data file has nothing of the token at all: this test looks past them")
	}

	// Kept in memory alone: started again, it can't be shown.
	to = makesToken(t, v, "Second")
	templates, err := parseTemplates()
	if err != nil {
		t.Fatal(err)
	}
	v.r = routes(serverDeps{store: s, templates: templates, cfg: config.Config{BaseURL: site, SecretKey: strings.Repeat("a", 32), RateBurst: 100, RatePerMinute: 600, MCPEnabled: true, MCPOAuth: true}})
	saysItIsOver(t, "started again", v.get(to))
}

// allText is everything in the database, as text.
func allText(t *testing.T, s *store.Store) string {
	t.Helper()
	names, err := s.DB().Query("SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE '%_fts%'")
	if err != nil {
		t.Fatal(err)
	}
	defer names.Close()
	var tables []string
	for names.Next() {
		var name string
		if err := names.Scan(&name); err != nil {
			t.Fatal(err)
		}
		tables = append(tables, name)
	}
	var all strings.Builder
	for _, table := range tables {
		rows, err := s.DB().Query(`SELECT * FROM "` + table + `"`)
		if err != nil {
			t.Fatal(err)
		}
		columns, err := rows.Columns()
		if err != nil {
			t.Fatal(err)
		}
		for rows.Next() {
			row := make([]any, len(columns))
			for i := range row {
				row[i] = new(any)
			}
			if err := rows.Scan(row...); err != nil {
				t.Fatal(err)
			}
			for _, one := range row {
				if text, is := (*one.(*any)).([]byte); is {
					fmt.Fprintln(&all, string(text))
				} else {
					fmt.Fprintln(&all, *one.(*any))
				}
			}
		}
		if err := rows.Close(); err != nil {
			t.Fatal(err)
		}
	}
	return all.String()
}

func TestSigningOutEmptiesWhatTheBrowserKept(t *testing.T) { // GRD-AC28, decided for T13: Back shows no private page
	t.Parallel()
	r, s := oauthRouter(t, site, true)
	well, unwritten, unread, ended := admin(t, r), admin(t, r), admin(t, r), admin(t, r)
	if err := s.DeleteSession(ended.cookie("formward_session")); err != nil {
		t.Fatal(err)
	}
	q := watchQueries(t, s)
	const signedOut, tryAgain = http.StatusFound, http.StatusServiceUnavailable
	for what, out := range map[string]struct {
		v      *visitor
		refuse func(n int) bool
		status int
	}{
		"signing out": {well, nil, signedOut},
		"signing out while the session can't be ended":    {unwritten, func(n int) bool { return n > 2 }, signedOut},
		"signing out while the data can't be read":        {unread, func(int) bool { return true }, tryAgain},
		"signing out of a sign-in that was ended already": {ended, nil, signedOut},
	} {
		var a answer
		q.during(out.refuse, func() { a = out.v.post("/admin/logout", nil) })
		if a.status != out.status || strings.HasPrefix(a.to, "/admin/login") != (out.status == signedOut) || !slices.Equal(a.header.Values("Clear-Site-Data"), []string{`"cache"`}) {
			t.Errorf("%s answers %d, to %q, with Clear-Site-Data %q, want %d and \"cache\" and nothing else", what, a.status, a.to, a.header.Values("Clear-Site-Data"), out.status)
		}
	}
}
