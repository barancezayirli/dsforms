package handler

import (
	"html/template"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/auth"
	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/store"
)

// A new token waits a minute to be shown, and no longer. The time in here is not
// the computer's: it stands still until everything waits, and then jumps.
func TestANewTokenWaitsAMinuteToBeShown(t *testing.T) { // GRD-AC28, decided for T13
	for wait, shown := range map[time.Duration]bool{0: true, 55 * time.Second: true, 61 * time.Second: false, 48 * time.Hour: false} {
		t.Run(wait.String(), func(t *testing.T) {
			t.Parallel()
			templates := map[string]*template.Template{"tokens.html": allTemplates(t)["tokens.html"], "token_new.html": allTemplates(t)["token_new.html"]}
			synctest.Test(t, func(t *testing.T) {
				s, err := store.New(":memory:")
				if err != nil {
					t.Fatal(err)
				}
				defer s.Close()
				h := &TokensHandler{Store: s, Base: Base{Nav: s, Everyone: roles.Everything(), SecretKey: testSecretKey, BaseURL: "https://example.com", Templates: templates}}
				r := chi.NewRouter()
				r.Group(func(r chi.Router) {
					r.Use(auth.RequireAuth(s, "", nil))
					r.Get("/admin/tokens", h.Page)
					r.Post("/admin/tokens", h.Create)
				})
				me, err := s.GetUserByUsername("admin")
				if err != nil {
					t.Fatal(err)
				}
				// The database has the computer's own time, so the session lasts for long.
				session, err := s.CreateSession(me, 100*365*24*time.Hour)
				if err != nil {
					t.Fatal(err)
				}
				send := func(req *http.Request) *httptest.ResponseRecorder {
					req.AddCookie(auth.CreateSessionCookie(session, "https://example.com"))
					w := httptest.NewRecorder()
					r.ServeHTTP(w, req)
					return w
				}
				form := url.Values{"name": {"laptop"}, "scopes": {"read"}, "reach": {"all"}}
				req := httptest.NewRequest("POST", "/admin/tokens", strings.NewReader(form.Encode()))
				req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
				made := send(req)
				if made.Code != http.StatusFound && made.Code != http.StatusSeeOther {
					t.Fatalf("GRD-AC28 after a token is made it answers %d, want the way to a page", made.Code)
				}
				time.Sleep(wait)
				page := send(httptest.NewRequest("GET", made.Header().Get("Location"), nil))
				if page.Code != http.StatusOK || strings.Contains(page.Body.String(), access.APITokenPrefix) != shown {
					t.Errorf("GRD-AC28 %v after it was made the page answers %d, and shows the token: %v, want %v", wait, page.Code, !shown, shown)
				}
			})
		})
	}
}
