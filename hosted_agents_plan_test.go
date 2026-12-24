package main

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/mcpserver"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/roles"
)

// A plan without agents (T11 of phase 2): what each way in is told, what the pages say, and
// that nothing ends by it. Every number and plan here is made up.

const (
	// noAgents is what an app or an agent is told, and what the pages say.
	noAgents, notInPlan = "Agents are not in the plan of this organization.", "Agents are not in your plan"
	// anyTime stands below the question where there is something to allow.
	anyTime = "You can disconnect it at any time"
)

// agentsIn says whether the plan of both organizations has agents.
func (h *hosted) agentsIn(yes bool) {
	h.t.Helper()
	h.allows(plan.Change{Agents: &yes})
}

// withAppsAndContact is withApps with the address that somebody asks for more at.
func withAppsAndContact(d *hostedDeps) {
	withApps(d)
	d.cfg.Hosted.Contact = contact
}

// TestAPlanWithoutAgentsLetsNoneIn: a token and an app are told why, and keep what they have.
func TestAPlanWithoutAgentsLetsNoneIn(t *testing.T) { // ORG-AC26, ORG-R16
	t.Parallel()
	h := theService(t, withAppsAndContact)
	yes := true
	h.except(h.box, plan.Change{Agents: &yes})
	a, has := h.connected(h.ada, h.acme)
	other, there := h.connected(h.ben, h.box)
	token := h.token(h.ada, h.acme)
	half := h.app("Half connected")
	code := half.lets(h.as(h.ada, h.acme), h.acme)
	left := h.token(h.mia, h.acme)

	h.agentsIn(false)
	h.settled()
	before := h.granted()
	for who, raw := range map[string]string{"a token": token, "an app": has.Access} {
		for what, body := range map[string]string{"that begins": initialize, "that lists its tools": `{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}`,
			"that uses one":           `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"list_forms","arguments":{}}}`,
			"that sends what is none": `{`} {
			w := httptest.NewRecorder()
			h.ServeHTTP(w, mcpRequest(body, raw))
			if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), noAgents) || strings.Contains(w.Body.String(), "zz-") || w.Header().Get("WWW-Authenticate") != "" {
				t.Errorf("ORG-AC26 %s %s is answered %d, %q: %.300q; want 403 and why", who, what, w.Code, w.Header().Get("WWW-Authenticate"), w.Body)
			}
		}
	}
	h.sees(t, "whose plan has agents", there.Access, h.box)
	// What is wrong with a token is said first: an app has to sign in again for that.
	h.ended(t, "of a token that never was", "fwd_zz-never")
	if err := h.main.RemoveMember(h.acme, h.mia.ID, h.ada.ID); err != nil {
		t.Fatal(err)
	}
	h.ended(t, "of somebody who was removed", left)
	if h.granted() == before {
		t.Error("what she had is there after she was removed")
	}

	// The access of an app goes on being renewed, and one half connected gets its own.
	renewed, late := a.renews(has.Refresh), half.fetches(code)
	if renewed.status != http.StatusOK || late.status != http.StatusOK {
		t.Fatalf("ORG-AC26 without agents an app renews its access: %d %q; and another fetches it: %d %q", renewed.status, renewed.said, late.status, late.said)
	}
	if w := h.calls("203.0.113.9", renewed.Access); w.Code != http.StatusForbidden {
		t.Errorf("ORG-AC26 with the access it renewed an app gets %d", w.Code)
	}
	if got := other.renews(there.Refresh); got.status != http.StatusOK {
		t.Errorf("ORG-AC26 an app of the other organization renews: %d", got.status)
	}

	h.agentsIn(true)
	for who, raw := range map[string]string{"a token": token, "an app": renewed.Access, "an app that was half connected": late.Access} {
		h.sees(t, "with agents in the plan again, "+who, raw, h.acme)
	}
	if got := a.renews(renewed.Refresh); got.status != http.StatusOK {
		t.Errorf("ORG-AC26 with agents in the plan again an app renews: %d %q", got.status, got.said)
	}
}

// TestAPlanThatCanNotBeReadLetsNoAgentIn: that is trouble, and never "not in your plan", and
// the page of the tokens leads to nothing new.
func TestAPlanThatCanNotBeReadLetsNoAgentIn(t *testing.T) { // ORG-AC26, E15
	t.Parallel()
	h := theService(t, withAppsAndContact)
	_, has := h.connected(h.ada, h.acme)
	token := h.token(h.ada, h.acme)
	h.sees(t, "before", token, h.acme)
	h.settled()
	if _, err := h.main.DB().Exec("ALTER TABLE plans RENAME TO zz_plans"); err != nil {
		t.Fatal(err)
	}
	for who, raw := range map[string]string{"a token": token, "an app": has.Access} {
		w := h.calls("203.0.113.9", raw)
		if w.Code != http.StatusServiceUnavailable || w.Header().Get("WWW-Authenticate") != "" || strings.Contains(w.Body.String(), noAgents) || strings.Contains(w.Body.String(), "plans") {
			t.Errorf("E15 the plan can't be read, and %s is answered %d: %.300q; want 503", who, w.Code, w.Body)
		}
	}
	ada := h.as(h.ada, h.acme)
	page := must(t, ada.get(ada.root+"/admin/tokens"), http.StatusOK)
	page.saysNone(t, "E15", notInPlan, "Ask us for more")
	if len(hrefs(page, "New token")) > 0 || strings.Contains(page.body, "/admin/tokens/new") {
		t.Error("E15 the plan can't be read, and the page of the tokens offers a new one")
	}
	if _, err := h.main.DB().Exec("ALTER TABLE zz_plans RENAME TO plans"); err != nil {
		t.Fatal(err)
	}
	h.sees(t, "once the plan can be read again", token, h.acme)
	h.sees(t, "once the plan can be read again", has.Access, h.acme)
}

// asksForMore fails unless a page says that agents are not in the plan, as drawn: an owner is
// led to the address to ask at, and anybody else is told which owner to ask, and no address.
func (a answer) asksForMore(t *testing.T, owns bool) {
	t.Helper()
	const upgrade = "pgrade to let an agent read, sort and set up your forms."
	a.saysAll(t, "ORG-AC26", notInPlan)
	a.saysNone(t, "ORG-AC26", "See plans")
	if !owns {
		a.saysAll(t, "ORG-AC26", "Ask ada@people.example, the owner, to u"+upgrade)
		a.saysNone(t, "ORG-AC26", "Ask us for more")
		if strings.Contains(a.body, contact) || strings.Contains(a.body, "mailto:") {
			t.Errorf("ORG-AC26 %s leads somebody who can't upgrade to the address for an owner", a.path)
		}
		return
	}
	a.saysAll(t, "ORG-AC26", "U"+upgrade, "Ask us for more")
	if to := a.link(t, "Ask us for more"); !strings.HasPrefix(to, "mailto:"+contact) {
		t.Errorf("ORG-D6 %q leads to %q, want the contact address", "Ask us for more", to)
	}
}

// TestThePageOfTheTokensWithoutAgentsInThePlan: it says so, nothing new is made, and what is
// there can be ended.
func TestThePageOfTheTokensWithoutAgentsInThePlan(t *testing.T) { // ORG-AC26, settings.tokens.plan
	t.Parallel()
	h := theService(t, withAppsAndContact)
	_, app := h.connected(h.ada, h.acme)
	token, second := h.token(h.ada, h.acme), h.token(h.mia, h.acme)
	ada := h.as(h.ada, h.acme)
	at := ada.root + "/admin/tokens"
	form := filled(t, must(t, ada.get(at+"/new"), http.StatusOK), at)
	form.Set("name", "One more")
	with := must(t, ada.get(at), http.StatusOK)
	with.saysNone(t, "ORG-AC26", notInPlan, "Ask us for more")
	if len(hrefs(with, "New token")) == 0 {
		t.Error("ORG-AC26 with agents in the plan no token can be made")
	}

	h.agentsIn(false)
	page := must(t, ada.get(at), http.StatusOK)
	page.asksForMore(t, true)
	page.saysNone(t, "ORG-AC26", "MCP_ENABLED", "No agent has access")
	if len(hrefs(page, "New token")) > 0 || strings.Contains(page.body, "/admin/tokens/new") {
		t.Error("ORG-AC26 without agents in the plan the page offers a new token")
	}
	before := h.granted()
	for what, a := range map[string]answer{"the form for a new token": ada.get(at + "/new"), "its panel": opened(ada, at+"/new"), "a new token": ada.post(at, form)} {
		if a.status >= 500 || slices.Contains(buttonsOf(a), "Make the token") || aToken.MatchString(a.body) {
			t.Errorf("ORG-AC26 %s is answered %d, with the buttons %q", what, a.status, buttonsOf(a))
		}
		ada.lands(a).saysAll(t, "ORG-AC26 "+what, notInPlan)
	}
	if h.granted() != before {
		t.Error("ORG-AC26 without agents in the plan a token was made")
	}

	if n := len(buttonsOf(mainOf(page))); n != 3 {
		t.Fatalf("ORG-AC26 the page has the buttons %q, want one to end each of three", buttonsOf(mainOf(page)))
	}
	said(t, ada, press(t, ada, page, wholeMain, "Disconnect Assistant"))
	mia := h.as(h.mia, h.acme)
	for _, role := range []roles.Role{roles.Admin, roles.Member} {
		h.becomes(h.mia, h.acme, role)
		must(t, mia.get(mia.root+"/admin/tokens"), http.StatusOK).asksForMore(t, false)
	}
	hers := must(t, mia.get(mia.root+"/admin/tokens"), http.StatusOK)
	said(t, mia, press(t, mia, hers, wholeMain, "Revoke Assistant"))
	h.agentsIn(true)
	h.ended(t, "ended while the plan had no agents", app.Access)
	h.ended(t, "ended while the plan had no agents", second)
	h.sees(t, "not ended", token, h.acme)
}

// TestNoAppIsLetIntoAnOrganizationWithoutAgents: it can be chosen, and the page says why there
// is nothing to allow.
func TestNoAppIsLetIntoAnOrganizationWithoutAgents(t *testing.T) { // ORG-AC26, settings.approve.org
	t.Parallel()
	h := theService(t, withAppsAndContact)
	if err := h.main.SetLastUsed(h.acme, h.mia.ID); err != nil {
		t.Fatal(err)
	}
	a, mia := h.app("Assistant"), h.as(h.mia, h.acme)
	from := mia.askedBy(a)
	yes := true
	h.except(h.box, plan.Change{Agents: &yes})
	h.agentsIn(false)
	page := mia.askedBy(a)
	if c := page.organizations(t); len(c.names) != 2 || c.chosen != "Acme zz-acme" {
		t.Errorf("ORG-AC26 she can choose %q, and %q is chosen", c.names, c.chosen)
	}
	page.asksForMore(t, false)
	page.saysNone(t, "ORG-AC26", "What it may do", "Which forms", "Quotes zz-acme", anyTime)
	h.becomes(h.mia, h.acme, roles.Admin)
	mia.askedBy(a).asksForMore(t, false)
	h.as(h.ada, h.acme).askedBy(a).asksForMore(t, true)
	if page.buttonOf("Allow") != nil || len(scopesOn(page)) > 0 {
		t.Errorf("ORG-AC26 without agents in the plan the page has the buttons %q and the rights %q", buttonsOf(page), scopesOn(page))
	}
	// Sent all the same, from a page of before.
	before := h.granted()
	got := mia.answers(from, "Allow", nil)
	if got.to != "" || got.status >= 500 || h.granted() != before {
		t.Errorf("ORG-AC26 without agents in the plan an app is let in: %d, to %q", got.status, got.to)
	}
	got.saysAll(t, "ORG-AC26", notInPlan)
	// The way back to the app is there, and tells it so.
	no := mia.answers(page, "Don't allow", nil)
	to, err := url.Parse(no.to)
	if err != nil || !strings.HasPrefix(no.to, callback+"?") || to.Query().Get("error") != "access_denied" || to.Query().Get("state") != itsState || to.Query().Get("code") != "" || h.granted() != before {
		t.Errorf("ORG-AC26 without agents in the plan the app is turned away, and the browser goes to %q (%d)", no.to, no.status)
	}

	other := mia.shows(page, "Boxworks zz-box")
	other.saysNone(t, "ORG-AC26", notInPlan)
	other.saysAll(t, "ORG-AC26", anyTime)
	h.sees(t, "let into the one with agents", a.fetches(codeOf(t, mia.answers(other, "Allow", nil))).Access, h.box)
	back := mia.shows(other, "Acme zz-acme")
	back.saysAll(t, "ORG-AC26", notInPlan)
}

// TestAnAppIsToldWhatATokenIsTold: with messages that wait and some that are hidden, each tool
// that reads says the same to both, and never a word of them.
func TestAnAppIsToldWhatATokenIsTold(t *testing.T) { // ORG-AC26, E7, E8
	t.Parallel()
	h := theService(t, withApps)
	h.letterIsOver()
	h.puts()
	h.hides()
	_, app := h.connected(h.ada, h.acme)
	token, asked := h.token(h.ada, h.acme), 0
	for _, one := range toolsOf(t, h, app.Access) {
		if action, _ := mcpserver.ActionOf(one.Name); action != roles.Read {
			continue
		}
		asked++
		for _, id := range []string{"zz-acme-1", "dim-1", "qq-wait-1"} {
			args := one.args()
			if args["submission_id"] != nil {
				args["submission_id"] = id
			}
			said, want := h.asks(app.Access, one.Name, args), h.asks(token, one.Name, args)
			if said != want {
				t.Errorf("ORG-AC26 %s of %s says to an app %.400s, and to a token %.400s", one.Name, id, said, want)
			}
			if found := keptBack.FindString(strings.ReplaceAll(said, id, "")); found != "" {
				t.Errorf("E7 %s of %s shows an app %q", one.Name, id, found)
			}
			if one.Name == "list_quarantine" && (!strings.Contains(said, `"id":"dim-1"`) || !strings.Contains(said, `"text_hidden"`)) {
				t.Errorf("E8 an app that lists the quarantine is not told of a hidden one, and why: %.600s", said)
			}
		}
	}
	if asked < 5 {
		t.Errorf("an app was told of %d tools that read, so this tests little", asked)
	}
}

// TestAnInstallHasNoPlanForAgents: no page and no answer speaks of one.
func TestAnInstallHasNoPlanForAgents(t *testing.T) { // ORG-AC29, ORG-R18
	t.Parallel()
	r, s := oauthRouter(t, site, true)
	v := admin(t, r)
	anApp(t, v)
	for _, path := range []string{addToken, newToken, askForAccess(t, v)} {
		must(t, v.get(path), http.StatusOK).saysNone(t, "ORG-R18", "your plan", "Ask us for more", "Upgrade")
	}
	raw, _, err := s.CreateAPIToken(theAdmin(t, s).ID, "Script", []string{"read"}, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, mcpRequest(initialize, raw))
	if w.Code != http.StatusOK || strings.Contains(w.Body.String(), "in the plan") {
		t.Errorf("ORG-R18 the agent of an install gets %d %.300q", w.Code, w.Body)
	}
}
