package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/barancezayirli/formward/internal/auth"
	"github.com/barancezayirli/formward/internal/flash"
)

// Whoever signs out is signed out in that browser, whatever the database does. When
// the server may still know the session, the page says so.
func TestSigningOutAlwaysSignsTheBrowserOut(t *testing.T) { // T15-AC2, C1
	t.Parallel()
	const stillOpen = "The session could not be ended on the server."
	only := func(which int) func(int) bool { return func(n int) bool { return n == which } }
	for name, trouble := range map[string]struct {
		refuse    func(n int) bool
		undeleted bool
		mustSay   bool // the session is open for certain
	}{
		"no trouble":                          {},
		"nothing can be read":                 {refuse: func(int) bool { return true }, mustSay: true},
		"the first query fails":               {refuse: only(1)},
		"the second query fails":              {refuse: only(2)},
		"the third query fails":               {refuse: only(3)},
		"all can be read and nothing deleted": {undeleted: true, mustSay: true},
	} {
		for _, fromBefore := range []bool{false, true} {
			for _, accept := range []string{"text/html,*/*", "*/*"} {
				t.Run(fmt.Sprintf("%s, a cookie from before %v, accepts %s", name, fromBefore, accept), func(t *testing.T) {
					t.Parallel()
					r, s := testRouter(t)
					v := admin(t, r)
					sessions := []string{v.cookie(auth.CookieName)}
					if fromBefore {
						sessions = append(sessions, v.holdFromBefore(s))
					}
					if trouble.undeleted {
						if _, err := s.DB().Exec("CREATE TRIGGER kept BEFORE DELETE ON sessions BEGIN SELECT RAISE(ABORT, 'zz-disk: read only'); END"); err != nil {
							t.Fatal(err)
						}
					}
					q := watchQueries(t, s)
					req := httptest.NewRequest("POST", site+"/admin/logout", nil)
					req.Header.Set("Accept", accept)
					var out answer
					q.During(trouble.refuse, func() { out = v.send(req) })

					for _, cookie := range []string{auth.CookieName, auth.OldCookieName, flash.OldCookieName} {
						if v.cookie(cookie) != "" {
							t.Errorf("T15-AC2 the browser still has the cookie %s", cookie)
						}
					}
					open := slices.ContainsFunc(sessions, func(session string) bool {
						_, err := s.GetSession(session)
						return err == nil
					})
					if trouble.mustSay && !open {
						t.Fatal("the session has ended: this case has no trouble in it")
					}
					want := "/admin/login"
					if open {
						want = "/admin/login?logout=incomplete"
					}
					if out.status != http.StatusFound || out.to != want {
						t.Fatalf("T15-AC2 it answers %d, to %q; want 302 to %s, as the session is open: %v", out.status, out.to, want, open)
					}
					var page answer
					_ = q.During(trouble.refuse, func() { page = v.get(out.to) })
					if page.status != http.StatusOK || strings.Contains(page.words, stillOpen) != open || strings.Contains(page.body, "zz-disk") {
						t.Errorf("T15-AC2 the sign-in page answers %d %.300q; want it to say that the session is open: %v", page.status, page.words, open)
					}
					if next := v.get("/admin/forms"); next.status != http.StatusFound || !strings.HasPrefix(next.to, "/admin/login") {
						t.Errorf("T15-AC2 when all is well again the browser is signed in: %d to %q", next.status, next.to)
					}
				})
			}
		}
	}
}

// Signing out is the one address that lets go of a session that can't be checked.
// Every other one behind the sign-in keeps it, and says to try again.
func TestOnlySigningOutLetsGoOfASessionThatCantBeChecked(t *testing.T) { // T15-AC2, C1
	t.Parallel()
	r, s := oauthRouter(t, site, true)
	v, stranger := admin(t, r), newVisitor(t, r)
	mine := v.cookie(auth.CookieName)
	type address struct{ method, path string }
	var behind []address
	err := chi.Walk(r, func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		path := strings.NewReplacer("{", "", "}", "", "*", "").Replace(route)
		a := stranger.send(httptest.NewRequest(method, site+path, nil))
		if path != "/admin/login" && a.status == http.StatusFound && strings.HasPrefix(a.to, "/admin/login") {
			behind = append(behind, address{method, path})
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(behind) < 40 || !slices.Contains(behind, address{"POST", "/admin/logout"}) {
		t.Fatalf("only %d addresses need a sign-in: %v", len(behind), behind)
	}
	q := watchQueries(t, s)
	for _, one := range behind {
		v.hold(auth.CookieName, mine)
		var a answer
		q.During(func(int) bool { return true }, func() { a = v.send(httptest.NewRequest(one.method, site+one.path, nil)) })
		status, to, kept := http.StatusServiceUnavailable, "", mine
		if one.path == "/admin/logout" {
			status, to, kept = http.StatusFound, "/admin/login?logout=incomplete", ""
		}
		if got := v.cookie(auth.CookieName); a.status != status || a.to != to || got != kept {
			t.Errorf("T15-AC2 %s %s: %d to %q, the session kept %v; want %d to %q, kept %v", one.method, one.path, a.status, a.to, got == mine, status, to, kept == mine)
		}
	}
}
