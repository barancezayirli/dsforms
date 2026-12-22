package main

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// Somebody who is signed in stays so while the data can't be read. They are told
// to try again, and when it can be read the next request goes on as before. A
// session that is really gone is still taken from the browser.
func TestAHiccupSignsNobodyOut(t *testing.T) { // T15-AC2
	t.Parallel()
	r, s := oauthRouter(t, site, true)
	aForm(t, s, "f1", "Quote request")
	v := admin(t, r)
	app := askForAccess(t, v)
	mine := v.cookie("formward_session")
	piece := func(path string) answer {
		req, err := http.NewRequest("GET", site+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("X-Fragment", "1")
		return v.send(req)
	}
	q := watchQueries(t, s)
	for what, ask := range map[string]func() answer{
		"a page":            func() answer { return v.get("/admin/forms") },
		"a piece of a page": func() answer { return piece("/admin/tokens/new") },
		"an app's request":  func() answer { return v.get(app) },
		"a change":          func() answer { return v.post("/admin/forms/f1/edit", url.Values{"name": {"Changed"}}) },
		"a delete":          func() answer { return v.post("/admin/forms/f1/delete", nil) },
	} {
		// The session is the first query, who it is of the second.
		for name, refused := range map[string]func(n int) bool{
			"nothing can be read":       func(int) bool { return true },
			"the session can't be read": func(n int) bool { return n == 1 },
			"the user can't be read":    func(n int) bool { return n == 2 },
		} {
			var a answer
			q.During(refused, func() { a = ask() })
			if a.status != http.StatusServiceUnavailable || a.to != "" {
				t.Errorf("T15-AC2 %s, %s: %d to %q, want 503 and nowhere else", what, name, a.status, a.to)
			}
			if strings.TrimSpace(a.body) == "" || strings.Contains(a.body, "zz-disk") || strings.Contains(a.body, "Quote request") {
				t.Errorf("T15-AC2 %s, %s: it says %q, want words, and neither the database's own nor what is inside", what, name, a.body)
			}
			if got := v.cookie("formward_session"); got != mine {
				t.Fatalf("T15-AC2 %s, %s: the browser's session is %q now, want it as it was", what, name, got)
			}
			if back := v.get("/admin/forms"); back.status != 200 || !strings.Contains(back.words, "Quote request") {
				t.Errorf("T15-AC2 %s, %s: afterwards the page answers %d to %q, want it as before", what, name, back.status, back.to)
			}
		}
	}
	if err := s.DeleteSession(mine); err != nil {
		t.Fatal(err)
	}
	if a := v.get("/admin/forms"); a.status != http.StatusFound || !strings.HasPrefix(a.to, "/admin/login") || v.cookie("formward_session") != "" {
		t.Errorf("T15-AC2 a session that is gone: %d to %q, and the browser keeps %q; want it signed out", a.status, a.to, v.cookie("formward_session"))
	}
}
