package handler

import (
	"bytes"
	"errors"
	"html"
	"log"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/auth"
	"github.com/barancezayirli/formward/internal/ratelimit"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/go-chi/chi/v5"
)

const testSecretKey = "test-secret-key-32-chars-long!!"

func setupAuth(t *testing.T) (*store.Store, *chi.Mux) {
	t.Helper()
	now := time.Now()
	return setupAuthAt(t, &now)
}

// setupAuthAt is setupAuth with a clock that the test moves.
func setupAuthAt(t *testing.T, now *time.Time) (*store.Store, *chi.Mux) {
	t.Helper()
	return setupAuthWith(t, now, func(s *store.Store) AuthStore { return s })
}

// setupAuthWith is setupAuthAt with what signing in sees of the store.
func setupAuthWith(t *testing.T, now *time.Time, seen func(*store.Store) AuthStore) (*store.Store, *chi.Mux) {
	t.Helper()
	s, err := store.New(":memory:")
	if err != nil {
		t.Fatalf("store.New error: %v", err)
	}
	guard := ratelimit.NewLoginGuard(5, 15*time.Minute, func() time.Time { return *now })

	ah := &AuthHandler{
		Store: seen(s),
		Base: Base{
			Nav:       s,
			SecretKey: testSecretKey,
			BaseURL:   "https://example.com",
			Templates: allTemplates(t),
		},
		LoginGuard: guard,
	}

	r := chi.NewRouter()
	r.Get("/admin/login", ah.LoginPage)
	r.Post("/admin/login", ah.LoginSubmit)
	r.Post("/admin/logout", ah.Logout)

	r.Group(func(r chi.Router) {
		r.Use(auth.RequireAuth(s))
		r.Get("/admin/forms", func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
			w.Write([]byte("dashboard"))
		})
	})

	return s, r
}

// trySignIn sends the sign-in form.
func trySignIn(t *testing.T, r http.Handler, username, password string) *httptest.ResponseRecorder {
	t.Helper()
	return sendSignIn(t, r, url.Values{"username": {username}, "password": {password}})
}

// sendSignIn sends the sign-in form with the fields it is given.
func sendSignIn(t *testing.T, r http.Handler, form url.Values) *httptest.ResponseRecorder {
	t.Helper()
	return sendSignInTo(t, r, "/admin/login", form)
}

// sendSignInTo is sendSignIn to an address that says something too.
func sendSignInTo(t *testing.T, r http.Handler, address string, form url.Values) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest("POST", address, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

// signedIn is whether an answer signs the browser in.
func signedIn(w *httptest.ResponseRecorder) bool {
	return slices.ContainsFunc(w.Result().Cookies(), func(c *http.Cookie) bool {
		return c.Name == auth.CookieName && c.Value != "" && c.MaxAge >= 0
	})
}

// TestTheSignInPage is GRD-AC17 and F2-R3: what each state says above the
// fields, auth.signin.1, 3 and 5, and what none of them says yet. Nothing in
// the address is ever shown.
func TestTheSignInPage(t *testing.T) {
	t.Parallel()
	_, r := setupAuth(t)
	const wrong = "Invalid username or password."
	const stays = "The session could not be ended on the server. Sign in and change your password to end it."
	const changed = "Your password was changed. Sign in with the new one."
	for query, says := range map[string]string{
		"": "", "?error=1": wrong, "?logout=incomplete": stays, "?error=<b>&logout=x&next=y": "",
		"?password=changed":                          changed,
		"?password=":                                 "",
		"?password=1":                                "",
		"?password=Changed":                          "",
		"?password=changed%20":                       "",
		"?password=changed%00":                       "",
		"?password=incomplete&logout=changed":        "",
		"?changed=1&error=changed":                   "",
		"?password=Zzaddress":                        "",
		"?password=%3Cb%3EZzaddress%3C/b%3E":         "",
		"?password=Zzaddress&password=changed":       "",
		"?error=Zzaddress&logout=Zzaddress":          "",
		"?username=Zzaddress&message=Zzaddress":      "",
		"?password=changed&username=Zzaddress&x=%22": changed,
	} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest("GET", "/admin/login"+query, nil))
		page := shownText(w.Body.String())
		above, _, _ := strings.Cut(page, "Username")
		for _, message := range []string{wrong, stays, changed} {
			if got := strings.Contains(page, message); got != (message == says) {
				t.Errorf("GRD-AC17 F2-R3 /admin/login%s says %q: %v", query, message, got)
			}
		}
		if !strings.Contains(above, says) {
			t.Errorf("GRD-AC17 F2-R3 /admin/login%s does not say %q above the fields", query, says)
		}
		if strings.Contains(w.Body.String(), "Zzaddress") {
			t.Errorf("F2-R3 /admin/login%s has what the address says on the page", query)
		}
		for _, always := range []string{"Username", "Password", "Log in"} {
			if !strings.Contains(page, always) {
				t.Errorf("GRD-AC17 /admin/login%s has no %q", query, always)
			}
		}
		for _, never := range []string{"Email", "Forgot", "Create an account", "Sign up"} {
			if strings.Contains(page, never) {
				t.Errorf("GRD-R15 /admin/login%s says %q, which is not built yet", query, never)
			}
		}
	}
}

// TestAWrongPasswordAndAnUnknownNameLookTheSame is GRD-AC17: a stranger can't
// find out who has an account.
func TestAWrongPasswordAndAnUnknownNameLookTheSame(t *testing.T) {
	t.Parallel()
	_, r := setupAuth(t)
	pages := map[string]string{}
	for _, username := range []string{"admin", "nobody-here", "", "admin' OR 1=1 --"} {
		w := trySignIn(t, r, username, "wrong")
		if w.Code != http.StatusFound || signedIn(w) {
			t.Fatalf("GRD-AC17 %q: status %d, signed in %v", username, w.Code, signedIn(w))
		}
		page := httptest.NewRecorder()
		r.ServeHTTP(page, httptest.NewRequest("GET", w.Header().Get("Location"), nil))
		pages[username] = w.Header().Get("Location") + "\n" + page.Body.String()
		if !strings.Contains(page.Body.String(), "Invalid username or password.") {
			t.Errorf("GRD-AC17 %q: the page does not say what is wrong", username)
		}
		if pages[username] != pages["admin"] {
			t.Errorf("GRD-AC17 the answer to %q is not the one a real user gets", username)
		}
	}
}

// TestTooManyWrongTries is GRD-AC17, auth.signin.4: the page, and when it ends.
func TestTooManyWrongTries(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	_, r := setupAuthAt(t, &now)

	for range 4 {
		trySignIn(t, r, "admin", "wrong")
	}
	if w := trySignIn(t, r, "admin", "admin"); !signedIn(w) {
		t.Fatalf("GRD-AC17 four wrong tries and the right password: %d, want signed in", w.Code)
	}
	for range 5 { // The right one started the count again.
		trySignIn(t, r, "admin", "wrong")
	}
	fifth := now
	for _, tc := range []struct {
		after time.Duration
		in    bool
	}{{0, false}, {15*time.Minute - time.Second, false}, {15 * time.Minute, true}} {
		now = fifth.Add(tc.after)
		w := trySignIn(t, r, "admin", "admin")
		if tc.in {
			if w.Code != http.StatusFound || !signedIn(w) {
				t.Errorf("GRD-AC17 the right password %v after the fifth wrong try: %d, want signed in", tc.after, w.Code)
			}
			continue
		}
		if w.Code != http.StatusTooManyRequests || signedIn(w) {
			t.Errorf("GRD-AC17 the right password %v after the fifth wrong try: %d, signed in %v; want 429 and nobody", tc.after, w.Code, signedIn(w))
		}
		if got := w.Header().Get("Content-Type"); !strings.HasPrefix(got, "text/html") || !strings.Contains(w.Body.String(), "/static/app.css") {
			t.Errorf("GRD-AC17 the answer is %q without the look, want a page", got)
		}
		if page := shownText(w.Body.String()); !strings.Contains(page, "15 minutes") {
			t.Errorf("GRD-AC17 the page does not say to wait 15 minutes: %.200q", page)
		}
	}
}

// steps is a store where something happens right after one of its calls
// succeeds: what another browser, or a command, does between two steps of a
// request. checked is for each time a password was right, in order, and changed
// for when a new one was stored; what has happened is no longer there.
type steps struct {
	*store.Store
	before  func() // right before the first password is checked
	checked []func()
	changed func()
}

func (s *steps) CheckPassword(username, password string) (store.User, error) {
	if s.before != nil {
		next := s.before
		s.before = nil
		next()
	}
	u, err := s.Store.CheckPassword(username, password)
	if err == nil && len(s.checked) > 0 {
		next := s.checked[0]
		s.checked = s.checked[1:]
		next()
	}
	return u, err
}

func (s *steps) ChangePassword(u store.User, newPassword string) (store.User, error) {
	changed, err := s.Store.ChangePassword(u, newPassword)
	if err == nil && s.changed != nil {
		next := s.changed
		s.changed = nil
		next()
	}
	return changed, err
}

// exec runs one statement a test needs, straight on the database.
func exec(t *testing.T, s *store.Store, statement string) {
	t.Helper()
	if _, err := s.DB().Exec(statement); err != nil {
		t.Fatalf("%s: %v", statement, err)
	}
}

func countSessions(t *testing.T, s *store.Store) int {
	t.Helper()
	var n int
	if err := s.DB().QueryRow("SELECT COUNT(*) FROM sessions").Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// TestAPasswordChangedWhileSigningInIsAWrongOne is F2-R1: it was right when it
// was checked, and by the time the session is asked for it is not the stored
// one. The answer is a wrong password's, and it counts as one.
func TestAPasswordChangedWhileSigningInIsAWrongOne(t *testing.T) {
	t.Parallel()
	const old, second, third = "the first passphrase", "the second passphrase", "the third passphrase"
	change := func(t *testing.T, s *store.Store, id, password string) {
		t.Helper()
		if err := s.UpdatePassword(id, password); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		name    string
		between func(t *testing.T, s *store.Store, id string)
	}{
		{"changed", func(t *testing.T, s *store.Store, id string) { change(t, s, id, second) }},
		{"changed twice", func(t *testing.T, s *store.Store, id string) {
			change(t, s, id, second)
			change(t, s, id, third)
		}},
		{"the person is deleted", func(t *testing.T, s *store.Store, id string) {
			t.Helper()
			if err := s.DeleteUser(id); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		t.Run("F2-R1 "+tc.name, func(t *testing.T) {
			t.Parallel()
			now := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
			between := &steps{}
			s, r := setupAuthWith(t, &now, func(s *store.Store) AuthStore {
				between.Store = s
				return between
			})
			if err := s.CreateUser("ada", old); err != nil {
				t.Fatal(err)
			}
			ada, err := s.GetUserByUsername("ada")
			if err != nil {
				t.Fatal(err)
			}
			for range 4 {
				trySignIn(t, r, "ada", "wrong")
			}
			between.checked = []func(){func() { tc.between(t, s, ada.ID) }}

			w := sendSignIn(t, r, url.Values{"username": {"ada"}, "password": {old}, "next": {"/admin/tokens"}})

			if len(between.checked) != 0 {
				t.Fatal("the password was not checked, so nothing happened after it")
			}
			const refused = "/admin/login?error=1&next=%2Fadmin%2Ftokens"
			if got := w.Header().Get("Location"); w.Code != http.StatusFound || got != refused || signedIn(w) {
				t.Errorf("the answer is %d to %q, signed in %v; want 302 to %q and nobody", w.Code, got, signedIn(w), refused)
			}
			if n := countSessions(t, s); n != 0 {
				t.Errorf("%d sessions are stored, want none", n)
			}
			if w := trySignIn(t, r, "admin", "admin"); w.Code != http.StatusTooManyRequests {
				t.Errorf("after four wrong tries and this one the answer is %d, want 429: it counts as the fifth", w.Code)
			}
		})
	}
}

// troubles are the two places where the database can fail a sign-in, with how
// it comes back. The reason is the database's own.
var troubles = []struct{ name, breaks, mends, reason string }{
	{"the password cannot be checked", "ALTER TABLE users RENAME TO away", "ALTER TABLE away RENAME TO users", "no such table"},
	{"the session cannot be stored", "CREATE TRIGGER refuse BEFORE INSERT ON sessions BEGIN SELECT RAISE(ABORT, 'no room'); END",
		"DROP TRIGGER refuse", "no room"},
}

const somethingWentWrong = "Something went wrong. Try again."

// typedIn is what a page has in one of its fields, and whether it has the field.
func typedIn(page, name string) (string, bool) {
	m := regexp.MustCompile(`<input\b[^>]*\bname="` + name + `"[^>]*\bvalue="([^"]*)"`).FindStringSubmatch(page)
	if m == nil {
		return "", false
	}
	return html.UnescapeString(m[1]), true
}

// TestASignInTheDatabaseFailsSaysSo is F2-R2: the page says that something went
// wrong and keeps what was typed but the password, the reason is logged with
// neither, and pressing the button again once the database is back signs in.
func TestASignInTheDatabaseFailsSaysSo(t *testing.T) {
	// Not parallel: it swaps the global log output.
	const username, password = `zzgrete" onfocus="x"><b>`, "zztyped passphrase"
	const request = "/oauth/authorize?client_id=c&state=a%26b"
	for _, tc := range troubles {
		for _, on := range []struct{ name, next, kept string }{
			{"on the way to an app's request", request, request}, {"on the way to nowhere", "", ""}, {"on the way to another website", "//evil.example/", ""},
		} {
			t.Run("F2-R2 "+tc.name+", "+on.name, func(t *testing.T) {
				s, r := setupAuth(t)
				if err := s.CreateUser(username, password); err != nil {
					t.Fatal(err)
				}
				exec(t, s, tc.breaks)
				var logged bytes.Buffer
				log.SetOutput(&logged)
				t.Cleanup(func() { log.SetOutput(os.Stderr) })

				w := sendSignIn(t, r, url.Values{"username": {username}, "password": {password}, "next": {on.next}})

				body := w.Body.String()
				if got := w.Header().Get("Content-Type"); w.Code != http.StatusInternalServerError || !strings.HasPrefix(got, "text/html") || signedIn(w) {
					t.Errorf("the answer is %d, %q, signed in %v; want 500, a page and nobody", w.Code, got, signedIn(w))
				}
				page := shownText(body)
				above, _, _ := strings.Cut(page, "Username")
				if !strings.Contains(above, somethingWentWrong) {
					t.Errorf("the page does not say %q above the fields: %.300q", somethingWentWrong, page)
				}
				for _, never := range []string{"Invalid username or password.", "Too many failed attempts", tc.reason} {
					if strings.Contains(page, never) {
						t.Errorf("the page says %q", never)
					}
				}
				if got, _ := typedIn(body, "username"); got != username {
					t.Errorf("the name in the field is %q, want %q as it was typed", got, username)
				}
				if got, _ := typedIn(body, "next"); got != on.kept {
					t.Errorf("the page carries %q along, want %q", got, on.kept)
				}
				for _, where := range []struct{ name, text string }{{"the page", body}, {"the address", w.Header().Get("Location")}, {"the log", logged.String()}} {
					if strings.Contains(where.text, password) || strings.Contains(where.text, url.QueryEscape(password)) {
						t.Errorf("the password is in %s", where.name)
					}
				}
				if strings.Contains(logged.String(), "zzgrete") {
					t.Errorf("the name is in the log:\n%s", logged.String())
				}
				if !strings.Contains(logged.String(), tc.reason) {
					t.Errorf("the reason %q is not logged:\n%s", tc.reason, logged.String())
				}

				exec(t, s, tc.mends)
				if n := countSessions(t, s); n != 0 {
					t.Errorf("%d sessions are stored, want none", n)
				}
				again := url.Values{"password": {password}}
				for _, field := range []string{"username", "next"} {
					if typed, there := typedIn(body, field); there {
						again.Set(field, typed)
					}
				}
				to := on.kept
				if to == "" {
					to = "/admin/forms"
				}
				if w := sendSignIn(t, r, again); w.Header().Get("Location") != to || !signedIn(w) {
					t.Errorf("the button pressed again: %d to %q, signed in %v; want signed in and on to %q", w.Code, w.Header().Get("Location"), signedIn(w), to)
				}
			})
		}
	}
}

// TestATroubleWithTheDatabaseIsNoWrongTry is F2-R2: it neither counts toward the
// 15 minutes nor lets anybody out of them.
func TestATroubleWithTheDatabaseIsNoWrongTry(t *testing.T) {
	t.Parallel()
	for _, tc := range troubles {
		t.Run("F2-R2 "+tc.name, func(t *testing.T) {
			t.Parallel()
			s, r := setupAuth(t)
			for range 4 {
				trySignIn(t, r, "admin", "wrong")
			}
			exec(t, s, tc.breaks)
			for n := range 6 {
				if w := trySignIn(t, r, "admin", "admin"); w.Code != http.StatusInternalServerError {
					t.Fatalf("try %d while the database fails: %d, want 500", n+1, w.Code)
				}
			}
			exec(t, s, tc.mends)
			if w := trySignIn(t, r, "admin", "admin"); !signedIn(w) {
				t.Fatalf("the right password after four wrong tries and the trouble: %d, want signed in", w.Code)
			}

			for range 5 {
				trySignIn(t, r, "admin", "wrong")
			}
			exec(t, s, tc.breaks)
			if w := trySignIn(t, r, "admin", "admin"); w.Code != http.StatusTooManyRequests {
				t.Errorf("after five wrong tries, while the database fails: %d, want 429", w.Code)
			}
			exec(t, s, tc.mends)
			if w := trySignIn(t, r, "admin", "admin"); w.Code != http.StatusTooManyRequests {
				t.Errorf("after five wrong tries, when the database is back: %d, want 429", w.Code)
			}
		})
	}

	for _, tc := range troubles {
		t.Run("F2-R2 wrong tries still count after it: "+tc.name, func(t *testing.T) {
			t.Parallel()
			s, r := setupAuth(t)
			for range 4 {
				trySignIn(t, r, "admin", "wrong")
			}
			exec(t, s, tc.breaks)
			if w := trySignIn(t, r, "admin", "admin"); w.Code != http.StatusInternalServerError {
				t.Errorf("while the database fails: %d, want 500", w.Code)
			}
			exec(t, s, tc.mends)
			trySignIn(t, r, "admin", "wrong")
			if w := trySignIn(t, r, "admin", "admin"); w.Code != http.StatusTooManyRequests {
				t.Errorf("after the fifth wrong try: %d, want 429", w.Code)
			}
		})
	}
}

// TestASignInThatWasSentSaysOnlyWhatItFound is F2-R3: what the address says is
// for the page a redirect leads to. The answer to the form is about the form.
func TestASignInThatWasSentSaysOnlyWhatItFound(t *testing.T) {
	t.Parallel()
	const address = "/admin/login?error=1&logout=incomplete&password=changed"
	const locked = "Too many failed attempts. Try again in 15 minutes."
	messages := []string{locked, somethingWentWrong, "Invalid username or password.",
		"The session could not be ended on the server.", "Your password was changed."}
	form := url.Values{"username": {"admin"}, "password": {"admin"}, "next": {"/admin/tokens"}}
	only := func(t *testing.T, w *httptest.ResponseRecorder, status int, says string) {
		t.Helper()
		if w.Code != status {
			t.Errorf("the answer is %d, want %d", w.Code, status)
		}
		page := shownText(w.Body.String())
		for _, message := range messages {
			if got := strings.Contains(page, message); got != (message == says) {
				t.Errorf("the page says %q: %v", message, got)
			}
		}
		if next, _ := typedIn(w.Body.String(), "next"); next != "/admin/tokens" {
			t.Errorf("the page carries %q along, want /admin/tokens", next)
		}
	}
	for _, tc := range troubles {
		t.Run("F2-R3 "+tc.name, func(t *testing.T) {
			t.Parallel()
			s, r := setupAuth(t)
			exec(t, s, tc.breaks)
			only(t, sendSignInTo(t, r, address, form), http.StatusInternalServerError, somethingWentWrong)
		})
	}
	t.Run("F2-R3 too many wrong tries", func(t *testing.T) {
		t.Parallel()
		_, r := setupAuth(t)
		for range 5 {
			trySignIn(t, r, "admin", "wrong")
		}
		only(t, sendSignInTo(t, r, address, form), http.StatusTooManyRequests, locked)
	})
	t.Run("F2-R3 a wrong password", func(t *testing.T) {
		t.Parallel()
		_, r := setupAuth(t)
		w := sendSignInTo(t, r, address, url.Values{"username": {"admin"}, "password": {"wrong"}})
		if got := w.Header().Get("Location"); w.Code != http.StatusFound || got != "/admin/login?error=1" {
			t.Errorf("the answer is %d to %q, want 302 to /admin/login?error=1", w.Code, got)
		}
	})
}

// TestADatabaseThatFailsTellsNobodyWhoHasAnAccount is F2-R2, for a stranger who
// tries names while the passwords cannot be read.
func TestADatabaseThatFailsTellsNobodyWhoHasAnAccount(t *testing.T) {
	t.Parallel()
	s, r := setupAuth(t)
	exec(t, s, troubles[0].breaks)
	pages := map[string]string{}
	for _, username := range []string{"admin", "zznobody"} {
		w := trySignIn(t, r, username, "wrong")
		if w.Code != http.StatusInternalServerError || !strings.Contains(shownText(w.Body.String()), somethingWentWrong) {
			t.Errorf("F2-R2 %s: the answer is %d without %q", username, w.Code, somethingWentWrong)
		}
		pages[username] = strings.ReplaceAll(w.Body.String(), `value="`+username+`"`, `value=""`)
	}
	if pages["admin"] != pages["zznobody"] {
		t.Error("F2-R2 the page for a name that has an account is not the one for a name that has none")
	}
}

func TestLoginPageReturns200(t *testing.T) {
	t.Parallel()
	_, r := setupAuth(t)
	req := httptest.NewRequest("GET", "/admin/login", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want 200", w.Code)
	}
}

func TestLoginPageErrorParam(t *testing.T) {
	t.Parallel()
	_, r := setupAuth(t)
	req := httptest.NewRequest("GET", "/admin/login?error=1", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want 200", w.Code)
	}
	if !strings.Contains(w.Body.String(), "Invalid username or password") {
		t.Error("error message not rendered")
	}
}

func TestLoginSubmitValidCredentials(t *testing.T) {
	t.Parallel()
	_, r := setupAuth(t)
	form := url.Values{"username": {"admin"}, "password": {"admin"}}
	req := httptest.NewRequest("POST", "/admin/login", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusFound {
		t.Errorf("status = %d, want 302", w.Code)
	}
	if loc := w.Header().Get("Location"); loc != "/admin/forms" {
		t.Errorf("Location = %q, want /admin/forms", loc)
	}
	found := false
	for _, c := range w.Result().Cookies() {
		if c.Name == auth.CookieName {
			found = true
		}
	}
	if !found {
		t.Error("session cookie not set")
	}
}

func TestLoginSubmitWrongPassword(t *testing.T) {
	t.Parallel()
	_, r := setupAuth(t)
	form := url.Values{"username": {"admin"}, "password": {"wrong"}}
	req := httptest.NewRequest("POST", "/admin/login", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusFound {
		t.Errorf("status = %d, want 302", w.Code)
	}
	if loc := w.Header().Get("Location"); loc != "/admin/login?error=1" {
		t.Errorf("Location = %q, want /admin/login?error=1", loc)
	}
	for _, c := range w.Result().Cookies() {
		if c.Name == auth.CookieName {
			t.Error("session cookie set on failed login")
		}
	}
}

func TestLoginSubmitWrongUsername(t *testing.T) {
	t.Parallel()
	_, r := setupAuth(t)
	form := url.Values{"username": {"nonexistent"}, "password": {"admin"}}
	req := httptest.NewRequest("POST", "/admin/login", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusFound {
		t.Errorf("status = %d, want 302", w.Code)
	}
	if loc := w.Header().Get("Location"); loc != "/admin/login?error=1" {
		t.Errorf("Location = %q, want /admin/login?error=1", loc)
	}
	for _, c := range w.Result().Cookies() {
		if c.Name == auth.CookieName {
			t.Error("session cookie set on failed login")
		}
	}
}

// TestAPasswordStoredByVersion130StillSignsIn is T1-AC3. Both passwords were
// stored by the published 1.3.0 program itself, at strength 12: one by its
// `user add`, one by the seed of its first admin, which is shorter than the
// minimum of 12 characters a new password has to have.
func TestAPasswordStoredByVersion130StillSignsIn(t *testing.T) {
	t.Parallel()
	const (
		long  = "$2a$12$xbs4An84C3EiAeVV5WeW1eia69vqhID.Cg.l6F3quL.rtw2YiyuW." // made-up-old-passphrase
		short = "$2a$12$tfI/TnMb16cXnGXTTs630OpyZx8Jq4yFWJuCLPlavrexOtA/5pTd6" // admin
	)
	for _, tc := range []struct {
		name, stored, typed string
		signedIn            bool
	}{
		{"T1-AC3 the right password signs in", long, "made-up-old-passphrase", true},
		{"T1-AC3 a wrong password is refused", long, "made-up-old-passphrasf", false},
		{"T1-AC3 a password shorter than today's minimum signs in", short, "admin", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			s, r := setupAuth(t)
			if _, err := s.DB().Exec("UPDATE users SET password = ? WHERE username = 'admin'", tc.stored); err != nil {
				t.Fatal(err)
			}

			form := url.Values{"username": {"admin"}, "password": {tc.typed}}
			req := httptest.NewRequest("POST", "/admin/login", strings.NewReader(form.Encode()))
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			answer := httptest.NewRecorder()
			r.ServeHTTP(answer, req)

			// Signed in means the next page opens, with whatever cookies the
			// answer gave.
			req = httptest.NewRequest("GET", "/admin/forms", nil)
			for _, c := range answer.Result().Cookies() {
				req.AddCookie(c)
			}
			page := httptest.NewRecorder()
			r.ServeHTTP(page, req)

			wantNext, wantPage := "/admin/forms", http.StatusOK
			if !tc.signedIn {
				wantNext, wantPage = "/admin/login?error=1", http.StatusFound
			}
			if next := answer.Header().Get("Location"); answer.Code != http.StatusFound || next != wantNext {
				t.Errorf("signing in answered %d to %q, want 302 to %q", answer.Code, next, wantNext)
			}
			if page.Code != wantPage {
				t.Errorf("the forms page then answered %d, want %d", page.Code, wantPage)
			}

			var stored string
			if err := s.DB().QueryRow("SELECT password FROM users WHERE username = 'admin'").Scan(&stored); err != nil {
				t.Fatal(err)
			}
			if stored != tc.stored {
				t.Errorf("the stored password was rewritten to %q", stored)
			}
		})
	}
}

func TestLoginSubmitLockout(t *testing.T) {
	t.Parallel()
	_, r := setupAuth(t)
	form := url.Values{"username": {"admin"}, "password": {"wrong"}}
	for i := 0; i < 5; i++ {
		req := httptest.NewRequest("POST", "/admin/login", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
	}
	req := httptest.NewRequest("POST", "/admin/login", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusTooManyRequests {
		t.Errorf("status = %d, want 429", w.Code)
	}
}

func TestLogout(t *testing.T) {
	t.Parallel()
	_, r := setupAuth(t)
	req := httptest.NewRequest("POST", "/admin/logout", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusFound {
		t.Errorf("status = %d, want 302", w.Code)
	}
	if loc := w.Header().Get("Location"); loc != "/admin/login" {
		t.Errorf("Location = %q, want /admin/login", loc)
	}
	for _, c := range w.Result().Cookies() {
		if c.Name == auth.CookieName && c.MaxAge == -1 {
			return
		}
	}
	t.Error("session cookie not cleared")
}

func TestAdminGuardNoCookie(t *testing.T) {
	t.Parallel()
	_, r := setupAuth(t)
	req := httptest.NewRequest("GET", "/admin/forms", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusFound {
		t.Errorf("status = %d, want 302", w.Code)
	}
	// The page it asked for rides along, so signing in lands back on it.
	if loc := w.Header().Get("Location"); loc != "/admin/login?next=%2Fadmin%2Fforms" {
		t.Errorf("Location = %q, want /admin/login?next=%%2Fadmin%%2Fforms", loc)
	}
}

func TestAdminGuardValidCookie(t *testing.T) {
	t.Parallel()
	s, r := setupAuth(t)
	admin, _ := s.GetUserByUsername("admin")
	token, _ := s.CreateSession(admin, 30*24*time.Hour)
	cookie := auth.CreateSessionCookie(token, "https://example.com")
	req := httptest.NewRequest("GET", "/admin/forms", nil)
	req.AddCookie(cookie)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want 200", w.Code)
	}
}

func TestAdminGuardTamperedCookie(t *testing.T) {
	t.Parallel()
	s, r := setupAuth(t)
	admin, _ := s.GetUserByUsername("admin")
	token, _ := s.CreateSession(admin, 30*24*time.Hour)
	cookie := auth.CreateSessionCookie(token, "https://example.com")
	cookie.Value += "tampered"
	req := httptest.NewRequest("GET", "/admin/forms", nil)
	req.AddCookie(cookie)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusFound {
		t.Errorf("status = %d, want 302", w.Code)
	}
}

// failingSessionStore deletes nothing and says so. With only set, that one
// session alone can't be deleted.
type failingSessionStore struct {
	AuthStore
	err  error
	only string
}

func (f failingSessionStore) DeleteSession(token string) error {
	if f.only != "" && token != f.only {
		return f.AuthStore.DeleteSession(token)
	}
	return f.err
}

// TestLogoutSaysSoWhenTheSessionSurvives is the regression test for a silent
// security failure.
//
// Logout called DeleteSession and discarded the error. The cookie was cleared
// either way, so the operator saw a completely normal logout — while the session
// row survived and RequireAuth kept accepting that token for up to 30 days.
// Anyone holding it (a shared machine, a captured cookie, a browser backup)
// stayed authenticated, and nothing anywhere said otherwise.
//
// Clearing the cookie is still right on the failure path — it is strictly better
// than leaving it — but it must not be the whole response, because it is the part
// that makes the failure invisible.
func TestLogoutSaysSoWhenTheSessionSurvives(t *testing.T) {
	t.Parallel()
	s, _ := setupAuth(t)

	ah := &AuthHandler{
		Store: failingSessionStore{AuthStore: s, err: errors.New("database is unavailable")},
		Base:  Base{Nav: s, SecretKey: testSecretKey, BaseURL: "https://example.com"},
	}

	admin, err := s.GetUserByUsername("admin")
	if err != nil {
		t.Fatalf("admin user: %v", err)
	}
	token, err := s.CreateSession(admin, 30*24*time.Hour)
	if err != nil {
		t.Fatalf("create session: %v", err)
	}

	req := httptest.NewRequest("POST", "/admin/logout", nil)
	req.AddCookie(auth.CreateSessionCookie(token, "https://example.com"))
	w := httptest.NewRecorder()
	ah.Logout(w, req)

	// The cookie must still be cleared: it costs nothing and it is the only part
	// of the logout that definitely worked.
	cleared := false
	for _, c := range w.Result().Cookies() {
		if c.Name == auth.CookieName && c.MaxAge < 0 {
			cleared = true
		}
	}
	if !cleared {
		t.Error("the session cookie was not cleared; a failed delete must not also " +
			"leave the browser holding the token")
	}

	// And it must not look like a clean logout.
	loc := w.Header().Get("Location")
	if loc == "/admin/login" {
		t.Fatal("a failed logout redirected exactly like a successful one.\n" +
			"The session is still valid on the server for up to 30 days and the " +
			"operator has no way to know, so they cannot change their password in " +
			"response.")
	}
	if !strings.Contains(loc, "logout=incomplete") {
		t.Errorf("Location = %q, want the incomplete-logout signal", loc)
	}
}

// TestLogoutWithACookieFromBeforeSaysSoWhenEitherSessionSurvives is GRD-D5: the
// other one still ends, and the browser keeps neither.
func TestLogoutWithACookieFromBeforeSaysSoWhenEitherSessionSurvives(t *testing.T) {
	t.Parallel()
	for _, survives := range []string{auth.CookieName, auth.OldCookieName} {
		t.Run(survives, func(t *testing.T) {
			t.Parallel()
			s, _ := setupAuth(t)
			admin, err := s.GetUserByUsername("admin")
			if err != nil {
				t.Fatal(err)
			}
			req := httptest.NewRequest("POST", "/admin/logout", nil)
			tokens := map[string]string{}
			for _, name := range []string{auth.CookieName, auth.OldCookieName} {
				if tokens[name], err = s.CreateSession(admin, time.Hour); err != nil {
					t.Fatal(err)
				}
				req.AddCookie(&http.Cookie{Name: name, Value: tokens[name]})
			}
			ah := &AuthHandler{
				Store: failingSessionStore{AuthStore: s, err: errors.New("database is unavailable"), only: tokens[survives]},
				Base:  Base{Nav: s, SecretKey: testSecretKey, BaseURL: "https://example.com"},
			}
			w := httptest.NewRecorder()
			ah.Logout(w, req)

			if loc := w.Header().Get("Location"); !strings.Contains(loc, "logout=incomplete") {
				t.Errorf("GRD-D5 Location = %q, want the incomplete-logout signal", loc)
			}
			for name, token := range tokens {
				if !slices.ContainsFunc(w.Result().Cookies(), func(c *http.Cookie) bool { return c.Name == name && c.MaxAge < 0 }) {
					t.Errorf("GRD-D5 the browser keeps %s", name)
				}
				if _, err := s.GetSession(token); name != survives && err == nil {
					t.Errorf("GRD-D5 the session in %s was not ended", name)
				}
			}
		})
	}
}

// TestLogoutSucceedsQuietly is the other half: the normal path must not start
// warning people for no reason, or the warning stops meaning anything.
func TestLogoutSucceedsQuietly(t *testing.T) {
	t.Parallel()
	s, _ := setupAuth(t)
	ah := &AuthHandler{
		Store: s,
		Base:  Base{Nav: s, SecretKey: testSecretKey, BaseURL: "https://example.com"},
	}

	admin, _ := s.GetUserByUsername("admin")
	token, err := s.CreateSession(admin, 30*24*time.Hour)
	if err != nil {
		t.Fatalf("create session: %v", err)
	}

	req := httptest.NewRequest("POST", "/admin/logout", nil)
	req.AddCookie(auth.CreateSessionCookie(token, "https://example.com"))
	w := httptest.NewRecorder()
	ah.Logout(w, req)

	if loc := w.Header().Get("Location"); loc != "/admin/login" {
		t.Errorf("Location = %q, want a clean /admin/login", loc)
	}
	// And the session really is gone.
	if _, err := s.GetSession(token); err == nil {
		t.Error("the session still resolves to a user after a successful logout")
	}
}

// TestLoginPageRendersTheIncompleteLogoutWarning closes the seam, not just the
// handler's half of it.
//
// Logout signals a failed invalidation with ?logout=incomplete, and LoginPage
// turns that into LogoutIncomplete. None of that reaches the operator unless the
// real template renders the field — and a warning nobody sees is the same as no
// warning, which is the state this whole fix exists to leave behind.
//
// This repo has shipped that exact shape twice: a template posting a field name
// no handler read, and a Degraded flag the template could not reach. Both halves
// were individually correct; nothing owned the join.
func TestLoginPageRendersTheIncompleteLogoutWarning(t *testing.T) {
	t.Parallel()

	tmpl := standaloneTemplate(t, "login.html")

	// Whitespace-normalised, because the copy wraps across lines in the template
	// and an assertion that breaks on re-indentation is a test that fails for the
	// wrong reason.
	render := func(data LoginData) string {
		var buf bytes.Buffer
		if err := tmpl.Execute(&buf, data); err != nil {
			t.Fatalf("executing login.html: %v", err)
		}
		return strings.Join(strings.Fields(buf.String()), " ")
	}

	warned := render(LoginData{LogoutIncomplete: true})
	if !strings.Contains(warned, "could not be ended on the server") {
		t.Error("login.html renders nothing for LogoutIncomplete.\n" +
			"The handler sets it, the redirect carries it, and the operator still " +
			"never learns their session is live.")
	}
	// It must say what to do, not merely that something failed.
	if !strings.Contains(warned, "change your password") {
		t.Error("the warning does not tell the operator to change their password, " +
			"which is the only action that revokes the session that is still valid")
	}

	if quiet := render(LoginData{}); strings.Contains(quiet, "could not be ended on the server") {
		t.Error("the warning renders on an ordinary login, so it will be ignored " +
			"by the time it matters")
	}
}

// The OAuth authorize endpoint sends a signed-out operator through login and
// needs them back afterwards, so login takes a next. It is an open redirect
// waiting to happen, and these rows are the ways it happens: each is a value
// urlsafe.RelativePath has refused before, for a bypass someone found.
func TestLoginSubmitFollowsOnlyALocalNext(t *testing.T) {
	t.Parallel()

	const authorize = "/oauth/authorize?client_id=c&redirect_uri=https%3A%2F%2Fclient.example%2Fcb&state=s"
	cases := []struct {
		name string
		next string
		want string
	}{
		{"absent", "", "/admin/forms"},
		{"the authorize request", authorize, authorize},
		{"another admin page", "/admin/tokens", "/admin/tokens"},
		{"absolute url", "https://evil.example/", "/admin/forms"},
		{"protocol-relative", "//evil.example/", "/admin/forms"},
		{"encoded backslashes", "/%5c%5cevil.example", "/admin/forms"},
		{"backslash produced by path.Clean", `/../\evil.example`, "/admin/forms"},
		{"javascript", "javascript:alert(1)", "/admin/forms"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, r := setupAuth(t)
			form := url.Values{"username": {"admin"}, "password": {"admin"}, "next": {tc.next}}
			req := httptest.NewRequest("POST", "/admin/login", strings.NewReader(form.Encode()))
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			if loc := w.Header().Get("Location"); loc != tc.want {
				t.Errorf("Location = %q, want %q", loc, tc.want)
			}
		})
	}
}

// A mistyped password must not lose the authorization the operator was in the
// middle of; it comes back on the error redirect, and only if it is local.
func TestLoginSubmitKeepsNextAcrossAFailedAttempt(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name, next, want string
	}{
		{"local next survives", "/oauth/authorize?client_id=c", "/admin/login?error=1&next=%2Foauth%2Fauthorize%3Fclient_id%3Dc"},
		{"hostile next is dropped", "//evil.example/", "/admin/login?error=1"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, r := setupAuth(t)
			form := url.Values{"username": {"admin"}, "password": {"wrong"}, "next": {tc.next}}
			req := httptest.NewRequest("POST", "/admin/login", strings.NewReader(form.Encode()))
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			if loc := w.Header().Get("Location"); loc != tc.want {
				t.Errorf("Location = %q, want %q", loc, tc.want)
			}
		})
	}
}

func TestLoginPageCarriesOnlyALocalNext(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name, next string
		want       bool
	}{
		{"local", "/oauth/authorize?client_id=c", true},
		{"hostile", "//evil.example/", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, r := setupAuth(t)
			req := httptest.NewRequest("GET", "/admin/login?next="+url.QueryEscape(tc.next), nil)
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			got := strings.Contains(w.Body.String(), `name="next"`)
			if got != tc.want {
				t.Errorf("next field rendered = %v, want %v; body: %s", got, tc.want, w.Body.String())
			}
		})
	}
}
