package main

import (
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/auth"
	"github.com/barancezayirli/formward/internal/flash"
	"github.com/barancezayirli/formward/internal/store"
)

// TestABrowserFromBeforeTheNewNameSignsInOnceMore is GRD-D5.
func TestABrowserFromBeforeTheNewNameSignsInOnceMore(t *testing.T) {
	t.Parallel()
	r, s := testRouter(t)
	owner := admin(t, r)
	fill(t, owner, s)
	message := regexp.MustCompile(`/admin/forms/[^/"]+/submissions/[0-9a-f-]{36}`).
		FindString(must(t, owner.get("/admin/search?q=order+13"), 200).body)
	if message == "" {
		t.Fatal("no message to open")
	}
	v := newVisitor(t, r)
	old := v.holdFromBefore(s)

	asked := v.get(message)
	if asked.status != http.StatusFound || !strings.HasPrefix(asked.to, "/admin/login") {
		t.Fatalf("GRD-D5 with the old cookie the message answers %d, to %q; want the sign-in page", asked.status, asked.to)
	}
	in := v.signIn(must(t, v.get(asked.to), 200), "admin", "admin")
	if in.status != http.StatusFound || in.to != message {
		t.Fatalf("GRD-D5 after signing in: %d, to %q, want the message it asked for, %s", in.status, in.to, message)
	}
	page := must(t, v.get(in.to), 200)
	if !strings.Contains(page.words, "Please call me about order 13") {
		t.Errorf("GRD-D5 the page after signing in is not the message")
	}
	if strings.Contains(page.words, "From before the upgrade.") {
		t.Errorf("GRD-D5 a notice kept under the old name is shown")
	}
	session := v.cookie("formward_session")
	if session == "" {
		t.Fatal("GRD-D5 no cookie named formward_session after signing in")
	}

	v.hasNothingFromBefore(s, old)
	old = v.holdFromBefore(s) // as if it came back
	if out := v.post("/admin/logout", nil); out.status != http.StatusFound || out.to != "/admin/login" {
		t.Errorf("GRD-D5 signing out answers %d, to %q", out.status, out.to)
	}
	v.hasNothingFromBefore(s, old)
	if next := v.get("/admin"); next.status != http.StatusFound || !strings.HasPrefix(next.to, "/admin/login") {
		t.Errorf("GRD-D5 after signing out the next page answers %d, to %q; want the sign-in page", next.status, next.to)
	}
	if _, err := s.GetSession(session); err == nil {
		t.Error("GRD-D5 the session still works on the server after signing out")
	}
}

// hasNothingFromBefore fails when the browser still has a cookie of the old
// name, or the server still knows the session that was in it.
func (v *visitor) hasNothingFromBefore(s *store.Store, session string) {
	v.t.Helper()
	for _, name := range []string{auth.OldCookieName, flash.OldCookieName} {
		if v.cookie(name) != "" {
			v.t.Errorf("GRD-D5 the browser still has the cookie %s", name)
		}
	}
	if _, err := s.GetSession(session); err == nil {
		v.t.Error("GRD-D5 the server still knows the session from before the new name")
	}
}

// TestSigningInAndOutWithAndWithoutACookieFromBefore is GRD-D5.
func TestSigningInAndOutWithAndWithoutACookieFromBefore(t *testing.T) {
	t.Parallel()

	t.Run("only that browser's own session ends", func(t *testing.T) {
		t.Parallel()
		r, s := testRouter(t)
		elsewhere := admin(t, r)
		v := newVisitor(t, r)
		old := v.holdFromBefore(s)
		must(t, v.signIn(v.get("/admin/login"), "admin", "admin"), 302)
		v.hasNothingFromBefore(s, old)
		must(t, v.get("/admin"), 200)
		must(t, elsewhere.get("/admin"), 200)
	})
	t.Run("one the server no longer knows is no problem", func(t *testing.T) {
		t.Parallel()
		r, s := testRouter(t)
		v := newVisitor(t, r)
		v.hold(auth.OldCookieName, "long gone")
		if in := v.signIn(v.get("/admin/login"), "admin", "admin"); in.status != 302 || in.to != "/admin/forms" {
			t.Fatalf("GRD-D5 signing in answers %d, to %q", in.status, in.to)
		}
		v.hasNothingFromBefore(s, "long gone")
		v.hold(auth.OldCookieName, "long gone")
		if out := v.post("/admin/logout", nil); out.to != "/admin/login" {
			t.Errorf("GRD-D5 signing out sends the browser to %q", out.to)
		}
		v.hasNothingFromBefore(s, "long gone")
	})
	t.Run("without one nothing is said about it", func(t *testing.T) {
		t.Parallel()
		r, _ := testRouter(t)
		v := newVisitor(t, r)
		in := v.signIn(v.get("/admin/login"), "admin", "admin")
		out := v.post("/admin/logout", nil)
		for what, a := range map[string]answer{"in": in, "out": out} {
			if len(a.cookies) != 1 || a.cookies[0].Name != "formward_session" {
				t.Errorf("GRD-D5 signing %s sets the cookies %v, want formward_session alone", what, a.cookies)
			}
		}
	})
}

// TestSigningIn is GRD-AC17, through the real routes.
func TestSigningIn(t *testing.T) {
	t.Parallel()

	t.Run("an app that asks for access gets its answer after a wrong password", func(t *testing.T) {
		t.Parallel()
		r, _ := oauthRouter(t, site, true)
		v := newVisitor(t, r)
		request := askForAccess(t, v)

		wrong := v.signIn(must(t, v.get(must(t, v.get(request), 302).to), 200), "admin", "wrong")
		again := must(t, v.get(must(t, wrong, 302).to), 200)
		if !strings.Contains(again.words, "Invalid username or password.") {
			t.Errorf("GRD-AC17 the page after a wrong password does not say so")
		}
		in := must(t, v.signIn(again, "admin", "admin"), 302)
		if in.to != request {
			t.Fatalf("GRD-AC17 after signing in the browser goes to %q\nwant the app's request %q", in.to, request)
		}
		if page := must(t, v.get(in.to), 200); !strings.Contains(page.words, "Assistant") {
			t.Errorf("GRD-AC17 the page is not the app's request: %.200s", page.words)
		}
	})

	for name, next := range map[string]string{
		"another website":                 "https://evil.example/admin",
		"another website, no scheme":      "//evil.example/",
		"another website, by a backslash": `/\evil.example`,
		"another website, by two":         `\\evil.example`,
		"another website, coded":          "/%5cevil.example",
		"another website, after a tab":    "/\t/evil.example",
		"another website, by a script":    "javascript:alert(1)",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r, _ := testRouter(t)
			v := newVisitor(t, r)
			page := must(t, v.get("/admin/login?next="+url.QueryEscape(next)), 200)
			if strings.Contains(page.body, "evil.example") || strings.Contains(page.body, "alert(1)") {
				t.Errorf("GRD-AC17 the sign-in page carries %q along", next)
			}
			if in := v.signIn(page, "admin", "admin"); in.to != "/admin/forms" {
				t.Errorf("GRD-AC17 after signing in the browser goes to %q, want /admin/forms", in.to)
			}
		})
	}
}

// TestAPasswordChangedWithoutANewSession is F2-R3: what the password page did is
// said on the sign-in page it leads to, once, and the new password signs in.
func TestAPasswordChangedWithoutANewSession(t *testing.T) {
	t.Parallel()
	const says, changed = "Your password was changed. Sign in with the new one.", "password was changed"
	r, s := testRouter(t)
	v := admin(t, r)
	if _, err := s.DB().Exec("CREATE TRIGGER refuse BEFORE INSERT ON sessions BEGIN SELECT RAISE(ABORT, 'refused'); END"); err != nil {
		t.Fatal(err)
	}
	a := must(t, v.post("/admin/account/password", url.Values{
		"current_password": {"admin"}, "new_password": {"a long password"}, "confirm_password": {"a long password"}}), 302)
	page := must(t, v.get(a.to), 200)
	if !strings.Contains(page.words, says) {
		t.Errorf("F2-R3 %s does not say %q: %.300s", a.to, says, page.words)
	}
	if _, err := s.DB().Exec("DROP TRIGGER refuse"); err != nil {
		t.Fatal(err)
	}
	in := must(t, v.signIn(page, "admin", "a long password"), 302)
	if first := must(t, v.get(in.to), 200); strings.Contains(first.words, changed) {
		t.Errorf("F2-R3 %s, after signing in, still says that the password was changed", in.to)
	}
}

// TestEachPageBeforeTheAppHasAHeading is U6: who hears a page finds what it is for by
// its first heading.
func TestEachPageBeforeTheAppHasAHeading(t *testing.T) {
	t.Parallel()
	r, _ := oauthRouter(t, site, true)
	v := newVisitor(t, r)
	asks := askForAccess(t, v)
	pages := map[string]answer{
		"after a wrong password": v.get("/admin/login?error=1"),
		"after signing out":      v.get("/admin/login?logout=incomplete"),
		"with a new password":    v.get("/admin/login?password=changed"),
		"sign in":                v.get("/admin/login"),
		"sign in, for an app":    v.get(must(t, v.get(asks), 302).to),
	}
	must(t, v.signIn(pages["sign in"], "admin", "admin"), 302)
	pages["an app is approved"] = v.get(asks)
	pages["an app is refused"] = v.get("/oauth/authorize?client_id=nobody")
	for range 6 {
		pages["too many tries"] = newVisitor(t, r).post("/admin/login", url.Values{"username": {"admin"}, "password": {"wrong"}})
	}
	for what, a := range pages {
		first := ""
		for _, el := range a.elements {
			if first == "" && regexp.MustCompile(`^h[1-6]$`).MatchString(el.name) {
				first = el.name
			}
		}
		if first != "h1" || mainHeadings(a) != 1 || !regexp.MustCompile(`(?s)<h1[^>]*>.*?\p{L}.*?</h1>`).MatchString(a.body) {
			t.Errorf("U6 %s (%d): the first heading is %q, and %d are main ones, want one main heading, first", what, a.status, first, mainHeadings(a))
		}
	}
	if a := pages["too many tries"]; a.status != http.StatusTooManyRequests {
		t.Errorf("the last wrong try answered %d", a.status)
	}
}
