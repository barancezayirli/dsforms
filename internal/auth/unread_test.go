package auth

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

// A sign-in that can't be checked is answered in the form the request reads.
func TestASignInThatCantBeCheckedIsAnsweredAsAsked(t *testing.T) { // T15-AC2
	t.Parallel()
	page := func(w http.ResponseWriter) {
		w.WriteHeader(http.StatusServiceUnavailable)
		if _, err := io.WriteString(w, "the page"); err != nil {
			t.Error(err)
		}
	}
	const words, forProgram = "Your sign-in can't be checked right now. Try again in a moment.\n",
		`{"error":"Your sign-in can't be checked right now. Try again in a moment.","success":false}` + "\n"
	withPage := TryLater(page)
	for _, tt := range []struct {
		name             string
		unchecked        http.Handler
		accept, fragment string
		want             string
	}{
		{"a browser", withPage, "text/html,*/*", "", "the page"},
		{"a part of a page", withPage, "*/*", "1", words},
		{"a program", withPage, "*/*", "", forProgram},
		{"a browser, and there is no page", nil, "text/html,*/*", "", words},
		{"a part of a page, and there is no page", nil, "text/html,*/*", "1", words},
		{"a program, and there is no page", nil, "*/*", "", forProgram},
	} {
		inside := false
		guarded := RequireAuth(failingSessions{session: errors.New("down")}, "", tt.unchecked)(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { inside = true }))
		r := httptest.NewRequest("POST", "/admin/forms", nil)
		r.AddCookie(&http.Cookie{Name: CookieName, Value: "token"})
		r.Header.Set("Accept", tt.accept)
		if tt.fragment != "" {
			r.Header.Set("X-Fragment", tt.fragment)
		}
		w := httptest.NewRecorder()
		guarded.ServeHTTP(w, r)
		if w.Code != http.StatusServiceUnavailable || w.Body.String() != tt.want || w.Header().Get("Retry-After") != "30" || inside || len(w.Result().Cookies()) != 0 {
			t.Errorf("T15-AC2 %s: %d %q after %q, inside %v, cookies %v; want 503 %q after 30, not inside, and the cookie as it was",
				tt.name, w.Code, w.Body, w.Header().Get("Retry-After"), inside, w.Result().Cookies(), tt.want)
		}
	}
}
