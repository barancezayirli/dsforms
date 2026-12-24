package handler

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/auth"
	"github.com/barancezayirli/formward/internal/ratelimit"
	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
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
			Everyone:  roles.Everything(),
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
		r.Use(auth.RequireAuth(s, "", nil))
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
		for _, always := range []string{"Username", "Password", "Sign in"} {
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

// comparing is a store whose passwords are compared when a test lets them.
type comparing struct {
	AuthStore
	at *support.Gate
}

func (c comparing) CheckPassword(username, password string) (access.User, error) {
	c.at.Pass()
	return c.AuthStore.CheckPassword(username, password)
}

// TestATryIsCountedBeforeItIsCompared: whoever sends many at once has no more of them compared
// than one after another, and whoever types the right one several times at once is let in.
func TestATryIsCountedBeforeItIsCompared(t *testing.T) { // ORG-AC7, ORG-AC29
	t.Parallel()
	now := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	open := func() (*support.Gate, http.Handler) {
		gate := support.Shut()
		_, r := setupAuthWith(t, &now, func(s *store.Store) AuthStore { return comparing{s, gate} })
		return gate, r
	}
	gate, r := open()
	var refused atomic.Int32
	compared, err := gate.Rush(300, func(n int) {
		if trySignIn(t, r, "admin", fmt.Sprint("wrong number ", n)).Code == http.StatusTooManyRequests {
			refused.Add(1)
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if compared == 0 || compared > 5 || int(refused.Load()) != 300-compared {
		t.Errorf("ORG-AC7 of 300 wrong passwords at once %d are compared and %d refused, want 5 compared and the others refused", compared, refused.Load())
	}
	if w := trySignIn(t, r, "admin", "admin"); w.Code != http.StatusTooManyRequests {
		t.Errorf("ORG-AC7 after them the right one is answered %d, want 429", w.Code)
	}
	now = now.Add(15 * time.Minute)
	if w := trySignIn(t, r, "admin", "admin"); !signedIn(w) {
		t.Errorf("ORG-AC7 a quarter of an hour later the right one is answered %d", w.Code)
	}

	gate, r = open()
	var in atomic.Int32
	right := func(int) {
		if signedIn(trySignIn(t, r, "admin", "admin")) {
			in.Add(1)
		}
	}
	if _, err := gate.Rush(4, right); err != nil {
		t.Fatal(err)
	}
	for range 8 {
		right(0)
	}
	if in.Load() != 12 {
		t.Errorf("ORG-AC7 of the right one, four times at once and eight after that, %d sign in", in.Load())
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
	w := doAdminRequest(t, s, r, "GET", "/admin/forms", "")
	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want 200", w.Code)
	}
}

func TestAdminGuardTamperedCookie(t *testing.T) {
	t.Parallel()
	s, r := setupAuth(t)
	cookie := loginCookie(t, s)
	cookie.Value += "tampered"
	w := doAdminRequestAs(t, cookie, r, "GET", "/admin/forms", "")
	if w.Code != http.StatusFound {
		t.Errorf("status = %d, want 302", w.Code)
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
