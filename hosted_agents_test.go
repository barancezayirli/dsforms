package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/mcpserver"
	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// An agent has one address for the whole service, and its token says which organization it
// is in (design §3 "The way in").

func withAgents(d *hostedDeps) { d.cfg.MCPEnabled = true }

// token is one of somebody's in an organization, for everything there.
func (h *hosted) token(who access.User, id string) string {
	h.t.Helper()
	return h.tokenNamed(who, id, "Assistant")
}

func (h *hosted) tokenNamed(who access.User, id, name string) string {
	h.t.Helper()
	var scopes []string
	for _, s := range mcpserver.AllScopes {
		scopes = append(scopes, string(s))
	}
	raw, _, err := h.main.For(id).CreateAPIToken(who.ID, name, scopes, nil, 0)
	if err != nil {
		h.t.Fatal(err)
	}
	return raw
}

// asks has an agent use a tool, and gives all it is told, refused or not.
//
// Each question comes from a computer of its own, so that none is asked too often.
func (h *hosted) asks(token, tool string, args map[string]any) string {
	h.t.Helper()
	n := h.asked.Add(1)
	ip := fmt.Sprintf("198.51.%d.%d", n/200, n%200+1)
	status, answer, err := support.Ask(through(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Header.Set("X-Forwarded-For", ip)
		h.ServeHTTP(w, r)
	})), site, token, tool, args)
	said, err2 := json.Marshal(answer)
	if err = errors.Join(err, err2); err != nil {
		h.t.Fatal(err)
	}
	return fmt.Sprint(status, " ", string(said))
}

// calls makes a request to the address of the agents, from the computer at ip.
func (h *hosted) calls(ip, token string) *httptest.ResponseRecorder {
	req := mcpRequest(initialize, token)
	req.Header.Set("X-Forwarded-For", ip)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w
}

func TestAnAgentIsInTheOrganizationOfItsToken(t *testing.T) { // ORG-AC9, ORG-AC10
	t.Parallel()
	h := theService(t, withAgents)
	for id, mark := range map[string]string{h.acme: "zz-acme", h.box: "zz-box"} {
		token := h.token(h.mia, id) // one person, who is in both
		if n := h.opens(func() {
			said := h.asks(token, "list_forms", nil)
			if !strings.Contains(said, mark+"-f") || strings.Count(said, "zz-") != strings.Count(said, mark) {
				t.Errorf("ORG-AC9 with a token of %s it is told %s", mark, said)
			}
		}); n > 1 {
			t.Errorf("ORG-AC9 for one agent %d databases were opened", n)
		}
	}
}

// TestWhatIsAnothersIsNotThereForAnAgent: every tool there is, with every id it takes, by a
// token and by an app, of somebody who is in one organization and of somebody who owns both.
func TestWhatIsAnothersIsNotThereForAnAgent(t *testing.T) { // ORG-AC9, ORG-AC15, E1
	t.Parallel()
	ownsBoth := func(h *hosted) {
		h.becomes(h.mia, h.acme, roles.Owner)
		h.becomes(h.mia, h.box, roles.Owner)
	}
	for who, agent := range map[string]func(h *hosted) (token string){
		"a token":                     func(h *hosted) string { return h.token(h.ada, h.acme) },
		"a token of an owner of both": func(h *hosted) string { ownsBoth(h); return h.token(h.mia, h.acme) },
		"an app that an owner of both let in": func(h *hosted) string {
			ownsBoth(h)
			_, p := h.connected(h.mia, h.acme)
			return p.Access
		},
	} {
		t.Run(who, func(t *testing.T) {
			t.Parallel()
			h := theService(t, withApps)
			walksTheTools(t, h, agent(h))
		})
	}
}

// walksTheTools asks for what is of Boxworks with an agent of Acme, and for what never was.
func walksTheTools(t *testing.T, h *hosted, token string) {
	t.Helper()
	before, people := h.holds(h.box), h.people()

	tools, asked := toolsOf(t, h, token), 0
	for _, tool := range tools {
		// Each kind of id it may take, and none.
		for _, kind := range []string{"", "f", "1", "h1", "w", "w-1"} {
			with := func(mark string) string {
				args := map[string]any{}
				for _, name := range slices.Sorted(maps.Keys(tool.Input.Properties)) {
					id := mark + "-" + kind
					switch {
					case name == "form_id" && kind == "f", strings.HasSuffix(name, "_id") && name != "form_id" && kind != "f", name == "id" && kind != "":
						args[name] = id
					case strings.HasSuffix(name, "_ids"):
						args[name] = []string{id}
					case name == "expected_count":
						args[name] = 3
					case name == "query":
						args[name] = mark
					case name == "type":
						args[name] = "keyword"
					case name == "value":
						args[name] = "zz-word-" + mark + kind
					}
				}
				if len(args) == 0 && kind != "" || kind != "" && !strings.Contains(fmt.Sprint(args), mark+"-") {
					return ""
				}
				said := h.asks(token, tool.Name, args)
				if strings.HasPrefix(said, "429") {
					t.Fatalf("%s is not answered, for it is asked too often: %s", tool.Name, said)
				}
				return strings.ReplaceAll(said, mark, "ID")
			}
			theirs, nobodys := with("zz-box"), with("zz-never")
			if theirs == "" {
				continue
			}
			asked++
			if theirs != nobodys && kind != "" {
				t.Errorf("ORG-AC9 %s with the %q of another says %.300s, and of what never was %.300s", tool.Name, kind, theirs, nobodys)
			}
			for _, words := range []string{"Jane ID", "Joe ID", "Quotes ID", h.ben.Username, h.jon.Username} {
				if strings.Contains(theirs, words) {
					t.Errorf("ORG-AC9 %s shows %q of another: %.300s", tool.Name, words, theirs)
				}
			}
		}
	}
	if asked < 15 {
		t.Errorf("%d tools were asked %d times, so this tests little", len(tools), asked)
	}
	if after := h.holds(h.box); after != before {
		t.Errorf("ORG-AC9 it was changed from %s to %s", before, after)
	}
	if after := h.people(); after != people {
		t.Errorf("ORG-AC9 the accounts of the service changed from %s to %s", people, after)
	}
}

// TestATokenThatIsNoneOfTheirs: the answers of an install, and nothing opened for a guess.
func TestATokenThatIsNoneOfTheirs(t *testing.T) { // ORG-AC9, ORG-AC14, E2
	t.Parallel()
	h := theService(t, withAgents)
	install, s := testRouterWith(t, func(d *serverDeps) { d.cfg.MCPEnabled = true })
	raw, made, err := s.CreateAPIToken(theAdmin(t, s).ID, "Gone", []string{"read"}, nil, 0)
	if err == nil {
		_, err = s.DeleteAPIToken(theAdmin(t, s).ID, made.ID)
	}
	if err != nil {
		t.Fatal(err)
	}
	theirs := h.token(h.mia, h.box)
	must := func(want int, what string) {
		t.Helper()
		if w := h.calls("203.0.113.9", theirs); w.Code != want {
			t.Errorf("ORG-AC14 %s an agent gets %d, want %d", what, w.Code, want)
		}
	}
	must(http.StatusOK, "while its person is a member")
	if err := h.main.RemoveMember(h.box, h.mia.ID, h.ben.ID); err != nil {
		t.Fatal(err)
	}
	must(http.StatusUnauthorized, "after its person was removed")
	if n := h.opens(func() {
		for what, token := range map[string]string{"none": "", "a guess": "zz-guess", "a deleted one": raw, "the id of an organization": h.box, "one of somebody who was removed": theirs} {
			req, req2 := mcpRequest(initialize, token), mcpRequest(initialize, token)
			if is := sameAnswer(newVisitor(t, h).send(req), newVisitor(t, install).send(req2)); is != "" {
				t.Errorf("ORG-AC9 with %s: on the service and on an install: %s", what, is)
			}
		}
	}); n != 0 {
		t.Errorf("ORG-AC9 for tokens that are none %d databases were opened", n)
	}
}

// TestAgentsOfOthersDoNotShutOneOut: many come from the computers of one company, so what
// one of them does wrong is nothing against another (E16).
func TestAgentsOfOthersDoNotShutOneOut(t *testing.T) { // E16
	t.Parallel()
	h := theService(t, withAgents)
	const shared = "198.51.100.99"
	good, other := h.token(h.ben, h.box), h.token(h.ada, h.acme)
	for n := range 15 {
		if w := h.calls(shared, fmt.Sprint("zz-guess-", n)); w.Code != http.StatusUnauthorized && w.Code != http.StatusTooManyRequests {
			t.Errorf("a guess gets %d", w.Code)
		}
	}
	if w := h.calls(shared, good); w.Code != http.StatusOK {
		t.Errorf("E16 after 15 wrong tokens from that computer a good one gets %d", w.Code)
	}
	limited := false
	for range 200 {
		limited = limited || h.calls(shared, other).Code == http.StatusTooManyRequests
	}
	if !limited {
		t.Error("E16 200 requests at once are not too many")
	}
	if w := h.calls(shared, good); w.Code != http.StatusOK {
		t.Errorf("E16 the agent of one asks too often, and that of another gets %d", w.Code)
	}
}

func TestAnAgentIsToldOfTroubleAndNotThatItsTokenIsWrong(t *testing.T) { // ORG-AC19, E3, E15
	t.Parallel()
	h := theService(t, withAgents)
	broken, well := h.token(h.ben, h.box), h.token(h.ada, h.acme)
	if err := os.WriteFile(h.file(h.box), []byte(strings.Repeat("no database ", 500)), 0o600); err != nil {
		t.Fatal(err)
	}
	if w := h.calls("203.0.113.9", broken); w.Code < 500 || strings.Contains(w.Body.String(), h.box) || strings.Contains(w.Body.String(), "database") {
		t.Errorf("E3 its organization can't be opened, and an agent gets %d %.200q", w.Code, w.Body)
	}
	if w := h.calls("203.0.113.9", well); w.Code != http.StatusOK {
		t.Errorf("E3 an agent of another organization gets %d", w.Code)
	}
	q := dbfail.Watch(t, h.main.DB())
	var w *httptest.ResponseRecorder
	q.Each(t, func() { w = h.calls("203.0.113.9", well) }, func(refused string) {
		if w.Code != http.StatusOK && w.Code < 500 || strings.Contains(w.Body.String(), dbfail.Word) {
			t.Errorf("E15 %s, an agent with a good token gets %d %.200q", refused, w.Code, w.Body)
		}
	})
	q.During(func(int) bool { return true }, func() { w = h.calls("203.0.113.9", well) })
	if w.Code < 500 {
		t.Errorf("E15 with nothing of the main database an agent gets %d", w.Code)
	}
}

func TestWithoutAgentsTheirAddressIsNotThere(t *testing.T) { // ORG-AC29
	t.Parallel()
	h := theService(t, nil)
	if w := h.calls("203.0.113.9", h.token(h.ben, h.box)); w.Code != http.StatusNotFound {
		t.Errorf("ORG-AC29 agents are switched off, and their address answers %d", w.Code)
	}
}
