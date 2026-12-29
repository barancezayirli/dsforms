package main

import (
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
)

// beforeLimits is how many questions each page of an install asks its database, the two of the
// sign-in among them, as it was before the pages of the hosted service said what is full and
// what waits (af2c9a68). An address stands here by its route and the names of what it is asked with.
var beforeLimits = map[string]int{
	"/admin":                9,
	"/admin/account":        3,
	"/admin/backups":        4,
	"/admin/backups/export": 3,
	"/admin/forms":          7,
	"/admin/forms/new":      3,
	"/admin/forms/{formID}/submissions/{subID}": 7,
	"/admin/forms/{id}":                         9,
	"/admin/forms/{id}/edit":                    6,
	"/admin/forms/{id}/connect":                 8, // T38: what an edit asked, the fields, and the last message
	"/admin/forms/{id}/fields":                  8, // the same
	"/admin/forms/{id}/spam":                    6,
	"/admin/forms/{id}/after":                   8, // T34: the form, its steps, and how their runs ended
	"/admin/forms/{id}/after/new":               7, // the steps, to know what can be added
	"/admin/forms/{id}/after/new/{kind}":        7,
	"/admin/forms/{id}/after/{step}":            7,
	"/admin/forms/{id}/export":                  4,
	"/admin/forms/{id}?page":                    9,
	"/admin/quarantine":                         34,
	"/admin/quarantine?page":                    34,
	"/admin/quarantine?sel":                     34,
	"/admin/rules":                              4,
	"/admin/search":                             3,
	"/admin/tokens":                             6,
	"/admin/tokens/new":                         4,
	"/admin/users":                              4,
	"/admin/users/new":                          3,
	"/admin/waitlists":                          4,
	"/admin/waitlists/new":                      3,
	"/admin/waitlists/{id}":                     7,
	"/admin/waitlists/{id}/broadcast":           7, // one more since: how many left the list (ACT-AC42)
	"/admin/waitlists/{id}/edit":                6,
	"/admin/waitlists/{id}/export":              4,
	"/admin?range":                              9,
}

// kindOf is an address without what differs between two of one page: the route that answers it,
// and the names of what it is asked with.
func kindOf(r chi.Routes, address string) string {
	at, err := url.Parse(address)
	if err != nil {
		return ""
	}
	kind := routeOf(r, http.MethodGet, address)
	if asked := slices.Sorted(maps.Keys(at.Query())); len(asked) > 0 {
		kind += "?" + strings.Join(asked, "&")
	}
	return kind
}

// TestAPageOfAnInstallAsksNoMoreThanItDid: nothing waits on an install and
// nothing is full, so no page of it asks for that.
func TestAPageOfAnInstallAsksNoMoreThanItDid(t *testing.T) { // ORG-AC29
	t.Parallel()
	r, s := testRouterWith(t, func(d *serverDeps) { d.cfg.MCPEnabled, d.cfg.MCPOAuth = true, true })
	fillWell(t, r, s)
	v := admin(t, r)
	one := map[string]string{} // an address of each kind
	eachPageOf(t, v, func(path string) bool {
		kind := kindOf(r, path)
		if _, seen := one[kind]; seen || !strings.HasPrefix(kind, "/admin") {
			return false
		}
		one[kind] = path
		return true
	}, func(string, string, answer) {})
	one["/admin"] = "/admin"

	q := watchQueries(t, s)
	for kind, path := range one {
		if asks := q.During(nil, func() { v.get(path) }); asks > beforeLimits[kind] {
			t.Errorf("ORG-AC29 %s asks %d questions of the database, and before this it asked %d (0: this page is new, so say how many it needs)", kind, asks, beforeLimits[kind])
		}
	}
	for kind := range beforeLimits {
		if one[kind] == "" {
			t.Errorf("no page leads to %s any more, so it was not looked at", kind)
		}
	}
	// The sign-in is there for who has none, and an email to a waitlist is there once it went out.
	elsewhere := []string{"/admin/login", "/admin/waitlists/{id}/broadcasts/{bid}"}
	if err := chi.Walk(r, func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		if method == http.MethodGet && strings.HasPrefix(route, "/admin") && one[route] == "" && !slices.Contains(elsewhere, route) {
			t.Errorf("ORG-AC29 no page leads to %s, so what it asks was not looked at", route)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
