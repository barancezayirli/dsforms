package main

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/access"
)

// The driver of the tests of apps on the service (T11 of phase 2): a program that registers,
// asks somebody to be let in, and fetches its access. What is expected is what the epic's T11
// says, §5a and R16 of the spec, and what is drawn (settings.approve, settings.tokens).

// withApps is the service with agents, and with apps that sign in.
func withApps(d *hostedDeps) {
	withAgents(d)
	withOwner(d)
	d.cfg.MCPOAuth = true
}

const (
	approving = "/oauth/authorize"
	callback  = "http://127.0.0.1:9/callback"
	// itsState is what an app gives along, to know its question by.
	itsState = "a&b=c d"
	// What the page of approving says where there is a choice.
	onlyThisOne, showForms = "It can't see your other organizations.", "Show its forms"
)

// app is a program that asks for access, on a computer of its own.
type app struct {
	h        *hosted
	v        *visitor
	at       string // what stands before its addresses: "" for one of a customer, forTheOwner for the owner's
	id       string
	verifier string
	question string // the address it opens in somebody's browser
}

// registers asks for an app to be known, from the computer of v.
func registers(v *visitor, name string) answer { v.t.Helper(); return registersAt(v, "", name) }

func registersAt(v *visitor, at, name string) answer {
	v.t.Helper()
	body, err := json.Marshal(map[string]any{"client_name": name, "redirect_uris": []string{callback}})
	if err != nil {
		v.t.Fatal(err)
	}
	req := httptest.NewRequest("POST", site+at+"/oauth/register", strings.NewReader(string(body)))
	req.Header.Set("Content-Type", asJSON)
	return v.send(req)
}

// app is one that has registered.
func (h *hosted) app(name string) *app { h.t.Helper(); return h.appAt("", name) }

func (h *hosted) appAt(at, name string) *app {
	h.t.Helper()
	a := &app{h: h, v: h.browser(), at: at, verifier: strings.Repeat("v", 43)}
	a.known(must(h.t, registersAt(a.v, at, name), http.StatusCreated))
	return a
}

// known reads the answer to an app that registered.
func (a *app) known(said answer) {
	a.h.t.Helper()
	var client struct {
		ID string `json:"client_id"`
	}
	if err := json.Unmarshal([]byte(said.body), &client); err != nil || client.ID == "" {
		a.h.t.Fatalf("an app that registers is told %.300q (%v)", said.body, err)
	}
	a.id = client.ID
	sum := sha256.Sum256([]byte(a.verifier))
	a.question = a.at + approving + "?" + url.Values{"response_type": {"code"}, "client_id": {a.id}, "state": {itsState}, "redirect_uri": {callback},
		"code_challenge": {base64.RawURLEncoding.EncodeToString(sum[:])}, "code_challenge_method": {"S256"}, "scope": {"read write delete"}}.Encode()
}

// pair is what an app is given for a code, or for renewing.
type pair struct {
	status         int
	Access         string `json:"access_token"`
	Refresh        string `json:"refresh_token"`
	Scope, Error   string
	said           string
	forbidsCaching bool
}

// token asks the address for tokens.
func (a *app) token(form url.Values) (p pair) {
	a.h.t.Helper()
	form.Set("client_id", a.id)
	req := httptest.NewRequest("POST", site+a.at+"/oauth/token", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", urlencoded)
	got := a.v.send(req)
	if err := json.Unmarshal([]byte(got.body), &p); err != nil {
		a.h.t.Fatalf("the address for tokens answers %d %.300q", got.status, got.body)
	}
	p.status, p.said = got.status, got.body
	p.forbidsCaching = strings.Contains(got.header.Get("Cache-Control"), "no-store")
	return p
}

// fetches turns the code that a browser was sent back with into access.
func (a *app) fetches(code string) pair {
	a.h.t.Helper()
	return a.token(url.Values{"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {callback}, "code_verifier": {a.verifier}, "resource": {site + a.at + "/mcp"}})
}

func (a *app) renews(refresh string) pair {
	a.h.t.Helper()
	return a.token(url.Values{"grant_type": {"refresh_token"}, "refresh_token": {refresh}})
}

// codeOf is the code in the address that a browser is sent back to, "" where there is none.
func codeOf(t *testing.T, a answer) string {
	t.Helper()
	if !strings.HasPrefix(a.to, callback+"?") {
		return ""
	}
	to, err := url.Parse(a.to)
	if err != nil {
		t.Fatal(err)
	}
	if got := to.Query().Get("state"); got != itsState {
		t.Errorf("ORG-AC15 the app gets the state %q back, want %q", got, itsState)
	}
	return to.Query().Get("code")
}

// ---- the page of approving ----

// choice is what the page offers under "Organization".
type choice struct {
	field  string
	names  []string          // as they stand there
	value  map[string]string // what each name sends
	chosen string            // the name of the one that is chosen
}

var (
	aSelect = regexp.MustCompile(`(?s)<select\b.*?</select>`)
	anOne   = regexp.MustCompile(`(?s)<option\b.*?</option>`)
)

// organizations reads the choice, which is labelled.
func (a answer) organizations(t *testing.T) choice {
	t.Helper()
	all := aSelect.FindAllString(a.body, -1)
	f := a.buttonOf(showForms)
	if len(all) != 1 || f == nil || f.fields["Organization"] == "" {
		t.Fatalf("ORG-AC15 %.120s (%d) has %d choices, and of the fields %v none is named Organization beside %q: %.500s", a.path, a.status, len(all), f, showForms, a.reads())
	}
	c := choice{field: f.fields["Organization"], value: map[string]string{}}
	for i, one := range anOne.FindAllString(all[0], -1) {
		els, name := readHTML(one)
		c.names = append(c.names, name)
		c.value[name] = els[0].attr("value")
		if i == 0 || els[0].has("selected") {
			c.chosen = name
		}
	}
	return c
}

// nameOf is how the pages call an organization of the folder.
func (h *hosted) nameOf(id string) string {
	h.t.Helper()
	o, err := h.main.Organization(id)
	if err != nil {
		h.t.Fatal(err)
	}
	return o.Name
}

// askedBy opens the question of an app in somebody's browser.
func (v *visitor) askedBy(a *app) answer {
	v.t.Helper()
	return must(v.t, v.get(a.question), http.StatusOK)
}

// answers fills in the page of approving and presses a button, as a browser without scripts
// does. change is what somebody fills in, or writes into the request.
func (v *visitor) answers(page answer, button string, change func(f url.Values)) answer {
	v.t.Helper()
	f := page.buttonOf(button)
	if f == nil || f.disabled {
		v.t.Fatalf("%.120s (%d) has no button %q to press: %.600s", page.path, page.status, button, page.reads())
	}
	if change != nil {
		change(f.values)
	}
	if strings.EqualFold(f.method, "post") {
		return v.post(f.action, f.values)
	}
	return v.get(f.action + "?" + f.values.Encode())
}

// shows chooses another organization, and gives its page.
func (v *visitor) shows(page answer, name string) answer {
	v.t.Helper()
	c := page.organizations(v.t)
	if c.value[name] == "" {
		v.t.Fatalf("ORG-AC15 %q can't be chosen, but %q", name, c.names)
	}
	next := must(v.t, v.lands(v.answers(page, showForms, func(f url.Values) { f.Set(c.field, c.value[name]) })), http.StatusOK)
	if now := next.organizations(v.t); now.chosen != name {
		v.t.Fatalf("ORG-AC15 %q was chosen, and the page is of %q", name, now.chosen)
	}
	return next
}

// scopesOn are the rights that a page offers.
func scopesOn(a answer) (all []string) {
	for _, el := range a.elements {
		if el.name == "input" && el.attr("name") == "scopes" && !el.has("disabled") {
			all = append(all, el.attr("value"))
		}
	}
	return all
}

// lets has somebody let an app into an organization, for everything the page offers them or
// for these rights alone, and gives the code it gets.
func (a *app) lets(v *visitor, id string, scopes ...string) (code string) {
	a.h.t.Helper()
	page, name := v.askedBy(a), a.h.nameOf(id)
	if page.organizations(v.t).chosen != name {
		page = v.shows(page, name)
	}
	if scopes == nil {
		scopes = scopesOn(page)
	}
	got := v.answers(page, "Allow", func(f url.Values) { f["scopes"] = scopes })
	if code = codeOf(v.t, got); code == "" {
		v.t.Fatalf("ORG-AC15 %q is let into %s, and the browser is sent to %q (%d): %.500s", a.id, name, got.to, got.status, got.reads())
	}
	return code
}

// connected is an app that somebody has let into an organization, and what it was given.
func (h *hosted) connected(who access.User, id string, scopes ...string) (*app, pair) {
	h.t.Helper()
	a := h.app("Assistant")
	return a, a.in(who, id, scopes...)
}

// in lets an app that has registered into an organization, and has it fetch its access.
func (a *app) in(who access.User, id string, scopes ...string) pair {
	a.h.t.Helper()
	p := a.fetches(a.lets(a.h.as(who, id), id, scopes...))
	if p.status != http.StatusOK || p.Access == "" || p.Refresh == "" {
		a.h.t.Fatalf("ORG-AC15 an app that was let in is answered %d %.300q", p.status, p.said)
	}
	return p
}

// granted is all that anybody was given: the codes, apps and tokens there are, each with its
// organization and person.
func (h *hosted) granted() string {
	h.t.Helper()
	var out string
	if err := h.main.DB().QueryRow(`SELECT coalesce(group_concat(one, char(10)), '') FROM (
		SELECT 'code ' || code_hash || organization_id || user_id || scopes || form_ids AS one FROM oauth_auth_codes
		UNION ALL SELECT 'app ' || id || organization_id || user_id || scopes || form_ids FROM oauth_grants
		UNION ALL SELECT 'token ' || id || organization_id || user_id || scopes || form_ids FROM api_tokens ORDER BY one)`).Scan(&out); err != nil {
		h.t.Fatal(err)
	}
	return out
}

// sees fails unless an agent sees the forms of one organization, and nothing of the other.
func (h *hosted) sees(t *testing.T, when, token, id string) {
	t.Helper()
	mark := h.markOf(id)
	if said := h.asks(token, "list_forms", nil); !strings.HasPrefix(said, "200") || !strings.Contains(said, mark+"-f") || strings.Count(said, "zz-") != strings.Count(said, mark) {
		t.Errorf("ORG-AC15 %s, an agent of %s is told %.400s", when, mark, said)
	}
}

// ended fails unless a token is one that never was.
func (h *hosted) ended(t *testing.T, when, token string) {
	t.Helper()
	if said, never := h.asks(token, "list_forms", nil), h.asks("fwd_zz-made-up", "list_forms", nil); said != never || !strings.HasPrefix(said, "401") {
		t.Errorf("ORG-AC15 %s, its token is answered %.300s, and one that never was %.300s", when, said, never)
	}
}

// TestAnAppFindsItsWayByTheAddressesItIsGiven: from the 401 of the agents' address on, every
// address is one that the service has, and is that of an install.
func TestAnAppFindsItsWayByTheAddressesItIsGiven(t *testing.T) { // ORG-AC15, ORG-AC29
	t.Parallel()
	h := theService(t, withApps)
	install, _ := oauthRouter(t, site, true)
	refused := h.calls("203.0.113.9", "")
	found := regexp.MustCompile(`resource_metadata="([^"]+)"`).FindStringSubmatch(refused.Header().Get("WWW-Authenticate"))
	if refused.Code != http.StatusUnauthorized || found == nil || !strings.HasPrefix(found[1], site+"/") {
		t.Fatalf("ORG-AC15 without a token it is answered %d, %q; want where to sign in", refused.Code, refused.Header().Get("WWW-Authenticate"))
	}
	reads := func(address string, into any) {
		t.Helper()
		path := strings.TrimPrefix(address, site)
		a := must(t, h.browser().get(path), http.StatusOK)
		if is := sameAnswer(a, asTheServiceGives(newVisitor(t, install).get(path))); is != "" {
			t.Errorf("ORG-AC29 %s on the service and on an install: %s", path, is)
		}
		if err := json.Unmarshal([]byte(a.body), into); err != nil {
			t.Fatal(err)
		}
	}
	var resource struct {
		Resource string
		Servers  []string `json:"authorization_servers"`
	}
	reads(found[1], &resource)
	if resource.Resource != site+"/mcp" || !slices.Equal(resource.Servers, []string{site}) {
		t.Fatalf("ORG-AC15 the address for agents is said to be %+v", resource)
	}
	var server struct {
		Authorize string `json:"authorization_endpoint"`
		Token     string `json:"token_endpoint"`
		Register  string `json:"registration_endpoint"`
	}
	reads(site+"/.well-known/oauth-authorization-server", &server)
	if server.Authorize != site+approving || server.Token != site+"/oauth/token" || server.Register != site+"/oauth/register" {
		t.Errorf("ORG-AC15 an app is led to %+v", server)
	}
	a, p := h.connected(h.ada, h.acme)
	h.sees(t, "let in", p.Access, h.acme)
	if !p.forbidsCaching {
		t.Error("ORG-AC15 what the app is given may be cached")
	}
	// The organizations have no address of that kind.
	ada := h.as(h.ada, h.acme)
	for _, path := range []string{a.question, "/oauth/register", "/.well-known/oauth-authorization-server"} {
		if got := ada.get(ada.root + path); got.status != http.StatusNotFound {
			t.Errorf("ORG-AC15 below an organization %.60s is answered %d", path, got.status)
		}
	}
}

// TestWithoutAppsThereIsNoAddressForThem: agents with tokens alone.
func TestWithoutAppsThereIsNoAddressForThem(t *testing.T) { // ORG-AC29
	t.Parallel()
	h := theService(t, withAgents)
	for path, method := range map[string]string{approving: "GET", "/oauth/register": "POST", "/oauth/token": "POST", "/.well-known/oauth-protected-resource/mcp": "GET"} {
		if a := h.browser().send(asBrowser(method, path)); a.status != http.StatusNotFound {
			t.Errorf("ORG-AC29 no app may sign in, and %s is answered %d", path, a.status)
		}
	}
	if w := h.calls("203.0.113.9", ""); strings.Contains(fmt.Sprint(w.Header()), "resource_metadata") {
		t.Errorf("ORG-AC29 no app may sign in, and it is led to %q", w.Header().Get("WWW-Authenticate"))
	}
}
