package main

import (
	"cmp"
	"fmt"
	"html/template"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/config"
	"github.com/barancezayirli/formward/internal/handler"
	"github.com/barancezayirli/formward/internal/leadsto"
	"github.com/barancezayirli/formward/internal/mail"
	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/screen"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// A page knows where it lives (T2 of phase 2): the pages of an organization, all of
// whose addresses begin with its root. The guard over what is written down is in
// root_guard_test.go; that an install is as it was, in the tests that were here before
// and in planning/progress/phase-2/T2-same.go.

// The two organizations. The name of one begins with that of the other.
const acme, acme2 = "/o/acme", "/o/acme-2"

// organizations is one site with both, as the front door of the service will have it:
// each program gets the addresses below its own root, and every other address goes to
// the first. They have the same data, so that a page of one is told from a page of the
// other by its addresses alone. plain is an install with that data.
func organizations(t *testing.T, change func(*serverDeps)) (front http.Handler, plain *chi.Mux, s *store.Store) {
	t.Helper()
	s, path := firstInstall(t)
	made := func(root string) *chi.Mux {
		d := serverDeps{
			store: s, templates: shippedTemplates(t), webhook: &chat{}, everyone: roles.Everything(), limits: handler.NoLimits{},
			cfg: config.Config{DBPath: path, BaseURL: site, SecretKey: strings.Repeat("a", 32),
				RateBurst: 1000, RatePerMinute: 6000, MCPEnabled: true, MCPOAuth: true},
		}
		if change != nil {
			change(&d)
		}
		d.root = root
		return routes(d)
	}
	first, second := made(acme), made(acme2)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == acme2 || strings.HasPrefix(r.URL.Path, acme2+"/") {
			second.ServeHTTP(w, r)
			return
		}
		first.ServeHTTP(w, r)
	}), made(""), s
}

// adminAddresses are the addresses of the app in a text, each with where it begins and
// ends, and with the organization before it when there is one. It is asked for every page
// there is, so it searches for the words and is no regular expression.
func adminAddresses(text string) (out [][2]int) {
	const app = "/admin"
	for end := 0; ; {
		at := strings.Index(text[end:], app)
		if at < 0 {
			return out
		}
		at += end
		end = at + len(app)
		if end < len(text) && (text[end] == '_' || '0' <= text[end] && text[end] <= '9' || 'a' <= text[end]|0x20 && text[end]|0x20 <= 'z') {
			continue // "/administrator"
		}
		if id := strings.LastIndexAny(text[:at], "/\"' \t\n\f\r<>&"); strings.HasSuffix(text[:id+1], "/o/") {
			at = id - len("/o")
		}
		out = append(out, [2]int{at, end})
	}
}

// strays are the addresses in a text that lead out of the organization at root: one of
// the app without it, one of another, and its root before anything but the app.
func strays(text, root string) (out []string) {
	inside := 0
	for _, at := range adminAddresses(text) {
		if text[at[0]:at[1]] == root+"/admin" {
			inside++
			continue
		}
		out = append(out, text[at[0]:min(len(text), at[1]+20)])
	}
	if n := strings.Count(text, "/o/"); len(out) == 0 && n != inside {
		out = append(out, fmt.Sprintf("%d addresses of an organization that are none of its app", n-inside))
	}
	return out
}

func TestAStrayAddressIsSeen(t *testing.T) { // ORG-AC10
	t.Parallel()
	for text, stray := range map[string]bool{
		`<a href="/o/acme/admin">`:                               false,
		`<a href="/o/acme/admin/forms?page=2">`:                  false,
		`https://example.com/o/acme/admin/forms`:                 false,
		`<link href="/static/app.css"> /f/f1 /oauth/authorize`:   false,
		`<a href="/admin">`:                                      true,
		`<a href="/o/acme/admin"> <a href="/admin/forms">`:       true,
		`data-more='/admin/forms'`:                               true,
		`https://example.com/admin/forms`:                        true,
		`<a href="/o/acme-2/admin">`:                             true,
		`<a href="/o//admin">`:                                   true,
		`<a href="/o/acme/o/acme/admin">`:                        true,
		`<code>https://example.com/o/acme/f/f1</code>`:           true,
		`<a href="/o/acme">`:                                     true,
		`<link href="/o/acme/static/app.css"> /o/acme/admin/new`: true,
		`/o/acme/administrator`:                                  true,
		`the "/administrator" and /admins of /o/acme/admin`:      false,
		`/o/a b/admin`:                                           true,
		`/o/acme/admin`:                                          false,
		`/admin`:                                                 true,
	} {
		if got := strays(text, acme); (len(got) > 0) != stray {
			t.Errorf("ORG-AC10 %s: strays %q, want some: %v", text, got, stray)
		}
	}
}

// outside are the addresses without an organization that a page of one may send to.
var outside = regexp.MustCompile(`^/(?:success|oauth/authorize)(?:$|\?)`)

// staysIn fails unless everything an answer leads to is in the organization at root, or
// public.
func staysIn(t *testing.T, where, root string, a answer) {
	t.Helper()
	if found := strays(a.body, root); len(found) > 0 {
		t.Errorf("ORG-AC10 %s leads out of the organization: %q", where, found)
	}
	if a.to != "" && !isIn(root, a.to) && !outside.MatchString(a.to) {
		t.Errorf("ORG-AC10 %s sends the browser to %q, want an address in %s", where, a.to, root)
	}
}

// isIn says whether a browser that is sent to an address gets to the app of the
// organization at root.
func isIn(root, to string) bool {
	host, path := leadsto.Place(to)
	return host == leadsto.Host && (path == root+"/admin" || strings.HasPrefix(path, root+"/admin/"))
}

func TestAnAddressOutsideIsSeen(t *testing.T) { // ORG-AC10
	t.Parallel()
	for to, in := range map[string]bool{
		"/o/acme/admin": true, "/o/acme/admin?range=7": true, "/o/acme/admin/forms/f1?page=2": true, site + "/o/acme/admin/forms": true,
		"/admin": false, "/": false, "/o/acme": false, "/o/acme-2/admin": false, "/o/acme/administrator": false, "//evil.example/o/acme/admin": false,
		"https://evil.example/o/acme/admin": false, "/o/acme/admin/../../acme-2/admin": false, "/o/acme/admin/%2e%2e/%2E%2E/acme-2/admin": false,
		`/\evil.example/o/acme/admin`: false,
	} {
		if got := isIn(acme, to); got != in {
			t.Errorf("ORG-AC10 %s is in the organization: %v, want %v", to, got, in)
		}
	}
}

// fillWell puts so much into the data that every list has a second page and every part
// of a page something to show. The names are fixed, for the addresses below.
func fillWell(t *testing.T, plain http.Handler, s *store.Store) (rule, token, grant, person string) {
	t.Helper()
	v := admin(t, plain)
	anApp(t, v)
	for _, f := range []store.Form{{ID: "f1", Name: "Contact", EmailTo: "me@example.com", WebhookURL: "https://hooks.example/a", WebhookFormat: "slack"},
		{ID: "f2", Name: "Orders"}, {ID: "f3", Name: "Quiet"}} {
		if err := s.CreateForm(f); err != nil {
			t.Fatal(err)
		}
	}
	// They are made within one second, and stand by name then: a walk that opens one page of each kind takes the first form,
	// f1, which has all kinds of steps. Where the second turned in between, a later one stood before it.
	if _, err := s.DB().Exec("UPDATE forms SET created_at = (SELECT MIN(created_at) FROM forms WHERE id IN ('f1', 'f2', 'f3')) WHERE id IN ('f1', 'f2', 'f3')"); err != nil {
		t.Fatal(err)
	}
	many(t, s, "f1", 60)
	hasTags(t, s, "f1-1", "sales lead", "big order")
	hasTags(t, s, "f1-2", "sales lead")
	alreadyGives(t, s, "f3")
	lostItsEmail(t, s, "f3", "f3-gift")
	manyHeld(t, s, "f2", 60)
	aWaitlist(t, s, "w1", "Launch", 60)
	aWaitlist(t, s, "w2", "Later", 1)
	if _, err := s.BroadcastToWaitlist(store.Broadcast{ID: "b1", WaitlistID: "w1", Subject: "News", Body: "We open soon."}, nil); err != nil {
		t.Fatal(err)
	}
	blocked, err := s.AddFilterRule(screen.KindBlock, screen.TypeDomain, "example.ru", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddFilterRule(screen.KindAllow, screen.TypeEmail, "ada@example.com", "a customer"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddFilterRule(screen.KindBlock, screen.TypeKeyword, "casino", ""); err != nil {
		t.Fatal(err)
	}
	_, made, err := s.CreateAPIToken(theAdmin(t, s).ID, "Script", []string{"read"}, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.CreateUser("jonas", "a long password"); err != nil {
		t.Fatal(err)
	}
	jonas, err := s.GetUserByUsername("jonas")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.DB().QueryRow("SELECT id FROM oauth_grants").Scan(&grant); err != nil {
		t.Fatal(err)
	}
	return blocked.ID, made.ID, grant, jonas.ID
}

// The parts of the walk below. Most addresses are the messages of one inbox, once for each
// page of the list they are opened from, and those in the quarantine.
const (
	everyOther   = "every other page"
	inbox        = "the inbox, page "
	quarantine   = "the quarantine"
	oddlyHeld    = "the quarantine, odd messages"
	pagesOfInbox = 3
)

// walkPart says which part looks at an address. A message links to the ones beside it,
// opened from the same page, so those stay together.
func walkPart(address string) string {
	path, query, _ := strings.Cut(address, "?")
	asked, err := url.ParseQuery(query)
	switch {
	case err != nil:
		return everyOther
	case strings.HasPrefix(path, acme+"/admin/quarantine"):
		if sel := asked.Get("sel"); sel != "" && strings.Contains("13579", sel[len(sel)-1:]) {
			return oddlyHeld
		}
		return quarantine
	case strings.Contains(path, "/forms/f1/submissions/"):
		return inbox + cmp.Or(asked.Get("from"), "1")
	}
	return everyOther
}

// leadsToParts are the other pages that a part opens for their links alone: those that
// lead to messages.
var leadsToParts = regexp.MustCompile(`^` + acme + `/admin(?:/forms/f1|/quarantine)?(?:\?[^/]*)?$`)

// TestEveryAddressOnEveryPageKeepsTheOrganization follows every link from the first page
// of an organization, and reads every page as a page and as a piece for the side panel. Its
// parts run beside each other, each on data of its own; at the end every address that one
// of them saw has to be one that its part looked at.
func TestEveryAddressOnEveryPageKeepsTheOrganization(t *testing.T) { // ORG-AC10
	t.Parallel()
	parts := []string{everyOther, quarantine, oddlyHeld}
	for page := range pagesOfInbox {
		parts = append(parts, inbox+fmt.Sprint(page+1))
	}
	type walk struct {
		looked, linked, routes []string
		pieces                 int
	}
	var mu sync.Mutex
	walks := map[string]walk{}
	var routes chi.Routes
	ran := support.WhenAllRan(t, len(parts), func() {
		// Each part has data of its own, and so its own ids for what the program names.
		own := regexp.MustCompile(`[0-9a-f]{8}-[0-9a-f-]{27}`)
		looked, seen, pages, pieces := map[string]bool{}, map[string]bool{}, 0, 0
		for _, w := range walks {
			pages, pieces = pages+len(w.looked), pieces+w.pieces
			for _, path := range w.looked {
				looked[own.ReplaceAllString(path, "*")] = true
			}
			for _, route := range w.routes {
				seen[route] = true
			}
		}
		for part, w := range walks {
			for _, path := range w.linked {
				if !looked[own.ReplaceAllString(path, "*")] {
					t.Errorf("ORG-AC10 %s has a link to %s, which %s did not look at", part, path, walkPart(path))
				}
			}
		}
		if err := chi.Walk(routes, func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
			if method == "GET" && strings.HasPrefix(route, "/admin") && !seen[route] {
				t.Errorf("ORG-AC10 no link of the organization leads to %s, so it was not looked at", route)
			}
			return nil
		}); err != nil {
			t.Error(err)
		}
		t.Logf("looked at %d addresses, %d of them as a piece too", pages, pieces)
	})
	for _, part := range parts {
		t.Run(part, func(t *testing.T) {
			t.Parallel()
			front, plain, s := organizations(t, nil)
			fillWell(t, plain, s)
			missedTwenty(t, s, "f1")
			agentAdds(t, s, "f1", "sales lead", "webhook "+ordersHook)
			linkWaits(t, s, "f1", newGuide)
			var w walk
			v := adminAt(t, front, acme)
			mine := func(path string) bool {
				return walkPart(path) == part || leadsToParts.MatchString(path) && !strings.Contains(path, "sel=")
			}
			_, w.linked = eachPageOf(t, v, mine, func(path, from string, a answer) {
				if walkPart(path) != part {
					return
				}
				w.looked = append(w.looked, path)
				if strings.HasPrefix(path, "/static/") {
					return
				}
				staysIn(t, path+", linked from "+from+",", acme, a)
				below, isApp := strings.CutPrefix(path, acme)
				if !isApp {
					return
				}
				w.routes = append(w.routes, routeOf(plain, "GET", below))
				if a.elements != nil {
					w.pieces++
					asPiece := opened(v, path)
					staysIn(t, asPiece.path, acme, asPiece)
				}
			})
			mu.Lock()
			defer mu.Unlock()
			walks[part], routes = w, plain
			ran()
		})
	}
}

// TestEveryActionLeadsBackIntoItsOrganization presses every button there is, without a
// script, and goes where it leads. What is wrong with an action is told on a page of
// the same organization too.
func TestEveryActionLeadsBackIntoItsOrganization(t *testing.T) { // ORG-AC10
	t.Parallel()
	const id = `[0-9a-f-]{36}`
	front, plain, s := organizations(t, nil)
	rule, token, grant, person := fillWell(t, plain, s)
	v := adminAt(t, front, acme)
	steps := ofSteps(t, s, "f1", "webhook https://hooks.example/zz1", "email last@example.com")
	hasFailed(t, s, "f1-33", "r1")
	missedTwenty(t, s, "f1")

	type action struct {
		route, path string // of the app: what stands after the root
		form        url.Values
		to          string // where it leads, after the root
	}
	actions := []action{
		{"/admin/forms/new", "", url.Values{"name": {"Another"}}, "/admin/forms/" + id + "/connect"},
		{"/admin/forms/{id}/edit", "/admin/forms/f1/edit", url.Values{"name": {"Contact"}}, "/admin/forms/f1/edit"},
		{"/admin/forms/{id}/fields", "/admin/forms/f1/fields", typedFields(acceptsAny, "website"), "/admin/forms/f1/fields"},
		{"/admin/forms/{id}/spam", "/admin/forms/f1/spam", url.Values{"spam_threshold": {"4"}}, "/admin/forms/f1/spam"},
		{"/admin/forms/{id}/after/new/{kind}", "/admin/forms/f1/after/new/webhook", url.Values{"target": {"https://hooks.example/a"}}, "/admin/forms/f1/after"},
		{"/admin/forms/{id}/after/{step}", "/admin/forms/f1/after/" + steps[0], url.Values{"target": {"https://hooks.example/b"}}, "/admin/forms/f1/after"},
		{"/admin/forms/{id}/after/{step}/move", "/admin/forms/f1/after/" + steps[0] + "/move", url.Values{"do": {"down"}}, "/admin/forms/f1/after"},
		{"/admin/forms/{id}/after/{step}/on", "/admin/forms/f1/after/" + steps[0] + "/on", url.Values{"on": {"false"}}, "/admin/forms/f1/after"},
		{"/admin/forms/{id}/after/{step}/turn-on", "/admin/forms/f1/after/" + steps[0] + "/turn-on", nil, "/admin/forms/f1/after"}, // it is on already
		{"/admin/forms/{id}/after/{step}/remove", "/admin/forms/f1/after/" + steps[0] + "/remove", nil, "/admin/forms/f1/after"},
		{"/admin/forms/{id}/freebie", "/admin/forms/f1/freebie", url.Values{"give": {"link"}, "link": {"https://boxworks.example/guide"}, "subject": {"Yours"}, "text": {"Here"}}, "/admin/forms/f1/freebie"},
		{"/admin/forms/{id}/freebie/turn-on", "/admin/forms/f1/freebie/turn-on", nil, "/admin/forms/f1/freebie"}, // none waits
		{"/admin/forms/{id}/freebie/turn-down", "/admin/forms/f1/freebie/turn-down", nil, "/admin/forms/f1/freebie"},
		{"/admin/forms/{id}/freebie/remove", "/admin/forms/f1/freebie/remove", nil, "/admin/forms/f1/freebie"},
		{"/admin/forms/{id}/ready", "/admin/forms/f1/ready", readyWords("Ask us", "Ask", "Thank you", asVisitor), "/admin/forms/f1/ready"},
		{"/admin/forms/{id}/freebie/recipients/{message}/again", "/admin/forms/f3/freebie/recipients/f3-gift/again", nil, "/admin/forms/f3/freebie/recipients"},
		{"/admin/settings/branding", "", url.Values{"show": {"off"}}, `/admin/settings/branding(\?[a-z=]+)?`},
		{"/admin/settings/usage", "", url.Values{"send": {"off"}}, `/admin/settings/usage(\?[a-z=]+)?`},
		{"/admin/forms/{id}/submissions/bulk-delete", "/admin/forms/f1/submissions/bulk-delete?page=2", url.Values{"ids": {"f1-30", "f1-31"}}, `/admin/forms/f1\?page=2`},
		{"/admin/submissions/{id}/tag", "/admin/submissions/f1-33/tag?from=2&size=50", url.Values{"add": {"big order"}}, `/admin/forms/f1/submissions/f1-33\?from=2&size=50`},
		{"/admin/submissions/{id}/delete", "/admin/submissions/f1-32/delete?page=2&size=50", nil, `/admin/forms/f1\?page=2&size=50`},
		{"/admin/forms/{formID}/submissions/{subID}/runs/{runID}/again", "/admin/forms/f1/submissions/f1-33/runs/r1/again?from=2&size=50", nil, `/admin/forms/f1/submissions/f1-33\?from=2&size=50`},
		{"/admin/forms/{id}/read-all", "/admin/forms/f1/read-all", nil, "/admin/forms/f1"},
		{"/admin/forms/{id}/delete", "/admin/forms/f3/delete", nil, "/admin/forms"},
		{"/admin/twenty/again", "", nil, "/admin/twenty"},
		{"/admin/twenty/disconnect", "", nil, "/admin/twenty"},
		{"/admin/quarantine/{id}/restore", "/admin/quarantine/f2-1/restore", url.Values{"from": {"2"}, "focus": {"f2-30"}}, `/admin/quarantine\?.*`},
		{"/admin/quarantine/{id}/report", "/admin/quarantine/f2-2/report", url.Values{"from": {"2"}}, `/admin/quarantine\?.*`},
		{"/admin/quarantine/delete", "/admin/quarantine/delete?page=2", url.Values{"ids": {"f2-3"}}, `/admin/quarantine\?.*`},
		{"/admin/quarantine/picked", "/admin/quarantine/picked", url.Values{"ids": {"f2-4", "f2-5"}, "do": {"delete"}}, "/admin/quarantine"},
		{"/admin/quarantine/picked", "/admin/quarantine/picked", url.Values{"do": {"restore"}}, "/admin/quarantine"},
		{"/admin/rules", "", url.Values{"kind": {"block"}, "type": {"email"}, "value": {"one@example.com"}}, "/admin/rules"},
		{"/admin/rules", "", url.Values{"kind": {"block"}, "type": {"email"}, "value": {"two@example.com"}, "held": {"f2-6"}, "from": {"2"}}, `/admin/quarantine\?sel=f2-6&from=2`},
		{"/admin/rules/{id}/delete", "/admin/rules/" + rule + "/delete", nil, "/admin/rules"},
		{"/admin/waitlists/new", "", url.Values{"name": {"Another"}}, "/admin/waitlists/" + id + "/edit"},
		{"/admin/waitlists/{id}/edit", "/admin/waitlists/w1/edit", url.Values{"name": {"Launch"}}, "/admin/waitlists/w1/edit"},
		{"/admin/waitlists/{id}/broadcast", "/admin/waitlists/w1/broadcast", nil, "/admin/waitlists/w1/broadcasts/" + id}, // filled in below
		{"/admin/waitlists/{id}/entries/{entryID}/delete", "/admin/waitlists/w1/entries/w1-30/delete?page=2", nil, `/admin/waitlists/w1\?page=2`},
		{"/admin/waitlists/{id}/delete", "/admin/waitlists/w2/delete", nil, "/admin/waitlists"},
		{"/admin/users/new", "", url.Values{"username": {"mia"}, "password": {"a long password"}, "confirm_password": {"a long password"}}, "/admin/users"},
		{"/admin/users/{id}/delete", "/admin/users/" + theAdmin(t, s).ID + "/delete", nil, "/admin/users"}, // oneself: refused
		{"/admin/users/{id}/delete", "/admin/users/" + person + "/delete", nil, "/admin/users"},
		{"/admin/tokens", "", url.Values{"name": {"Another"}, "scopes": {"read"}, "reach": {"all"}}, `/admin/tokens\?\w+=` + id},
		{"/admin/tokens/{id}/delete", "/admin/tokens/" + token + "/delete", nil, "/admin/tokens"},
		{"/admin/tokens/grants/{id}/delete", "/admin/tokens/grants/" + grant + "/delete", nil, "/admin/tokens"},
		{"/admin/backups/import", "", nil, "/admin/backups"}, // no file
		{"/admin/account/password", "", url.Values{"current_password": {"admin"}, "new_password": {"a long password"}, "confirm_password": {"a long password"}}, `/admin/(?:account|login\?password=changed)`},
	}
	pressed := map[string]bool{"/admin/login": true, "/admin/logout": true, "/admin/quarantine/empty": true, "/admin/twenty": true} // below
	press := func(a action) answer {
		t.Helper()
		path := a.path
		if path == "" {
			path = a.route
		}
		pressed[a.route] = true
		req := asBrowser("POST", acme+path)
		req.Body = http.NoBody
		if len(a.form) > 0 {
			sent := httptest.NewRequest("POST", site+acme+path, strings.NewReader(a.form.Encode()))
			req.Body, req.ContentLength = sent.Body, sent.ContentLength
		}
		got := v.send(req)
		where := "POST " + acme + path
		staysIn(t, where, acme, got)
		if (got.status != 302 && got.status != 303) || !regexp.MustCompile(`^`+acme+`(?:`+a.to+`)$`).MatchString(got.to) {
			t.Errorf("ORG-AC10 %s answers %d, to %q; want it to lead to %s%s", where, got.status, got.to, acme, a.to)
			return got
		}
		page := v.get(got.to)
		if page.status != 200 {
			t.Errorf("ORG-AC10 %s leads to %s, which answers %d", where, got.to, page.status)
		}
		staysIn(t, got.to+", after "+where+",", acme, page)
		return page
	}
	for _, a := range actions {
		if a.route == "/admin/waitlists/{id}/broadcast" {
			page := v.get(acme + a.path)
			a.form = url.Values{"subject": {"News"}, "body": {"We open soon."}}
			for _, el := range page.elements {
				if el.name == "input" && el.attr("type") == "hidden" {
					a.form.Set(el.attr("name"), el.attr("value"))
				}
			}
		}
		press(a)
	}

	// Emptying says what was seen, so it is pressed on the page.
	page := v.get(acme + "/admin/quarantine")
	const empties = acme + "/admin/quarantine/empty"
	if !slices.ContainsFunc(page.elements, func(el element) bool { return el.name == "form" && el.attr("action") == empties }) {
		t.Errorf("ORG-AC10 the quarantine of the organization has no button that goes to %s", empties)
	} else {
		press(action{"/admin/quarantine/empty", "/admin/quarantine/empty", filled(t, page, empties), "/admin/quarantine"})
	}
	// With no key typed the page says so itself.
	typed := v.post(acme+"/admin/twenty", nil)
	staysIn(t, "POST "+acme+"/admin/twenty", acme, typed)
	if page := v.lands(typed); page.status != http.StatusOK || !strings.HasPrefix(page.path, acme+"/admin/twenty") {
		t.Errorf("ORG-AC10 connecting without a key leads to %s, which answers %d", page.path, page.status)
	}
	if out := v.post(acme+"/admin/logout", nil); out.status != 302 || out.to != acme+"/admin/login" {
		t.Errorf("ORG-AC10 signing out answers %d, to %q", out.status, out.to)
	}

	if err := chi.Walk(plain, func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		if method == "POST" && strings.HasPrefix(route, "/admin") && !pressed[route] {
			t.Errorf("ORG-AC10 %s is pressed by nobody here: add it to the actions", route)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// TestAnUploadIsReadWholeInAnOrganizationToo: the limits on what is sent go by the
// address, and so by what stands after the root.
func TestAnUploadIsReadWholeInAnOrganizationToo(t *testing.T) { // ORG-AC10
	t.Parallel()
	front, plain, _ := organizations(t, nil)
	upload := "--here\r\nContent-Disposition: form-data; name=\"file\"; filename=\"a.db\"\r\n\r\n" + strings.Repeat("no copy ", 20<<10) + "\r\n--here--\r\n"
	for _, v := range []*visitor{admin(t, plain), adminAt(t, front, acme)} {
		a := v.sends(v.root+"/admin/backups/import", "", "multipart/form-data; boundary=here", upload)
		if a.to != v.root+"/admin/backups" {
			t.Errorf("ORG-AC10 an upload to %s: %d, to %q", a.path, a.status, a.to)
		} else if says := notices(v.get(a.to)); !strings.HasPrefix(says, "That file was rejected.") {
			t.Errorf("ORG-AC10 an upload to %s of more than a form may have: %q, want that it was read and is no copy", a.path, says)
		}
	}
}

// panics is a chat service whose every message is a bug of the program.
type panics struct{}

func (panics) Send(store.Form, store.Submission) error { panic("zz-broken") }

// TestWhatGoesWrongIsSaidInTheOrganization: the pages nobody links to, each with a way
// back that is in the organization. Not parallel, since a panic is logged.
func TestWhatGoesWrongIsSaidInTheOrganization(t *testing.T) { // ORG-AC10
	templates, err := parseTemplates()
	if err != nil {
		t.Fatal(err)
	}
	front, plain, s := organizations(t, func(d *serverDeps) { d.templates, d.webhook = templates, panics{} })
	fillWell(t, plain, s)
	v := adminAt(t, front, acme)
	stranger := newVisitor(t, front)
	stranger.root = acme
	q := watchQueries(t, s)
	large := url.Values{"name": {strings.Repeat("a", 70<<10)}}

	for what, tt := range map[string]struct {
		ask    func() answer
		status int
		back   string // an address on it
	}{
		"no such page":             {func() answer { return v.get(acme + "/admin/no-such") }, 404, "/admin"},
		"no such page, signed out": {func() answer { return stranger.get(acme + "/admin/no-such") }, 404, "/admin"},
		"a form that is gone":      {func() answer { return v.get(acme + "/admin/forms/gone") }, 404, "/admin"},
		"a message that is gone":   {func() answer { return v.get(acme + "/admin/forms/f1/submissions/gone") }, 404, "/admin"},
		"a delete of what is gone": {func() answer { return v.post(acme+"/admin/waitlists/gone/delete", nil) }, 404, "/admin"},
		"a form that is too large": {func() answer { return v.post(acme+"/admin/forms/new", large) }, 413, "/admin"},
		"a form that can't be read": {func() answer {
			return v.sends(acme+"/admin/forms/new", "", "application/x-www-form-urlencoded", "name=%zz")
		}, 400, "/admin"},
		"a name that is missing": {func() answer { return v.post(acme+"/admin/forms/new", url.Values{"name": {""}}) }, 200, "/admin/forms/new"},
		"a bug of the program": {func() answer {
			return v.post(acme+"/admin/forms/f1/after/new/webhook", url.Values{"target": {"https://hooks.example/x"}, "do": {"test"}})
		}, 500, "/admin"},
		"a page that breaks": {func() answer {
			whole := maps.Clone(templates)
			defer maps.Copy(templates, whole)
			templates["home.html"] = template.Must(template.New("base").Parse(`{{define "base"}}{{index .ZzReason 9}}{{end}}`))
			return v.get(acme + "/admin")
		}, 500, "/admin"},
		"a sign-in that can't be checked": {func() (a answer) {
			q.During(func(int) bool { return true }, func() { a = v.send(asBrowser("GET", acme+"/admin/forms")) })
			return a
		}, 503, "/admin"},
		"a sign-in that fails": {func() (a answer) {
			page := stranger.get(acme + "/admin/login")
			q.During(func(int) bool { return true }, func() { a = stranger.signIn(page, "admin", "admin") })
			return a
		}, 500, "/admin/login"},
	} {
		a := tt.ask()
		if a.status != tt.status {
			t.Errorf("ORG-AC10 %s: %d, to %q, want %d", what, a.status, a.to, tt.status)
		}
		staysIn(t, what, acme, a)
		if !slices.ContainsFunc(a.elements, func(el element) bool {
			return el.name == "a" && el.attr("href") == acme+tt.back || el.name == "form" && el.attr("action") == acme+tt.back
		}) {
			t.Errorf("ORG-AC10 %s: the page has no way to %s%s", what, acme, tt.back)
		}
	}
	if a := opened(stranger, acme+"/admin/forms"); a.status != 401 {
		t.Errorf("ORG-AC10 a piece for somebody who is signed out: %d, to %q, want 401", a.status, a.to)
	}
	// The held message has a page of its own, which is in the quarantine.
	if a := v.get(acme + "/admin/forms/f2/submissions/f2-1"); a.to != acme+"/admin/quarantine?sel=f2-1" {
		t.Errorf("ORG-AC10 the address of a held message leads to %q", a.to)
	}
}

// TestNobodyGetsIntoAnOrganizationWithoutSigningIn asks for every address of the route
// table, as TestEveryAdminRouteRequiresAuth does for an install.
func TestNobodyGetsIntoAnOrganizationWithoutSigningIn(t *testing.T) { // ORG-AC10
	t.Parallel()
	front, plain, _ := organizations(t, nil)
	checked := 0
	if err := chi.Walk(plain, func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		if !strings.HasPrefix(route, "/admin") || route == "/admin/login" {
			return nil
		}
		checked++
		path := acme + regexp.MustCompile(`\{\w+\}`).ReplaceAllString(route, "some-id")
		a := newVisitor(t, front).send(asBrowser(method, path))
		want := acme + "/admin/login"
		if method == "GET" {
			want += "?next=" + url.QueryEscape(path)
		}
		if a.status != http.StatusFound || a.to != want {
			t.Errorf("ORG-AC10 %s %s, signed out: %d, to %q, want %q", method, path, a.status, a.to, want)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if checked < 40 {
		t.Errorf("only %d addresses were asked for", checked)
	}
}

// TestAnAddressWithoutTheOrganizationIsNoPageOfOne: the organization is in the address
// and nowhere else, so the program of one never answers for an address without it.
func TestAnAddressWithoutTheOrganizationIsNoPageOfOne(t *testing.T) { // ORG-AC10
	t.Parallel()
	front, plain, s := organizations(t, nil)
	aForm(t, s, "f1", "Contact")
	v := admin(t, plain)
	v.r = front
	for _, path := range []string{"/admin", "/admin/forms", "/admin/forms/f1"} {
		if a := v.get(path); a.status == 200 || a.to != "" && !isIn(acme, a.to) {
			t.Errorf("ORG-AC10 %s, without an organization, answers %d, to %q", path, a.status, a.to)
		}
	}
	if a := v.post("/admin/forms/f1/delete", nil); len(formNames(t, s)) != 1 {
		t.Errorf("ORG-AC10 a delete without an organization in its address was done: %d, to %q", a.status, a.to)
	}
}

func formNames(t *testing.T, s *store.Store) (names []string) {
	t.Helper()
	forms, err := s.ListForms(access.AllForms())
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range forms {
		names = append(names, f.Name)
	}
	return names
}

// TestSigningInComesBackToTheSameOrganization is the only address of a page that a
// request can name: where to go after signing in.
func TestSigningInComesBackToTheSameOrganization(t *testing.T) { // ORG-AC10
	t.Parallel()
	front, plain, s := organizations(t, nil)
	aForm(t, s, "f1", "Contact")
	app := askForAccess(t, admin(t, plain))

	for next, to := range map[string]string{
		"":                                    acme + "/admin/forms",
		acme + "/admin/forms/f1?page=2":       acme + "/admin/forms/f1?page=2",
		acme + "/admin?range=90":              acme + "/admin?range=90",
		app:                                   app,                   // an app asks for access: public, and it picks no organization
		"/admin/forms/f1":                     acme + "/admin/forms", // of no organization
		"/":                                   acme + "/admin/forms",
		acme2 + "/admin/forms/f1":             acme + "/admin/forms", // of another one
		"/o/acmee/admin":                      acme + "/admin/forms",
		acme + "/adminx":                      acme + "/admin/forms",
		acme + "/admin/../../acme-2/admin":    acme + "/admin/forms",
		acme + "/admin/%2e%2e/%2e%2e/acme-2":  acme + "/admin/forms",
		"//evil.example" + acme + "/admin":    acme + "/admin/forms",
		"https://evil.example/o/acme/admin":   acme + "/admin/forms",
		`/\evil.example/o/acme/admin`:         acme + "/admin/forms",
		"/oauth/authorize/../../o/acme-2/adm": acme + "/admin/forms",
		"/oauth/%2e%2e/o/acme-2/admin":        acme + "/admin/forms",
		"javascript:alert(1)//o/acme/admin":   acme + "/admin/forms",
	} {
		v := newVisitor(t, front)
		v.root = acme
		page := v.get(acme + "/admin/login?next=" + url.QueryEscape(next))
		staysIn(t, "the sign-in page asked to go on to "+next, acme, page)
		wrong := v.signIn(page, "admin", "wrong")
		if !strings.HasPrefix(wrong.to, acme+"/admin/login?error=1") {
			t.Errorf("ORG-AC10 next=%q, a wrong password: %d, to %q, want the sign-in page of %s", next, wrong.status, wrong.to, acme)
			continue
		}
		if a := v.signIn(v.get(wrong.to), "admin", "admin"); a.status != 302 || a.to != to {
			t.Errorf("ORG-AC10 next=%q leads to %q (%d) after signing in, want %q", next, a.to, a.status, to)
		}
		// Sent past the page, by a form a stranger made.
		if a := v.post(acme+"/admin/login", url.Values{"username": {"admin"}, "password": {"admin"}, "next": {next}}); a.to != to {
			t.Errorf("ORG-AC10 next=%q, sent straight to the server, leads to %q, want %q", next, a.to, to)
		}
	}

	// From the page they wanted, over the sign-in page, back to it.
	v := newVisitor(t, front)
	v.root = acme
	asked := v.get(acme + "/admin/forms/f1?page=2")
	if want := acme + "/admin/login?next=" + url.QueryEscape(acme+"/admin/forms/f1?page=2"); asked.to != want {
		t.Fatalf("ORG-AC10 signed out, the inbox leads to %q, want %q", asked.to, want)
	}
	if a := v.signIn(must(t, v.get(asked.to), 200), "admin", "admin"); a.to != acme+"/admin/forms/f1?page=2" {
		t.Errorf("ORG-AC10 after signing in the browser goes to %q, want the inbox it asked for", a.to)
	}
}

// TestAnActionLeadsNowhereABrowserNames: what else a request carries that could be
// taken for a place to go back to.
func TestAnActionLeadsNowhereABrowserNames(t *testing.T) { // ORG-AC10
	t.Parallel()
	front, plain, s := organizations(t, nil)
	fillWell(t, plain, s)
	v := adminAt(t, front, acme)
	const evil = "https://evil.example" + acme2 + "/admin"
	for i, path := range []string{
		"/admin/submissions/f1-%d/delete?page=//evil.example&size=/o/acme-2",
		"/admin/submissions/f1-%d/delete?root=/o/acme-2&next=" + url.QueryEscape(evil) + "&return=/o/acme-2/admin",
		"/admin/rules?held=../../../../o/acme-2/admin&from=/o/acme-2#%d",
		"/admin/quarantine/f2-%d/restore?from=/o/acme-2&focus=/../../o/acme-2/admin",
		"/admin/forms/%%2e%%2e%%2f%%2e%%2e%%2facme-2%%2fadmin/read-all#%d",
		"/admin/forms/../read-all#%d",
	} {
		path, _, _ = strings.Cut(fmt.Sprintf(path, i+1), "#")
		body := url.Values{"root": {acme2}, "org": {"acme-2"}, "next": {evil}, "kind": {"block"}, "type": {"email"}, "value": {fmt.Sprintf("n%d@example.com", i)}}
		req := asBrowser("POST", acme+path)
		req.Body = httptest.NewRequest("POST", site, strings.NewReader(body.Encode())).Body
		for name, value := range map[string]string{"Referer": evil, "Origin": "https://evil.example", "X-Forwarded-Host": "evil.example",
			"X-Forwarded-Prefix": acme2, "X-Original-URL": acme2 + "/admin", "X-Rewrite-URL": acme2 + "/admin"} {
			req.Header.Set(name, value)
		}
		if a := v.send(req); a.status < 300 || a.status > 499 || a.status < 400 && !isIn(acme, a.to) {
			t.Errorf("ORG-AC10 POST %s%s answers %d, to %q, want the same organization or a refusal", acme, path, a.status, a.to)
		} else {
			staysIn(t, "POST "+acme+path, acme, a)
		}
	}
	for _, path := range []string{"/admin?range=/o/acme-2", "/admin/search?q=" + url.QueryEscape("zz"), "/admin/quarantine?sel=/o/acme-2/adm", "/admin/forms/f1?page=/o/acme-2&size=/o/acme-2"} {
		req := asBrowser("GET", acme+path)
		req.Header.Set("Referer", evil)
		a := v.send(req)
		staysIn(t, acme+path, acme, must(t, a, 200))
	}
}

// TestWithoutAScriptEveryStepStaysInTheOrganization takes the three steps as a browser
// without a script does: by the link or the form that stands on the page.
func TestWithoutAScriptEveryStepStaysInTheOrganization(t *testing.T) { // ORG-AC10
	t.Parallel()
	service := &chat{}
	front, plain, s := organizations(t, func(d *serverDeps) { d.webhook = service })
	fillWell(t, plain, s)
	for _, root := range []string{acme, acme2} {
		v := adminAt(t, front, root)

		// A period is picked.
		home := must(t, v.get(root+"/admin"), 200)
		var periods []string
		for _, el := range home.elements {
			if el.name == "a" && strings.Contains(el.attr("href"), "range=") {
				periods = append(periods, el.attr("href"))
			}
		}
		if want := []string{root + "/admin?range=7", root + "/admin?range=30", root + "/admin?range=90"}; !slices.Equal(periods, want) {
			t.Errorf("ORG-AC10 the periods are %q, want %q", periods, want)
		} else if a := must(t, v.get(periods[2]), 200); !slices.Equal(picked(a), []string{"90"}) {
			t.Errorf("ORG-AC10 %s has %q picked, want 90", a.path, picked(a))
		} else {
			staysIn(t, a.path, root, a)
		}

		// A message is deleted, on the second page of its inbox.
		id := ids(t, s, "f1")[20]
		inbox := v.get(root + "/admin/forms/f1/submissions/" + id + "?from=2")
		at := slices.IndexFunc(inbox.elements, func(el element) bool {
			return el.name == "form" && strings.HasPrefix(el.attr("action"), root+"/admin/submissions/"+id+"/delete")
		})
		if at < 0 {
			t.Errorf("ORG-AC10 %s has no button that deletes it in %s", inbox.path, root)
		} else {
			done := v.post(inbox.elements[at].attr("action"), nil)
			if done.to != root+"/admin/forms/f1?page=2" {
				t.Errorf("ORG-AC10 after a delete the browser goes to %q", done.to)
			}
			if a := v.get(done.to); !strings.Contains(notices(a), "Submission deleted.") || slices.Contains(ids(t, s, "f1"), id) {
				t.Errorf("ORG-AC10 after a delete, %s (%d) says %q", a.path, a.status, notices(a))
			}
		}

		// A chat address is tested.
		before := len(service.got())
		list := must(t, v.get(root+"/admin/forms/f1/after"), http.StatusOK)
		for _, one := range listOf(list) {
			if !strings.HasPrefix(one.at, root+"/admin/forms/f1/after/") {
				t.Errorf("ORG-AC10 in %s a step leads to %q", root, one.at)
			} else if page := must(t, v.get(one.at), http.StatusOK); page.buttonOf(sendATest) != nil && one.title != "Send me an email" {
				if a := v.lands(v.press(page, sendATest, nil)); !strings.HasPrefix(a.path, root+"/") || len(service.got()) != before+1 || !strings.Contains(notices(a), cameThrough) {
					t.Errorf("ORG-AC10 a chat address tested: %s says %q, and %d messages were sent", a.path, notices(a), len(service.got())-before)
				}
			}
		}
		if len(service.got()) == before {
			t.Errorf("ORG-AC10 in %s no step was tested", root)
		}
	}
}

// TestANoticeIsShownInItsOwnOrganization: two organizations in two tabs of one browser.
func TestANoticeIsShownInItsOwnOrganization(t *testing.T) { // ORG-AC10
	t.Parallel()
	const deleted, added = "Submission deleted.", "Rule added."
	front, plain, s := organizations(t, nil)
	fillWell(t, plain, s)
	v := adminAt(t, front, acme)
	remove := func(root, id string) {
		t.Helper()
		if a := v.post(root+"/admin/submissions/"+id+"/delete", nil); a.status != 302 {
			t.Fatalf("ORG-AC10 the delete in %s answers %d", root, a.status)
		}
	}
	says := func(root, page, want string) {
		t.Helper()
		if got := notices(must(t, v.get(root+page), 200)); got != want {
			t.Errorf("ORG-AC10 %s%s says %q, want %q", root, page, got, want)
		}
	}
	for i, two := range [][2]string{{acme, acme2}, {acme2, acme}} { // the name of one begins with the other's
		remove(two[0], fmt.Sprintf("f1-%d", 10*i+1))
		says(two[1], "/admin", "")
		says(two[1], "/admin/forms/f1", "")
		says(two[0], "/admin/users", deleted) // any page of its own
		says(two[0], "/admin/forms", "")      // once
		says(two[1], "/admin/forms", "")

		// One is due in each: neither takes the other's place.
		remove(two[0], fmt.Sprintf("f1-%d", 10*i+2))
		if a := v.post(two[1]+"/admin/rules", url.Values{"kind": {"block"}, "type": {"email"}, "value": {fmt.Sprintf("n%d@example.com", i)}}); a.status != 303 {
			t.Fatalf("ORG-AC10 the rule in %s: %d", two[1], a.status)
		}
		says(two[1], "/admin/rules", added)
		says(two[1], "/admin/rules", "")
		says(two[0], "/admin/forms/f1", deleted)
		says(two[0], "/admin/forms/f1", "")
	}
}

// TestAnAddressWithSomethingElseInPlaceOfAnOrganization is page not found.
func TestAnAddressWithSomethingElseInPlaceOfAnOrganization(t *testing.T) { // ORG-AC10
	t.Parallel()
	front, _, _ := organizations(t, nil)
	in, stranger := adminAt(t, front, acme), newVisitor(t, front)
	for _, path := range []string{
		"/o/<script>zz-alert(1)</script>/admin",
		"/o/%3Cscript%3Ezz-alert(1)%3C%2Fscript%3E/admin",
		"/o/%22%3E%3Cimg%20src=x%20onerror=zz-alert(1)%3E/admin/forms",
		"/o/zz-unknown/admin",
		"/o/zz-unknown",
		"/o//admin",
		"/o//zz-evil.example/admin",
		"/o/acme//admin/forms",
		"/o/acme//zz-evil.example/admin",
		"//zz-evil.example/o/acme/admin",
		"/o/../admin",
		"/o/%2e%2e/admin",
		"/o/acme/../admin",
		"/o/acme/../acme-2/admin",
		"/o/acme/%2e%2e/acme-2/admin",
		"/o/acme%2Fadmin",
		"/o/acme%2F..%2Facme-2/admin",
		"/o/acme%00/admin",
		"/o/acme%20/admin",
		"/o/ACME/admin",
		`/o/acme\zz-evil.example/admin`,
		"/o/acme/zz-page",
		"/o/acme/o/acme/admin",
		"/o/acme/f/zz-form",
		"/o/acme/static/app.css",
		"/o",
		"/o/",
	} {
		for who, v := range map[string]*visitor{"signed in": in, "signed out": stranger} {
			req := httptest.NewRequest("GET", site+"/", nil)
			req.URL.Path, req.URL.RawPath, req.RequestURI = path, "", path
			if unescaped, err := url.PathUnescape(path); err == nil && unescaped != path { // as net/http reads it
				req.URL.Path, req.URL.RawPath = unescaped, path
			}
			a := v.send(req)
			if a.status != http.StatusNotFound || !strings.Contains(a.words, "Page not found") || a.to != "" {
				t.Errorf("ORG-AC10 %s, %s: %d, to %q, %.60q; want \"Page not found\"", path, who, a.status, a.to, a.words)
			}
			if strings.Contains(a.body, "zz-") || strings.Contains(a.body, "acme-2") {
				t.Errorf("ORG-AC10 %s, %s: the page has a piece of the address", path, who)
			}
			if strings.HasPrefix(req.URL.Path, acme+"/") {
				staysIn(t, path+", "+who, acme, a)
			} else if strings.Contains(a.body, "/o/") {
				t.Errorf("ORG-AC10 %s, %s: it is below no organization, and the page names one", path, who)
			}
		}
	}
}

func TestTheRootOfAnOrganizationIsItsOverview(t *testing.T) { // ORG-AC10
	t.Parallel()
	front, _, _ := organizations(t, nil)
	for _, root := range []string{acme, acme2} {
		v := adminAt(t, front, root)
		for _, path := range []string{root, root + "/"} {
			a := v.get(path)
			if a.status != http.StatusFound || a.to != root+"/admin" {
				t.Errorf("ORG-AC10 %s answers %d, to %q, want %s/admin", path, a.status, a.to, root)
				continue
			}
			if home := must(t, v.get(a.to), 200); !strings.Contains(home.body, "<title>Overview") && !strings.Contains(home.words, "Good ") {
				t.Errorf("ORG-AC10 %s leads to %.80q, want Overview", path, home.words)
			}
		}
	}
}

// TestWhatIsPublicHasNoOrganization: what a website or an agent is given is the address
// it has on an install.
func TestWhatIsPublicHasNoOrganization(t *testing.T) { // ORG-AC10, ORG-AC29
	t.Parallel()
	front, plain, s := organizations(t, nil)
	fillWell(t, plain, s)
	v := adminAt(t, front, acme)
	onInstall := admin(t, plain)
	page := func(path string) func(*visitor) answer {
		return func(v *visitor) answer { return v.get(v.root + path) }
	}
	for want, ask := range map[string]func(*visitor) answer{
		`action="https://example.com/f/f1"`: page("/admin/forms/f1/connect"),
		`action="https://example.com/w/w1"`: page("/admin/waitlists/w1/edit"),
		"https://example.com/mcp": func(v *visitor) answer { // shown beside a new token
			return v.get(v.post(v.root+"/admin/tokens", url.Values{"name": {"Another"}, "scopes": {"read"}, "reach": {"all"}}).to)
		},
	} {
		shown, before := must(t, ask(v), 200), must(t, ask(onInstall), 200)
		if !strings.Contains(shown.words, want) || !strings.Contains(before.words, want) {
			t.Errorf("ORG-AC10 %s does not show %s, or an install does not", shown.path, want)
		}
		staysIn(t, shown.path, acme, shown)
	}

	// The program of an organization answers those addresses as an install does.
	sent := url.Values{"name": {"Ada"}, "email": {"ada@example.com"}, "message": {"Hello"}}
	for path, status := range map[string]int{"/f/f1": 302, "/w/w1": 302, "/f/gone": 404, "/w/gone": 404} {
		sent.Set("email", "ada"+strings.ReplaceAll(path, "/", "-")+"@example.com")
		a := newVisitor(t, front).post(path, sent)
		if a.status != status || status == 302 && !strings.HasPrefix(a.to, thanksAfter(path)) {
			t.Errorf("ORG-AC10 POST %s: %d, to %q, want %d as on an install", path, a.status, a.to, status)
		}
		if strings.Contains(a.body+a.to, "acme") || strings.Contains(a.body, "/admin") {
			t.Errorf("ORG-AC10 POST %s names the organization, or leads into the app: %q", path, a.to)
		}
	}
	for _, path := range []string{"/static/app.css", "/success", "/healthz"} {
		if a := newVisitor(t, front).get(path); a.status != 200 || strings.Contains(a.body, acme) {
			t.Errorf("ORG-AC10 %s: %d, want it as on an install", path, a.status)
		}
	}
}

// TestTheButtonOfAnEmailOpensTheMessageInItsOrganization follows both links of the email
// about a new message, signed out.
func TestTheButtonOfAnEmailOpensTheMessageInItsOrganization(t *testing.T) { // ORG-AC10
	t.Parallel()
	box := postbox.Open(t)
	m := &mail.Mailer{Host: box.Host, Port: box.Port, From: "hello@boxworks.example", BaseURL: site, Root: acme}
	front, _, s := organizations(t, func(d *serverDeps) { d.mailer, d.sendMailer = m, m })
	if err := s.CreateForm(store.Form{ID: "f1", Name: "Contact", EmailTo: "me@example.com"}); err != nil {
		t.Fatal(err)
	}
	must(t, newVisitor(t, front).post("/f/f1", url.Values{"name": {"Ada"}, "message": {"The one I mean"}}), 302)
	e := box.Wait(t, 1)[0].Open(t)
	for n, says := range []string{"The one I mean", "Send an email to"} {
		links := e.Page.Links()
		if len(links) != 2 || !strings.HasPrefix(links[n], site+acme+"/admin/forms/f1/") {
			t.Fatalf("ORG-AC10 the email has the links %q, want both in %s", links, acme)
		}
		v := newVisitor(t, front)
		v.root = acme
		asked := v.get(strings.TrimPrefix(links[n], site))
		in := v.signIn(must(t, v.get(asked.to), 200), "admin", "admin")
		if page := v.get(in.to); site+in.to != links[n] || page.status != 200 || !strings.Contains(page.words, says) {
			t.Errorf("ORG-AC10 %s leads to %s (%d) after signing in, want it to say %q", links[n], in.to, page.status, says)
		}
	}
}

// TestAnInstallKnowsNoOrganization: the addresses of the service are not there.
func TestAnInstallKnowsNoOrganization(t *testing.T) { // ORG-AC29
	t.Parallel()
	r, s := testRouter(t)
	aForm(t, s, "f1", "Contact")
	v := admin(t, r)
	for _, path := range []string{"/o", "/o/", acme, acme + "/", acme + "/admin", acme + "/admin/login", acme + "/admin/forms", "/o//admin"} {
		if a := v.get(path); a.status != 404 || strings.Contains(a.body, "/o/") {
			t.Errorf("ORG-AC29 %s on an install: %d, to %q, want page not found", path, a.status, a.to)
		}
	}
	if a := v.post(acme+"/admin/forms/f1/delete", nil); a.status != 404 || len(formNames(t, s)) != 1 {
		t.Errorf("ORG-AC29 a delete below an organization, on an install: %d", a.status)
	}
}
