package handler

import (
	"html/template"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// What the front door of the hosted service answers a visitor before any handler of a form
// or a waitlist is there (design of phase 2, E3 and E15). The pages in the look are compared
// with an install's by the tests of the program; with no template these are the plain words.
func TestTheAnswersOfTheDoorToAVisitor(t *testing.T) { // ORG-AC19
	t.Parallel()
	p := VisitorPages{Templates: map[string]*template.Template{}}
	for _, tc := range []struct {
		what   string
		answer func(http.ResponseWriter, *http.Request, bool)
		status int
		words  [2]string // for a form, and for a waitlist
	}{
		{"gone", p.Gone, http.StatusNotFound, [2]string{"message", "sign-up"}},
		{"unavailable", p.Unavailable, http.StatusServiceUnavailable, [2]string{"message", "sign-up"}},
		{"too many", p.TooManyPosts, http.StatusTooManyRequests, [2]string{"message", "sign-up"}},
	} {
		for i, waitlist := range []bool{false, true} {
			w := httptest.NewRecorder()
			tc.answer(w, httptest.NewRequest("POST", "/f/x", nil), waitlist)
			if w.Code != tc.status || !strings.Contains(w.Body.String(), "Your "+tc.words[i]+" was not sent.") {
				t.Errorf("ORG-AC19 %s, waitlist %v: %d %q", tc.what, waitlist, w.Code, w.Body)
			}
			if retry := w.Header().Get("Retry-After"); (retry != "") != (tc.status == http.StatusServiceUnavailable) {
				t.Errorf("ORG-AC19 %s: Retry-After %q", tc.what, retry)
			}
		}
	}
}
