package handler

import (
	"bytes"
	"errors"
	"html/template"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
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
	s, err := store.New(":memory:")
	if err != nil {
		t.Fatalf("store.New error: %v", err)
	}
	now := time.Now()
	guard := ratelimit.NewLoginGuard(5, 15*time.Minute, func() time.Time { return now })

	loginTmpl := template.Must(template.New("login.html").Parse(
		`<!DOCTYPE html><html><body>` +
			`{{if .LoginError}}<p>Invalid username or password</p>{{end}}` +
			`<form method="POST" action="/admin/login">` +
			`{{if .Next}}<input type="hidden" name="next" value="{{.Next}}">{{end}}` +
			`<input name="username"><input name="password" type="password">` +
			`<button type="submit">Log in</button></form></body></html>`))

	templates := map[string]*template.Template{
		"login.html": loginTmpl,
	}

	ah := &AuthHandler{
		Store: s,
		Base: Base{
			Nav:       s,
			SecretKey: testSecretKey,
			BaseURL:   "https://example.com",
			Templates: templates,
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
	token, _ := s.CreateSession(admin.ID, 30*24*time.Hour)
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
	token, _ := s.CreateSession(admin.ID, 30*24*time.Hour)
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

// failingSessionStore deletes nothing and says so.
type failingSessionStore struct {
	AuthStore
	err error
}

func (f failingSessionStore) DeleteSession(string) error { return f.err }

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
	token, err := s.CreateSession(admin.ID, 30*24*time.Hour)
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
	token, err := s.CreateSession(admin.ID, 30*24*time.Hour)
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

	// Parsed with the sprite, the way main.go loads it: login.html includes
	// {{template "icons"}}, so on its own it cannot execute at all.
	tmpl, err := template.ParseFiles(
		filepath.Join(templateDir, "login.html"),
		filepath.Join(templateDir, "icons.html"),
	)
	if err != nil {
		t.Fatalf("parsing the real login.html: %v", err)
	}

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
