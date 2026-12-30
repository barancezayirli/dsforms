package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/auth"
	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/service"
)

// Who may let an agent run the hosted service, and what its access is worth elsewhere (T66 of phase 6; LCH-R9,
// LCH-AC9). The driver is in hosted_owner_test.go.

// rightsTicked are the rights on a page of approving, and whether each is ticked.
func rightsTicked(a answer) map[string]bool {
	all := map[string]bool{}
	for _, el := range a.elements {
		if el.name == "input" && el.attr("name") == "scopes" {
			all[el.attr("value")] = el.has("checked")
		}
	}
	return all
}

// TestTheOwnerLetsAnAgentRunTheService: from a browser in which nobody is signed in to an agent that looks.
func TestTheOwnerLetsAnAgentRunTheService(t *testing.T) { // LCH-R9, LCH-AC9, service.approve
	t.Parallel()
	h := theService(t, withOwner) // without agents and apps for the customers
	a, ben := h.appAt(forTheOwner, "Claude"), h.browser()
	asked := must(t, ben.get(a.question), http.StatusFound)
	if want := "/admin/login?next=" + url.QueryEscape(a.question); asked.to != want {
		t.Fatalf("LCH-R9 signed out he is sent to %q, want %q", asked.to, want)
	}
	back := ben.press(ben.lands(asked), "Sign in", typing{"Email": h.ben.Username, "Password": theirPassphrase})
	if back.to != a.question {
		t.Fatalf("LCH-R9 signed in he goes to %q, want the question again, %q", back.to, a.question)
	}
	page := must(t, ben.get(back.to), http.StatusOK)
	page.saysAll(t, "LCH-AC9", "Let Claude run the service?", "It acts as you, for all organizations. Everything it does is written down.",
		"Look things up", "Organizations, accounts, plans, usage and how the service is doing. Never what is in a message.",
		"Stop and start", "Suspend an organization and restore it, and give it other limits until a day.",
		"Ask to delete", "It prepares a deletion. You say yes or no on a page of your own.",
		"You can disconnect it at any time on your account page.")
	page.saysNone(t, "LCH-AC9", "API tokens")
	// It isn't drawn: an app calls itself what it likes, and where its answer goes is all there is to know it by.
	page.saysAll(t, "LCH-AC9", "127.0.0.1:9")
	page.saysNone(t, "LCH-AC9", "Which forms", "zz-")
	isAsWritten(t, "LCH-AC9 service.approve what is ticked at first", rightsTicked(page), map[string]bool{mayLook: true, mayStop: true, mayAskToDelete: false})
	if got := page.header.Get("Cache-Control"); !strings.Contains(got, "no-store") {
		t.Errorf("LCH-AC9 the page is sent with Cache-Control %q", got)
	}

	// Nothing ticked: it says so, ticks nothing by itself, and nothing is granted.
	was := dbfail.Keep(t, h.main.DB()) // that he has the question open is noted, as for the customers' agents
	none := ben.answers(page, "Allow", func(f url.Values) { f.Del("scopes"); f.Set(approvesWith, theirPassphrase) })
	none.saysAll(t, "LCH-AC9", "Pick at least one thing it may do.", "Let Claude run the service?")
	if why := strings.Index(none.body, "Pick at least one"); why > strings.Index(none.body, `name="scopes"`) {
		t.Error("LCH-AC9 what is wrong stands below the ticks, out of a small window")
	}
	if codeOf(t, none) != "" || none.to != "" || was.ChangedBut(whoLooks) != "" {
		t.Errorf("LCH-AC9 nothing was ticked, and he is sent to %q, with this in the database: %s", none.to, was.ChangedBut(whoLooks))
	}
	isAsWritten(t, "LCH-AC9 what is ticked after nothing was", rightsTicked(none), map[string]bool{mayLook: false, mayStop: false, mayAskToDelete: false})
	for what, rights := range map[string][]string{"a right of the customers' agents": {"read", "write", "delete"}, "a right that there isn't": {"zz-all"}, "one that there is, with one that there isn't": {mayLook, "zz-all"}} {
		if got := ben.answers(page, "Allow", func(f url.Values) { f["scopes"] = rights; f.Set(approvesWith, theirPassphrase) }); codeOf(t, got) != "" || got.status >= 500 || was.ChangedBut(whoLooks) != "" {
			t.Errorf("LCH-AC9 %s is written into the page: %d, to %q, %s", what, got.status, got.to, was.ChangedBut(whoLooks))
		}
	}

	no := ben.answers(page, "Don't allow", nil)
	if to, err := url.Parse(no.to); err != nil || !strings.HasPrefix(no.to, callback+"?") || to.Query().Get("error") != "access_denied" || to.Query().Get("code") != "" || was.ChangedBut(whoLooks) != "" {
		t.Errorf("LCH-AC9 he doesn't allow it and is sent to %q (%d), %s", no.to, no.status, was.ChangedBut(whoLooks))
	}

	p := a.fetches(codeOf(t, ben.answers(none, "Allow", func(f url.Values) { f["scopes"] = []string{mayLook}; f.Set(approvesWith, theirPassphrase) })))
	if p.status != http.StatusOK || p.Scope != mayLook || !p.forbidsCaching {
		t.Fatalf("LCH-AC9 for the code it is given %d %.300q, want access to %q", p.status, p.said, mayLook)
	}
	(&ownersAgent{hosted: h, app: a, pair: p}).works("let in,")
}

// TestTheOwnersAgentFindsItsWay by the addresses it is given, which are none of the customers'. Theirs stay as they
// were, and name nothing of the owner's.
func TestTheOwnersAgentFindsItsWay(t *testing.T) { // LCH-R9, LCH-AC9
	t.Parallel()
	h, without := theService(t, withApps), theService(t, func(d *hostedDeps) { withApps(d); d.cfg.Hosted.Owner = "" })
	h.hasOwner("while there is one")
	var resource struct {
		Resource string
		Servers  []string `json:"authorization_servers"`
		Rights   []string `json:"scopes_supported"`
	}
	reads := func(path string, into any) {
		t.Helper()
		a := must(t, h.browser().get(path), http.StatusOK)
		if err := json.Unmarshal([]byte(a.body), into); err != nil {
			t.Fatal(err)
		}
	}
	reads(ownersResource, &resource)
	slices.Sort(resource.Rights)
	if resource.Resource != site+forTheOwner+"/mcp" || !slices.Equal(resource.Servers, []string{site + forTheOwner}) || !slices.Equal(resource.Rights, []string{mayAskToDelete, mayLook, mayStop}) {
		t.Errorf("LCH-R9 the owner's address is said to be %+v", resource)
	}
	var server struct {
		Issuer    string
		Authorize string `json:"authorization_endpoint"`
		Token     string `json:"token_endpoint"`
		Register  string `json:"registration_endpoint"`
	}
	reads(ownersServer, &server)
	if at := site + forTheOwner; server.Issuer != at || server.Authorize != at+approving || server.Token != at+"/oauth/token" || server.Register != at+"/oauth/register" {
		t.Errorf("LCH-R9 the owner's agent is led to %+v", server)
	}
	for _, path := range []string{"/.well-known/oauth-protected-resource", "/.well-known/oauth-protected-resource/mcp", "/.well-known/oauth-authorization-server"} {
		is, was := h.browser().get(path), without.browser().get(path)
		if is := sameAnswer(is, was); is != "" || was.status != http.StatusOK {
			t.Errorf("LCH-R9 %s (%d) with an owner and without one: %s", path, was.status, is)
		}
	}
}

// TestNoOtherWebsiteReadsWhatTheOwnersAddressesSay: the owner's agent is a program, so no page of a browser is told that
// it may ask, before it does or with the answer. The addresses for the customers' apps go on saying so.
func TestNoOtherWebsiteReadsWhatTheOwnersAddressesSay(t *testing.T) { // LCH-R9
	t.Parallel()
	const elsewhere = "https://evil.example"
	h := theService(t, withApps)
	g, ben := h.run(), h.as(h.ben, h.box)
	for _, path := range ownersAddresses {
		for who, v := range map[string]*visitor{"nobody": h.browser(), "the owner": ben} {
			for _, method := range []string{"GET", "POST", "DELETE"} {
				before := v.asksFirst(path, elsewhere, method)
				isNoYes(t, fmt.Sprintf("LCH-R9 before %s sends a %s to %s", who, method, path), before)
				if before.status < 400 {
					t.Errorf("LCH-R9 %s asks whether a %s to %s may be sent, and is answered %d", who, method, path, before.status)
				}
				req := asBrowser(method, path)
				req.Header.Set("Origin", elsewhere)
				req.Header.Set("Sec-Fetch-Site", "cross-site")
				isNoYes(t, fmt.Sprintf("LCH-R9 %s sends a %s to %s", who, method, path), v.send(req))
			}
		}
	}
	req := mcpRequest(initialize, g.Access)
	req.URL.Path, req.RequestURI = forTheOwner+"/mcp", forTheOwner+"/mcp"
	req.Header.Set("Origin", elsewhere)
	isNoYes(t, "LCH-R9 with the owner's token", h.browser().send(req))
	for _, path := range []string{"/oauth/token", "/oauth/register", "/.well-known/oauth-authorization-server"} {
		if a := h.browser().asksFirst(path, elsewhere, "POST"); a.header.Get(allowedOrigin) != "*" {
			t.Errorf("LCH-R9 %s of the customers' apps says %q to another website, want what it said before", path, a.header.Get(allowedOrigin))
		}
	}
}

// strangersTokens are all that somebody could hold and that is none of the owner's agent, by what it is. Ben's own are
// among them: to run the service is another thing than to be in an organization.
func strangersTokens(h *hosted) map[string]string {
	all := map[string]string{"a made-up one": "fwd_zz-made-up", "none of ours": "zz", "one with a blank": "fwd_a fwd_b", "a very long one": strings.Repeat("f", 5000)}
	for name, of := range map[string]struct {
		who access.User
		in  string
	}{"an owner's": {h.ada, h.acme}, "a member's": {h.mia, h.acme}, "Ben's own": {h.ben, h.box}} {
		all[name+" token of an organization"] = h.token(of.who, of.in)
		_, p := h.connected(of.who, of.in)
		all[name+" app's access"], all[name+" app's key to renew it"] = p.Access, p.Refresh
	}
	return all
}

// TestACustomersTokenIsNothingAtTheOwnersAddress: "not found" for each, to the byte that of an address that never was.
// It changes nothing, leaves no line in the log, and the token goes on where it belongs.
func TestACustomersTokenIsNothingAtTheOwnersAddress(t *testing.T) { // LCH-R9, LCH-AC9
	t.Parallel()
	h := theService(t, withApps)
	g := h.run()
	all := strangersTokens(h)
	ended := h.token(h.ada, h.acme)
	h.exec("DELETE FROM api_tokens WHERE id = (SELECT id FROM api_tokens ORDER BY rowid DESC LIMIT 1)")
	all["one that was ended"] = ended
	all["the owner's key to renew"] = g.Refresh
	all["a code of the owner's"] = h.appAt(forTheOwner, "Half").letsRun(h.as(h.ben, h.box), mayLook)
	was, logged := dbfail.Keep(t, h.main.DB()), len(h.lines(0))
	for what, token := range all {
		h.isNobody(what, token)
	}
	if now := was.Changed(); now != "" || len(h.lines(0)) != logged {
		t.Errorf("LCH-R9 at the owner's address a stranger's token changed %s", now)
	}
	g.works("after all of these,")
	for _, id := range []string{h.acme, h.box} {
		h.sees(t, "after it was tried at the owner's address", all[map[string]string{h.acme: "an owner's", h.box: "Ben's own"}[id]+" app's access"], id)
	}
}

// TestTheOwnersTokenIsNothingAtTheCustomersAddress: that of one that never was, and it isn't used up by the try.
func TestTheOwnersTokenIsNothingAtTheCustomersAddress(t *testing.T) { // LCH-R9, LCH-AC9
	t.Parallel()
	h := theService(t, withApps)
	g := h.runBy(h.ben, mayLook, mayStop, mayAskToDelete)
	theirs := h.app("Assistant")
	for _, body := range []string{initialize, toolCall(t, "list_forms", nil), toolCall(t, "find_organizations", nil)} {
		never := h.speaks("", "fwd_zz-made-up", body)
		for what, token := range map[string]string{"access": g.Access, "key to renew": g.Refresh} {
			if is := sameAnswer(never, h.speaks("", token, body)); is != "" || never.status != http.StatusUnauthorized {
				t.Errorf("LCH-R9 the owner's %s and a made-up token (%d) at the customers' address: %s", what, never.status, is)
			}
		}
	}

	// The keys to renew and the codes, by an app of either side at the other's address.
	half := h.appAt(forTheOwner, "Half")
	code := half.letsRun(h.as(h.ben, h.box), mayLook)
	as := func(id, at string) *app { return &app{h: h, v: h.browser(), id: id, at: at, verifier: half.verifier} }
	for what, a := range map[string]*app{"an app of the customers": theirs, "the owner's app": as(g.app.id, ""), "the owner's app that waits": as(half.id, "")} {
		if is, never := a.renews(g.Refresh), a.renews("fwd_zz-made-up"); is.status != never.status || is.said != never.said || is.Access != "" {
			t.Errorf("LCH-R9 %s renews with the owner's key at the customers' address: %d %q, and with a made-up one %d %q", what, is.status, is.said, never.status, never.said)
		}
		if is, never := a.fetches(code), a.fetches("zz-made-up"); is.status != never.status || is.said != never.said || is.Access != "" {
			t.Errorf("LCH-R9 %s fetches with the owner's code at the customers' address: %d %q, and with a made-up one %d %q", what, is.status, is.said, never.status, never.said)
		}
	}
	g.works("after its access was tried at the customers' address,")
	if p := g.app.renews(g.Refresh); p.status != http.StatusOK {
		t.Errorf("LCH-R9 its key was tried at the customers' address, and at its own it is worth %d %q", p.status, p.said)
	}
	if p := half.fetches(code); p.status != http.StatusOK {
		t.Errorf("LCH-R9 its code was tried at the customers' address, and at its own it is worth %d %q", p.status, p.said)
	}
}

// TestAnAppOfOneSideIsUnknownAtTheOther, to whoever asks, and so is a page that was answered for one.
func TestAnAppOfOneSideIsUnknownAtTheOther(t *testing.T) { // LCH-R9, LCH-AC9
	t.Parallel()
	h := theService(t, withApps)
	ben := h.as(h.ben, h.box)
	owners, theirs := h.appAt(forTheOwner, "Runner"), h.app("Assistant")
	ownersPage, theirPage := ben.askedBy(owners), ben.askedBy(theirs)
	_, inBox := h.connected(h.ben, h.box)
	was := dbfail.Keep(t, h.main.DB())
	never := h.neverWas(ben, "GET", forTheOwner)

	// One of the customers', or none at all, at the owner's.
	question := func(id string) string {
		_, asked, _ := strings.Cut(owners.question, "?")
		q, err := url.ParseQuery(asked)
		if err != nil {
			t.Fatal(err)
		}
		q.Set("client_id", id)
		return "?" + q.Encode()
	}
	for what, id := range map[string]string{"an app of the customers": theirs.id, "one that never was": "zz-never", "none": ""} {
		if is := sameAnswer(never, ben.get(forTheOwner+approving+question(id))); is != "" {
			t.Errorf("LCH-R9 %s asks the owner, and an address that never was: %s", what, is)
		}
		a := &app{h: h, v: h.browser(), id: id, at: forTheOwner, verifier: owners.verifier}
		for by, form := range map[string]url.Values{
			"with a customer's key": {"grant_type": {"refresh_token"}, "refresh_token": {inBox.Refresh}, "client_id": {id}},
			"with a made-up code":   {"grant_type": {"authorization_code"}, "code": {"zz"}, "redirect_uri": {callback}, "code_verifier": {a.verifier}, "client_id": {id}},
		} {
			got := h.browser().post(forTheOwner+"/oauth/token", form)
			if is := sameAnswer(h.neverWas(h.browser(), "POST", forTheOwner), got); is != "" {
				t.Errorf("LCH-R9 %s asks for the owner's tokens %s, and an address that never was: %s", what, by, is)
			}
		}
	}
	// The owner's at the customers': as one that never was.
	at := func(id string) answer { return ben.get(approving + question(id)) }
	if is, wasNever := at(owners.id), at("zz-never"); is.status != wasNever.status || is.to != "" || strings.ReplaceAll(is.body, owners.id, "") != strings.ReplaceAll(wasNever.body, "zz-never", "") {
		t.Errorf("LCH-R9 the owner's app asks at the customers' address, and is answered %d %.400s; one that never was %d %.400s", is.status, is.reads(), wasNever.status, wasNever.reads())
	}

	// What stands in the one page, sent to the address of the other.
	for what, sent := range map[string]struct {
		page answer
		to   string
	}{"the customers' page to the owner's address": {theirPage, forTheOwner + approving}, "the owner's page to the customers' address": {ownersPage, approving}} {
		for _, rights := range [][]string{{"read"}, {mayLook}, {mayLook, mayStop, mayAskToDelete}} {
			form := sent.page.buttonOf("Allow")
			form.values["scopes"] = rights
			form.values.Set(approvesWith, theirPassphrase)
			if got := ben.post(sent.to, form.values); codeOf(t, got) != "" || got.to != "" || got.status < 400 || got.status >= 500 {
				t.Errorf("LCH-R9 %s, for %q: %d, to %q", what, rights, got.status, got.to)
			}
		}
	}
	if now := was.Changed(); now != "" {
		t.Errorf("LCH-R9 an app of one side at the other's address changed %s", now)
	}
}

// TestNobodyButTheOwnerLetsAnAgentRunIt: the question, the answer to it, and the page to sign in tell nobody else that
// there is anything.
func TestNobodyButTheOwnerLetsAnAgentRunIt(t *testing.T) { // LCH-R9, LCH-AC9
	t.Parallel()
	h := theService(t, withApps)
	a := h.appAt(forTheOwner, "Runner")
	form := h.as(h.ben, h.box).askedBy(a).buttonOf("Allow")
	form.values.Set(approvesWith, theirPassphrase) // everybody's, so it is not what they lack
	h.becomes(h.mia, h.box, "owner")               // as much as he is, but for the service
	ben := h.as(h.ben, h.box)
	others := map[string]*visitor{"the owner of another organization": h.as(h.ada, h.acme), "another owner of his": h.as(h.mia, h.acme), "somebody in none": h.as(h.jon, h.acme)}
	was := dbfail.Keep(t, h.main.DB())
	for name, v := range others {
		if is := sameAnswer(h.neverWas(v, "GET", forTheOwner), v.get(a.question)); is != "" {
			t.Errorf("LCH-R9 %s opens the question, and an address that never was: %s", name, is)
		}
		if is := sameAnswer(h.neverWas(v, "POST", forTheOwner), v.post(form.action, form.values)); is != "" {
			t.Errorf("LCH-R9 %s sends his answer, and to an address that never was: %s", name, is)
		}
		if now := was.Changed(); now != "" {
			t.Errorf("LCH-R9 %s changed %s", name, now)
		}
	}
	// Signed out, and with a session that is over, his answer goes to an address that never was: to sign in is what the
	// question alone leads to. Nor is that of a page of another website worth anything.
	over := h.browser()
	over.hold(auth.CookieName, "zz-over")
	for name, v := range map[string]*visitor{"nobody": h.browser(), "a session that is over": over} {
		if is := sameAnswer(h.neverWas(v, "POST", forTheOwner), v.post(form.action, form.values)); is != "" || was.Changed() != "" {
			t.Errorf("LCH-R9 %s sends his answer, and to an address that never was: %s, with %s", name, is, was.Changed())
		}
	}
	req := asBrowser("POST", form.action+"?"+form.values.Encode())
	req.Header.Set("Origin", "https://evil.example")
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	if got := ben.send(req); codeOf(t, got) != "" || got.status < 400 || was.Changed() != "" {
		t.Errorf("LCH-R9 another website sends his answer: %d, to %q, with %s", got.status, got.to, was.Changed())
	}
}

// TestWithoutAnOwnerThereIsNoAddress: each address is one that never was, for everybody, and what was given before is
// over: also when the setting comes back.
func TestWithoutAnOwnerThereIsNoAddress(t *testing.T) { // LCH-R9, LCH-AC9, design E2
	t.Parallel()
	const jons = "jon@people.example" // who runs it at first, and is in no organization
	runBy := func(email string) func(*hostedDeps) {
		return func(d *hostedDeps) { withApps(d); d.cfg.Hosted.Owner = email }
	}
	waits := func(h *hosted, email string) (verifies string) {
		h.t.Helper()
		_, link, err := h.main.SignUp(email, theirPassphrase, "2027-01", h.now().Add(time.Hour))
		if err != nil {
			h.t.Fatal(err)
		}
		return link
	}
	moves := func(h *hosted, who access.User, to string) {
		h.t.Helper()
		raw, err := h.main.CreateLink(service.Link{UserID: who.ID, For: service.ChangeEmail, Email: to, Until: h.now().Add(time.Hour)})
		if err == nil {
			_, _, err = h.main.SetEmailByLink(raw)
		}
		if err != nil {
			h.t.Fatal(err)
		}
	}
	for what, tc := range map[string]struct {
		happens func(h *hosted)
		// back is what puts an owner of the same address there again.
		back func(h *hosted)
	}{
		"the setting is gone":                 {func(h *hosted) { h.startsAgain(runBy("")) }, func(h *hosted) { h.startsAgain(runBy(jons)) }},
		"it names somebody without account":   {func(h *hosted) { h.startsAgain(runBy("nobody@people.example")) }, func(h *hosted) { h.startsAgain(runBy(jons)) }},
		"it names an account that waits":      {func(h *hosted) { waits(h, "kim@people.example"); h.startsAgain(runBy("kim@people.example")) }, func(h *hosted) { h.startsAgain(runBy(jons)) }},
		"the account is deleted":              {func(h *hosted) { h.must(h.main.DeleteAccount(h.jon)) }, func(h *hosted) { _, err := h.main.Verify(waits(h, jons)); h.must(err) }},
		"the account has another address":     {func(h *hosted) { moves(h, h.jon, "jon.new@people.example") }, func(h *hosted) { moves(h, h.jon, jons) }},
		"the address went to somebody else's": {func(h *hosted) { moves(h, h.jon, "jon.new@people.example"); waits(h, jons) }, func(h *hosted) { _, err := h.main.Verify(waits(h, jons)); h.must(err) }},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			h := theService(t, runBy(jons))
			g := h.runBy(h.jon, mayLook, mayStop)
			half := h.appAt(forTheOwner, "Half")
			code := half.letsRun(h.as(h.jon, h.acme), mayLook)
			form := h.as(h.jon, h.acme).askedBy(half).buttonOf("Allow")
			form.values.Set(approvesWith, theirPassphrase)
			g.works("while he runs it,")

			tc.happens(h)
			h.hasNoOwner(what, h.as(h.ada, h.acme), h.as(h.ben, h.box))
			h.isNobody(what+", the agent of before", g.Access)
			posts := func(when string) {
				t.Helper()
				for by, sent := range map[string]url.Values{
					"its key":  {"grant_type": {"refresh_token"}, "refresh_token": {g.Refresh}, "client_id": {g.app.id}},
					"its code": {"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {callback}, "code_verifier": {half.verifier}, "client_id": {half.id}, "resource": {site + forTheOwner + "/mcp"}},
				} {
					if got := h.browser().post(forTheOwner+"/oauth/token", sent); got.status < 400 || got.status >= 500 || strings.Contains(got.body, "access_token") {
						t.Errorf("LCH-R9 %s, %s, %s is worth %d %.300q", what, when, by, got.status, got.body)
					}
				}
			}
			posts("while there is none")

			tc.back(h)
			h.hasOwner(what + ", and again there is one")
			h.isNobody(what+", and again there is one: the agent of before", g.Access)
			posts("and again there is one")
			next, err := h.main.GetUserByUsername(jons)
			h.must(err)
			if got := h.as(next, h.acme).post(form.action, form.values); next.ID != h.jon.ID && codeOf(t, got) != "" {
				t.Errorf("LCH-R9 %s, and the page of before lets an app in for whoever has the address now", what)
			}
			h.runBy(next, mayLook).works(what + ", let in anew,")
		})
	}
}

func (h *hosted) must(err error) {
	h.t.Helper()
	if err != nil {
		h.t.Fatal(err)
	}
}

// TestTheOwnerCanConfirmTheAddressLater: the address opens without a start of the program, and not a moment before.
func TestTheOwnerCanConfirmTheAddressLater(t *testing.T) { // LCH-R9, LCH-AC9
	t.Parallel()
	h := theService(t, func(d *hostedDeps) { withApps(d); d.cfg.Hosted.Owner = "Kim@People.example" })
	h.hasNoOwner("there is no such account")
	kim, link, err := h.main.SignUp("kim@people.example", theirPassphrase, "2027-01", h.now().Add(time.Hour))
	h.must(err)
	h.hasNoOwner("the account waits")
	_, err = h.main.Verify(link)
	h.must(err)
	h.hasOwner("confirmed, and in other letters than the setting")
	h.runBy(kim, mayLook).works("confirmed,")
}

// TestAnInstallHasNoOwner: neither the addresses nor a word, whatever is set. The service beside it has them.
func TestAnInstallHasNoOwner(t *testing.T) { // LCH-R9, design E2
	t.Parallel()
	h := theService(t, withApps)
	h.hasOwner("on the service")
	install, s := testRouterWith(t, func(d *serverDeps) {
		d.cfg.MCPEnabled, d.cfg.MCPOAuth, d.cfg.Hosted.Owner = true, true, "admin"
	})
	v := newVisitor(t, install)
	person, err := s.GetUserByUsername("admin")
	h.must(err)
	session, err := s.CreateSession(person, time.Hour)
	h.must(err)
	v.hold(auth.CookieName, session)
	for _, path := range ownersAddresses {
		for _, method := range []string{"GET", "POST"} {
			never := v.send(asBrowser(method, "/zz-never/zz"))
			if is := sameAnswer(never, v.send(asBrowser(method, path))); is != "" || never.status != http.StatusNotFound {
				t.Errorf("LCH-R9 E2 on an install %s %s, and an address that never was (%d): %s", method, path, never.status, is)
			}
		}
	}
	for _, path := range []string{"/admin/account", "/admin/tokens", "/admin/tokens/new", "/.well-known/oauth-authorization-server"} {
		must(t, v.get(path), http.StatusOK).saysNone(t, "LCH-R9 E2", "run the service", "Disconnect", forTheOwner+"/", mayAskToDelete)
	}
}

// accountOf is the page of somebody's own account, wherever it stands for them: it is there without an organization too.
func accountOf(t *testing.T, v *visitor) answer {
	t.Helper()
	return must(t, v.lands(v.get("/admin/account")), http.StatusOK)
}

// runners are the agents of the owner's that a page offers to disconnect.
func runners(a answer) int {
	return len(slices.DeleteFunc(buttonsOf(a), func(name string) bool { return name != "Disconnect Runner" }))
}

// TestTheOwnerDisconnectsAnAgentOnTheirAccountPage, where the page of approving says so: with its name, since when it is
// connected and when it was last used, as the apps of the customers are listed. Nobody else sees it, or can end it.
func TestTheOwnerDisconnectsAnAgentOnTheirAccountPage(t *testing.T) { // LCH-R9, LCH-AC9, service.approve
	t.Parallel()
	const ourTime = "Jan 2, 2006 15:04" // as on the page of tokens
	for name, tc := range map[string]struct {
		who func(h *hosted) access.User
		// before is done before anybody lets an agent in.
		before func(h *hosted)
	}{
		"in an organization":     {func(h *hosted) access.User { return h.ben }, func(*hosted) {}},
		"in a suspended one":     {func(h *hosted) access.User { return h.ben }, func(h *hosted) { h.suspends(h.box) }},
		"in no organization yet": {func(h *hosted) access.User { return h.jon }, func(*hosted) {}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := theService(t, func(d *hostedDeps) {
				withApps(d)
				if name == "in no organization yet" {
					d.cfg.Hosted.Owner = "jon@people.example"
				}
			})
			tc.before(h)
			who := tc.who(h)
			owner := h.as(who, h.box)
			if none := accountOf(t, owner); runners(none) != 0 || strings.Contains(none.body, "Agents that run the service") {
				t.Errorf("LCH-R9 before any agent is let in there is a list of them: %.900s", none.reads())
			}

			g := h.runBy(who, mayLook, mayStop)
			connected := h.now().UTC().Format(ourTime)
			list := accountOf(t, owner)
			list.saysAll(t, "LCH-AC9", "Agents that run the service", "Runner", connected, "Never")
			if runners(list) != 1 || !strings.Contains(list.body, "It stops working at once, and has to be approved again to come back.") {
				t.Fatalf("LCH-AC9 the owner let one agent in, and their account page has %d to disconnect, or asks nothing before: %.900s", runners(list), list.reads())
			}
			h.later(30 * time.Minute)
			g.works("half an hour later,")
			list = accountOf(t, owner)
			list.saysAll(t, "LCH-AC9", connected, h.now().UTC().Format(ourTime))
			list.saysNone(t, "LCH-AC9", "Never")
			if leaks := []string{g.Access, g.Refresh}; strings.Contains(list.body, leaks[0]) || strings.Contains(list.body, leaks[1]) {
				t.Error("LCH-R9 the account page has a token or a key of the agent")
			}

			other := h.runBy(who, mayLook)
			list = accountOf(t, owner)
			if runners(list) != 2 {
				t.Fatalf("LCH-AC9 the owner let two agents in, and their account page has %d", runners(list))
			}
			form := list.buttonOf("Disconnect Runner")
			for name, v := range map[string]*visitor{"an owner of an organization": h.as(h.ada, h.acme), "somebody in the organization of the owner": h.as(h.mia, h.box)} {
				if page := accountOf(t, v); runners(page) != 0 || strings.Contains(page.body, "Runner") || strings.Contains(page.body, forTheOwner+"/") {
					t.Errorf("LCH-R9 %s is shown the agents that run the service: %.900s", name, page.reads())
				}
				if got := v.post(form.action, form.values); got.status != http.StatusNotFound {
					t.Errorf("LCH-R9 %s disconnects the owner's agent, and is answered %d", name, got.status)
				}
			}
			out := h.browser()
			if is := sameAnswer(h.neverWas(out, "POST", forTheOwner), out.send(asBrowser("POST", form.action))); is != "" {
				t.Errorf("LCH-R9 nobody at all disconnects the owner's agent, and at an address that never was: %s", is)
			}
			g.works("after others tried to end it,")
			other.works("after others tried to end it,")

			back := said(t, owner, owner.post(form.action, form.values))
			if !strings.HasSuffix(back.path, "/admin/account") {
				t.Errorf("LCH-AC9 after disconnecting the owner is on %q, want their account page", back.path)
			}
			back = owner.lands(back)
			back.saysAll(t, "LCH-AC9 after disconnecting", "Agent disconnected. It has to be approved again to come back.")
			back.saysNone(t, "LCH-AC9 after disconnecting", "App disconnected")
			gone, left := g, other
			if strings.HasPrefix(g.asksAt(forTheOwner, g.Access, "find_organizations", nil), "200 ") {
				gone, left = other, g
			}
			left.works("with the other one disconnected,")
			h.isNobody("disconnected, its access", gone.Access)
			if p := gone.app.renews(gone.Refresh); p.status < 400 || p.Access != "" {
				t.Errorf("LCH-R9 disconnected it renews its access: %d", p.status)
			}
			if n := runners(accountOf(t, owner)); n != 1 {
				t.Errorf("LCH-AC9 one of two agents is disconnected, and the list has %d", n)
			}
		})
	}
}

// TestTheTwoListsOfAppsAreApart: "API tokens" has the apps that the customers let in, the account page of the owner the
// agents that run the service, and neither has one of the other. Who runs it no longer has no such list.
func TestTheTwoListsOfAppsAreApart(t *testing.T) { // LCH-R9, LCH-AC9
	t.Parallel()
	h := theService(t, withApps)
	h.run()
	h.app("Reader").in(h.ben, h.box, "read")
	ben := h.as(h.ben, h.box)
	tokens, account := must(t, ben.get(ben.root+"/admin/tokens"), http.StatusOK), accountOf(t, ben)
	if !slices.Contains(buttonsOf(tokens), "Disconnect Reader") || strings.Contains(tokens.body, "Runner") || strings.Contains(tokens.body, forTheOwner+"/") {
		t.Errorf("LCH-R9 the customers' apps are not listed alone: %.900s", tokens.reads())
	}
	if runners(account) != 1 || strings.Contains(account.body, "Reader") {
		t.Errorf("LCH-R9 the owner's agents are not listed alone: %.900s", account.reads())
	}
	// Those of the customers' apps keep the words of their own page.
	gone := said(t, ben, press(t, ben, tokens, wholeMain, "Disconnect Reader"))
	gone.saysAll(t, "ORG-AC15", "App disconnected.")
	gone.saysNone(t, "ORG-AC15", "Agent disconnected")
	h.startsAgain(func(d *hostedDeps) { withApps(d); d.cfg.Hosted.Owner = h.ada.Username })
	for _, who := range []access.User{h.ben, h.ada} {
		if page := accountOf(t, h.as(who, h.box)); strings.Contains(page.body, "Runner") || strings.Contains(page.body, forTheOwner+"/") {
			t.Errorf("LCH-R9 with somebody else as the owner %s is shown an agent of before: %.900s", who.Username, page.reads())
		}
	}
}

// TestTheOwnersAccessEndsAndIsRenewed: after its hour it is told to renew, which is no secret to an app that is let in;
// a key or a code that comes twice ends all that it gave.
func TestTheOwnersAccessEndsAndIsRenewed(t *testing.T) { // LCH-R9
	t.Parallel()
	h := theService(t, withOwner)
	g := h.run()
	h.later(access.AccessTokenTTL + time.Second)
	if a := h.speaks(forTheOwner, g.Access, initialize); a.status != http.StatusUnauthorized || !strings.Contains(a.header.Get("WWW-Authenticate"), "resource_metadata") {
		t.Errorf("LCH-R9 after its hour it is answered %d, %q; want to renew its access", a.status, a.header.Get("WWW-Authenticate"))
	}
	next := g.app.renews(g.Refresh)
	if next.status != http.StatusOK || next.Scope != mayLook+" "+mayStop {
		t.Fatalf("LCH-R9 it renews its access and is answered %d %.300q", next.status, next.said)
	}
	renewed := &ownersAgent{hosted: h, app: g.app, pair: next}
	renewed.works("renewed,")
	if p := g.app.renews(g.Refresh); p.status != http.StatusBadRequest || p.Error != "invalid_grant" {
		t.Errorf("LCH-R9 a key that was used comes again: %d %q", p.status, p.said)
	}
	h.isNobody("its key came twice, what it gave", next.Access)

	a := h.appAt(forTheOwner, "Runner")
	code := a.letsRun(h.as(h.ben, h.box), mayLook)
	once, twice := a.fetches(code), a.fetches(code)
	if once.status != http.StatusOK || twice.status != http.StatusBadRequest || twice.Error != "invalid_grant" {
		t.Errorf("LCH-R9 a code gives %d, and the second time %d %q", once.status, twice.status, twice.said)
	}
	h.isNobody("its code came twice, what it gave", once.Access)

	late := h.appAt(forTheOwner, "Late")
	code = late.letsRun(h.as(h.ben, h.box), mayLook)
	h.later(time.Hour)
	if p := late.fetches(code); p.status != http.StatusBadRequest || p.Error != "invalid_grant" {
		t.Errorf("LCH-R9 a code is fetched an hour later: %d %q", p.status, p.said)
	}
}

// TestAnAgentHasTheRightsItWasGiven: it is told of no other tool, and one that it uses all the same is refused and does
// nothing. The right to ask for a deletion gives none of the others.
func TestAnAgentHasTheRightsItWasGiven(t *testing.T) { // LCH-R9, LCH-AC9
	t.Parallel()
	h := theService(t, withOwner)
	for _, right := range []string{mayLook, mayStop, mayAskToDelete} {
		g := h.runBy(h.ben, right)
		told := namesOf(g.tools())
		for name, one := range toolsOfTheOwner {
			if slices.Contains(told, name) != (one.right == right) {
				t.Errorf("LCH-R9 an agent that may only %q is told of %q", right, told)
			}
			if one.right == right {
				continue
			}
			was := h.asItStands()
			g.refused("with the right to "+right+" alone", name, one.args(h))
			if now := h.asItStands(); now != was {
				t.Errorf("LCH-R9 an agent that may only %q uses %s, and there is\n%s\nof\n%s", right, name, now, was)
			}
		}
	}
}

// asItStands is what the owner's agent can change of an organization.
func (h *hosted) asItStands() string {
	h.t.Helper()
	return value(h.t, h.main.DB(), "SELECT coalesce(group_concat(id || ' ' || coalesce(suspended_at, '') || ' ' || suspended_why, char(10)), '') FROM organizations") +
		"\n" + value(h.t, h.main.DB(), "SELECT count(*) || ' ' || coalesce(group_concat(organization_id || last_day || why), '') FROM exceptions")
}

// TestWhoGuessesIsHeldUpAlone: many tries from one place are slowed down, and the owner's agent elsewhere goes on.
func TestWhoGuessesIsHeldUpAlone(t *testing.T) { // LCH-R9
	t.Parallel()
	h := theService(t, withOwner)
	g := h.run()
	thief, slowed := h.browser(), 0
	for range 60 {
		req := mcpRequest(initialize, "fwd_zz-guess")
		req.URL.Path, req.RequestURI = forTheOwner+"/mcp", forTheOwner+"/mcp"
		switch a := thief.send(req); a.status {
		case http.StatusTooManyRequests:
			slowed++
		case http.StatusNotFound:
		default:
			t.Fatalf("LCH-R9 a guess is answered %d %.200q", a.status, a.body)
		}
	}
	if slowed < 20 {
		t.Errorf("LCH-R9 of 60 guesses from one place only %d are slowed down", slowed)
	}
	g.works("while another place guesses,")
	if a := registersAt(h.browser(), forTheOwner, "Another"); a.status != http.StatusCreated {
		t.Errorf("LCH-R9 while another place guesses an app that registers is answered %d", a.status)
	}
	full := 0
	for range 40 {
		if a := registersAt(thief, forTheOwner, "Many"); a.status == http.StatusTooManyRequests {
			full++
		}
	}
	if full < 10 {
		t.Errorf("LCH-R9 of 40 apps that register from one place only %d are slowed down", full)
	}
}
