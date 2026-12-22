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
	guarded := RequireAuth(failingSessions{session: errors.New("down")}, TryLater(page))(http.NotFoundHandler())
	for _, tt := range []struct{ name, accept, fragment, want string }{
		{"a browser", "text/html,*/*", "", "the page"},
		{"a part of a page", "*/*", "1", triedLater + "\n"},
		{"a program", "*/*", "", `{"error":"Your sign-in can't be checked right now. Try again in a moment.","success":false}` + "\n"},
	} {
		r := httptest.NewRequest("POST", "/admin/forms", nil)
		r.AddCookie(&http.Cookie{Name: CookieName, Value: "token"})
		r.Header.Set("Accept", tt.accept)
		if tt.fragment != "" {
			r.Header.Set("X-Fragment", tt.fragment)
		}
		w := httptest.NewRecorder()
		guarded.ServeHTTP(w, r)
		if w.Code != http.StatusServiceUnavailable || w.Body.String() != tt.want || w.Header().Get("Retry-After") != "30" {
			t.Errorf("T15-AC2 %s: %d %q after %q, want 503 %q after 30", tt.name, w.Code, w.Body, w.Header().Get("Retry-After"), tt.want)
		}
	}
}
