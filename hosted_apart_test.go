package main

import (
	"cmp"
	"context"
	"fmt"
	"html"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/auth"
	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/flash"
	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// The proof that two organizations of the service never meet (T15 of phase 2), on everything
// there is: the routes come from the running program, and one that nobody has said how to call
// fails here by its name. The tools of the agents are in hosted_apart_agents_test.go.

// call is a request as somebody makes it in their own organization, with <kind> wherever an id
// stands, in its address and in what it sends.
type call struct {
	path   string // "" is the route as it stands
	fields url.Values
	args   string // of a tool, as they are sent
	// some says that of several picked ones those that are there are done. Without it nothing
	// is done unless all are there.
	some bool
	// idle is why nothing shows whether the id was one's own.
	idle string
	// still is why it changes nothing, though it is no question. Without it one's own is changed.
	still string
	// no is why no id stands in it, or why one is no secret. It is asked all the same, with ids
	// beside it.
	no string
}

// fieldsWith are the fields, each with one value or, for some, with several.
func fieldsWith(pairs ...string) url.Values {
	out := url.Values{}
	for i := 0; i < len(pairs); i += 2 {
		out.Add(pairs[i], pairs[i+1])
	}
	return out
}

const (
	noID        = "it takes no id"
	ofVisitors  = "the address of a form or a waitlist is public"
	oneIsSecret = "what stands in it is itself the secret, and lets in whoever has it"
	leadsTo     = "it leads to the page of the id, which is asked for by itself"
	toWhom      = "an invite is told of to whom it was sent alone"
	ofTheDoor   = "a page of the service, outside every organization"
	ofTheOwner  = "whoever runs the service has it alone, for an agent of theirs (hosted_owner_access_test.go)"
)

// callsOf says how each route is called. A route that is an install's, an organization's or
// the front door's is one: the same words of an address mean the same everywhere.
var callsOf = map[string][]call{
	"GET /":                        {{no: noID}},
	"GET /admin":                   {{path: "/admin?range=7", no: noID}},
	"GET /admin/login":             {{no: noID}},
	"POST /admin/login":            {{no: noID}},
	"POST /admin/logout":           {{no: noID}},
	"GET /admin/account":           {{no: noID}},
	"POST /admin/account/email":    {{no: noID}},
	"POST /admin/account/password": {{no: noID}},
	"GET /admin/account/delete":    {{no: noID}},
	"POST /admin/account/delete":   {{no: noID}},

	"GET /admin/forms":                       {{no: noID}},
	"GET /admin/forms/new":                   {{no: noID}},
	"POST /admin/forms/new":                  {{fields: fieldsWith("name", "zz-new"), no: noID}},
	"GET /admin/forms/{id}":                  {{path: "/admin/forms/<form>?page=1"}},
	"GET /admin/forms/{id}/edit":             {{path: "/admin/forms/<form>/edit"}},
	"POST /admin/forms/{id}/edit":            {{path: "/admin/forms/<form>/edit", fields: fieldsWith("name", "zz-new")}},
	"GET /admin/forms/{id}/connect":          {{path: "/admin/forms/<form>/connect"}},
	"GET /admin/forms/{id}/fields":           {{path: "/admin/forms/<form>/fields"}},
	"POST /admin/forms/{id}/fields":          {{path: "/admin/forms/<form>/fields", fields: fieldsWith("accept", "list", "row", "1", "name-1", "zz-field", "kind-1", "text", "trap", "zz-trap")}},
	"GET /admin/forms/{id}/spam":             {{path: "/admin/forms/<form>/spam"}},
	"POST /admin/forms/{id}/spam":            {{path: "/admin/forms/<form>/spam", fields: fieldsWith("spam_threshold", "4")}},
	"GET /admin/forms/{id}/after":            {{path: "/admin/forms/<form>/after"}},
	"GET /admin/forms/{id}/after/new":        {{path: "/admin/forms/<form>/after/new"}},
	"GET /admin/forms/{id}/after/new/{kind}": {{path: "/admin/forms/<form>/after/new/webhook"}, {path: "/admin/forms/<form>/after/new/waitlist"}},
	"POST /admin/forms/{id}/after/new/{kind}": {{path: "/admin/forms/<form>/after/new/webhook", fields: fieldsWith("target", "https://zz-new.example/x")},
		{path: "/admin/forms/<form>/after/new/webhook", fields: fieldsWith("target", chatAddress, "do", "test"), still: "it sends one, and keeps nothing"},
		{path: "/admin/forms/<form>/after/new/waitlist", fields: fieldsWith("target", "<waitlist>")}},
	"GET /admin/forms/{id}/after/{step}": {{path: "/admin/forms/<form2>/after/<step>"}},
	"POST /admin/forms/{id}/after/{step}": {{path: "/admin/forms/<form2>/after/<step>", fields: fieldsWith("target", "https://zz-new.example/x")},
		{path: "/admin/forms/<form2>/after/<step>", fields: fieldsWith("target", chatAddress, "do", "test"), still: "it sends one, and keeps nothing"}},
	"POST /admin/forms/{id}/after/{step}/on":                    {{path: "/admin/forms/<form2>/after/<step>/on", fields: fieldsWith("on", "false")}},
	"POST /admin/forms/{id}/after/{step}/move":                  {{path: "/admin/forms/<form2>/after/<step>/move", fields: fieldsWith("do", "down")}},
	"POST /admin/forms/{id}/after/{step}/remove":                {{path: "/admin/forms/<form2>/after/<step>/remove"}},
	"POST /admin/forms/{id}/after/{step}/send-link":             {{path: "/admin/forms/<form2>/after/<step>/send-link", idle: "it is a webhook, which nobody is asked about"}},
	"GET /admin/forms/{id}/export":                              {{path: "/admin/forms/<form>/export"}},
	"POST /admin/forms/{id}/delete":                             {{path: "/admin/forms/<form>/delete"}},
	"POST /admin/forms/{id}/read-all":                           {{path: "/admin/forms/<form>/read-all"}},
	"GET /admin/forms/{id}/after/{step}/turn-on":                {{path: "/admin/forms/<form2>/after/<step>/turn-on"}},
	"POST /admin/forms/{id}/after/{step}/turn-on":               {{path: "/admin/forms/<form2>/after/<step>/turn-on", idle: "it waits for nobody; one that does is in hosted_steps_waiting_test.go"}},
	"GET /admin/forms/{id}/freebie":                             {{path: "/admin/forms/<form2>/freebie"}},
	"POST /admin/forms/{id}/freebie/turn-on":                    {{path: "/admin/forms/<form2>/freebie/turn-on", idle: "it does not say what was shown"}},
	"POST /admin/forms/{id}/freebie/turn-down":                  {{path: "/admin/forms/<form2>/freebie/turn-down"}},
	"POST /admin/forms/{id}/freebie":                            {{path: "/admin/forms/<form2>/freebie", fields: fieldsWith("give", "link", "link", "https://zz-new.example", "subject", "Yours", "text", "Here")}},
	"POST /admin/forms/{id}/freebie/remove":                     {{path: "/admin/forms/<form2>/freebie/remove"}},
	"GET /admin/forms/{id}/freebie/email":                       {{path: "/admin/forms/<form2>/freebie/email"}},
	"GET /admin/forms/{id}/freebie/recipients":                  {{path: "/admin/forms/<form2>/freebie/recipients"}},
	"POST /admin/forms/{id}/freebie/recipients/{message}/again": {{path: "/admin/forms/<form2>/freebie/recipients/<gift>/again"}},
	"GET /admin/twenty":                                         {{no: noID}},
	"POST /admin/twenty":                                        {{fields: fieldsWith("form", "<form>"), idle: "without a key nothing is connected, and the form is where that would lead"}},
	"POST /admin/twenty/again":                                  {{no: noID}},
	"POST /admin/twenty/disconnect":                             {{no: noID}},
	"GET /admin/forms/{id}/ready":                               {{path: "/admin/forms/<form>/ready"}},
	"POST /admin/forms/{id}/ready":                              {{path: "/admin/forms/<form>/ready", fields: fieldsWith("title", "zz-new", "button", "zz-new", "thanks", "zz-new", "colours", "dark")}},
	"POST /admin/forms/{id}/submissions/bulk-delete": {{path: "/admin/forms/<form>/submissions/bulk-delete",
		fields: fieldsWith("ids", "<message>", "ids", "<message2>"), some: true}},
	"POST /admin/forms/{id}/send-link": {{path: "/admin/forms/<form>/send-link"}},
	"GET /admin/forms/{formID}/submissions/{subID}": {{path: "/admin/forms/<form>/submissions/<message>"},
		{path: "/admin/forms/<form>/submissions/<held>"}},
	"POST /admin/forms/{formID}/submissions/{subID}/runs/{runID}/again": {{path: "/admin/forms/<form>/submissions/<message>/runs/<run>/again"}},
	"POST /admin/submissions/{id}/delete":                               {{path: "/admin/submissions/<message>/delete"}, {path: "/admin/submissions/<held>/delete"}},
	"POST /admin/submissions/{id}/tag": {{path: "/admin/submissions/<message>/tag", fields: fieldsWith("add", "zz-new")},
		{path: "/admin/submissions/<message>/tag", fields: fieldsWith("remove", "zz-none"), idle: "it has no such tag"},
		{path: "/admin/submissions/<held>/tag", fields: fieldsWith("add", "zz-new"), idle: "it is held, and takes no tag"}},
	"GET /admin/search": {{path: "/admin/search?q=<word>"}},

	"GET /admin/quarantine": {{path: "/admin/quarantine?sel=<held2>"}, {path: "/admin/quarantine?focus=<held2>"}},
	"POST /admin/quarantine/{id}/restore": {{path: "/admin/quarantine/<held>/restore"},
		{path: "/admin/quarantine/<message>/restore", idle: "it is in the inbox already"},
		{path: "/admin/quarantine/<held>/restore", fields: fieldsWith("focus", "<held3>", "from", "1", "size", "25"), idle: leadsTo}},
	"POST /admin/quarantine/{id}/report": {{path: "/admin/quarantine/<held>/report", still: "it is noted in the log"},
		{path: "/admin/quarantine/<message>/report", idle: "it is in the inbox, and was not held"}},
	"POST /admin/quarantine/delete": {
		{path: "/admin/quarantine/delete", fields: fieldsWith("ids", "<held>", "ids", "<held2>"), some: true},
		{path: "/admin/quarantine/delete?focus=<held3>", fields: fieldsWith("ids", "<held>"), idle: leadsTo}},
	"POST /admin/quarantine/picked": {
		{path: "/admin/quarantine/picked", fields: fieldsWith("do", "restore", "ids", "<held>", "ids", "<held2>"), some: true},
		{path: "/admin/quarantine/picked", fields: fieldsWith("do", "delete", "ids", "<held>", "ids", "<held2>"), some: true},
		{path: "/admin/quarantine/picked", fields: fieldsWith("do", "restore", "ids", "<message>", "ids", "<held2>"), idle: "the first is in the inbox already"}},
	"POST /admin/quarantine/empty": {{path: "/admin/quarantine/empty", fields: fieldsWith("shown", "3", "newest_since", "{since}", "newest_id", "<held>")}},
	"GET /admin/rules":             {{no: noID}},
	"POST /admin/rules": {{path: "/admin/rules", fields: fieldsWith("kind", "block", "type", "keyword", "value", "zz-rule", "held", "<held>"), idle: leadsTo},
		{path: "/admin/rules", fields: fieldsWith("kind", "block", "type", "keyword", "value", "casino <word>", "held", "<held>"), idle: leadsTo}},
	"POST /admin/rules/{id}/delete": {{path: "/admin/rules/<rule>/delete"}},

	"GET /admin/waitlists":                                {{no: noID}},
	"GET /admin/waitlists/new":                            {{no: noID}},
	"POST /admin/waitlists/new":                           {{fields: fieldsWith("name", "zz-new"), no: noID}},
	"GET /admin/waitlists/{id}":                           {{path: "/admin/waitlists/<waitlist>?page=1"}},
	"GET /admin/waitlists/{id}/edit":                      {{path: "/admin/waitlists/<waitlist>/edit"}},
	"POST /admin/waitlists/{id}/edit":                     {{path: "/admin/waitlists/<waitlist>/edit", fields: fieldsWith("name", "zz-new")}},
	"POST /admin/waitlists/{id}/delete":                   {{path: "/admin/waitlists/<waitlist>/delete"}},
	"GET /admin/waitlists/{id}/export":                    {{path: "/admin/waitlists/<waitlist>/export"}},
	"POST /admin/waitlists/{id}/entries/{entryID}/delete": {{path: "/admin/waitlists/<waitlist>/entries/<entry>/delete?page=1"}},
	"GET /admin/waitlists/{id}/broadcast":                 {{path: "/admin/waitlists/<waitlist>/broadcast"}},
	"POST /admin/waitlists/{id}/broadcast":                {{path: "/admin/waitlists/<waitlist>/broadcast", fields: fieldsWith("subject", "zz-new", "body", "zz-new", "people", "2", "postal", "zz-new")}},
	"GET /admin/waitlists/{id}/broadcasts/{bid}":          {{path: "/admin/waitlists/<waitlist>/broadcasts/<letter>"}},

	"GET /admin/skills":        {{no: noID}},
	"GET /admin/skills/{file}": {{path: "/admin/skills/sort-by-intent.md", no: "a file that is the same for everybody"}},

	"GET /admin/tokens":     {{no: noID}},
	"GET /admin/tokens/new": {{no: noID}},
	"POST /admin/tokens": {{path: "/admin/tokens", fields: fieldsWith("name", "zz-new", "scopes", "read", "reach", "listed", "form_ids", "<form>")},
		{path: "/admin/tokens", fields: fieldsWith("name", "zz-new", "scopes", "read", "form_ids", "<form>", "form_ids", "<form2>")}},
	"POST /admin/tokens/{id}/delete":        {{path: "/admin/tokens/<token>/delete"}, {path: "/admin/tokens/<theirtoken>/delete"}},
	"POST /admin/tokens/grants/{id}/delete": {{path: "/admin/tokens/grants/<app>/delete"}},

	"GET /admin/organization":                {{no: noID}},
	"POST /admin/organization":               {{fields: fieldsWith("name", "zz-new"), no: noID}},
	"POST /admin/organization/leave":         {{no: noID}},
	"GET /admin/organizations/new":           {{no: noID}},
	"POST /admin/organizations/new":          {{no: noID}},
	"GET /admin/members":                     {{no: noID}},
	"GET /admin/members/invite":              {{no: noID}},
	"POST /admin/members/invite":             {{fields: fieldsWith("email", "zz-new@people.example", "role", "member"), no: noID}},
	"POST /admin/members/{id}/role":          {{path: "/admin/members/<person>/role", fields: fieldsWith("role", "member")}},
	"POST /admin/members/{id}/remove":        {{path: "/admin/members/<person>/remove"}},
	"POST /admin/members/invites/{id}/again": {{path: "/admin/members/invites/<invite>/again"}},
	"POST /admin/members/invites/{id}/back":  {{path: "/admin/members/invites/<invite>/back"}},
	"GET /admin/plan":                        {{no: noID}},
	"GET /admin/organization/data":           {{no: noID}},
	"POST /admin/organization/data":          {{no: noID}},
	"GET /admin/organization/data/file":      {{no: noID}},
	"GET /admin/organization/delete":         {{no: noID}},
	"GET /admin/organization/forms":          {{no: noID}},
	"POST /admin/organization/delete":        {{fields: fieldsWith("name", "zz-new"), no: noID}}, // which is not its name
	"GET /admin/settings/branding":           {{no: noID}},
	"POST /admin/settings/branding":          {{fields: fieldsWith("show", "off"), no: noID}},
	"GET /organization/deleted":              {{no: ofTheDoor}},
	"GET " + selfHosting:                     {{no: ofTheDoor}},
	"GET /pricing":                           {{no: ofTheDoor}},
	"GET /terms":                             {{no: ofTheDoor}},
	"GET /privacy":                           {{no: ofTheDoor}},
	"GET /privacy/dont-count":                {{no: ofTheDoor}},
	"POST /usage/weekly":                     {{no: ofTheDoor}},
	"POST /privacy/dont-count":               {{no: ofTheDoor}},
	"GET /acceptable-use":                    {{no: ofTheDoor}},
	"GET /data":                              {{no: ofTheDoor}},
	"GET /robots.txt":                        {{no: ofTheDoor}},
	"POST /account/terms":                    {{no: ofTheDoor}},
	"GET /sitemap.xml":                       {{no: ofTheDoor}},

	"* /f/{formID}":                    {{path: "/f/<own form>", fields: fieldsWith("message", "zz-new"), no: ofVisitors}},
	"* /w/{waitlistID}":                {{path: "/w/<own waitlist>", fields: fieldsWith("email", "zz-new@example.org"), no: ofVisitors}},
	"GET /w/{waitlistID}/leave/{key}":  {{path: "/w/<own waitlist>/leave/<leave>"}},
	"HEAD /w/{waitlistID}/leave/{key}": {{path: "/w/<own waitlist>/leave/<leave>", still: "it looks, as GET does"}},
	"POST /w/{waitlistID}/leave/{key}": {{path: "/w/<own waitlist>/leave/<leave>", fields: fieldsWith("List-Unsubscribe", "One-Click")},
		{path: "/w/<own waitlist>/leave/<leave>", fields: fieldsWith("do", "leave")},
		{path: "/w/<own waitlist>/leave/<leave>", fields: fieldsWith("do", "join"), still: "they are on the list"}},
	"* /w/{waitlistID}/leave/{key}":     {{path: "/w/<own waitlist>/leave/<leave>", idle: "it is refused, whoever's link it is"}},
	"* /static/*":                       {{path: "/static/app.css", no: "a file that everybody may have"}},
	"GET /success":                      {{no: ofVisitors}},
	"GET /healthz":                      {{no: noID}},
	"* /mcp":                            {{no: "the tools of an agent are asked one by one (hosted_apart_agents_test.go)"}},
	"GET /f/{formID}/form":              {{path: "/f/<own form>/form", no: ofVisitors}},
	"GET /embed.js":                     {{no: "a file that everybody may have"}},
	"GET /f/{formID}/thanks":            {{path: "/f/<own form>/thanks", no: ofVisitors}},
	"GET /f/{formID}/thanks/{key}":      {{path: "/f/<own form>/thanks/zz", no: oneIsSecret}},
	"GET /f/{formID}/thanks/{key}/file": {{path: "/f/<own form>/thanks/zz/file", no: oneIsSecret}},

	"GET /signup":            {{no: ofTheDoor}},
	"POST /signup":           {{no: ofTheDoor}},
	"GET /forgot":            {{no: ofTheDoor}},
	"POST /forgot":           {{no: ofTheDoor}},
	"GET /verify":            {{no: ofTheDoor}},
	"POST /verify/again":     {{no: ofTheDoor}},
	"GET /verify/done":       {{no: ofTheDoor}},
	"GET /reset/done":        {{no: ofTheDoor}},
	"GET /address/done":      {{no: ofTheDoor}},
	"GET /account/deleted":   {{no: ofTheDoor}},
	"GET /notify/done":       {{no: ofTheDoor}},
	"GET /verify/":           {{no: oneIsSecret}},
	"POST /verify/":          {{no: oneIsSecret}},
	"GET /verify/{secret}":   {{path: "/verify/<invite>", idle: "an id is not the secret of a link"}},
	"POST /verify/{secret}":  {{path: "/verify/<invite>", idle: "an id is not the secret of a link"}},
	"GET /reset/":            {{no: oneIsSecret}},
	"POST /reset/":           {{no: oneIsSecret}},
	"GET /reset/{secret}":    {{path: "/reset/<invite>", idle: "an id is not the secret of a link"}},
	"POST /reset/{secret}":   {{path: "/reset/<invite>", idle: "an id is not the secret of a link"}},
	"GET /address/":          {{no: oneIsSecret}},
	"POST /address/":         {{no: oneIsSecret}},
	"GET /address/{secret}":  {{path: "/address/<invite>", idle: "an id is not the secret of a link"}},
	"POST /address/{secret}": {{path: "/address/<invite>", idle: "an id is not the secret of a link"}},
	"GET /notify/{secret}":   {{path: "/notify/<invite>", idle: "an id is not the secret of a link"}},
	"POST /notify/{secret}":  {{path: "/notify/<invite>", idle: "an id is not the secret of a link"}},
	"GET /notify/end/{key}":  {{path: "/notify/end/<invite>", idle: "an id is not the key of a link"}},
	"POST /notify/end/{key}": {{path: "/notify/end/<invite>", idle: "an id is not the key of a link"}},
	"GET /invite/{secret}":   {{path: "/invite/<invite>", idle: "an id is not the secret of a link"}},
	"GET /invite":            {{path: "/invite?id=<invite>", idle: toWhom}},
	"POST /invite": {{path: "/invite", fields: fieldsWith("do", "join", "id", "<invite>"), idle: toWhom},
		{path: "/invite", fields: fieldsWith("do", "no", "id", "<invite>"), idle: toWhom}},

	"* /.well-known/oauth-protected-resource":             {{no: ofTheDoor}},
	"* /.well-known/oauth-protected-resource/mcp":         {{no: ofTheDoor}},
	"* /.well-known/oauth-authorization-server":           {{no: ofTheDoor}},
	"* /oauth/register":                                   {{no: ofTheDoor}},
	"* /oauth/token":                                      {{no: oneIsSecret}},
	"* /service/mcp":                                      {{no: ofTheOwner}},
	"* /service/oauth/authorize":                          {{no: ofTheOwner}},
	"* /service/oauth/register":                           {{no: ofTheOwner}},
	"* /service/oauth/token":                              {{no: ofTheOwner}},
	"* /service/apps/{id}/disconnect":                     {{path: "/service/apps/<app>/disconnect", idle: ofTheOwner}},
	"* /service/deletions/{id}":                           {{no: ofTheOwner}},
	"* /.well-known/oauth-protected-resource/service/mcp": {{no: ofTheOwner}},
	"* /.well-known/oauth-authorization-server/service":   {{no: ofTheOwner}},
	"GET /oauth/authorize":                                {{path: "{question}", no: "what an app asks names no organization"}},
	"POST /oauth/authorize": {{path: "/oauth/authorize", fields: fieldsWith("{consent}", "", "organization", "<organization>")},
		{path: "/oauth/authorize", fields: fieldsWith("{consent}", "", "organization", "<own organization>", "reach", "listed", "form_ids", "<form>")}},
}

// callsOfRoute are the ways to call a route by its name, of one that takes any method too, and of a HEAD those of
// its GET.
func callsOfRoute(name string) []call {
	if calls, ok := callsOf[name]; ok {
		return calls
	}
	method, path, _ := strings.Cut(name, " ")
	if calls, ok := callsOf["GET "+path]; ok && method == http.MethodHead { // which answers as GET does
		return calls
	}
	return callsOf["* "+path]
}

// theShares are the parts of the walk, which go side by side: a call is in the first that its
// address fits, with what it does to picked ones and the first of them, and one that is added
// later is in the last.
var theShares = []struct {
	name string
	of   *regexp.Regexp
}{
	{"forms", regexp.MustCompile(`^/admin/forms(/new|/\{id\}(/edit|/connect|/fields|/spam|/after(/.*)?|/freebie(/remove|/turn-on|/turn-down|/email|/recipients(/.*)?)?|/ready|/delete|/export|/send-link)?)?$`)},
	{"messages", regexp.MustCompile(`^/admin/(forms|submissions|search)\b`)},
	{"picked ones to delete", regexp.MustCompile(`^/admin/quarantine/(delete$|picked delete )`)},
	{"picked ones with one of the inbox", regexp.MustCompile(`^/admin/quarantine/picked \w+ <message>`)},
	{"picked ones", regexp.MustCompile(`^/admin/quarantine/picked `)},
	{"held ones and rules", regexp.MustCompile(`^/admin/(quarantine|rules)\b`)},
	{"waitlists", regexp.MustCompile(`^/admin/waitlists\b`)},
	{"people", regexp.MustCompile(`^/admin/(members|organizations?|plan|settings)\b`)},
	{"tokens", regexp.MustCompile(`^/admin/(tokens|skills)\b`)},
	{"apps", regexp.MustCompile(`^/(oauth|\.well-known|mcp)\b`)},
	{"the door", regexp.MustCompile(``)},
}

func shareOf(name string, c call) string {
	_, path, _ := strings.Cut(name, " ")
	if do := c.fields.Get("do"); do != "" {
		path += " " + do + " " + c.fields.Get("ids")
	}
	for _, one := range theShares {
		if one.of.MatchString(path) {
			return one.name
		}
	}
	return ""
}

// everyRoute is each route of the service by its name, without what stands before /admin.
func (h *hosted) everyRoute() []string {
	h.t.Helper()
	front, ok := h.Handler.(*chi.Mux)
	if !ok {
		h.t.Fatal("the front door is no route table, so its routes can't be asked for")
	}
	all := asksOf(h.t, front, "/o/{org}")
	maps.Copy(all, asksOf(h.t, h.table(h.acme), rootOf(h.acme)))
	return slices.Sorted(maps.Keys(all))
}

// TestEveryRouteIsCalledInTheProof: a route that is added later is in the walk below, or it is
// named here until somebody says how it is called.
func TestEveryRouteIsCalledInTheProof(t *testing.T) { // ORG-AC9
	t.Parallel()
	h := theService(t, withApps)
	all := h.everyRoute()
	if len(all) < 90 {
		t.Errorf("the service has %d routes, so this looks at the wrong tables", len(all))
	}
	used := map[string]bool{}
	for _, name := range all {
		calls := callsOfRoute(name)
		if len(calls) == 0 {
			t.Errorf("ORG-AC9 nobody said how %s is called with an id: add it to callsOf", name)
		}
		_, path, _ := strings.Cut(name, " ")
		used[name], used["* "+path] = true, true
		for _, c := range calls {
			// An id in its address is asked for, but where whoever knows it may have it.
			if at := kindsIn(cmp.Or(c.path, path)); c.no == "" && len(at)+len(c.kinds()) == 0 || c.no == noID && strings.Contains(path, "{") {
				t.Errorf("ORG-AC9 %s is called with no id, and nothing says why: %+v", name, c)
			}
		}
	}
	for name := range callsOf {
		if !used[name] {
			t.Errorf("ORG-AC9 %s is said how to call, and is no route", name)
		}
	}
}

// twins is the service with two that are used at once, and what each of them is asked with.
type twins struct {
	*hosted
	who     access.User
	session string
	both    bool                         // they own the other one too
	ids     map[string]map[string]string // by whose they are: "own", "other's" and "never", each kind
	since   string                       // what the page of the quarantine says of the newest
	token   string                       // of hers in her own organization, for everything there
	granted string                       // what an app has that she let in there
	app     *app
	consent url.Values // what its question is answered with
	asked   int
	held    map[string]int // what a test keeps under way, by its kind: nobody waits for it
	strange []string       // what of the other one no answer may hold
	// What the databases hold, to compare with and to go back to.
	ofOwn, ofOther, ofMain *dbfail.Kept
	files                  map[string]string // those made for owners, which rows of the main database name
}

// neverLike is an id of the same shape that nobody ever had.
func neverLike(id string) string {
	if strings.Contains(id, "zz-") {
		return strings.NewReplacer("zz-box", "zz-nix").Replace(id)
	}
	return strings.Map(func(r rune) rune {
		if i := strings.IndexRune("0123456789abcdef", r); i >= 0 {
			return rune("123456789abcdef0"[i])
		}
		return r
	}, id)
}

// twoApart is a service in which Acme and Boxworks have the same of everything, for somebody
// who owns Acme, or both. more is what they have beside that.
func twoApart(t *testing.T, both bool, more ...func(w *twins)) *twins {
	t.Helper()
	w := &twins{hosted: withForms(t, withApps, withContact), both: both, ids: map[string]map[string]string{"own": {}, "other's": {}, "never": {}}}
	h := w.hosted
	w.who = h.ada
	if both {
		w.who = h.mia
	}
	h.becomes(h.mia, h.acme, roles.Owner)
	h.becomes(h.mia, h.box, roles.Owner)
	h.letterOfIsOver(h.box)
	for whose, id := range map[string]string{"own": h.acme, "other's": h.box} {
		mark, colleague := h.markOf(id), h.jon
		if whose == "other's" {
			colleague = h.ben
		} else {
			h.joinsAs(h.jon, h.acme, h.ada, service.Admin)
		}
		h.addsForm(id, store.Form{ID: mark + "-g", Name: "Contact", WebhookURL: chatAddress, WebhookFormat: "slack"})
		step := ""
		h.in(id, func(s *store.Store) { // the first of two, so that it can go down; the other is off, and leads no visitor
			step = value(t, s.DB(), "SELECT id FROM steps WHERE form_id = ?", mark+"-g")
			ofSteps(t, s, mark+"-g", "-page /thanks")
		})
		_, invite, err := h.main.CreateInvite(service.Invite{Organization: id, Email: mark + "@people.example", Role: service.Member, By: h.mia.ID, Until: h.now().Add(time.Hour)})
		if err != nil {
			t.Fatal(err)
		}
		// What is hers in one is not hers in the other: Mia has the same in both.
		asker := w.who
		if !both && whose == "other's" {
			asker = h.ben
		}
		connects(t, h.main.For(id), asker.ID)
		h.tokenNamed(asker, id, "Asker "+mark)
		h.tokenNamed(colleague, id, "Colleague "+mark)
		h.in(id, func(s *store.Store) { hasFailed(t, s, mark+"-1", mark+"-r1") })
		one := func(query string, args ...any) string { return value(t, h.main.DB(), query, args...) }
		var leave string // the key of the link by which the first of the waitlist leaves it
		h.in(id, func(s *store.Store) {
			leave, err = s.LeaveKey(mark+"-w", value(t, s.DB(), "SELECT email FROM waitlist_entries WHERE id = ?", mark+"-w-1"))
		})
		if err != nil {
			t.Fatal(err)
		}
		w.ids[whose] = map[string]string{
			"form": mark + "-f", "form2": mark + "-g", "step": step, "message": mark + "-1", "message2": mark + "-2", "held": mark + "-h1", "held2": mark + "-h2", "held3": mark + "-h3", "run": mark + "-r1", "gift": mark + "-gift",
			"rule": h.rules[mark], "waitlist": mark + "-w", "entry": mark + "-w-1", "leave": leave, "letter": h.letters[mark], "person": colleague.ID, "invite": invite.ID, "organization": id, "word": mark,
			"token":      one("SELECT id FROM api_tokens WHERE name = ?", "Asker "+mark),
			"theirtoken": one("SELECT id FROM api_tokens WHERE name = ?", "Colleague "+mark),
			"app":        one("SELECT id FROM oauth_grants WHERE organization_id = ? AND user_id = ? ORDER BY id LIMIT 1", id, asker.ID),
		}
	}
	for kind, id := range w.ids["other's"] {
		w.ids["never"][kind] = neverLike(id)
		w.strange = append(w.strange, id)
	}
	w.strange = append(w.strange, "zz-box", "Boxworks", h.ben.Username)

	session, err := h.main.CreateSession(w.who, 24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	w.session, w.app, w.token = session, h.app("Asks"), h.token(w.who, h.acme)
	_, given := h.connected(w.who, h.acme)
	w.granted = given.Access
	page := must(t, w.browser().get(rootOf(h.acme)+"/admin/quarantine"), http.StatusOK)
	for _, el := range page.elements {
		if el.name == "input" && el.attr("name") == "newest_since" {
			w.since = el.attr("value")
		}
	}
	for _, add := range more {
		add(w)
	}
	h.hasItsFile(h.mia, h.box)
	h.hasItsFile(h.mia, h.acme) // which is the one used last then
	h.usedLast(w.who, h.acme)
	h.databaseNoted(h.acme)
	h.databaseNoted(h.box)
	h.sendsNoMore(h.box) // or what they write by themselves is taken for a change
	h.sendsNoMore(h.acme)
	h.in(h.acme, func(s *store.Store) { w.ofOwn = dbfail.Keep(t, s.DB()) })
	h.in(h.box, func(s *store.Store) { w.ofOther = dbfail.Keep(t, s.DB()) })
	w.ofMain, w.files = dbfail.Keep(t, h.main.DB()), h.onTheDisk()
	return w
}

// mainBack puts the main database back, and with it the files that its rows name.
func (w *twins) mainBack() {
	w.t.Helper()
	w.ofMain.Back()
	now := w.onTheDisk()
	for name := range now {
		if _, was := w.files[name]; !was {
			if err := os.Remove(filepath.Join(w.dir, "exports", name)); err != nil {
				w.t.Fatal(err)
			}
		}
	}
	for name, content := range w.files {
		if is, there := now[name]; there && is == content {
			continue
		}
		if err := os.WriteFile(filepath.Join(w.dir, "exports", name), []byte(content), 0o600); err != nil {
			w.t.Fatal(err)
		}
	}
}

// settled waits until nothing is under way any more, but for what a test holds up itself.
func (w *twins) settled() {
	w.t.Helper()
	if w.held == nil {
		w.hosted.settled()
		return
	}
	if err := support.Until(fmt.Sprintf("nothing but %v to be under way", w.held), func() (bool, string, error) {
		left := w.underWay()
		return maps.Equal(left, w.held), fmt.Sprint(left), nil
	}); err != nil {
		w.t.Fatal(err)
	}
}

// underWay is how much of each kind is under way right now.
func (w *twins) underWay() map[string]int {
	now, done := context.WithCancel(context.Background())
	done()
	return w.work.Wait(now)
}

// browser is one that keeps nothing but the sign-in: what one answer leaves in it is not there
// for the next.
func (w *twins) browser() *visitor {
	v := w.hosted.browser()
	v.root = rootOf(w.acme)
	v.hold(auth.CookieName, w.session)
	return v
}

// ---- where an id stands ----

var aKind = regexp.MustCompile(`<(own )?([a-z]+[0-9]?)>`)

// kindsIn are the ids that stand in a text, "form" for <form>, but for what is one's own always.
func kindsIn(text string) (all []string) {
	if plain, err := url.QueryUnescape(text); err == nil {
		text = plain
	}
	for _, m := range aKind.FindAllStringSubmatch(text, -1) {
		if m[1] == "" {
			all = append(all, m[2])
		}
	}
	return all
}

// kinds are the ids that stand in a call, in the order in which fill puts them.
func (c call) kinds() []string {
	all := append(kindsIn(c.path), kindsIn(c.args)...)
	for _, field := range slices.Sorted(maps.Keys(c.fields)) {
		for _, value := range c.fields[field] {
			all = append(all, kindsIn(value)...)
		}
	}
	return all
}

// writings are the ways in which an id may be written.
var writings = map[string]func(id string) string{
	"as it is":     func(id string) string { return id },
	"in capitals":  strings.ToUpper,
	"with a blank": func(id string) string { return " " + id + " " },
	"in percent":   inPercent,
}

// inPercent writes each letter as an address may: "%7A" for "z".
func inPercent(id string) string {
	var out strings.Builder
	for i := range len(id) {
		fmt.Fprintf(&out, "%%%02X", id[i])
	}
	return out.String()
}

// request is one, with every id that is not one's own written down.
type request struct {
	at     string // the address, without the root
	fields url.Values
	args   string
	theirs []string            // the ids in it that are not one's own, as they were written
	as     func(*http.Request) // changes how it is sent, nil for as a browser does
}

// fill writes ids into a call. whose says for the nth place where an id stands whose it is
// there, and how it is written.
func (w *twins) fill(c call, route string, whose func(n int, kind string) (whose, writing string)) (r request) {
	n := 0
	put := func(text string, inAddress bool) string {
		return aKind.ReplaceAllStringFunc(text, func(m string) string {
			of, writing := "own", "as it is"
			kind := aKind.FindStringSubmatch(m)
			if kind[1] == "" {
				of, writing = whose(n, kind[2])
				n++
			}
			id, ok := w.ids[of][kind[2]]
			if !ok {
				w.t.Fatalf("%s: nothing is of the kind %q", route, m)
			}
			written := writings[writing](id)
			if of != "own" {
				r.theirs = append(r.theirs, id, written)
			}
			if inAddress && writing != "in percent" {
				written = strings.ReplaceAll(url.QueryEscape(written), "+", "%20")
			}
			return written
		})
	}
	_, path, _ := strings.Cut(route, " ")
	at := cmp.Or(c.path, path)
	if at == "{question}" {
		at = w.app.question
	}
	r.at, r.args, r.fields = put(at, true), put(c.args, false), url.Values{}
	for _, name := range slices.Sorted(maps.Keys(c.fields)) {
		for _, value := range c.fields[name] {
			if name == "{consent}" {
				if w.consent == nil {
					w.asksOnce()
				}
				for name, values := range w.consent {
					if !c.fields.Has(name) {
						r.fields[name] = values
					}
				}
				continue
			}
			r.fields.Add(name, put(strings.ReplaceAll(value, "{since}", w.since), false))
		}
	}
	return r
}

// asksOnce opens the question of an app in her browser, and keeps what "Allow" sends, as the page
// has it. The app is let in by that once, and works in her organization, or the walk tries nothing.
func (w *twins) asksOnce() {
	w.t.Helper()
	v := w.browser()
	page := v.askedBy(w.app)
	if name := w.nameOf(w.acme); page.organizations(w.t).chosen != name {
		page = v.shows(page, name)
	}
	allow := page.buttonOf("Allow")
	w.consent = allow.values
	given := w.app.fetches(codeOf(w.t, v.post(allow.action, allow.values)))
	if given.Access == "" {
		w.t.Fatalf("ORG-AC9 the app that is let in is given %d %.300q, so nothing is asked by one", given.status, given.said)
	}
	w.works("let in as the walk does", given.Access)
	w.settled() // the page is noted as looked at, which is not what is asked here
	w.mainBack()
}

// beside gives a request every name that a parameter with an id has anywhere, but for those it
// has: a page that begins to read one is found here.
func (w *twins) beside(r request, whose string) request {
	ids := maps.Clone(w.ids[whose])
	if w.both {
		ids["organization"] = w.acme // the other one is theirs
	}
	more := url.Values{"id": {ids["message"], ids["form"]}, "ids": {ids["message"], ids["held"]}, "form": {ids["form"]}, "form_id": {ids["form"]}, "form_ids": {ids["form"]}, "sel": {ids["held"]},
		"focus": {ids["held"]}, "held": {ids["held"]}, "org": {ids["organization"]}, "user_id": {ids["person"]}, "made": {ids["token"]}, "next": {rootOf(ids["organization"]) + "/admin/forms/" + ids["form"]}}
	path, query, _ := strings.Cut(r.at, "?")
	had, err := url.ParseQuery(query)
	if err != nil {
		w.t.Fatal(err)
	}
	fields := maps.Clone(r.fields)
	for name, values := range more {
		if had.Has(name) || r.fields.Has(name) {
			continue
		}
		fields[name] = values
		had[name] = values
	}
	return request{at: path + "?" + had.Encode(), fields: fields, theirs: append(slices.Collect(maps.Values(ids)), r.theirs...)}
}

// ---- what came of it ----

// outcome is all that comes of a request: the answer with what its cookies say, and what is no
// longer in the databases as it was. Where it leads is asked for by the row of that page.
type outcome struct {
	answer
	rows    string // of one's own and of the main database, as they were and as they are, where they changed
	changed bool
	inOwn   bool // something of one's own is changed
}

// does makes a request, and puts back what it did. way is "" for a page or a form that is
// sent, "as a piece", or a method.
func (w *twins) does(what, method string, r request, root, way string) (out outcome) {
	w.t.Helper()
	out.answer = w.sends(method, r, root, way)
	w.leaves(what, &out, nil)
	return out
}

// sends makes a request in a browser that has nothing but the sign-in.
func (w *twins) sends(method string, r request, root, way string) answer {
	path := r.at
	if strings.HasPrefix(path, "/admin") {
		path = root + path
	}
	body := r.fields.Encode()
	if method == http.MethodGet || method == http.MethodHead {
		body = ""
	}
	req := httptest.NewRequest(cmp.Or(map[string]string{"asked about": http.MethodHead}[way], method), site+path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", urlencoded)
	}
	if way == "as a piece" {
		req.Header.Set("X-Fragment", "1")
	}
	req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: w.session})
	// Each from a computer of its own, or one of two that are compared is the one too many.
	n := w.hosted.asked.Add(1)
	req.RemoteAddr = fmt.Sprintf("198.18.%d.%d:1234", 100+n/100%100, 100+n%100)
	if r.as != nil {
		r.as(req)
	}
	rec := httptest.NewRecorder()
	w.ServeHTTP(rec, req)
	return answer{path: path, status: rec.Code, to: rec.Header().Get("Location"), header: rec.Header(), cookies: rec.Result().Cookies(), body: rec.Body.String()}
}

// leaves notes what a request did, and puts it back. Rows of the main database that aside fits
// are no change, and stay.
func (w *twins) leaves(what string, out *outcome, aside *regexp.Regexp) {
	w.t.Helper()
	w.settled()
	if w.ofOther != nil {
		if changed := w.ofOther.Changed(); changed != "" {
			w.t.Errorf("ORG-AC9 %s changed in the other organization\n%s", what, changed)
			w.ofOther.Back()
		}
	}
	own, main := w.ofOwn.Changed(), w.ofMain.Changed()
	if aside != nil {
		main = aside.ReplaceAllString(main, "")
	}
	var rows []string
	for line := range strings.Lines(own + main) {
		if strings.HasPrefix(line, "- ") || strings.HasPrefix(line, "+ ") {
			rows = append(rows, line)
		}
	}
	slices.Sort(rows)
	out.rows, out.inOwn, out.changed = strings.Join(rows, ""), own != "", own+main != ""
	if own != "" {
		w.ofOwn.Back()
	}
	if main != "" {
		w.mainBack()
	}
	out.answer = withOpenCookies(out.answer)
}

// withOpenCookies is an answer with what its cookies say in place of what the program seals.
func withOpenCookies(a answer) answer {
	a.header, a.cookies = a.header.Clone(), slices.Clone(a.cookies)
	a.header.Del("Set-Cookie")
	for i, c := range a.cookies {
		one := *c
		if text, ok := flash.Unseal(strings.Repeat("a", 32), c.Value); ok {
			one.Value = text
		}
		one.Raw = ""
		a.cookies[i] = &one
		a.header.Add("Set-Cookie", fmt.Sprintf("%+v", one))
	}
	return a
}

// madeNow is what is made anew at each request, and is another one each time.
var madeNow = regexp.MustCompile(`made=[\w-]+|code=[\w-]+|fwd_\w+|\b\d{10}\.[0-9a-f]{64}\b|\b[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}\b`)

// without is what was told with these ids, however an answer writes them, taken out.
// The other organization stands in the menu of whoever owns it too, whatever they ask for.
func (w *twins) without(o outcome, ids []string) (out outcome) {
	take := takesOut(ids, "Boxworks zz-box", "NAME", w.box, "ORGANIZATION", w.ids["never"]["organization"], "ORGANIZATION")
	path, _, _ := strings.Cut(o.path, "?")
	filledInOnce := strings.HasPrefix(path, "/f/") && strings.HasSuffix(path, "/form")
	out = o.with(func(text string) string {
		if filledInOnce { // the key of a ready-made form is a new one each time, and the one value its page has
			text = keyOfAForm.ReplaceAllString(text, "KEY")
		}
		return aTime.ReplaceAllStringFunc(madeNow.ReplaceAllString(take.Replace(text), "MADE"), func(at string) string {
			if when, err := time.Parse(time.RFC3339, at); err == nil && time.Since(when).Abs() < 10*time.Minute {
				return "NOW"
			}
			return at
		})
	})
	// In a row nothing stands between two values. In order once more without what is random.
	rows := slices.Collect(strings.Lines(madeInARow.ReplaceAllStringFunc(aGiftKey.ReplaceAllString(out.rows, "${1}KEY${2}"), func(made string) string {
		if when, err := time.Parse(aRowsTime, made); err == nil && time.Since(when).Abs() > 10*time.Minute && time.Until(when.Add(-store.GiftFor)).Abs() > 10*time.Minute {
			return made
		}
		return "MADE"
	})))
	slices.Sort(rows)
	out.rows = strings.Join(rows, "")
	return out
}

var keyOfAForm = regexp.MustCompile(`value="[\w-]{16,}"`)

var aTime = regexp.MustCompile(`\b\d{4}-\d\d-\d\dT\d\d:\d\d:\d\dZ`)

// aRowsTime is a time as dbfail writes one, and madeInARow that, an id, the hash of a secret, a
// number by which a write is known (of 64 bits by chance, so it can be a short one), and the address of a computer that sends asks from.
const aRowsTime = "2006-01-02 15:04:05 -0700 MST"

var madeInARow = regexp.MustCompile(`\d{4}-\d\d-\d\d \d\d:\d\d:\d\d \+0000 UTC|[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}|[0-9a-f]{64}|-?\d{11,}|198\.18\.1\d\d\.1\d\d`)

// aGiftKey is the key of a freebie in a row about who got one, before the next id or the time until which it works.
var aGiftKey = regexp.MustCompile(`(?m)^([+-] gift.*?)[A-Za-z0-9_-]{22,43}?(zz-|[01]?20\d\d-)`)

// takesOut takes these ids out of a text, however it writes them, after the pairs of others.
func takesOut(ids []string, others ...string) *strings.Replacer {
	all := others
	for _, id := range ids {
		for _, one := range []string{id, strings.ToUpper(id), strings.ToLower(id), strings.TrimSpace(id)} {
			for _, written := range []string{one, url.QueryEscape(one), url.PathEscape(one), html.EscapeString(one), url.QueryEscape(url.QueryEscape(one)), html.EscapeString(url.QueryEscape(one)), strings.ToLower(url.QueryEscape(one))} {
				all = append(all, written, "ID")
			}
		}
	}
	pairs := slices.Collect(slices.Chunk(all, 2))
	slices.SortStableFunc(pairs[len(others)/2:], func(a, b []string) int { return len(b[0]) - len(a[0]) })
	return strings.NewReplacer(slices.Concat(pairs...)...)
}

// with is an outcome with put done to every text of it.
func (o outcome) with(put func(string) string) (out outcome) {
	out.answer, out.rows, out.changed, out.inOwn = o.answer, put(o.rows), o.changed, o.inOwn
	out.path, out.to, out.body, out.header = put(o.path), put(o.to), put(o.body), http.Header{}
	for name, values := range o.header {
		for _, one := range values {
			out.header.Add(name, put(one))
		}
	}
	return out
}

// differs says in what two tellings are not the same, or "".
func (o outcome) differs(from outcome) string {
	if is := sameAnswer(o.answer, from.answer); is != "" {
		return is
	}
	if o.rows != from.rows || o.changed != from.changed {
		return fmt.Sprintf("changed, %v and %v:\n%s\nand\n%s", o.changed, from.changed, o.rows, from.rows)
	}
	return ""
}

// withoutInMenu is a page without the one line of its menu that leads to another organization of
// whoever looks. The name or the address of that one anywhere else stays.
func withoutInMenu(body, id, name string) string {
	open := `<a class="nav-item" href="` + rootOf(id) + `/admin" title="` + name + `"`
	before, line, there := strings.Cut(body, open)
	if !there {
		return body
	}
	line, after, _ := strings.Cut(line, "</a>")
	return before + strings.Replace(line, `<span class="label truncate" dir="auto">`+name+`</span>`, "", 1) + after
}

// asWhoeverIsInBoth is an answer without what whoever owns the other one too is rightly told of
// it: its line in the menu, its name and address where they choose one for an app or are asked
// whether to leave both with their account, and that they are led to it, with a word of it, when
// they left this one.
func (w *twins) asWhoeverIsInBoth(o outcome) outcome {
	const name = "Boxworks zz-box"
	if path, _, _ := strings.Cut(o.path, "?"); strings.HasSuffix(path, "/admin/organization/leave") && o.to == rootOf(w.box)+"/admin" {
		o.to, o.header = "", o.header.Clone()
		o.header.Del("Location")
		for i, cookie := range o.header.Values("Set-Cookie") { // what the page there says of it
			o.header["Set-Cookie"][i] = strings.Replace(cookie, " Path:"+rootOf(w.box)+" ", " ", 1)
		}
	}
	return o.with(func(text string) string {
		if path, _, _ := strings.Cut(o.path, "?"); strings.HasPrefix(path, "/oauth/authorize") || strings.HasSuffix(path, deletePage) {
			return strings.NewReplacer(name, "", w.box, "").Replace(text)
		}
		return withoutInMenu(text, w.box, name)
	})
}

// holdsOf is what an answer holds of the other organization.
func (w *twins) holdsOf(o outcome) (found []string) {
	for _, one := range w.strange {
		if strings.Contains(o.body, one) || strings.Contains(fmt.Sprintln(o.to, o.header), one) {
			found = append(found, one)
		}
	}
	return found
}

// differ says how two outcomes differ, with these ids taken out of both. Most are the same as
// they are, and to take anything out takes long.
func (w *twins) differ(a, b outcome, ids []string) string {
	if a.differs(b) == "" {
		return ""
	}
	return w.without(a, ids).differs(w.without(b, ids))
}

// ---- the walk ----

// TestNoRouteTellsWhetherAnothersIsThere: every route of the service, by somebody who owns one
// organization and by somebody who owns the other one too, with an id of the other wherever
// one can stand, however it is written, alone and beside one's own. The answer is that to an
// id that never was, and nothing of the other one is read or changed.
func TestNoRouteTellsWhetherAnothersIsThere(t *testing.T) { // ORG-AC9, ORG-R6, E1
	t.Parallel()
	for _, share := range theShares {
		for who, both := range map[string]bool{"of one": false, "of both": true} {
			t.Run(share.name+" by an owner "+who, func(t *testing.T) {
				t.Parallel()
				w := twoApart(t, both, func(w *twins) { // the forms without messages give something
					for whose, id := range map[string]string{"own": w.acme, "other's": w.box} {
						w.in(id, func(s *store.Store) {
							alreadyGives(t, s, w.ids[whose]["form2"])
							lostItsEmail(t, s, w.ids[whose]["form2"], w.ids[whose]["gift"])
							linkWaits(t, s, w.ids[whose]["form2"], newGuide)
						})
					}
				})
				for _, name := range w.everyRoute() {
					for _, c := range callsOfRoute(name) {
						if shareOf(name, c) == share.name && !strings.HasPrefix(name, "CONNECT ") {
							w.walks(name, c)
						}
					}
				}
				least := 20
				if strings.HasPrefix(share.name, "picked ones") {
					least = 10 // each has a call or two
				}
				if w.asked < least {
					t.Errorf("only %d requests were made", w.asked)
				}
			})
		}
	}
}

// howAsked makes one of the requests that are compared, for "own", "other's" or "never".
type howAsked func(whose string, r request) outcome

// alike fails unless an id of the other one is answered as one that never was, and holds
// nothing of the other one.
func (w *twins) alike(what string, ask howAsked, make func(whose string) request) {
	w.t.Helper()
	w.asked += 2
	theirs, nobodys := make("other's"), make("never")
	got, want := ask("other's", theirs), ask("never", nobodys)
	if got.differs(want) != "" { // most are the same as they are
		if is := w.without(got, theirs.theirs).differs(w.without(want, nobodys.theirs)); is != "" {
			w.t.Errorf("ORG-AC9 %s, of the other one and of nobody: %s", what, is)
		}
	}
	if w.both {
		got = w.asWhoeverIsInBoth(got)
	}
	if found := w.holdsOf(got); len(found) > 0 {
		if found = w.holdsOf(got.with(takesOut(theirs.theirs).Replace)); len(found) > 0 {
			w.t.Errorf("ORG-AC9 %s holds %q of the other one", what, found)
		}
	}
}

// everywhere says that every id of a call is of one, as it is.
func everywhere(whose string) func(int, string) (string, string) {
	return func(int, string) (string, string) { return whose, "as it is" }
}

// onlyAsks are the routes and the tools that change nothing, by their names.
var onlyAsks = regexp.MustCompile(`^(GET /|get_|list_|search_)`)

// inEachPlace has an id that is not one's own in each place of a call in turn, in every
// writing, among one's own ones. several is from which place on they are picked ones.
func (w *twins) inEachPlace(name string, c call, several int, ask howAsked) {
	w.t.Helper()
	mine := ask("own", w.fill(c, name, everywhere("own")))
	if !onlyAsks.MatchString(name) && len(c.kinds()) > 0 && c.idle == "" && c.still == "" && !mine.changed {
		w.t.Errorf("%s with one's own changes nothing, so this tests nothing of it: %d %.300q", name, mine.status, mine.to+mine.body)
	}
	ownIDs := slices.Collect(maps.Values(w.ids["own"]))
	for i, kind := range c.kinds() {
		if kind == "organization" && w.both {
			continue // it is theirs
		}
		at := func(writing string) func(whose string) request {
			return func(whose string) request {
				return w.fill(c, name, func(n int, _ string) (string, string) {
					if n == i {
						return whose, writing
					}
					return "own", "as it is"
				})
			}
		}
		for writing := range writings {
			if w.both && writing != "as it is" {
				continue // how it is written is asked for whoever is in one
			}
			w.alike(fmt.Sprintf("%s with a <%s> %s", name, kind, writing), ask, at(writing))
		}
		// The call is right only if one's own is found.
		nobodys := ask("never", at("as it is")("never"))
		if is := w.without(mine, ownIDs).differs(w.without(nobodys, append(slices.Collect(maps.Values(w.ids["never"])), ownIDs...))); is == "" && c.idle == "" {
			w.t.Errorf("%s is answered with one's own <%s> as with one that never was, so this tests nothing of it", name, kind)
		}
		if c.some && i >= several && !nobodys.inOwn {
			w.t.Errorf("ORG-AC9 %s with a <%s> that never was among one's own does nothing with these: %.300q", name, kind, nobodys.to+nobodys.body)
		}
	}
}

// walks calls one route with every id that it takes.
func (w *twins) walks(name string, c call) {
	w.t.Helper()
	method, path, _ := strings.Cut(name, " ")
	at := func(way string, root func(whose string) string) howAsked {
		return func(whose string, r request) outcome {
			return w.does(name, method, r, root(whose), way)
		}
	}
	own := func(string) string { return rootOf(w.acme) }
	ofAll := func(whose string) request { return w.fill(c, name, everywhere(whose)) }
	w.inEachPlace(name, c, len(kindsIn(c.path)), at("", own))
	if kinds := c.kinds(); len(kinds) > 0 && !(w.both && slices.Contains(kinds, "organization")) {
		w.alike(name+" with nothing of one's own", at("", own), ofAll)
		if method == http.MethodGet {
			w.alike(name+" as a piece", at("as a piece", own), ofAll)
			w.alike(name+" asked about", at("asked about", own), ofAll)
		}
		w.alike(name+" at an old address", at("", func(string) string { return "" }), ofAll)
		// Own and other's under one name, whichever comes first.
		for field, values := range c.fields {
			if len(kindsIn(values[0])) == 0 {
				continue
			}
			for _, first := range []string{"own", "other's"} {
				w.alike(name+" with both as "+field+", "+first+" first", at("", own), func(whose string) request {
					r, o := ofAll("own"), ofAll(whose)
					r.theirs = o.theirs
					if first == "own" {
						r.fields[field] = append(r.fields[field], o.fields[field]...)
					} else {
						r.fields[field] = append(o.fields[field], r.fields[field]...)
					}
					return r
				})
			}
		}
	}
	w.alike(name+" with others beside it", at("", own), func(whose string) request { return w.beside(ofAll("own"), whose) })
	if !w.both && strings.HasPrefix(path, "/admin") {
		w.alike(name+" at the other's address", at("", func(whose string) string { return rootOf(w.ids[whose]["organization"]) }), func(whose string) request {
			r := ofAll(whose)
			r.theirs = append(r.theirs, w.ids[whose]["organization"])
			return r
		})
	}
}

// TestEveryIDThatAPageSendsIsInTheProof: a field or a part of a query in which some page, or the
// answer to what was sent, has an id is one in which the walk puts another's too.
func TestEveryIDThatAPageSendsIsInTheProof(t *testing.T) { // ORG-AC9
	t.Parallel()
	w := twoApart(t, false)
	v := w.browser()
	ids := map[string]string{}
	for kind, id := range w.ids["own"] {
		if kind != "word" { // which is part of every other
			ids[id] = kind
		}
	}
	table, found := w.table(w.acme), map[string]bool{}
	offers := everyOfferOf(t, v, table, func(string, answer) {})
	for name, calls := range callsOf { // and where a browser is sent when something was done
		method, _, _ := strings.Cut(name, " ")
		for _, c := range calls {
			if c.no == "" {
				to := w.does(name, method, w.fill(c, name, everywhere("own")), v.root, "").to
				if route := routeOf(table, http.MethodGet, to); route != "" {
					led := "GET " + strings.TrimPrefix(route, v.root)
					offers[led] = append(offers[led], offer{path: to})
				}
			}
		}
	}
	for name, all := range offers {
		sent := url.Values{}
		for _, o := range all {
			at, err := url.Parse(o.path)
			if err != nil {
				t.Fatal(err)
			}
			for _, some := range []url.Values{at.Query(), o.fields, o.may} {
				for field, values := range some {
					sent[field] = append(sent[field], values...)
				}
			}
		}
		known := map[string]bool{}
		for _, c := range callsOfRoute(name) {
			if _, query, has := strings.Cut(c.path, "?"); has {
				for _, part := range strings.Split(query, "&") {
					field, value, _ := strings.Cut(part, "=")
					known[field] = known[field] || len(kindsIn(value)) > 0
				}
			}
			for field, values := range c.fields {
				known[field] = known[field] || len(kindsIn(strings.Join(values, " "))) > 0
			}
		}
		for field, values := range sent {
			for _, value := range values {
				kind, is := ids[value]
				if !is {
					continue
				}
				found[kind] = true
				if !known[field] {
					t.Errorf("ORG-AC9 a page sends the id of a %s as %q to %s, and callsOf has none there", kind, field, name)
				}
			}
		}
	}
	for _, kind := range []string{"form", "held", "message"} { // in a box that nobody ticked, in a link, in a list
		if !found[kind] {
			t.Errorf("no page sends the id of a %s, only of %v, so this tests little", kind, found)
		}
	}
}

// TestAnothersIsLookedForNoLongerThanNobodys: as many queries are made for an id of the other
// organization as for one that never was, and none of them in the database of the other one. How
// long an answer takes is not measured: this is what would make it differ.
func TestAnothersIsLookedForNoLongerThanNobodys(t *testing.T) { // ORG-AC9, ORG-R6, E1
	t.Parallel()
	for _, share := range theShares {
		t.Run(share.name, func(t *testing.T) {
			t.Parallel()
			asksForAsMuch(t, share.name)
		})
	}
}

func asksForAsMuch(t *testing.T, share string) {
	t.Helper()
	w := twoApart(t, false)
	var ofOwn, ofOther *dbfail.Queries
	w.in(w.acme, func(s *store.Store) { ofOwn = dbfail.Watch(t, s.DB()) })
	w.in(w.box, func(s *store.Store) { ofOther = dbfail.Watch(t, s.DB()) })
	ofMain := dbfail.Watch(t, w.main.DB())
	ofOwn.OfTheRequestAlone()
	ofMain.OfTheRequestAlone()
	type asked struct{ own, main, other int }
	compared, most := 0, asked{}
	for _, name := range w.everyRoute() {
		method, _, _ := strings.Cut(name, " ")
		for _, c := range callsOfRoute(name) {
			kinds := c.kinds()
			if len(kinds) == 0 || shareOf(name, c) != share {
				continue
			}
			count := func(whose string) (n asked) {
				r := w.fill(c, name, everywhere(whose))
				w.settled()
				n.other = ofOther.During(nil, func() {
					n.main = ofMain.During(nil, func() {
						n.own = ofOwn.During(nil, func() { w.sends(method, r, rootOf(w.acme), "") })
						w.settled()
					})
				})
				w.ofOwn.Back()
				w.mainBack()
				return n
			}
			theirs, nobodys := count("other's"), count("never")
			if theirs != nobodys || theirs.other > 0 {
				t.Errorf("ORG-AC9 %s with ids of the other one asks for %+v, and with some that never were for %+v", name, theirs, nobodys)
			}
			compared++
			most = asked{max(most.own, theirs.own), max(most.main, theirs.main), 0}
		}
	}
	if compared == 0 || most.own+most.main < 2 {
		t.Errorf("%d calls were compared, and at most %+v queries were seen", compared, most)
	}
}

// TestAnInstallHasNoAddressOfTheService: every route that the service has and an install has not,
// by its own table, and each of the service's below the address of an organization, is there
// answered as what never was.
func TestAnInstallHasNoAddressOfTheService(t *testing.T) { // ORG-AC29
	t.Parallel()
	w := twoApart(t, false)
	install, _ := testRouter(t)
	v := admin(t, install)
	never := map[string]answer{}
	for _, method := range []string{http.MethodGet, http.MethodPost} {
		never[method] = v.send(httptest.NewRequest(method, site+"/nothing", nil))
	}
	for _, path := range []string{"/o", "/o/", "/o/acme", "/o/acme/"} { // which are routes nowhere
		if is := sameAnswer(v.get(path), never[http.MethodGet]); is != "" {
			t.Errorf("ORG-AC29 an install answers %s otherwise than for what is not there: %s", path, is)
		}
	}
	theirs := asksOf(t, install, "")
	hosted := 0
	for _, name := range w.everyRoute() {
		method, path, _ := strings.Cut(name, " ")
		if never[method].status == 0 || path == "/static/*" {
			continue // of any method, or a file
		}
		r := w.fill(callsOfRoute(name)[0], name, everywhere("own"))
		var at []string
		if _, has := theirs[name]; !has && routeOf(install, method, strings.SplitN(r.at, "?", 2)[0]) == "" {
			hosted++
			at = append(at, r.at)
		}
		if strings.HasPrefix(path, "/admin") {
			at = append(at, rootOf(w.acme)+r.at, rootOf("acme")+r.at)
		}
		for _, path := range at {
			req := httptest.NewRequest(method, site+path, strings.NewReader(r.fields.Encode()))
			if method == http.MethodPost {
				req.Header.Set("Content-Type", urlencoded)
			}
			if is := sameAnswer(v.send(req), never[method]); is != "" {
				t.Errorf("ORG-AC29 an install answers %s %s otherwise than for what is not there: %s", method, path, is)
			}
		}
	}
	if hosted < 25 || never[http.MethodGet].status != http.StatusNotFound || never[http.MethodPost].status != http.StatusNotFound {
		t.Errorf("the service has %d routes that an install has not, and what never was is answered %d", hosted, never[http.MethodGet].status)
	}
}
