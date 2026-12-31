package main

import (
	"context"
	"fmt"
	"maps"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/orgs"
	"github.com/barancezayirli/formward/internal/ownnet"
	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/testdata/savedform"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
	"github.com/go-chi/chi/v5"
)

// What each person may do on the pages of an organization (T8 of phase 2), asked of the
// route table there is: a route that is added is asked for by itself. What an agent may do
// is in roles_agents_test.go, and what a page says in roles_pages_test.go.

// theTable is §5a of planning/specs/organizations.md for the routes of the pages: each
// line, whether a member may do it (an owner and an admin may do all of this), and the
// routes that are it. A route that is not here is judged by the action it names alone.
var theTable = []struct {
	line   string
	member bool
	routes []string
}{
	{"Read messages, held ones and waitlists", true, []string{"GET /admin", "GET /admin/forms", "GET /admin/forms/{id}", "GET /admin/forms/{formID}/submissions/{subID}",
		"GET /admin/search", "GET /admin/quarantine", "GET /admin/waitlists", "GET /admin/waitlists/{id}"}},
	{"Read what an agent set up that waits for a person (E9 of phase 5, form.action.waiting.no)", true, []string{"GET /admin/forms/{id}/after/{step}/turn-on"}},
	{`mark; "Not spam"`, true, []string{"POST /admin/forms/{id}/read-all", "POST /admin/quarantine/{id}/restore", "POST /admin/quarantine/{id}/report", "POST /admin/quarantine/picked",
		"POST /admin/forms/{formID}/submissions/{subID}/runs/{runID}/again", "POST /admin/submissions/{id}/tag"}},
	{"Delete", false, []string{"POST /admin/forms/{id}/submissions/bulk-delete", "POST /admin/submissions/{id}/delete", "POST /admin/quarantine/delete",
		"POST /admin/quarantine/empty", "POST /admin/waitlists/{id}/entries/{entryID}/delete"}},
	{"export", false, []string{"GET /admin/forms/{id}/export", "GET /admin/waitlists/{id}/export"}},
	{"forms", false, []string{"GET /admin/forms/new", "POST /admin/forms/new", "GET /admin/forms/{id}/edit", "POST /admin/forms/{id}/edit",
		"GET /admin/forms/{id}/connect", "GET /admin/forms/{id}/fields", "POST /admin/forms/{id}/fields", "GET /admin/forms/{id}/spam", "POST /admin/forms/{id}/spam",
		"GET /admin/forms/{id}/after", "GET /admin/forms/{id}/after/new", "GET /admin/forms/{id}/after/new/{kind}", "POST /admin/forms/{id}/after/new/{kind}",
		"GET /admin/forms/{id}/after/{step}", "POST /admin/forms/{id}/after/{step}", "POST /admin/forms/{id}/after/{step}/on",
		"POST /admin/forms/{id}/after/{step}/move", "POST /admin/forms/{id}/after/{step}/remove", "POST /admin/forms/{id}/after/{step}/send-link",
		"POST /admin/forms/{id}/after/{step}/turn-on", "POST /admin/forms/{id}/freebie/turn-on", "POST /admin/forms/{id}/freebie/turn-down",
		"GET /admin/forms/{id}/freebie", "POST /admin/forms/{id}/freebie", "POST /admin/forms/{id}/freebie/remove",
		"GET /admin/forms/{id}/ready", "POST /admin/forms/{id}/ready", "POST /admin/forms/{id}/delete", "GET /admin/organization/forms", "POST /admin/forms/{id}/send-link",
		"GET /admin/twenty", "POST /admin/twenty", "POST /admin/twenty/again", "POST /admin/twenty/disconnect",
		"GET /admin/forms/{id}/freebie/email", "GET /admin/forms/{id}/freebie/recipients", "POST /admin/forms/{id}/freebie/recipients/{message}/again"}},
	{"waitlists", false, []string{"GET /admin/waitlists/new", "POST /admin/waitlists/new", "GET /admin/waitlists/{id}/edit", "POST /admin/waitlists/{id}/edit", "POST /admin/waitlists/{id}/delete"}},
	{"rules", false, []string{"GET /admin/rules", "POST /admin/rules", "POST /admin/rules/{id}/delete"}},
	{"sending to a waitlist", false, []string{"GET /admin/waitlists/{id}/broadcast", "POST /admin/waitlists/{id}/broadcast", "GET /admin/waitlists/{id}/broadcasts/{bid}"}},
	{"Invite and remove people, change roles", false, []string{"GET /admin/members", "GET /admin/members/invite", "POST /admin/members/invite", "POST /admin/members/{id}/role",
		"POST /admin/members/{id}/remove", "POST /admin/members/invites/{id}/again", "POST /admin/members/invites/{id}/back"}},
	{"See the plan's page", false, []string{"GET /admin/plan"}},
	{"Change the name", false, []string{"POST /admin/organization"}},
	{"The name of the service before visitors, on an install too (ACT-AC40)", false, []string{"GET /admin/settings/branding", "POST /admin/settings/branding"}},
	{"Everything as one file, which an owner alone has (PAY-AC35)", false, []string{"GET /admin/organization/data", "POST /admin/organization/data", "GET /admin/organization/data/file"}},
	{"Delete the organization, which an owner alone does (PAY-R21, PAY-AC36)", false, []string{"GET /admin/organization/delete", "POST /admin/organization/delete"}},
	{"what is one's own: which organizations, leaving one, making one", true, []string{"GET /admin/organization", "POST /admin/organization/leave", "GET /admin/organizations/new", "POST /admin/organizations/new"}},
	{"Access tokens and connected apps: own ones", true, []string{"GET /admin/tokens", "GET /admin/tokens/new", "POST /admin/tokens", "POST /admin/tokens/{id}/delete", "POST /admin/tokens/grants/{id}/delete"}},
	{"The skills for one's own agent, which are the same for everybody (TAG-R8)", true, []string{"GET /admin/skills", "GET /admin/skills/{file}"}},
}

// ofOrganizations are the routes that only the service has.
var ofOrganizations = regexp.MustCompile(`( /admin/(members|organizations?|plan)\b|/send-link$)`)

// routeAsks is a route of a table: what it asks somebody to be allowed, or why nothing.
type routeAsks struct {
	action roles.Action
	none   string
}

// asksOf reads a route table, by "POST /admin/rules", without the root its pages have.
func asksOf(t *testing.T, table chi.Routes, root string) map[string]routeAsks {
	t.Helper()
	all := map[string]routeAsks{}
	if err := chi.Walk(table, func(method, route string, h http.Handler, _ ...func(http.Handler) http.Handler) error {
		name := method + " " + strings.TrimPrefix(route, root)
		action, none, ok := actionOf(h)
		if !ok || (action == "") == (strings.TrimSpace(none) == "") || action != "" && !slices.Contains(roles.Actions, action) {
			t.Errorf("ORG-AC12 nobody said who may use %s: it names the action %q, and %q for why it needs none", name, action, none)
		}
		all[name] = routeAsks{action, none}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return all
}

// table is the route table of an organization, which is made when it is opened.
func (h *hosted) table(id string) (r *chi.Mux) {
	h.t.Helper()
	ctx, done := context.WithTimeout(context.Background(), support.Hangs)
	defer done()
	if err := h.orgs.Use(ctx, id, func(o *orgs.Org) error { r, _ = o.Serves.(*chi.Mux); return nil }); err != nil {
		h.t.Fatal(err)
	}
	if r == nil {
		h.t.Fatal("what answers for an organization is no route table, so its routes can't be asked for")
	}
	return r
}

// becomes gives somebody another role in an organization, as another program would: nothing
// that is running is told.
func (h *hosted) becomes(who access.User, id string, role roles.Role) {
	h.t.Helper()
	all, err := h.main.Members(id)
	if err != nil {
		h.t.Fatal(err)
	}
	by := who.ID
	for _, one := range all {
		if one.Role == service.Owner && one.UserID != who.ID {
			by = one.UserID
		}
	}
	if err := h.main.SetRole(id, who.ID, service.Role(role), by); err != nil {
		h.t.Fatal(err)
	}
}

// The addresses that work like passwords, and that only who may change a form sees.
const chatAddress, notifies = "https://hooks.example/services/zz-secret-chat", "zz-secret-notify@people.example"

// withForms is the service with a form in Acme that has both addresses, and a token and a
// connected app of Mia's there. Nothing it sends goes out of the test.
func withForms(t *testing.T, more ...func(*hostedDeps)) *hosted {
	t.Helper()
	outside := ownnet.New(t)
	outside.Name("hooks.example", "93.184.215.14")
	outside.Serve("93.184.215.14:443", func(http.ResponseWriter, *http.Request) {})
	h := theService(t, func(d *hostedDeps) {
		withAgents(d)
		d.guard.Lookup, d.guard.Connect = outside.Lookup, outside.Connect
		d.guard.Here = func() ([]net.Addr, error) { return nil, nil }
		d.cfg.Hosted.Own = []netip.Prefix{netip.MustParsePrefix("151.101.0.0/22")}
		for _, change := range more {
			change(d)
		}
	})
	h.in(h.acme, func(s *store.Store) {
		f, err := s.GetForm("zz-acme-f")
		if err == nil {
			f.EmailTo, f.WebhookURL, f.WebhookFormat = notifies, chatAddress, "slack"
			err = savedform.Save(s, f)
		}
		if err != nil {
			t.Fatal(err)
		}
	})
	h.letterIsOver()
	h.token(h.mia, h.acme)
	connects(t, h.main.For(h.acme), h.mia.ID)
	return h
}

// hasPeople gives Acme whoever an admin may change too, which an owner is not: Jon, an admin,
// and an invite that he sent.
func (h *hosted) hasPeople() service.Invite {
	h.t.Helper()
	h.joinsAs(h.jon, h.acme, h.ada, service.Admin)
	_, invite, err := h.main.CreateInvite(service.Invite{Organization: h.acme, Email: "zz-waits@people.example", Role: service.Member, By: h.jon.ID, Until: h.now().Add(time.Hour)})
	if err != nil {
		h.t.Fatal(err)
	}
	return invite
}

// letterIsOver is letterOfIsOver for Acme.
func (h *hosted) letterIsOver() { h.t.Helper(); h.letterOfIsOver(h.acme) }

// letterOfIsOver waits until the email to the waitlist of an organization, which the folder
// has, is sent or given up: until then what becomes of it is written down.
func (h *hosted) letterOfIsOver(id string) {
	h.t.Helper()
	mark := h.markOf(id)
	h.in(id, func(s *store.Store) {
		if err := support.Until("the email to the waitlist of "+mark+" to be over", func() (bool, string, error) {
			b, err := s.GetBroadcast(h.letters[mark])
			return b.Status == "done", b.Status, err
		}); err != nil {
			h.t.Fatal(err)
		}
	})
}

// connects gives somebody a connected app, as its sign-in does.
func connects(t *testing.T, people *access.Accounts, userID string) {
	t.Helper()
	connectsAs(t, people, userID, "An app")
}

// connectsAs is connects for an app with this name, and gives what the app has then.
func connectsAs(t *testing.T, people *access.Accounts, userID, name string) (pair access.TokenPair) {
	t.Helper()
	app, err := people.CreateOAuthClient(name, []string{"http://127.0.0.1:9/callback"}, []string{"authorization_code"})
	if err != nil {
		t.Fatal(err)
	}
	code, err := people.CreateAuthCode(access.AuthCode{ClientID: app.ID, UserID: userID, RedirectURI: app.RedirectURIs[0], Scopes: []string{"read"}})
	if err == nil {
		pair, err = people.ExchangeAuthCode(code, func(access.AuthCode) bool { return true })
	}
	if err != nil {
		t.Fatal(err)
	}
	return pair
}

// offer is one request that a page offers, as a browser would send it.
type offer struct {
	method, path, on string
	fields           url.Values
	may              url.Values // what else somebody can choose there: a box that isn't ticked, another button
}

// send makes the request, as a browser that is on the page.
func (o offer) send(v *visitor) answer {
	v.t.Helper()
	req := httptest.NewRequest(o.method, site+withoutPlace(o.path), nil)
	if o.method == "POST" {
		req = httptest.NewRequest(o.method, site+o.path, strings.NewReader(o.fields.Encode()))
		req.Header.Set("Content-Type", urlencoded)
	}
	if o.on != "" {
		req.Header.Set("Referer", site+o.on)
	}
	return v.send(req)
}

// fillIns is what somebody writes into the fields that a page leaves empty.
var fillIns = url.Values{"name": {"zz-new"}, "add": {"zz-new"}, "subject": {"zz-new"}, "body": {"zz-new"}, "postal": {"zz-new"}, "value": {"zz-new"}, "username": {"zz-new"}, "email": {"zz-new@people.example"}, "password": {"another long passphrase"}}

// offersOf opens every page there is, as somebody who follows every link, with what the side
// panel shows, and gives the first offer of each route: of a link, and of a form with what
// stands in it and something typed. It ends at pages that answer 400 or more, and names them.
func offersOf(t *testing.T, v *visitor, table chi.Routes, look func(path string, a answer)) map[string]offer {
	t.Helper()
	first := map[string]offer{}
	for name, all := range everyOfferOf(t, v, table, look) {
		first[name] = all[0]
	}
	return first
}

// everyOfferOf is offersOf with all the offers of each route, in the order in which they came.
func everyOfferOf(t *testing.T, v *visitor, table chi.Routes, look func(path string, a answer)) map[string][]offer {
	t.Helper()
	all := map[string][]offer{}
	note := func(method, path, on string, fields, may url.Values) {
		if route := routeOf(table, method, path); route != "" {
			name := method + " " + strings.TrimPrefix(route, v.root)
			all[name] = append(all[name], offer{method: method, path: path, on: on, fields: fields, may: may})
		}
	}
	read := func(path string, a answer) {
		look(path, a)
		for _, el := range a.elements {
			switch {
			case el.name == "a" && el.attr("href") != "":
				if at, err := url.Parse(path); err == nil {
					if to, err := at.Parse(el.attr("href")); err == nil && to.Host == "" && to.Scheme == "" {
						note("GET", to.RequestURI(), path, nil, nil)
					}
				}
			case el.name == "form" && !strings.EqualFold(el.attr("method"), "post"):
				note("GET", targetOf(path, el), path, fieldsOf(a, el.form), choicesOf(a, el))
			case el.name == "form":
				fields := fieldsOf(a, el.form)
				fields.Del("ask")                  // what a yes sends: the script, or the page that asks, leaves it out
				for _, other := range a.elements { // the tick boxes and buttons beside it, that name it
					if id := el.attr("id"); id != "" && other.attr("form") == id && other.attr("name") != "" && !fields.Has(other.attr("name")) {
						fields.Set(other.attr("name"), other.attr("value"))
					}
				}
				if fields.Has("name") && !fields.Has("shown") { // which says what was read beside it
					fields.Set("name", "") // settings that are sent as they stand change nothing
				}
				for name, other := range map[string]string{"trap": "zz-trap", "spam_threshold": "4", "text": "zz-new"} {
					if fields.Has(name) {
						fields.Set(name, other) // so do the other sections of a form
					}
				}
				for name, values := range fillIns {
					if fields.Has(name) && fields.Get(name) == "" {
						fields[name] = values
					}
				}
				if fields.Has("scopes") || strings.HasSuffix(el.attr("action"), "/admin/tokens") {
					fields.Set("scopes", "read")
				}
				note("POST", targetOf(path, el), path, fields, choicesOf(a, el))
			}
		}
	}
	eachPageOf(t, v, func(string) bool { return true }, func(path, _ string, a answer) {
		note("GET", path, "", nil, nil)
		read(path, a)
		if strings.Contains(path, "/submissions/") || strings.Contains(path, "sel=") || strings.HasSuffix(path, "/tokens/new") {
			read(path+" (the panel)", opened(v, path))
		}
	})
	return all
}

// choicesOf is every value that a form of a page can send of what stands there: each box and
// each button, ticked and pressed or not, and each choice of a list, beside it too.
func choicesOf(a answer, form element) url.Values {
	may, list := url.Values{}, ""
	id := form.attr("id")
	for _, el := range a.elements {
		ofIt := el.form == form.form || id != "" && el.attr("form") == id
		switch name := el.attr("name"); {
		case el.name == "select":
			if list = ""; ofIt {
				list = name
			}
		case el.name == "option" && list != "":
			may.Add(list, el.attr("value"))
		case ofIt && name != "" && (el.name == "input" || el.name == "button"):
			may.Add(name, el.attr("value"))
		}
	}
	return may
}

// noSay is what an organization says to somebody whose role is too small for a page, and for
// what they sent (planning/design/batch-7: role.no.page and role.no.action).
var (
	notThisPage = regexp.MustCompile(`This page is for owners\b`)
	notThisDeed = regexp.MustCompile(`(Nothing was [a-z ]+|Nobody was (?:removed|invited))\. You are an? (?:member|admin) of \x{2068}?Acme zz-acme\x{2069}? now, and only owners [a-z ]+\.`)
)

// apart is a name in a sentence of ours, with the two signs around it that keep the
// direction of the one out of the other.
func apart(name string) string { return "\u2068" + name + "\u2069" }

// isRefusal says in what an answer is not the one to a member of Acme whose role is too
// small for what they asked, or "".
func isRefusal(v *visitor, method string, a answer) string {
	v.t.Helper()
	switch {
	case a.to != "" && method != "POST":
		return "it leads elsewhere, to " + a.to
	case a.to != "" && !isIn(v.root, a.to):
		return "it leads out of the organization, to " + a.to
	case a.to == "" && a.status != http.StatusForbidden, a.to != "" && a.status != http.StatusFound && a.status != http.StatusSeeOther:
		return fmt.Sprintf("it answers %d", a.status)
	case a.header.Get("Content-Disposition") != "":
		return "it is a file: " + a.header.Get("Content-Disposition")
	}
	page, says := v.lands(a), notThisPage
	if method == "POST" {
		says = notThisDeed
	}
	if page.status != http.StatusForbidden && page.status != http.StatusOK || !says.MatchString(page.words) {
		return fmt.Sprintf("the page at the end, %s, answers %d and does not say %q: %.400q", page.path, page.status, says, mainOf(page).words)
	}
	return ""
}

// secrets are the two addresses in an answer. A member never sees one.
func secrets(a answer) (found []string) {
	for _, one := range []string{chatAddress, "zz-secret-chat", notifies, url.QueryEscape(notifies), url.QueryEscape(chatAddress)} {
		if strings.Contains(a.body, one) || strings.Contains(fmt.Sprint(a.header), one) {
			found = append(found, one)
		}
	}
	return found
}

// TestEveryRouteSaysWhoMayUseIt: an install's, an organization's and the front door's. A
// route that is added without a word on it is named here.
func TestEveryRouteSaysWhoMayUseIt(t *testing.T) { // ORG-AC12
	t.Parallel()
	h := theService(t, withApps)
	install, _ := testRouterWith(t, func(d *serverDeps) { d.cfg.MCPEnabled, d.cfg.MCPOAuth = true, true })
	front, ok := h.Handler.(*chi.Mux)
	if !ok {
		t.Fatal("the front door is no route table, so its routes can't be asked for")
	}
	for _, tc := range []struct {
		what  string
		table chi.Routes
		root  string
		least int
	}{{"an install", install, "", 60}, {"an organization", h.table(h.acme), rootOf(h.acme), 45}, {"the front door", front, "/o/{org}", 50}} {
		all := asksOf(t, tc.table, tc.root)
		if len(all) < tc.least {
			t.Errorf("%s has %d routes, so this looks at the wrong table", tc.what, len(all))
		}
		for _, line := range theTable {
			for _, name := range line.routes {
				if tc.what == "an install" && ofOrganizations.MatchString(name) {
					if _, there := all[name]; there {
						t.Errorf("ORG-AC29 an install has %s", name)
					}
					continue
				}
				asks, there := all[name]
				if !there {
					t.Errorf("ORG-AC12 %s: %s is not there, and stands in the table of this test", tc.what, name)
				} else if asks.action != "" && roles.As(roles.Member).Can(asks.action) != line.member || asks.action == "" {
					t.Errorf("ORG-AC12 %s: %s asks for %q (%q), and the spec says %q, for a member: %v", tc.what, name, asks.action, asks.none, line.line, line.member)
				}
			}
		}
		// Every role there is may read and mark, so the table can't tell those two apart: whoever may
		// nothing but read changes nothing, apart from which organizations are theirs.
		for name, asks := range all {
			if asks.action == roles.Read && !strings.HasPrefix(name, "GET ") && name != "POST /admin/organization/leave" && name != "POST /admin/organizations/new" {
				t.Errorf("ORG-AC12 %s: %s asks only for %q, and changes something", tc.what, name, asks.action)
			}
		}
		if tc.what != "an organization" {
			continue
		}
		// Whoever is signed in is asked everywhere, but for signing in and out and one's own account.
		var none []string
		for name, asks := range all {
			if asks.none != "" && strings.Contains(name, " /admin") {
				none = append(none, name)
			}
		}
		slices.Sort(none)
		if want := []string{"GET /admin/account", "GET /admin/account/delete", "GET /admin/login", "POST /admin/account/delete", "POST /admin/account/email", "POST /admin/account/password", "POST /admin/login", "POST /admin/logout"}; !slices.Equal(none, want) {
			t.Errorf("ORG-AC12 of an organization these ask for no role: %q, want %q", none, want)
		}
	}
}

// TestEachRoleAtEveryAddress asks for every route there is, as each role, with what the pages
// of an owner offer there: what the role may do is done, and what it may not is refused
// and changes nothing.
func TestEachRoleAtEveryAddress(t *testing.T) { // ORG-AC12, ORG-R7
	t.Parallel()
	for _, role := range []roles.Role{roles.Owner, roles.Admin, roles.Member} {
		t.Run(string(role), func(t *testing.T) {
			t.Parallel()
			h := withForms(t)
			h.in(h.acme, func(s *store.Store) { alreadyGives(t, s, "zz-acme-f"); lostItsEmail(t, s, "zz-acme-f", "zz-acme-gift") })
			table := h.table(h.acme)
			all := asksOf(t, table, rootOf(h.acme))
			mia := h.as(h.mia, h.acme)
			h.becomes(h.mia, h.acme, roles.Owner)
			invite := h.hasPeople()
			h.hasItsFile(h.mia, h.acme)
			h.in(h.acme, func(s *store.Store) {
				hasFailed(t, s, "zz-acme-1", "zz-acme-r1")
				missedTwenty(t, s, "zz-acme-f")
				agentAdds(t, s, "zz-acme-f", "", "webhook "+ordersHook)
				linkWaits(t, s, "zz-acme-f", newGuide)
			})
			offers := offersOf(t, mia, table, func(string, answer) {})
			for name, id := range map[string]string{"/admin/members/{id}/role": h.jon.ID, "/admin/members/{id}/remove": h.jon.ID,
				"/admin/members/invites/{id}/again": invite.ID, "/admin/members/invites/{id}/back": invite.ID} {
				if o, ok := offers["POST "+name]; ok {
					o.path, o.fields = mia.root+strings.Replace(name, "{id}", id, 1), url.Values{"role": {"member"}}
					offers["POST "+name] = o
				}
			}
			offers["POST /admin/twenty"] = connectsNothing(mia.root)
			// The closed page of a suspended one alone leads there.
			offers["GET "+formsPage] = offer{method: "GET", path: mia.root + formsPage}
			h.in(h.acme, func(s *store.Store) { // what is typed on the page of a step, and a step that can go down
				all, err := s.Steps("zz-acme-f")
				if err != nil || len(all) < 2 {
					t.Fatalf("the form has the steps %+v, %v; want two", all, err)
				}
				at := mia.root + "/admin/forms/zz-acme-f/after/"
				for name, o := range map[string]offer{
					"new/{kind}":  {path: at + "new/webhook", fields: url.Values{"target": {"https://zz-new.example/x"}}},
					"{step}":      {path: at + all[0].ID, fields: url.Values{"target": {"zz-new@people.example"}}},
					"{step}/move": {path: at + all[0].ID + "/move", fields: url.Values{"do": {"down"}}},
				} {
					name = "POST /admin/forms/{id}/after/" + name
					if was, ok := offers[name]; ok {
						was.path, was.fields = o.path, o.fields
						offers[name] = was
					}
				}
			})
			h.becomes(h.mia, h.acme, role)
			h.settled()
			var work *dbfail.Kept
			h.in(h.acme, func(s *store.Store) {
				if _, err := s.DB().Exec(`UPDATE submissions SET read = 0`); err != nil { // the pages were opened
					t.Fatal(err)
				}
				work = dbfail.Keep(t, s.DB())
			})
			people := dbfail.Keep(t, h.main.DB())

			var idle []string // what a role may do, and changes nothing
			for _, name := range slices.Sorted(maps.Keys(all)) {
				asks := all[name]
				if _, path, _ := strings.Cut(name, " "); asks.none != "" || onlyWithStripe(path) {
					continue
				}
				o, ok := offers[name]
				if !ok {
					t.Errorf("ORG-AC12 no page of an owner leads to %s, so it is not tested", name)
					continue
				}
				a := o.send(mia)
				h.settled()
				changed := work.Changed() + people.Changed()
				if roles.As(role).Can(asks.action) {
					if a.status >= 400 || notThisDeed.MatchString(mia.lands(a).words) {
						t.Errorf("ORG-AC12 %s of %s may %s, and gets %d: %.300q", name, role, asks.action, a.status, a.words)
					}
					if o.method == "POST" && changed == "" {
						idle = append(idle, name)
					}
				} else {
					if is := isRefusal(mia, o.method, a); is != "" {
						t.Errorf("ORG-AC12 %s of %s may not %s, and this is no refusal: %s", name, role, asks.action, is)
					}
					if changed != "" {
						t.Errorf("ORG-AC12 %s of %s is refused, and changed\n%s", name, role, changed)
					}
					if o.method == "GET" {
						for way, request := range map[string]*http.Request{"as a piece": aPiece("GET", o.path), "asked about": asBrowser("HEAD", o.path)} {
							if b := mia.send(request); b.status != http.StatusForbidden && b.status != http.StatusMethodNotAllowed || b.header.Get("Content-Disposition") != "" {
								t.Errorf("ORG-AC12 %s, %s, of %s answers %d", name, way, role, b.status)
							}
						}
					}
				}
				if role == roles.Member {
					if found := append(secrets(a), secrets(mia.lands(a))...); len(found) > 0 {
						t.Errorf("ORG-AC12 %s shows a member %q", name, found)
					}
				}
				work.Back()
				people.Back()
			}
			// These say something and write nothing: a report goes to the log, and
			// an organization is not deleted without its name typed (TestAWrongNameDeletesNothing), and
			// nothing is connected without a key.
			want := []string{"POST /admin/quarantine/{id}/report"}
			if role != roles.Member { // who is refused it
				want = append(want, "POST /admin/twenty")
			}
			if role == roles.Owner {
				want = slices.Insert(want, 0, "POST /admin/organization/delete")
			}
			if !slices.Equal(idle, want) {
				t.Errorf("as %s these did nothing, so that they are not refused is not known: %q, want only %q", role, idle, want)
			}
		})
	}
}
