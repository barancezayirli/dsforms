package handler

import (
	"net/http"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/dbfail"
)

// A member who meets a held-up database gets a 503 and never SQLite's words, whichever
// query it was that did not get through.
func TestAMemberIsToldThatTheDatabaseIsBusy(t *testing.T) { // ORG-AC31
	t.Parallel()
	in, _ := newFilled(t)
	q := dbfail.Watch(t, in.s.DB())
	q.With(dbfail.Held)
	for _, tt := range []struct {
		what string
		do   func() answered
	}{
		{"the first page", func() answered { return in.get("/admin/forms") }},
		{"the quarantine", func() answered { return in.get("/admin/quarantine") }},
		{"a chat tried from a page", func() answered { return in.post("/admin/forms/f1/test-webhook", nil) }},
	} {
		var a answered
		q.Each(t, func() { a = tt.do() }, func(refused string) {
			if strings.Contains(a.words, "locking protocol") {
				t.Errorf("ORG-AC31 %s, %s: it says SQLite's words: %s", tt.what, refused, a.words)
			}
			if a.code == http.StatusInternalServerError {
				t.Errorf("ORG-AC31 %s, %s: it says that it is broken, not busy: %d %s", tt.what, refused, a.code, a.words)
			}
		})
	}
}
