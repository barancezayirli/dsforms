package main

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// A suspended organization at the front door (T62 of phase 6): every page of it, every tool of an agent, and what
// its visitors are told. Which route is closed and which goes on is judged by hand here, so a new one fails until
// it is. What is expected comes from planning/specs/ready-to-launch.md (LCH-R11, LCH-R14, LCH-AC11), the design's
// E6, and the drawing org.suspended. The walk is that of hosted_apart_test.go.

const itsReason = "It sent spam to people who never asked."

// closedToItsPeople are the pages of a suspended organization that show org.suspended and do nothing.
var closedToItsPeople = []string{
	"GET /admin",
	"GET /admin/forms", "GET /admin/forms/new", "POST /admin/forms/new", "GET /admin/forms/{formID}/submissions/{subID}", "POST /admin/forms/{formID}/submissions/{subID}/runs/{runID}/again", "GET /admin/forms/{id}", "GET /admin/forms/{id}/after", "GET /admin/forms/{id}/after/new", "GET /admin/forms/{id}/after/new/{kind}", "POST /admin/forms/{id}/after/new/{kind}", "GET /admin/forms/{id}/after/{step}", "POST /admin/forms/{id}/after/{step}", "POST /admin/forms/{id}/after/{step}/move", "POST /admin/forms/{id}/after/{step}/on", "POST /admin/forms/{id}/after/{step}/remove", "POST /admin/forms/{id}/after/{step}/send-link", "GET /admin/forms/{id}/after/{step}/turn-on", "POST /admin/forms/{id}/after/{step}/turn-on", "GET /admin/forms/{id}/connect", "GET /admin/forms/{id}/edit", "POST /admin/forms/{id}/edit", "GET /admin/forms/{id}/export", "GET /admin/forms/{id}/fields", "POST /admin/forms/{id}/fields", "GET /admin/forms/{id}/freebie", "POST /admin/forms/{id}/freebie", "GET /admin/forms/{id}/freebie/email", "GET /admin/forms/{id}/freebie/recipients", "POST /admin/forms/{id}/freebie/recipients/{message}/again", "POST /admin/forms/{id}/freebie/remove", "POST /admin/forms/{id}/freebie/turn-down", "POST /admin/forms/{id}/freebie/turn-on", "POST /admin/forms/{id}/read-all", "GET /admin/forms/{id}/ready", "POST /admin/forms/{id}/ready", "POST /admin/forms/{id}/send-link", "GET /admin/forms/{id}/spam", "POST /admin/forms/{id}/spam", "POST /admin/forms/{id}/submissions/bulk-delete",
	"GET /admin/members", "GET /admin/members/invite", "POST /admin/members/invite", "POST /admin/members/invites/{id}/again", "POST /admin/members/invites/{id}/back", "POST /admin/members/{id}/remove", "POST /admin/members/{id}/role",
	"GET /admin/organization", "POST /admin/organization",
	"GET /admin/plan",
	"GET /admin/quarantine", "POST /admin/quarantine/delete", "POST /admin/quarantine/empty", "POST /admin/quarantine/picked", "POST /admin/quarantine/{id}/report", "POST /admin/quarantine/{id}/restore",
	"GET /admin/rules", "POST /admin/rules", "POST /admin/rules/{id}/delete",
	"GET /admin/search",
	"GET /admin/settings/branding", "POST /admin/settings/branding",
	"GET /admin/skills", "GET /admin/skills/{file}",
	"POST /admin/submissions/{id}/delete", "POST /admin/submissions/{id}/tag",
	"GET /admin/tokens", "POST /admin/tokens", "POST /admin/tokens/grants/{id}/delete", "GET /admin/tokens/new", "POST /admin/tokens/{id}/delete",
	"GET /admin/twenty", "POST /admin/twenty", "POST /admin/twenty/again", "POST /admin/twenty/disconnect",
	"GET /admin/waitlists", "GET /admin/waitlists/new", "POST /admin/waitlists/new", "GET /admin/waitlists/{id}", "GET /admin/waitlists/{id}/broadcast", "POST /admin/waitlists/{id}/broadcast", "GET /admin/waitlists/{id}/broadcasts/{bid}", "POST /admin/waitlists/{id}/delete", "GET /admin/waitlists/{id}/edit", "POST /admin/waitlists/{id}/edit", "POST /admin/waitlists/{id}/entries/{entryID}/delete", "GET /admin/waitlists/{id}/export",
}

// closedToVisitors answer that the form is closed, and keep nothing.
var closedToVisitors = []string{"* /f/{formID}", "* /w/{waitlistID}", "GET /f/{formID}/form", "GET /f/{formID}/thanks", "GET /f/{formID}/thanks/{key}", "GET /f/{formID}/thanks/{key}/file"}

// whatGoesOn is each route that answers as before, by why.
var whatGoesOn = map[string][]string{
	"a person's own account, whatever they belong to": {"GET /admin/login", "POST /admin/login", "POST /admin/logout", "GET /admin/account", "POST /admin/account/email", "POST /admin/account/password",
		"GET /admin/account/delete", "POST /admin/account/delete", "POST /account/terms"},
	"its owner takes everything with them":     {"GET /admin/organization/data", "POST /admin/organization/data", "GET /admin/organization/data/file"},
	"its owner deletes it, with today's page":  {"GET /admin/organization/delete", "POST /admin/organization/delete"},
	"whoever may delete its forms deletes one": {"GET /admin/organization/forms", "POST /admin/forms/{id}/delete"},
	"a person leaves it, or begins another":    {"POST /admin/organization/leave", "GET /admin/organizations/new", "POST /admin/organizations/new"},
	"whoever is on a waitlist can leave it":    {"GET /w/{waitlistID}/leave/{key}", "POST /w/{waitlistID}/leave/{key}", "* /w/{waitlistID}/leave/{key}"},
	"it is of the service, and of no organization": {"GET /", "GET /healthz", "GET /embed.js", "* /static/*", "GET /success", "GET /signup", "POST /signup", "GET /forgot", "POST /forgot",
		"GET /verify", "GET /verify/", "POST /verify/", "GET /verify/{secret}", "POST /verify/{secret}", "POST /verify/again", "GET /verify/done",
		"GET /reset/", "POST /reset/", "GET /reset/{secret}", "POST /reset/{secret}", "GET /reset/done", "GET /address/", "POST /address/", "GET /address/{secret}", "POST /address/{secret}", "GET /address/done",
		"GET /account/deleted", "GET /organization/deleted", "GET /notify/done"},
	"a page of the website, which is of no organization": {"GET /pricing", "GET /self-hosting", "GET /terms", "GET /privacy", "GET /acceptable-use", "GET /data", "GET /robots.txt", "GET /sitemap.xml",
		"GET /privacy/dont-count", "HEAD /privacy/dont-count", "POST /privacy/dont-count", "POST /usage/weekly"},
	"somebody ends the emails that they get, or says that they want none": {"GET /notify/{secret}", "POST /notify/{secret}", "GET /notify/end/{key}", "POST /notify/end/{key}"},
	"an invite is of a person, who sees the closed page then":             {"GET /invite", "POST /invite", "GET /invite/{secret}"},
	"whoever runs the service has an agent, whatever organization is suspended": {"* /service/mcp", "* /service/oauth/authorize", "* /service/oauth/register", "* /service/oauth/token",
		"* /service/apps/{id}/disconnect", "* /service/deletions/{id}", "* /.well-known/oauth-protected-resource/service/mcp", "* /.well-known/oauth-authorization-server/service"},
	"an app is refused where it asks for something": {"* /.well-known/oauth-protected-resource", "* /.well-known/oauth-protected-resource/mcp", "* /.well-known/oauth-authorization-server", "* /oauth/register", "* /oauth/token"},
}

// closedToAgents refuse it by name, each in a test of its own below: a token and an app, and to let another app in.
var closedToAgents = []string{"* /mcp", "GET /oauth/authorize", "POST /oauth/authorize"}

// listedAs is the name by which a route stands in a list, "" for one that is in none.
func listedAs(name string, in []string) string {
	method, path, _ := strings.Cut(name, " ")
	for _, one := range []string{name, map[string]string{http.MethodHead: "GET "}[method] + path, "* " + path} {
		if slices.Contains(in, one) {
			return one
		}
	}
	return ""
}

func theyGoOn() (all []string) {
	for _, some := range whatGoesOn {
		all = append(all, some...)
	}
	return all
}

// TestEveryRouteIsJudgedForASuspendedOrganization: a route that is added fails here until somebody says whether it is
// closed. The next test asks it whether that holds.
func TestEveryRouteIsJudgedForASuspendedOrganization(t *testing.T) { // LCH-R14, design E6
	t.Parallel()
	h := theService(t, withApps)
	lists := map[string][]string{"closed to its people": closedToItsPeople, "closed to visitors": closedToVisitors, "closed to agents": closedToAgents, "goes on": theyGoOn()}
	used := map[string]bool{}
	for _, name := range h.everyRoute() {
		var in []string
		for what, list := range lists {
			if one := listedAs(name, list); one != "" {
				in = append(in, what)
				used[one] = true
			}
		}
		if len(in) != 1 {
			t.Errorf("LCH-R14 of %s it is said that for a suspended organization it is %q, want one of: closed to its people, closed to visitors, closed to agents, goes on", name, in)
		}
	}
	for what, list := range lists {
		for _, one := range list {
			if !used[one] {
				t.Errorf("LCH-R14 %s is said to be %s, and is no route", one, what)
			}
		}
	}
}

// suspends does the deed as another program does it: nothing that runs is told.
func (h *hosted) suspends(id string) {
	h.t.Helper()
	if changed, err := h.main.Suspend(id, itsReason, service.By{}); err != nil || !changed {
		h.t.Fatalf("LCH-R11 to suspend it: %v, %v", changed, err)
	}
}

func (h *hosted) restores(id string) {
	h.t.Helper()
	if changed, err := h.main.Restore(id, service.By{}); err != nil || !changed {
		h.t.Fatalf("LCH-R11 to restore it: %v, %v", changed, err)
	}
}

// saidBy is what an answer says to whoever reads it.
func saidBy(a answer) string {
	_, words := readHTML(a.body)
	return strings.NewReplacer("\u2068", "", "\u2069", "", "\u2019", "'").Replace(words)
}

func isSuspendedPage(a answer, name string) bool {
	return a.status == http.StatusForbidden && strings.Contains(saidBy(a), name+" is suspended") && strings.Contains(saidBy(a), "The suspension itself deletes nothing.")
}

// TestEveryRouteOfASuspendedOrganization, asked for by an owner who gives the ids of what is there: each that is
// closed says so and changes nothing, and each that goes on answers as it does in one that is open.
func TestEveryRouteOfASuspendedOrganization(t *testing.T) { // LCH-R14, LCH-AC11, design E6
	t.Parallel()
	open := twoApart(t, false)
	w := twoApart(t, false, func(w *twins) { w.suspends(w.acme) })
	own := func(int, string) (string, string) { return "own", "as it is" }
	name := w.nameOf(w.acme)
	asked := 0
	for _, route := range w.everyRoute() {
		method, _, _ := strings.Cut(route, " ")
		closed, visitors := listedAs(route, closedToItsPeople) != "", listedAs(route, closedToVisitors) != ""
		if !slices.Contains([]string{http.MethodGet, http.MethodPost, http.MethodHead}, method) || listedAs(route, closedToAgents) != "" {
			continue
		}
		// What takes posts alone says so to any other method, as ever.
		visitors = visitors && (method == http.MethodPost || !strings.HasPrefix(listedAs(route, closedToVisitors), "* "))
		for n, c := range callsOfRoute(route) {
			what := fmt.Sprintf("%s, called for time %d", route, n+1)
			got := w.does(what, method, w.fill(c, route, own), rootOf(w.acme), "")
			asked++
			switch {
			case method == http.MethodHead:
				if closed && got.status != http.StatusForbidden || visitors && got.status < http.StatusBadRequest {
					t.Errorf("design E6 %s is answered %d", what, got.status)
				}
			case closed:
				if !isSuspendedPage(got.answer, name) {
					t.Errorf("LCH-AC11 %s is answered %d, to %q: %.200q; want 403 and that it is suspended", what, got.status, got.to, saidBy(got.answer))
				}
			case visitors:
				if got.status < 400 || got.status > 499 || !strings.Contains(strings.ToLower(saidBy(got.answer)), "closed") {
					t.Errorf("design E6 %s is answered %d, to %q: %.200q; want that the form is closed", what, got.status, got.to, saidBy(got.answer))
				}
			default:
				if route == "GET "+formsPage { // which an open one has no need of: it leads to its forms (LCH-R18)
					if got.status != http.StatusOK {
						t.Errorf("LCH-R18 %s is answered %d, want the list", what, got.status)
					}
					continue
				}
				want := open.does(what, method, open.fill(c, route, own), rootOf(open.acme), "")
				if got.status != want.status {
					t.Errorf("design E6 %s is answered %d: %.200q; want %d as in one that is open", what, got.status, saidBy(got.answer), want.status)
				}
			}
			if (closed || visitors) && got.changed {
				t.Errorf("LCH-R14 %s changed something:\n%s", what, got.rows)
			}
		}
	}
	if asked < 120 {
		t.Errorf("only %d calls were made, so this tests little", asked)
	}
}

// TestEveryToolOfASuspendedOrganizationIsRefused, by a token and by an app that was let in, with the reason. None is
// ended by that: restored, each works again.
func TestEveryToolOfASuspendedOrganizationIsRefused(t *testing.T) { // LCH-R14, design E6
	t.Parallel()
	var tools []string
	w := twoApart(t, false, func(w *twins) {
		tools = namesOf(toolsOf(t, w.hosted, w.token))
		w.suspends(w.acme)
	})
	if len(tools) < 20 {
		t.Fatalf("there are only the tools %q, so this tests little", tools)
	}
	own := func(int, string) (string, string) { return "own", "as it is" }
	for who, token := range map[string]string{"a token": w.token, "an app": w.granted} {
		for _, tool := range tools {
			for _, c := range callsOfTools[tool] {
				got := w.asksATool(token, tool, w.fill(c, "POST /mcp", own).args)
				if got.status != http.StatusForbidden || !strings.Contains(got.body, "is suspended") {
					t.Errorf("design E6 %s that uses %s is told %d %.200q, want 403 and that the organization is suspended", who, tool, got.status, got.body)
				}
				if got.changed {
					t.Errorf("LCH-R14 %s that uses %s changed something:\n%s", who, tool, got.rows)
				}
			}
		}
		if a := w.calls("198.51.100.7", token); a.Code != http.StatusForbidden || !strings.Contains(a.Body.String(), "is suspended") {
			t.Errorf("design E6 %s that says hello is told %d %.200q", who, a.Code, a.Body.String())
		}
	}
	w.restores(w.acme)
	w.works("design E6 restored, a token", w.token)
	w.works("design E6 restored, an app", w.granted)
}

// TestWhatASuspendedOrganizationShowsToWhom, on any page: an owner can write to us and take everything along, and
// anybody else is told whom to ask.
func TestWhatASuspendedOrganizationShowsToWhom(t *testing.T) { // LCH-AC11, LCH-R14, org.suspended
	t.Parallel()
	h := theService(t, withContact)
	h.joinsAs(h.jon, h.acme, h.ada, service.Admin)
	h.suspends(h.acme)
	name := h.nameOf(h.acme)
	const first = "Its forms do not accept messages for now. The suspension itself deletes nothing."
	for _, path := range []string{"/admin", "/admin/forms", "/admin/members", "/admin/plan", "/admin/organization", "/admin/zz-no-page"} {
		for _, one := range []struct {
			who           access.User
			owns, deletes bool // the organization, and its forms
		}{{h.ada, true, true}, {h.jon, false, true}, {h.mia, false, false}} {
			a := h.as(one.who, h.acme).get(rootOf(h.acme) + path)
			what := one.who.Username + " at " + path
			if !isSuspendedPage(a, name) {
				t.Errorf("LCH-AC11 %s is answered %d: %.200q", what, a.status, saidBy(a))
				continue
			}
			words := saidBy(a)
			for _, says := range []string{first, "Change organization", "Sign out"} {
				if !strings.Contains(words, says) {
					t.Errorf("org.suspended %s isn't told %q: %s", what, says, words)
				}
			}
			for says, is := range map[string]bool{"We sent the reason to " + h.ada.Username: one.owns, "Write to us": one.owns, "Export everything": one.owns, removeIt: one.owns, deletesForm: one.deletes, "the owner, what happened": !one.owns, "Ask " + h.ada.Username: !one.owns} {
				if strings.Contains(words, says) != is {
					t.Errorf("org.suspended %s is told %q: %v, want %v: %s", what, says, !is, is, words)
				}
			}
			if strings.Contains(words, itsReason) {
				t.Errorf("org.suspended %s is told the reason, which went by email: %s", what, words)
			}
		}
	}
	page := h.as(h.ada, h.acme).get(rootOf(h.acme) + "/admin")
	if to := page.link(t, "Export everything"); !strings.HasSuffix(to, "/admin/organization/data") {
		t.Errorf("org.suspended Export everything leads to %q", to)
	}
	if to := page.link(t, removeIt); to != rootOf(h.acme)+removePage {
		t.Errorf("org.suspended %q leads to %q", removeIt, to)
	}
	// It is quiet, and after what somebody would rather do.
	if words := saidBy(page); strings.Index(words, "Write to us") > strings.Index(words, "Export everything") || strings.Index(words, "Export everything") > strings.Index(words, removeIt) {
		t.Errorf("org.suspended it has them in another order: %s", words)
	}
	if to := page.link(t, "Write to us"); !strings.HasPrefix(to, "mailto:"+contact) {
		t.Errorf("org.suspended Write to us leads to %q", to)
	}
	// Mia is in the other one too, which is as it was, and can be gone to.
	must(t, h.as(h.mia, h.box).get(rootOf(h.box)+"/admin"), http.StatusOK)
	// Whoever is in none of the two is told nothing, as of any other.
	if a := h.as(h.ben, h.box).get(rootOf(h.acme) + "/admin"); a.status != http.StatusNotFound || strings.Contains(saidBy(a), "suspended") {
		t.Errorf("LCH-R14 somebody of another organization is told %d: %.200q", a.status, saidBy(a))
	}
	h.restores(h.acme)
	must(t, h.as(h.ada, h.acme).get(rootOf(h.acme)+"/admin"), http.StatusOK)
}

// TestAnOwnerExportsAndLeavesASuspendedOrganization: nobody else has its file, and whoever is in it can go.
func TestAnOwnerExportsAndLeavesASuspendedOrganization(t *testing.T) { // LCH-R14, design E6
	t.Parallel()
	h := theService(t, withContact)
	h.joinsAs(h.jon, h.acme, h.ada, service.Admin)
	h.addsForm(h.acme, store.Form{ID: "zz-f9", Name: "Zz-form"})
	h.suspends(h.acme)
	owner := h.as(h.ada, h.acme)
	file := owner.loads(owner.makesFile(nil))
	if !strings.HasPrefix(file.body, "PK") || len(file.body) < 200 {
		t.Errorf("design E6 the file of everything is %d bytes, beginning %.20q", len(file.body), file.body)
	}
	for _, who := range []access.User{h.jon, h.mia} {
		for _, path := range []string{"/admin/organization/data", "/admin/organization/data/file"} {
			if a := h.as(who, h.acme).get(rootOf(h.acme) + path); a.status == http.StatusOK || strings.HasPrefix(a.body, "PK") {
				t.Errorf("design E6 %s at %s is answered %d, want no file", who.Username, path, a.status)
			}
		}
	}
	h.as(h.mia, h.acme).leaves()
	if is, err := h.main.Members(h.acme); err != nil || len(is) != 2 {
		t.Errorf("design E6 once Mia left there are %+v, %v, want the two others", is, err)
	}
}

// TestAnybodyButTheOnlyOwnerLeavesFromTheClosedPage, by the button and the question of the organization's own page, and is
// then where leaving always leads. The only owner has no such button: they would leave it with nobody.
func TestAnybodyButTheOnlyOwnerLeavesFromTheClosedPage(t *testing.T) { // LCH-R14, ORG-AC13, design E6
	t.Parallel()
	for name, one := range map[string]struct {
		who   func(h *hosted) access.User
		lands func(h *hosted) string // where they are afterwards
		left  string
	}{
		"a member of two":        {func(h *hosted) access.User { return h.mia }, func(h *hosted) string { return rootOf(h.box) + "/admin" }, "ada=owner jon=admin"},
		"an admin of no other":   {func(h *hosted) access.User { return h.jon }, func(h *hosted) string { return "/admin" }, "ada=owner mia=member"},
		"an owner beside others": {func(h *hosted) access.User { h.becomes(h.mia, h.acme, roles.Owner); return h.ada }, func(h *hosted) string { return "/admin" }, "jon=admin mia=owner"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := theService(t, withContact)
			h.joinsAs(h.jon, h.acme, h.ada, service.Admin)
			who := one.who(h)
			v, leave := h.as(who, h.acme), "Leave "+acmeName
			asked := func(page answer) string {
				if page.buttonOf(leave) == nil {
					t.Fatalf("LCH-R14 there is no %q on the page (%d): %.300s", leave, page.status, saidBy(page))
				}
				question := plainly(must(t, v.press(page, leave, nil), http.StatusOK))
				question.saysAll(t, "ORG-AC13", leave+"?", "You lose access at once")
				return mainOrAll(question).reads()
			}
			open := asked(plainly(v.get(v.root + "/admin/organization")))
			h.suspends(h.acme)
			closed := plainly(v.get(v.root + "/admin"))
			if !isSuspendedPage(closed, acmeName) {
				t.Fatalf("LCH-AC11 it is answered %d: %.200q", closed.status, saidBy(closed))
			}
			said := asked(closed)
			for _, words := range []string{"your tokens and connected apps for it end", "Its forms and messages stay."} {
				if strings.Contains(open, words) != strings.Contains(said, words) {
					t.Errorf("ORG-AC13 the question of a suspended one is another: %q, and of an open one: %q", said, open)
				}
			}
			areNow(t, "ORG-AC13 before the yes the people", len(strings.Fields(h.peopleOf(h.acme))), 3)
			question := plainly(v.press(closed, leave, nil))
			if back := v.lands(v.get(question.link(t, "Cancel"))); !isSuspendedPage(back, acmeName) {
				t.Errorf("LCH-R14 \"Cancel\" leads to %s (%d), want back to the closed page", back.path, back.status)
			}
			end := plainly(v.lands(v.press(question, "Leave", nil)))
			if end.status != http.StatusOK || end.path != one.lands(h) {
				t.Errorf("ORG-AC13 they are at %s (%d), want %s", end.path, end.status, one.lands(h))
			}
			end.saysAll(t, "ORG-AC13", "You left "+acmeName)
			areNow(t, "ORG-AC13 the people", h.peopleOf(h.acme), one.left)
		})
	}
	t.Run("the only owner", func(t *testing.T) {
		t.Parallel()
		h := theService(t, withContact)
		h.suspends(h.acme)
		if page := plainly(h.as(h.ada, h.acme).get(rootOf(h.acme) + "/admin")); page.buttonOf("Leave "+acmeName) != nil {
			t.Error("ORG-AC13 the only owner is offered to leave")
		}
	})
}

// TestAnOwnerDeletesASuspendedOrganization that pays, from the page that says so, with the question of any other one: it
// names what goes, says that nothing is paid back, and doesn't send them to a page that is closed. Then they can delete
// their account.
func TestAnOwnerDeletesASuspendedOrganization(t *testing.T) { // LCH-R14, PAY-AC36, PAY-AC38, org.suspended, org.delete.confirm
	t.Parallel()
	shop, _ := aStripe(t)
	_, price := shop.Sells("Bigger", 1300, map[string]string{"formward": "plan", "place": "3", "forms": "23", "users": "22", "submissions": "270", "held_days": "29", "emails": "0", "agents": "yes"})
	h := theService(t, func(d *hostedDeps) {
		withContact(d)
		d.paidAt(t, shop)
	})
	h.later(shop.Now().Add(time.Hour).Sub(h.now())) // so that it is paid an hour before the deed, by either clock
	hears := h.hearsFrom(shop)
	hears()
	customer, paid := shop.Bought(h.acme, stripetest.Good, price)
	hears()
	h.joinsAs(h.jon, h.acme, h.ada, service.Admin)
	h.suspends(h.acme)
	ada := h.as(h.ada, h.acme)
	alone := plainly(must(t, ada.lands(ada.get(deletePage)), http.StatusOK))
	alone.saysAll(t, "PAY-AC38", acmeName+" needs an owner first")

	first := must(t, ada.get(ada.root+"/admin"), http.StatusForbidden)
	question := plainly(must(t, ada.get(first.link(t, removeIt)), http.StatusOK))
	question.saysAll(t, "PAY-AC36", "Delete "+acmeName+"?", noWayBack, "1 form and ", "Access for 3 members and their agents",
		"The rest of the month you paid for is not paid back.", "Type "+acmeName+" to go on")
	question.saysNone(t, "LCH-R14", payFirst, "Open payment", itsReason)
	if back := ada.get(question.link(t, "Cancel")); back.status != http.StatusOK && !isSuspendedPage(back, acmeName) {
		t.Errorf("PAY-AC36 \"Cancel\" leads to an answer %d: %.200q", back.status, saidBy(back))
	}
	plainly(must(t, ada.lands(ada.post(ada.typesName(question, "Acme"))), http.StatusOK)).saysAll(t, "PAY-AC36 with another name", notItsName, "Delete "+acmeName+"?")
	for what, form := range map[string]url.Values{"no name": {"name": {""}}, "nothing at all": {}, "blanks": {"name": {"  "}}} {
		plainly(must(t, ada.lands(ada.post(ada.root+removePage, form)), http.StatusOK)).saysAll(t, "PAY-AC36 with "+what, notItsName, "Delete "+acmeName+"?")
	}
	for _, who := range []access.User{h.jon, h.mia} {
		v := h.as(who, h.acme)
		for how, a := range map[string]answer{"asks": v.get(v.root + removePage), "presses": v.post(v.root+removePage, url.Values{"name": {acmeName}})} {
			if !isSuspendedPage(a, acmeName) {
				t.Errorf("LCH-R14 %s %s, and is answered %d: %.200q", who.Username, how, a.status, saidBy(a))
			}
		}
	}
	h.settled()
	h.isLeft(t, "refused,", h.acme, true)

	plainly(ada.lands(ada.post(ada.typesName(question, acmeName)))).saysAll(t, "PAY-AC36", acmeName+" is deleted")
	h.settled()
	h.isLeft(t, "deleted,", h.acme, false)
	if is := shop.Does("GET", "subscriptions/"+paid)["status"]; is != "canceled" {
		t.Errorf("LCH-R14 what it paid is %v", is)
	}
	charges, _ := shop.Does("GET", "charges", "customer", customer, "limit", "100")["data"].([]any)
	if len(charges) != 1 || charges[0].(map[string]any)["amount_refunded"] != 0.0 {
		t.Errorf("LCH-R14 there are these payments: %v, want the one of before, and nothing of it back", charges)
	}
	if a := h.as(h.mia, h.box).get(rootOf(h.acme) + "/admin"); a.status != http.StatusNotFound || strings.Contains(saidBy(a), "suspended") {
		t.Errorf("PAY-AC37 once it is gone somebody who was in it is told %d: %.200q", a.status, saidBy(a))
	}
	page := plainly(must(t, ada.lands(ada.get(deletePage)), http.StatusOK))
	page.saysNone(t, "PAY-AC38 with nothing to own any more", "needs an owner first", acmeName)
	ada.lands(ada.press(page, deleteMine, typing{herPassword: theirPassphrase})).saysAll(t, "PAY-AC38", isDeleted)
	h.isGone("PAY-AC38", h.ada.Username)
}

// TestTheVisitorsOfASuspendedOrganization are told that the form is closed, in the way they asked, and nothing is
// kept. Those of another one are not. Restored, each is taken again.
func TestTheVisitorsOfASuspendedOrganization(t *testing.T) { // LCH-R14, design E6
	t.Parallel()
	h := theService(t, nil)
	h.hasFreebies(true)
	h.addsForm(h.acme, store.Form{ID: "f1", Name: "Contact"})
	h.addsWaitlist(h.acme, store.Waitlist{ID: "w1", Name: "Spring"})
	h.addsForm(h.box, store.Form{ID: "f9", Name: "Contact"})
	h.gives(h.acme, "f1", "ours.pdf", []byte("zz-the-gift"))
	h.spring("hannah@example.org")
	link := h.leaveLink("hannah@example.org")
	before, thanks, _ := isGiven(t, h, 1, "f1", elif)
	h.settled()
	had := h.holds(h.acme)
	h.suspends(h.acme)

	v := newVisitor(t, h)
	posts := map[string]string{"/f/f1": elif, "/w/w1": "email=zz-new@example.org"}
	for path, body := range posts {
		for _, accept := range []string{chrome, firefox, asJSON, "*/*", "none"} {
			a := v.sends(path, accept, urlencoded, body)
			if a.status < 400 || a.status > 499 || a.to != "" || !strings.Contains(strings.ToLower(a.body), "closed") {
				t.Errorf("design E6 %s asked with %.12q is answered %d, to %q: %.200q; want that it is closed", path, accept, a.status, a.to, a.body)
			}
			if accept == asJSON && !strings.HasPrefix(a.header.Get("Content-Type"), "application/json") {
				t.Errorf("design E6 %s asked for JSON is answered with %q", path, a.header.Get("Content-Type"))
			}
			if strings.Contains(strings.ToLower(a.body), "suspended") || strings.Contains(a.body, itsReason) {
				t.Errorf("design E6 %s tells a visitor of the suspension: %.200q", path, a.body)
			}
		}
	}
	for _, path := range []string{"/f/f1/form", "/f/f1/thanks", thanks, thanks + "/file"} {
		a := before.get(strings.TrimPrefix(path, site))
		if a.status < 400 || a.status > 499 || strings.Contains(a.body, "zz-the-gift") || !strings.Contains(strings.ToLower(a.body), "closed") || strings.Contains(a.body, "<form") {
			t.Errorf("design E6 %s is answered %d: %.200q; want that it is closed", path, a.status, a.body)
		}
	}
	h.settled()
	if now := h.holds(h.acme); now != had {
		t.Errorf("LCH-R14 while it is suspended something came in.\nbefore:\n%s\nafter:\n%s", had, now)
	}
	// Whoever is on the list can leave it.
	leavesByMail(t, "design E6", h, link)
	h.isOut("design E6 suspended,", "hannah@example.org", true)
	must(t, newVisitor(t, h).get(strings.TrimPrefix(link, site)), http.StatusOK)
	if _, a := fillsIn(t, h, 5, "f9", chrome, elif); a.status != http.StatusFound {
		t.Errorf("LCH-R14 the form of another one is answered %d", a.status)
	}

	h.restores(h.acme)
	for path, body := range posts {
		if a := newVisitor(t, h).sendsFrom("2001:db8:62::1", path, chrome, urlencoded, strings.NewReader(body)); a.status != http.StatusFound {
			t.Errorf("LCH-R11 restored, %s is answered %d: %.200q", path, a.status, a.body)
		}
	}
	isDownload(t, "LCH-R11 restored, the file", before.get(strings.TrimPrefix(thanks, site)+"/file"), "ours.pdf", []byte("zz-the-gift"))
}

// TestAnAppIsNotLetIntoASuspendedOrganization, by whoever may do so in one that is open.
func TestAnAppIsNotLetIntoASuspendedOrganization(t *testing.T) { // LCH-R14, design E6
	t.Parallel()
	h := theService(t, withApps)
	a := h.app("Assistant")
	v := h.as(h.mia, h.box)
	page := v.askedBy(a) // before the deed, and it is answered after it
	h.suspends(h.box)
	allow := page.buttonOf("Allow")
	if allow == nil {
		t.Fatalf("the question has no button Allow: %s", page.words)
	}
	values := maps.Clone(allow.values)
	values.Set("organization", h.box)
	got := v.post(allow.action, values)
	if strings.Contains(got.to, "code=") {
		t.Errorf("design E6 an app is let into it: %d, to %q", got.status, got.to)
	}
	var grants int
	if err := h.main.DB().QueryRow("SELECT count(*) FROM oauth_auth_codes WHERE organization_id = ?", h.box).Scan(&grants); err != nil || grants != 0 {
		t.Errorf("design E6 %d codes were made for it, %v", grants, err)
	}
}

// TestAnAppAsksInAnOpenOrganization: where nobody chose one, a suspended one that was used last keeps no app from the others. Of
// those that are open it is the one used last, and the rest of the question is as it was.
func TestAnAppAsksInAnOpenOrganization(t *testing.T) { // LCH-R14, ORG-AC15, settings.approve.4
	t.Parallel()
	h := theService(t, withApps)
	const never = "Aardvark" // the first by name, and never used
	h.organizationOf(h.mia, never)
	for _, id := range []string{h.box, h.acme} {
		if err := h.main.SetLastUsed(id, h.mia.ID); err != nil {
			t.Fatal(err)
		}
	}
	h.suspends(h.acme)
	a, mia := h.app("Assistant"), h.browser()
	// Signed out, as somebody comes from an app.
	in := mia.lands(must(t, mia.get(a.question), http.StatusFound))
	page := must(t, mia.lands(mia.press(in, "Sign in", typing{"Email": h.mia.Username, "Password": theirPassphrase})), http.StatusOK)
	page.saysAll(t, "ORG-AC15", "Let Assistant in?")
	c := page.organizations(t)
	if want := []string{never, h.nameOf(h.acme), h.nameOf(h.box)}; !slices.Equal(c.names, want) || c.chosen != h.nameOf(h.box) {
		t.Errorf("ORG-AC15 she can choose %q, and %q is chosen; want hers by name, %q, and of the open ones the one used last, %q", c.names, c.chosen, want, h.nameOf(h.box))
	}
	if !strings.Contains(page.words, "Quotes zz-box") || strings.Contains(page.words, "zz-acme-f") || strings.Contains(page.words, "Quotes zz-acme") {
		t.Errorf("ORG-AC15 of the forms it shows %.900s; want those of the one that is chosen", page.words)
	}
	p := a.fetches(codeOf(t, mia.answers(page, "Allow", nil)))
	h.sees(t, "let into the open one", p.Access, h.box)
	var elsewhere int
	if err := h.main.DB().QueryRow("SELECT count(*) FROM oauth_grants WHERE organization_id <> ?", h.box).Scan(&elsewhere); err != nil || elsewhere != 0 {
		t.Errorf("LCH-R14 the app is let into %d others too, %v", elsewhere, err)
	}

	// The next one that is open, though it was never used.
	h.suspends(h.box)
	if c := mia.askedBy(h.app("Another")).organizations(t); c.chosen != never {
		t.Errorf("ORG-AC15 with one open alone %q is chosen, want %q", c.chosen, never)
	}
}

// TestAnAppIsToldThatASuspendedOrganizationIsClosed: where she names it herself, though another is open, and where none is. What
// she had open before still lets the app into the open one.
func TestAnAppIsToldThatASuspendedOrganizationIsClosed(t *testing.T) { // LCH-R14, ORG-AC15, org.suspended
	t.Parallel()
	h := theService(t, withApps)
	if err := h.main.SetLastUsed(h.box, h.mia.ID); err != nil {
		t.Fatal(err)
	}
	a, mia := h.app("Assistant"), h.as(h.mia, h.box)
	acme, box := h.nameOf(h.acme), h.nameOf(h.box)
	h.suspends(h.acme)
	asked, before := mia.askedBy(a), h.granted()
	c := asked.organizations(t)
	for _, button := range []string{showForms, "Allow"} {
		shut := mia.lands(mia.answers(asked, button, func(f url.Values) { f.Set(c.field, c.value[acme]) }))
		if !isSuspendedPage(shut, acme) {
			t.Errorf("LCH-R14 %q with the suspended one is answered %d: %.300q", button, shut.status, saidBy(shut))
		}
	}
	if after := h.granted(); after != before {
		t.Errorf("LCH-R14 the app was let in: %v, before %v", after, before)
	}
	h.sees(t, "let into the open one afterwards", a.fetches(codeOf(t, mia.answers(asked, "Allow", nil))).Access, h.box)

	// With none open it is the page of the one used last, and nothing is asked.
	h.suspends(h.box)
	shut := mia.lands(mia.get(a.question))
	if !isSuspendedPage(shut, box) || shut.buttonOf("Allow") != nil {
		t.Errorf("LCH-R14 with both suspended she is answered %d: %.300q", shut.status, saidBy(shut))
	}
}

// TestAPageOfASuspendedOrganizationWithoutAReason: one that was suspended since the copy that the service was put back from, and
// then deleted, is there again and closed, and the reason isn't known any more (docs/hosted.md). Each page is the same as with
// one, and none has a place that is empty. No plan can be bought.
func TestAPageOfASuspendedOrganizationWithoutAReason(t *testing.T) { // LCH-R14, LCH-R12, org.suspended, service.delete.org
	t.Parallel()
	h := theService(t, func(d *hostedDeps) { withOwner(d); withContact(d) })
	h.joinsAs(h.jon, h.acme, h.ada, service.Admin)
	h.suspends(h.acme)
	name, asked := h.nameOf(h.acme), h.asker().asksFor(anOrganization, h.acme, theyAsked)
	pages := func() map[string]answer {
		return map[string]answer{
			"its owner":                h.as(h.ada, h.acme).get(rootOf(h.acme) + "/admin"),
			"an admin":                 h.as(h.jon, h.acme).get(rootOf(h.acme) + "/admin"),
			"a member":                 h.as(h.mia, h.acme).get(rootOf(h.acme) + "/admin"),
			"its owner, who deletes":   h.as(h.ada, h.acme).asksToRemove(),
			"whoever runs the service": h.as(h.ben, h.box).opensIt(asked),
		}
	}
	with := pages()
	h.exec("UPDATE organizations SET suspended_why = '' WHERE id = ?", h.acme)
	for who, page := range pages() {
		if page.status != with[who].status || saidBy(page) != saidBy(with[who]) || len(page.elements) != len(with[who].elements) {
			t.Errorf("LCH-R14 without a reason %s reads (%d)\n%s, and with one (%d)\n%s", who, page.status, saidBy(page), with[who].status, saidBy(with[who]))
		}
	}
	inThisOrder(t, "service.delete.org", mainOf(h.as(h.ben, h.box).opensIt(asked)), "Suspended", "Since ", "Reason", theyAsked)
	if is := h.run().looksAt(h.acme); !is.Suspended || is.SuspendedSince == "" || is.SuspendedWhy != "" {
		t.Errorf("LCH-R10 the agent of whoever runs the service reads %+v, want that it is suspended, and no reason", is)
	}
	ada := h.as(h.ada, h.acme)
	for _, path := range []string{"/admin/plan", "/admin/plan/choose", "/admin/plan/choose/small"} {
		for way, a := range map[string]answer{"get": ada.get(rootOf(h.acme) + path), "post": ada.post(rootOf(h.acme)+path, url.Values{"extra": {"mail"}})} {
			if !isSuspendedPage(a, name) {
				t.Errorf("LCH-R14 its owner's %s of %s is answered %d, to %q", way, path, a.status, a.to)
			}
		}
	}
}

// TestNoRoleOpensAPageOfASuspendedOrganization, by a post either, whatever is sent with it.
func TestNoRoleOpensAPageOfASuspendedOrganization(t *testing.T) { // LCH-R14, LCH-AC11
	t.Parallel()
	h := theService(t, nil)
	h.suspends(h.acme)
	for _, role := range []roles.Role{roles.Member, roles.Admin, roles.Owner} {
		h.becomes(h.mia, h.acme, role)
		v := h.as(h.mia, h.acme)
		for _, path := range []string{"/admin/forms/new", "/admin/members/invite", "/admin/organization", removePage, "/admin/settings/branding"} {
			a := v.post(rootOf(h.acme)+path, url.Values{"name": {"zz-changed"}, "email": {"zz-new@people.example"}, "role": {"member"}, "show": {"off"}})
			if path == removePage && role == roles.Owner {
				plainly(a).saysAll(t, "PAY-AC36 an owner, with another name typed", notItsName)
			} else if !isSuspendedPage(a, h.nameOf(h.acme)) {
				t.Errorf("LCH-AC11 a post of a person with the role %q to %s is answered %d, to %q", role, path, a.status, a.to)
			}
		}
	}
	if got := h.nameOf(h.acme); strings.Contains(got, "zz-changed") {
		t.Errorf("LCH-R14 its name is %q now", got)
	}
}

// hasNoMenu fails unless a page of a suspended organization stands by itself: no menu, no search, no tabs, and no link
// to what is closed but the one that says so.
func (v *visitor) hasNoMenu(what string, a answer, name string) {
	v.t.Helper()
	back, menu := false, []string{}
	for _, el := range a.elements {
		class, to := " "+el.attr("class")+" ", el.attr("href")
		legal := strings.Contains(class, " legal-links ") // to the terms and the privacy page
		if el.name == "nav" && !legal || el.name == "aside" || el.attr("role") == "search" {
			menu = append(menu, "<"+el.name+class+">")
		}
		if el.name == "a" && strings.HasPrefix(to, v.root+"/admin") && isSuspendedPage(v.get(to), name) {
			if to == v.root+"/admin" {
				back = true
			} else {
				menu = append(menu, strings.TrimPrefix(to, v.root))
			}
		}
	}
	if len(menu) > 0 {
		v.t.Errorf("design E6 %s has these of the menu, or that are closed: %q", what, menu)
	}
	if (strings.HasPrefix(what, "organization/") || what == "account") && (!back || !strings.Contains(saidBy(a), name+" is suspended")) {
		v.t.Errorf("design E6 %s should say that %s is suspended, and lead back to that page (%v): %.300q", what, name, back, saidBy(a))
	}
}

// TestWhatGoesOnOfASuspendedOrganizationStandsByItself: everything that the menu leads to is closed.
func TestWhatGoesOnOfASuspendedOrganizationStandsByItself(t *testing.T) { // LCH-R14, design E6
	t.Parallel()
	h := theService(t, withContact)
	h.suspends(h.acme)
	name := h.nameOf(h.acme)
	ada := h.as(h.ada, h.acme)
	pages := map[string]answer{
		"organization/data":                    must(t, ada.get(ada.root+"/admin/organization/data"), http.StatusOK),
		"organization/data, with the file":     ada.makesFile(nil),
		"organization/delete":                  must(t, ada.get(ada.root+removePage), http.StatusOK),
		"organization/delete, a name mistyped": must(t, ada.lands(ada.post(ada.typesName(plainly(ada.get(ada.root+removePage)), "zz"))), http.StatusOK),
	}
	pages["account"] = must(t, ada.get(ada.root+"/admin/account"), http.StatusOK)
	pages["organization/forms"] = must(t, ada.get(ada.root+formsPage), http.StatusOK)
	first := ada.get(ada.root + "/admin")
	pages["Change organization, with no other"] = must(t, ada.get(first.link(t, "Change organization")), http.StatusOK)
	for what, a := range pages {
		ada.hasNoMenu(what, a, name)
	}
	if to := first.link(t, "Change organization"); !strings.HasSuffix(to, "/admin/organizations/new") {
		t.Errorf("design E6 with no other organization \"Change organization\" leads to %q", to)
	}
	h.restores(h.acme)
	if a := must(t, ada.get(ada.root+removePage), http.StatusOK); !slices.ContainsFunc(a.elements, func(el element) bool { return el.name == "nav" }) {
		t.Error("design E6 restored, the page has no menu")
	}
}

// TestAnAnswerToAnEmailOfOursReachesUs, of every email that the service itself sends: some ask for one, and SMTP_FROM
// may be read by nobody. What an organization sends to its list isn't ours to answer.
func TestAnAnswerToAnEmailOfOursReachesUs(t *testing.T) { // LCH-R11, email.service, design E9
	t.Parallel()
	box := postbox.Open(t)
	sending, stop := context.WithCancel(context.Background())
	h := theService(t, func(d *hostedDeps) {
		withContact(d)
		d.sendsTo(box)
		d.sending = sending
	})
	t.Cleanup(stop)
	looks := func() { h.behind.LookAtChanges(context.Background()); h.settled() }
	v := h.browser()
	v.lands(v.press(must(t, v.get("/forgot"), http.StatusOK), "Send the link", typing{"Email": h.ada.Username}))
	h.as(h.ada, h.acme).makesFile(nil)
	looks()
	h.suspends(h.acme)
	looks()
	h.restores(h.acme)
	looks()
	ours := map[string]int{"Choose a new password": 0, "Your export is ready": 0, h.nameOf(h.acme) + " is suspended": 0, h.nameOf(h.acme) + " is open again": 0}
	others := 0
	for _, one := range box.Got() {
		e := one.Open(t)
		_, is := ours[e.Subject]
		if ours[e.Subject]++; !is { // of Acme to somebody on its list
			delete(ours, e.Subject)
			others++
		}
		if to := e.Header.Get("Reply-To"); strings.Contains(to, contact) != is {
			t.Errorf("email.service an answer to %q goes to %q; that it goes to %s should be %v", e.Subject, cmp.Or(to, "whom SMTP_FROM names"), contact, is)
		}
	}
	for subject, many := range ours {
		if many != 1 {
			t.Errorf("email.service %d emails %q went out, want one", many, subject)
		}
	}
	if others == 0 {
		t.Error("no email of an organization went out, so this doesn't tell the two apart")
	}
}

// TestThePagesOfPayingAreClosedWhileItIsSuspended: they are there with Stripe alone, so the lists above can't have them.
// Nothing is begun or changed at Stripe by them, whose news are heard as ever. "Choose this" on the website leads its owner
// to the closed page, and to the plan once it is restored.
func TestThePagesOfPayingAreClosedWhileItIsSuspended(t *testing.T) { // LCH-R14, LCH-AC11, LCH-R2, design E6
	t.Parallel()
	c := aCounter(t, aMarchDay)
	ada, name, ways := c.owner(), c.nameOf(c.acme), c.waysToPay()
	choose := must(t, c.browser().get(thePrices), http.StatusOK).cardOf(t, "Small").link(t, "Choose this")
	c.suspends(c.acme)
	asked := len(c.stripe.Asked())
	for route := range c.addressesOfPaying() { // with those that are added later
		if strings.HasSuffix(route, "/*") {
			ways[route] = "/admin/plan/never"
		}
		path := ways[route]
		if path == "" {
			t.Errorf("LCH-AC11 nobody said how %s is called: add it to waysToPay", route)
			continue
		}
		a := answer{}
		if strings.HasPrefix(route, "POST ") {
			a = ada.post(ada.root+path, url.Values{})
		} else {
			a = ada.get(ada.root + path)
		}
		if !isSuspendedPage(a, name) {
			t.Errorf("LCH-AC11 %s is answered %d, to %q: %.200q; want 403 and that it is suspended", route, a.status, a.to, saidBy(a))
		}
	}
	if a := ada.lands(ada.get(choose)); !isSuspendedPage(a, name) {
		t.Errorf("LCH-AC11 \"Choose this\" is answered %d: %.200q; want 403 and that it is suspended", a.status, saidBy(a))
	}
	for _, one := range c.stripe.Asked()[asked:] {
		if one.Method != http.MethodGet {
			t.Errorf("LCH-R14 Stripe is asked for %s %s", one.Method, one.Path)
		}
	}
	c.alsoSells("huge", "Huge", 9900, ofBig)
	if len(c.stripe.News()) == 0 {
		t.Error("Stripe has no news, so this doesn't show that they are heard")
	}
	c.hearsFrom(c.stripe)() // each is answered 200
	c.restores(c.acme)
	c.before("LCH-R2 restored", plainly(must(t, ada.lands(ada.get(choose)), http.StatusOK)), c.acme, "small")
}

// TestAnOnlyOwnerIsNotSentToAPageThatIsClosed: before their account they have to delete the organization. To make somebody
// else an owner is on a page that is closed while it is suspended.
func TestAnOnlyOwnerIsNotSentToAPageThatIsClosed(t *testing.T) { // LCH-R14, design E6
	t.Parallel()
	h := theService(t, withContact)
	h.suspends(h.acme)
	ada := h.as(h.ada, h.acme)
	a := must(t, ada.get(ada.root+"/admin/account/delete"), http.StatusOK)
	ada.hasNoMenu("account/delete", a, h.nameOf(h.acme))
	if !slices.ContainsFunc(a.elements, func(el element) bool { return el.name == "a" && el.attr("href") == ada.root+removePage }) {
		t.Errorf("design E6 the page to delete an account doesn't lead to that to delete the organization: %.400q", saidBy(a))
	}
}

// TestAPageWithoutTheMenuHasTheScriptsOfOneWithIt: a page of an organization is made to work with them, and a suspended
// one has a frame of its own. The pages are read off the route table, so that one which goes on later is asked too.
func TestAPageWithoutTheMenuHasTheScriptsOfOneWithIt(t *testing.T) { // LCH-R14, design E6
	t.Parallel()
	h := theService(t, withContact)
	ada := h.as(h.ada, h.acme)
	pages := map[string]answer{}
	read := func(path string) answer {
		return ada.lands(ada.get(ada.root + path))
	}
	for _, route := range h.everyRoute() {
		method, path, _ := strings.Cut(route, " ")
		if method == http.MethodGet && strings.HasPrefix(path, "/admin/") && path != "/admin/login" && listedAs(route, theyGoOn()) != "" {
			pages[path] = read(path)
		}
	}
	// What makes a page work, in its order: each script, the mark that there are scripts, and where the drawer goes.
	needs := func(a answer) (all []string) {
		for _, el := range a.elements {
			switch src, _, _ := strings.Cut(el.attr("src"), "?"); {
			case el.name == "script" && src != "":
				all = append(all, src)
			case el.name == "script" && strings.Contains(el.text, "classList.add('js')"):
				all = append(all, "says that there are scripts")
			case el.attr("id") == "drawer-root":
				all = append(all, "a place for the drawer")
			}
		}
		return all
	}
	h.suspends(h.acme)
	compared := 0
	for path, open := range pages {
		want, got := needs(open), needs(read(path))
		if len(want) < 5 {
			t.Errorf("%s of an open organization has only %q, so this looks at the wrong page", path, want)
			continue
		}
		compared++
		if !slices.Equal(got, want) {
			t.Errorf("design E6 %s of a suspended organization has %q, want as in an open one %q", path, got, want)
		}
	}
	if compared < 5 {
		t.Errorf("only %d pages were compared: %q", compared, slices.Sorted(maps.Keys(pages)))
	}
}

// TestAVisitorsWayAsksTheMainDatabaseOnce for whose an address is and whether it is suspended, and then for what the plan
// allows, as before there were suspensions. What is asked in between can lose a message that is there already: this is
// how TestAMessageIsKeptWhenThePlanCanNotBeRead was broken. The numbers are those of the version before (b5b28f79).
func TestAVisitorsWayAsksTheMainDatabaseOnce(t *testing.T) { // LCH-R14, ORG-AC19, E4, design E6
	t.Parallel()
	h := theService(t, nil)
	q := dbfail.Watch(t, h.main.DB())
	q.OfTheRequestAlone()
	n := 100
	asks := func(method, path, accept, kind, body string) func() answer {
		return func() answer {
			n++
			req := httptest.NewRequest(method, site+path, strings.NewReader(body))
			req.Header.Set("X-Forwarded-For", fmt.Sprintf("2001:db8:62::%x", n))
			req.Header.Set("Origin", "https://shop.example")
			req.Header.Set("Accept", accept)
			if body != "" {
				req.Header.Set("Content-Type", kind)
			}
			if method == http.MethodOptions {
				req.Header.Set("Access-Control-Request-Method", http.MethodPost)
			}
			return newVisitor(t, h).send(req)
		}
	}
	const asked = "application/json"
	for what, way := range map[string]struct {
		does func() answer
		asks int
	}{
		"a form of a page":           {asks("POST", "/f/zz-acme-f", chrome, urlencoded, "message=zz-a"), 3},
		"a form by a script":         {asks("POST", "/f/zz-acme-f", asJSON, urlencoded, "message=zz-b"), 3},
		"a form as JSON":             {asks("POST", "/f/zz-acme-f", asJSON, asked, `{"message":"zz-c"}`), 3},
		"spam":                       {asks("POST", "/f/zz-acme-f", chrome, urlencoded, spam+"zz-d"), 2},
		"a waitlist of a page":       {asks("POST", "/w/zz-acme-w", chrome, urlencoded, "email=zz-e@example.org"), 2},
		"a waitlist by a script":     {asks("POST", "/w/zz-acme-w", asJSON, asked, `{"email":"zz-f@example.org"}`), 2},
		"a browser that asks before": {asks("OPTIONS", "/f/zz-acme-f", "*/*", "", ""), 0},
		"the same of a waitlist":     {asks("OPTIONS", "/w/zz-acme-w", "*/*", "", ""), 0},
		"the page of a form":         {asks("GET", "/f/zz-acme-f/form", chrome, "", ""), 2},
		"the page of thanks":         {asks("GET", "/f/zz-acme-f/thanks", chrome, "", ""), 2},
	} {
		a := way.does() // the organization is open from now on
		if a.status >= 400 {
			t.Fatalf("%s is answered %d, so this tests nothing: %.200q", what, a.status, a.body)
		}
		h.settled()
		if got := q.During(nil, func() { a = way.does() }); got != way.asks {
			t.Errorf("ORG-AC19 for %s the main database is asked %d times, want %d: %q", what, got, way.asks, q.Who())
		}
		if a.status >= 400 {
			t.Errorf("ORG-AC19 %s is answered %d: %.200q", what, a.status, a.body)
		}
		h.settled()
		if way.asks < 2 {
			continue // there is no question after the first
		}
		// Whatever is asked after the first question loses nobody anything.
		q.During(func(at int) bool { return at > 1 }, func() { a = way.does() })
		if a.status >= 400 {
			t.Errorf("ORG-AC19 %s, where the main database fails after the first question, is answered %d: %.200q", what, a.status, a.body)
		}
		h.settled()
	}
}
