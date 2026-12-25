package auth

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/access"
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

	handler := RequireAuth(s, "", nil)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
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
	handler := RequireAuth(s, "", nil)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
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
	handler := RequireAuth(s, "", nil)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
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
	handler := RequireAuth(s, "", nil)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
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
	handler := RequireAuth(s, "", nil)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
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

	handler := RequireAuth(s, "", nil)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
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
	handler := RequireAuth(s, "", nil)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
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

// failingSessions is a store that answers for each session with one error, and
// for who it is of with another.
type failingSessions struct{ session, err error }

func (f failingSessions) GetSession(string) (string, error) { return "u1", f.session }
func (f failingSessions) GetUserByID(string) (access.User, error) {
	return access.User{ID: "u1"}, f.err
}

// A session alone lets nobody in: the account behind it has to be there. What is
// gone signs the browser out; what can't be read now leaves it signed in.
func TestASessionWhoseUserCantBeReadLetsNobodyIn(t *testing.T) { // T15-AC2
	t.Parallel()
	down := fmt.Errorf("get session: %w", errors.New("zz-disk is gone"))
	gone := fmt.Errorf("get session: %w", store.ErrNotFound)
	for _, tt := range []struct {
		name, fragment string
		session, user  error
		code           int
		inside, kept   bool // the page was reached; the cookie stays
	}{
		{"the user is there", "", nil, nil, http.StatusOK, true, true},
		{"the session is gone", "", gone, nil, http.StatusFound, false, false},
		{"the user is gone", "", nil, gone, http.StatusFound, false, false},
		{"the session can't be read", "", down, nil, http.StatusServiceUnavailable, false, true},
		{"the user can't be read", "", nil, down, http.StatusServiceUnavailable, false, true},
		{"a part of a page, and the session is gone", "1", gone, nil, http.StatusUnauthorized, false, false},
		{"a part of a page, and the user is gone", "1", nil, gone, http.StatusUnauthorized, false, false},
		{"a part of a page, and the session can't be read", "1", down, nil, http.StatusServiceUnavailable, false, true},
		{"a part of a page, and the user can't be read", "1", nil, down, http.StatusServiceUnavailable, false, true},
	} {
		inside := false
		page := RequireAuth(failingSessions{tt.session, tt.user}, "", nil)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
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
		want := ""
		if tt.code == http.StatusFound {
			want = "/admin/login?next=%2Fadmin%2Fforms"
		}
		if to := w.Header().Get("Location"); to != want {
			t.Errorf("T15-AC2 %s: sent to %q, want %q", tt.name, to, want)
		}
		if kept := len(w.Result().Cookies()) == 0; kept != tt.kept {
			t.Errorf("T15-AC2 %s: the browser keeps its session: %v, want %v", tt.name, kept, tt.kept)
		}
		if said := w.Body.String(); strings.Contains(said, "zz-disk") || tt.code >= 400 && strings.TrimSpace(said) == "" {
			t.Errorf("T15-AC2 %s: it says %q, want words, and not the database's own", tt.name, said)
		}
	}
}
