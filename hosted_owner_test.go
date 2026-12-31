package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/ownermcp"
	"github.com/barancezayirli/formward/internal/store"
)

// The driver of the tests of the owner's agent (T66 of phase 6): a second address for agents, for whoever runs the
// hosted service, with an approval, tokens and tools of its own. An app of the owner is one like those of the customers
// (hosted_apps_test.go), at other addresses. What is expected comes from planning/specs/ready-to-launch.md (LCH-R9 to
// LCH-R13, LCH-AC9, LCH-AC13), the design's E2, E12 and E13, and the drawing service.approve.

const (
	// Ben, who owns Boxworks, runs the service.
	whoRunsIt = "ben@people.example"
	// forTheOwner stands before each address that the owner's agent uses.
	forTheOwner = "/service"
	// Where the owner's agent is told how to ask to be let in (RFC 9728, RFC 8414).
	ownersResource, ownersServer = "/.well-known/oauth-protected-resource/service/mcp", "/.well-known/oauth-authorization-server/service"

	// The three rights. With the third an agent asks, and a person deletes (hosted_owner_delete_test.go).
	mayLook, mayStop, mayAskToDelete = "look", "stop", "ask_to_delete"
)

func withOwner(d *hostedDeps) { d.cfg.Hosted.Owner = whoRunsIt }

// ownersAddresses are all there are for the owner's agent, but for its tools.
var ownersAddresses = []string{forTheOwner + "/mcp", forTheOwner + approving, forTheOwner + "/oauth/token", forTheOwner + "/oauth/register", ownersResource, ownersServer, forTheOwner + "/apps/zz-app/disconnect", forTheOwner + "/deletions/zz-deletion"}

// ownersAgent is an app that the owner has let run the service, and what it was given.
type ownersAgent struct {
	*hosted
	app *app
	pair
}

// approvesWith is the name of the field for the password on the page where the owner lets an agent in.
const approvesWith = "password"

// letsRun has somebody let an app run the service, with these rights and their password, and gives the code it gets.
func (a *app) letsRun(v *visitor, rights ...string) (code string) {
	a.h.t.Helper()
	page := v.askedBy(a)
	got := v.answers(page, "Allow", func(f url.Values) { f["scopes"] = rights; f.Set(approvesWith, theirPassphrase) })
	if code = codeOf(v.t, got); code == "" {
		v.t.Fatalf("LCH-R9 an app is let run the service, and the browser is sent to %q (%d): %.500s", got.to, got.status, got.reads())
	}
	return code
}

// runBy is an agent of somebody who runs the service.
func (h *hosted) runBy(who access.User, rights ...string) *ownersAgent {
	h.t.Helper()
	g := &ownersAgent{hosted: h, app: h.appAt(forTheOwner, "Runner")}
	g.pair = g.app.fetches(g.app.letsRun(h.as(who, h.box), rights...))
	if g.status != http.StatusOK || g.Access == "" || g.Refresh == "" {
		h.t.Fatalf("LCH-R9 an app that was let run the service is answered %d %.300q", g.status, g.said)
	}
	return g
}

// run is an agent of Ben's that may look, stop and start.
func (h *hosted) run() *ownersAgent { h.t.Helper(); return h.runBy(h.ben, mayLook, mayStop) }

// uses has the owner's agent use a tool, and gives its answer into a value that has a place for all that is in it.
func (g *ownersAgent) uses(tool string, args map[string]any, into any) {
	g.t.Helper()
	said := g.asksAt(forTheOwner, g.Access, tool, args)
	body, ok := strings.CutPrefix(said, "200 ")
	if !ok || strings.HasPrefix(body, `{"refused":`) {
		g.t.Fatalf("LCH-R10 %s with %.200v is answered %.500s", tool, args, said)
	}
	if into == nil {
		return
	}
	read := json.NewDecoder(strings.NewReader(body))
	read.DisallowUnknownFields()
	if err := read.Decode(into); err != nil {
		g.t.Fatalf("LCH-R10 %s answers %.500s: %v", tool, body, err)
	}
}

// refused has it use a tool in a way that has to be refused, and gives what it is told.
func (g *ownersAgent) refused(what, tool string, args map[string]any) (told string) {
	g.t.Helper()
	said := g.asksAt(forTheOwner, g.Access, tool, args)
	told, ok := strings.CutPrefix(said, `200 {"refused":`)
	if !ok {
		g.t.Errorf("LCH-R11 %s: %s is not refused: %.500s", what, tool, said)
	}
	return told
}

// speaks sends an agent's words as they are to one of the two addresses, from a computer of its own, and gives every
// byte of the answer.
func (h *hosted) speaks(at, token, body string) answer {
	h.t.Helper()
	req := mcpRequest(body, token)
	req.URL.Path, req.RequestURI = at+"/mcp", at+"/mcp"
	return h.browser().send(req)
}

// toolCall is what an agent sends to use a tool.
func toolCall(t *testing.T, tool string, args map[string]any) string {
	t.Helper()
	if args == nil {
		args = map[string]any{}
	}
	body, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": tool, "arguments": args}})
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}

// tools are those that an agent is told of.
func (g *ownersAgent) tools() (all []tool) {
	g.t.Helper()
	said := g.speaks(forTheOwner, g.Access, `{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}`)
	body := said.body
	if _, after, isStream := strings.Cut(body, "data: "); isStream {
		body, _, _ = strings.Cut(after, "\n")
	}
	var list struct {
		Result struct {
			Tools []tool `json:"tools"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(body), &list); err != nil || said.status != http.StatusOK {
		g.t.Fatalf("LCH-R10 asked for its tools it is answered %d %.500q (%v)", said.status, said.body, err)
	}
	return list.Result.Tools
}

// neverWas is the answer of an address of the service that there never was, to the same person and the same words.
func (h *hosted) neverWas(v *visitor, method, path string) answer {
	h.t.Helper()
	begins, _, _ := strings.Cut(strings.TrimPrefix(path, "/"), "/")
	never := v.send(asBrowser(method, "/"+begins+"/zz-never"))
	if never.status != http.StatusNotFound {
		h.t.Fatalf("LCH-R9 %s of an address that never was is answered %d", method, never.status)
	}
	return never
}

// hasNoOwner fails unless each address of the owner's is one that never was, whatever is asked of it and by whom.
func (h *hosted) hasNoOwner(what string, all ...*visitor) {
	h.t.Helper()
	for i, v := range append(all, h.browser()) {
		for _, path := range ownersAddresses {
			for _, method := range []string{"GET", "HEAD", "POST", "OPTIONS", "PUT", "DELETE"} {
				if is := sameAnswer(h.neverWas(v, method, path), v.send(asBrowser(method, path))); is != "" {
					h.t.Errorf("LCH-R9 %s, asked by visitor %d: %s %s and an address that never was: %s", what, i, method, path, is)
				}
			}
		}
	}
}

// hasOwner fails unless a program without a token is told where to sign in, which it is only while somebody runs it.
func (h *hosted) hasOwner(what string) {
	h.t.Helper()
	a := h.speaks(forTheOwner, "", initialize)
	if a.status != http.StatusUnauthorized || !strings.Contains(a.header.Get("WWW-Authenticate"), `resource_metadata="`+site+ownersResource+`"`) {
		h.t.Fatalf("LCH-R9 %s, an agent that begins is answered %d, %q; want where to sign in", what, a.status, a.header.Get("WWW-Authenticate"))
	}
}

// isNobody fails unless a token is nothing at the owner's address: as one of an address that never was, with no hint.
func (h *hosted) isNobody(what, token string) {
	h.t.Helper()
	for _, body := range []string{initialize, toolCall(h.t, "find_organizations", nil), `{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}`, "{"} {
		never := h.speaks(forTheOwner+"/zz-never", token, body)
		if is := sameAnswer(never, h.speaks(forTheOwner, token, body)); is != "" || never.status != http.StatusNotFound {
			h.t.Errorf("LCH-R9 %s at the owner's address and at one that never was (%d): %s", what, never.status, is)
		}
	}
}

// works fails unless the agent sees the organizations.
func (g *ownersAgent) works(what string) {
	g.t.Helper()
	if said := g.asksAt(forTheOwner, g.Access, "find_organizations", nil); !strings.HasPrefix(said, "200 ") || !strings.Contains(said, g.acme) {
		g.t.Errorf("LCH-R9 %s the owner's agent is answered %.300s", what, said)
	}
}

// ---- what the tools answer ----

type (
	foundOrganization struct {
		ID        string          `json:"id"`
		Name      ownermcp.Quoted `json:"name"`
		Made      string          `json:"made"`
		Plan      string          `json:"plan"`
		People    int             `json:"people"`
		Suspended bool            `json:"suspended"`
		// How it has its plan: free, paid or given; and each limit that it is over.
		PlanIs         string        `json:"plan_is"`
		PaysExtras     bool          `json:"pays_extras"`
		PaymentMissing bool          `json:"payment_missing"`
		Over           []isOverLimit `json:"over"`
	}
	isOverLimit struct {
		Limit string `json:"limit"`
		Used  int    `json:"used"`
		Of    int    `json:"of"`
	}
	foundOrganizations struct {
		All   []foundOrganization `json:"organizations"`
		Total int                 `json:"total"`
		Next  string              `json:"next"`
	}
	foundAccount struct {
		ID            string          `json:"id"`
		Email         ownermcp.Quoted `json:"email"`
		Since         string          `json:"since"`
		Confirmed     bool            `json:"confirmed"`
		Organizations []string        `json:"organizations"`
	}
	foundAccounts struct {
		All   []foundAccount `json:"accounts"`
		Total int            `json:"total"`
		Next  string         `json:"next"`
	}
	inNumbers struct {
		SignUps        int `json:"sign_ups"`
		InUse          int `json:"organizations_in_use"`
		Messages       int `json:"messages"`
		Held           int `json:"held"`
		FailedSteps    int `json:"failed_steps"`
		FailedPayments int `json:"failed_payments"`
	}
	howItIs struct {
		Day   string    `json:"day"`
		Month string    `json:"month"`
		Today inNumbers `json:"today"`
		Week  inNumbers `json:"last_7_days"`
		All   inNumbers `json:"this_month"`
	}
	mayMisuse struct {
		Days     int `json:"days"`
		MostHeld []struct {
			ID       string `json:"id"`
			Messages int    `json:"messages"`
			Held     int    `json:"held"`
		} `json:"most_held"`
		Refused []struct {
			ID        string `json:"id"`
			Addresses int    `json:"addresses"`
		} `json:"refused_addresses"`
		ManyForms []struct {
			ID    string `json:"id"`
			Forms int    `json:"forms_in_an_hour"`
		} `json:"many_forms"`
	}
	mayHave struct {
		Forms    *int  `json:"forms"`
		Users    *int  `json:"users"`
		Messages *int  `json:"messages"`
		HeldDays *int  `json:"held_days"`
		Emails   *int  `json:"emails"`
		Agents   *bool `json:"agents"`
		Twenty   *bool `json:"twenty"`
		Freebie  *bool `json:"freebie"`
		OwnName  *bool `json:"own_name"`
	}
	// otherLimits are those that one has in place of its plan's, and nothing else.
	otherLimits struct {
		mayHave
		LastDay string `json:"last_day"`
	}
	oneOrganization struct {
		foundOrganization
		Owners []struct {
			ID    string          `json:"id"`
			Email ownermcp.Quoted `json:"email"`
		} `json:"owners"`
		Forms     int `json:"forms"`
		Waitlists int `json:"waitlists"`
		ThisMonth struct {
			Messages int `json:"messages"`
			Held     int `json:"held"`
			Emails   int `json:"emails"`
		} `json:"this_month"`
		Limits              mayHave      `json:"limits"`
		OtherLimits         *otherLimits `json:"other_limits"`
		SuspendedSince      string       `json:"suspended_since"`
		SuspendedWhy        string       `json:"suspended_why"`
		PaymentMissingSince string       `json:"payment_missing_since"`
	}
	deedDone struct {
		ID        string `json:"id"`
		Changed   bool   `json:"changed"`
		Suspended bool   `json:"suspended"`
	}
)

// finds are the ids of what is found, and how many there are in all.
func (g *ownersAgent) finds(find string) (ids []string, f foundOrganizations) {
	g.t.Helper()
	g.uses("find_organizations", map[string]any{"find": find}, &f)
	for _, one := range f.All {
		ids = append(ids, one.ID)
	}
	return ids, f
}

func (g *ownersAgent) looksAt(id string) (o oneOrganization) {
	g.t.Helper()
	g.uses("get_organization", map[string]any{"id": id}, &o)
	return o
}

// ---- the log ----

// lines are those of the log from one on, each with all that stands in it but when.
func (h *hosted) lines(from int) (all []string) {
	h.t.Helper()
	rows, err := h.main.DB().Query("SELECT person || '|' || agent || '|' || did || '|' || about || '|' || ended FROM service_log ORDER BY rowid LIMIT -1 OFFSET ?", from)
	if err != nil {
		h.t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var one string
		if err := rows.Scan(&one); err != nil {
			h.t.Fatal(err)
		}
		all = append(all, one)
	}
	if err := rows.Err(); err != nil {
		h.t.Fatal(err)
	}
	return all
}

// ---- what there is by hand ----

// exec writes into the main database what no page or command would take.
func (h *hosted) exec(query string, args ...any) {
	h.t.Helper()
	if _, err := h.main.DB().Exec(query, args...); err != nil {
		h.t.Fatal(err)
	}
}

// isCalled gives an organization a name that ReadName would refuse, as an older version or a slip could have kept it.
func (h *hosted) isCalled(id, name string) {
	h.t.Helper()
	h.exec("UPDATE organizations SET name = ? WHERE id = ?", name, id)
}

// isAsWritten compares two values as JSON.
func isAsWritten(t *testing.T, item string, got, want any) {
	t.Helper()
	is, err := json.Marshal(got)
	should, err2 := json.Marshal(want)
	if err != nil || err2 != nil {
		t.Fatal(err, err2)
	}
	if !bytes.Equal(is, should) {
		t.Errorf("%s: %s, want %s", item, is, should)
	}
}

// formsThatWriteTo makes a form for each of these addresses.
func (h *hosted) formsThatWriteTo(id string, emails ...string) (forms []string) {
	h.t.Helper()
	for i, email := range emails {
		form := fmt.Sprintf("%s-to-%d", h.markOf(id), i)
		h.addsForm(id, store.Form{ID: form, Name: "Form", EmailTo: email})
		forms = append(forms, form)
	}
	return slices.Clip(forms)
}
