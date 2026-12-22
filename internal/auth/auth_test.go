package auth

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/store"
)

func TestCreateSessionCookieAttributes(t *testing.T) {
	t.Parallel()
	c := CreateSessionCookie("abc123token", "https://example.com")
	if !c.HttpOnly {
		t.Error("HttpOnly = false")
	}
	if c.SameSite != http.SameSiteLaxMode {
		t.Error("SameSite != Lax")
	}
	if !c.Secure {
		t.Error("Secure = false for https")
	}
	if c.Path != "/" {
		t.Errorf("Path = %q", c.Path)
	}
	if c.MaxAge != 30*24*60*60 {
		t.Errorf("MaxAge = %d", c.MaxAge)
	}
	if c.Value != "abc123token" {
		t.Errorf("Value = %q, want abc123token", c.Value)
	}
	if c.Name != CookieName {
		t.Errorf("Name = %q", c.Name)
	}
}

func TestCreateSessionCookieSecureFalseHTTP(t *testing.T) {
	t.Parallel()
	c := CreateSessionCookie("token", "http://localhost")
	if c.Secure {
		t.Error("Secure = true for http")
	}
}

// TestTheSessionCookieHasTheNewName is GRD-D5: the old one is not read.
func TestTheSessionCookieHasTheNewName(t *testing.T) {
	t.Parallel()
	for _, c := range []*http.Cookie{CreateSessionCookie("token", "https://example.com"), ClearSessionCookie()} {
		if c.Name != "formward_session" {
			t.Errorf("GRD-D5 the cookie is named %q, want formward_session", c.Name)
		}
	}
	req := httptest.NewRequest("GET", "/", nil)
	req.AddCookie(&http.Cookie{Name: OldCookieName, Value: "old"})
	if token, ok := GetSessionToken(req); ok {
		t.Errorf("GRD-D5 the old cookie alone gives the token %q", token)
	}
	req.AddCookie(&http.Cookie{Name: "formward_session", Value: "new"})
	if token, _ := GetSessionToken(req); token != "new" {
		t.Errorf("GRD-D5 beside the old cookie the token is %q, want new", token)
	}
}

func TestGetSessionToken(t *testing.T) {
	t.Parallel()
	req := httptest.NewRequest("GET", "/", nil)
	req.AddCookie(&http.Cookie{Name: CookieName, Value: "mytoken"})
	token, ok := GetSessionToken(req)
	if !ok {
		t.Fatal("ok = false")
	}
	if token != "mytoken" {
		t.Errorf("token = %q", token)
	}
}

func TestGetSessionTokenMissing(t *testing.T) {
	t.Parallel()
	req := httptest.NewRequest("GET", "/", nil)
	_, ok := GetSessionToken(req)
	if ok {
		t.Fatal("ok = true for missing cookie")
	}
}

func TestGetSessionTokenEmpty(t *testing.T) {
	t.Parallel()
	req := httptest.NewRequest("GET", "/", nil)
	req.AddCookie(&http.Cookie{Name: CookieName, Value: ""})
	_, ok := GetSessionToken(req)
	if ok {
		t.Fatal("ok = true for empty cookie value")
	}
}

func TestClearSessionCookie(t *testing.T) {
	t.Parallel()
	c := ClearSessionCookie()
	if c.MaxAge != -1 {
		t.Errorf("MaxAge = %d", c.MaxAge)
	}
	if c.Name != CookieName {
		t.Errorf("Name = %q", c.Name)
	}
}

func TestRequireAuthValidSession(t *testing.T) {
	t.Parallel()
	s, _ := store.New(":memory:")
	admin, _ := s.GetUserByUsername("admin")
	token, _ := s.CreateSession(admin, 30*24*time.Hour)

	handler := RequireAuth(s)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, ok := UserFromContext(r.Context())
		if !ok {
			t.Fatal("no user in context")
		}
		if u.Username != "admin" {
			t.Errorf("Username = %q", u.Username)
		}
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest("GET", "/admin/forms", nil)
	req.AddCookie(&http.Cookie{Name: CookieName, Value: token})
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want 200", w.Code)
	}
}

func TestRequireAuthInvalidToken(t *testing.T) {
	t.Parallel()
	s, _ := store.New(":memory:")
	handler := RequireAuth(s)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	req := httptest.NewRequest("GET", "/admin/forms", nil)
	req.AddCookie(&http.Cookie{Name: CookieName, Value: "invalid-token"})
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != http.StatusFound {
		t.Errorf("status = %d, want 302", w.Code)
	}
	// Should clear the stale cookie
	for _, c := range w.Result().Cookies() {
		if c.Name == CookieName && c.MaxAge == -1 {
			return
		}
	}
	t.Error("stale cookie not cleared")
}

func TestRequireAuthNoCookie(t *testing.T) {
	t.Parallel()
	s, _ := store.New(":memory:")
	handler := RequireAuth(s)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	req := httptest.NewRequest("GET", "/admin/forms", nil)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != http.StatusFound {
		t.Errorf("status = %d, want 302", w.Code)
	}
}

func TestRequireAuthExpiredSession(t *testing.T) {
	t.Parallel()
	s, _ := store.New(":memory:")
	admin, _ := s.GetUserByUsername("admin")
	token, _ := s.CreateSession(admin, -1*time.Hour) // already expired
	handler := RequireAuth(s)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	req := httptest.NewRequest("GET", "/admin/forms", nil)
	req.AddCookie(&http.Cookie{Name: CookieName, Value: token})
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != http.StatusFound {
		t.Errorf("status = %d, want 302", w.Code)
	}
}

func TestRequireAuthDeletedSession(t *testing.T) {
	t.Parallel()
	s, _ := store.New(":memory:")
	admin, _ := s.GetUserByUsername("admin")
	token, _ := s.CreateSession(admin, 30*24*time.Hour)
	s.DeleteSession(token) // simulate logout
	handler := RequireAuth(s)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	req := httptest.NewRequest("GET", "/admin/forms", nil)
	req.AddCookie(&http.Cookie{Name: CookieName, Value: token})
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != http.StatusFound {
		t.Errorf("status = %d, want 302 after session deleted", w.Code)
	}
}

// TestRequireAuthAnswers401ToFragmentRequests covers a UI lock-up rather than an
// auth hole. fetch follows redirects transparently and /admin/login answers 200
// with a full HTML page, so redirecting a fragment request made r.ok true and
// the login page was injected into the reader drawer — where Escape, the
// backdrop and the close button all select elements that page does not contain,
// leaving the operator with a scroll-locked overlay and only a reload to escape.
func TestRequireAuthAnswers401ToFragmentRequests(t *testing.T) {
	t.Parallel()
	s, err := store.New(":memory:")
	if err != nil {
		t.Fatalf("store.New: %v", err)
	}

	handler := RequireAuth(s)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	tests := []struct {
		name     string
		fragment bool
		cookie   *http.Cookie
		want     int
	}{
		{name: "no session, ordinary request redirects", want: http.StatusFound},
		{name: "no session, fragment request is unauthorized", fragment: true, want: http.StatusUnauthorized},
		{
			name:     "invalid session, fragment request is unauthorized",
			fragment: true,
			cookie:   CreateSessionCookie("not-a-real-token", "https://example.com"),
			want:     http.StatusUnauthorized,
		},
		{
			name:   "invalid session, ordinary request redirects",
			cookie: CreateSessionCookie("not-a-real-token", "https://example.com"),
			want:   http.StatusFound,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			req := httptest.NewRequest("GET", "/admin/forms/f1/submissions/s1", nil)
			if tt.fragment {
				req.Header.Set("X-Fragment", "1")
			}
			if tt.cookie != nil {
				req.AddCookie(tt.cookie)
			}
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, req)

			if w.Code != tt.want {
				t.Errorf("status = %d, want %d", w.Code, tt.want)
			}
			// A 401 must not carry a redirect the client could follow.
			if tt.want == http.StatusUnauthorized && w.Header().Get("Location") != "" {
				t.Errorf("401 response also set Location: %q", w.Header().Get("Location"))
			}
		})
	}
}

// TestRequireAuthRemembersWhereAGetWasGoing. A signed-out GET is sent to login
// with the page it asked for, so signing in lands back on it. The OAuth
// authorize endpoint depends on this: an operator who clicks "connect" in a
// client while signed out must come back to the consent page, not the inbox.
//
// Only GETs: a POST's URL replayed as a GET after login is a different request,
// so a POST goes to the plain login page as before.
func TestRequireAuthRemembersWhereAGetWasGoing(t *testing.T) {
	t.Parallel()
	s, err := store.New(":memory:")
	if err != nil {
		t.Fatalf("store.New: %v", err)
	}
	handler := RequireAuth(s)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	cases := []struct {
		method, target, want string
	}{
		{"GET", "/oauth/authorize?client_id=c&state=a%20b", "/admin/login?next=%2Foauth%2Fauthorize%3Fclient_id%3Dc%26state%3Da%2520b"},
		{"GET", "/admin/forms", "/admin/login?next=%2Fadmin%2Fforms"},
		{"POST", "/admin/forms", "/admin/login"},
	}
	for _, tc := range cases {
		t.Run(tc.method+" "+tc.target, func(t *testing.T) {
			t.Parallel()
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, httptest.NewRequest(tc.method, tc.target, nil))
			if loc := w.Header().Get("Location"); loc != tc.want {
				t.Errorf("Location = %q, want %q", loc, tc.want)
			}
		})
	}
}

// failingSessions is a store that knows every session, and can't read who it is of.
type failingSessions struct{ err error }

func (f failingSessions) GetSession(string) (string, error)      { return "u1", nil }
func (f failingSessions) GetUserByID(string) (store.User, error) { return store.User{ID: "u1"}, f.err }

// A session alone lets nobody in: the account behind it has to be there.
func TestASessionWhoseUserCantBeReadLetsNobodyIn(t *testing.T) { // T15-AC2
	t.Parallel()
	for _, tt := range []struct {
		name, fragment string
		err            error
		code           int
		inside         bool
	}{
		{"the user is there", "", nil, http.StatusOK, true},
		{"the user is gone", "", store.ErrNotFound, http.StatusFound, false},
		{"the database can't be read", "", errors.New("the disk is gone"), http.StatusFound, false},
		{"a part of a page, and the user is gone", "1", store.ErrNotFound, http.StatusUnauthorized, false},
	} {
		inside := false
		page := RequireAuth(failingSessions{tt.err})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			inside = true
		}))
		r := httptest.NewRequest("GET", "/admin/forms", nil)
		r.AddCookie(&http.Cookie{Name: CookieName, Value: "token"})
		if tt.fragment != "" {
			r.Header.Set("X-Fragment", tt.fragment)
		}
		w := httptest.NewRecorder()
		page.ServeHTTP(w, r)
		if inside != tt.inside || w.Code != tt.code {
			t.Errorf("T15-AC2 %s: the page was reached: %v (%d), want %v (%d)", tt.name, inside, w.Code, tt.inside, tt.code)
		}
		if to := w.Header().Get("Location"); tt.code == http.StatusFound && to != "/admin/login?next=%2Fadmin%2Fforms" {
			t.Errorf("T15-AC2 %s: sent to %q, want the page to sign in", tt.name, to)
		}
	}
}
