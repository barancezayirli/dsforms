package main

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/mcpserver"
	"github.com/barancezayirli/formward/internal/ratelimit"
	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/go-chi/chi/v5"
)

// What the agent of each person may do (ORG-R9): what whoever made its token may do now, at
// each call, and never more, whatever the scopes of the token say.

// theirTools is §5a for the tools: those that a member's agent may not use.
var theirTools = map[string]bool{"delete_submission": true, "delete_quarantined": true, "empty_quarantine": true, "list_filter_rules": true, "add_block_rule": true,
	"get_form": true, "create_form": true, "change_form": true, "add_action": true, "set_freebie": true, "try_block_rule": true}

// couldDo is in what an agent is told whose person may not do something: who could.
var couldDo = regexp.MustCompile(`(?i)\bowners?\b.*\badmins?\b`)

// tool is one that an agent is told of, with the names of its arguments, those that it can't be called without, and what
// it answers.
type tool struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Input       struct {
		Properties map[string]any `json:"properties"`
		Required   []string       `json:"required"`
	} `json:"inputSchema"`
	Output any `json:"outputSchema"`
}

// toolsOf are the tools that somebody's agent is told of.
func toolsOf(t *testing.T, r http.Handler, token string) (all []tool) {
	t.Helper()
	req := mcpRequest(`{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}`, token)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	said := w.Body.String()
	if _, after, isStream := strings.Cut(said, "data: "); isStream {
		said, _, _ = strings.Cut(after, "\n")
	}
	var list struct {
		Result struct {
			Tools []tool `json:"tools"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(said), &list); err != nil {
		t.Fatalf("%d: %v: %.300q", w.Code, err, said)
	}
	return list.Result.Tools
}

func namesOf(all []tool) (names []string) {
	for _, one := range all {
		names = append(names, one.Name)
	}
	slices.Sort(names)
	return names
}

// args is something of Acme's for each argument that a tool takes.
func (o tool) args() map[string]any {
	have := map[string]any{"form_id": "zz-acme-f", "submission_id": "zz-acme-1", "submission_ids": []string{"zz-acme-h1", "zz-acme-h2"}, "expected_count": 3,
		"query": "zz-acme", "status": "all", "type": "keyword", "value": "zz-new", "note": "zz-new",
		"name": "zz-new", "title": "zz-new", "kind": "webhook", "to": "https://93.184.215.14/zz-new", "link": "https://93.184.215.14/zz-new", "subject": "zz-new", "text": "zz-new"}
	// Those that go together, and no filter that finds nothing or that another one rules out.
	if o.Name == "tag_submissions" {
		have["submission_ids"], have["tag"] = []string{"zz-acme-1", "zz-acme-2"}, "Lead"
	}
	if o.Name == "change_form" {
		delete(have, "name")
	}
	args := map[string]any{}
	for name := range o.Input.Properties {
		if v, ok := have[name]; ok {
			args[name] = v
		}
	}
	return args
}

// acmeKept is all that Acme holds now, to compare with and to go back to.
func (h *hosted) acmeKept() (kept *dbfail.Kept) {
	h.t.Helper()
	h.in(h.acme, func(s *store.Store) { kept = dbfail.Keep(h.t, s.DB()) })
	return kept
}

// TestEachRoleWithEveryTool: a token with every scope, of a person in each role.
func TestEachRoleWithEveryTool(t *testing.T) { // ORG-AC12, ORG-R9
	t.Parallel()
	h := withForms(t)
	token := h.token(h.mia, h.acme)
	h.becomes(h.mia, h.acme, roles.Owner)
	h.hasFreebies(true)
	tools := toolsOf(t, h, token)
	if len(tools) < 22 {
		t.Fatalf("an owner's agent is told of %q, so this tests little", namesOf(tools))
	}
	for name := range theirTools {
		if !slices.Contains(namesOf(tools), name) {
			t.Errorf("ORG-AC12 an owner's agent is not told of %s", name)
		}
	}
	kept := h.acmeKept()
	for _, role := range []roles.Role{roles.Owner, roles.Admin, roles.Member} {
		h.becomes(h.mia, h.acme, role)
		var may []string
		for _, one := range tools {
			action, ok := mcpserver.ActionOf(one.Name)
			if !ok {
				t.Fatalf("ORG-AC12 nobody said who may use the tool %s", one.Name)
			}
			if roles.As(roles.Member).Can(action) == theirTools[one.Name] {
				t.Errorf("ORG-AC12 %s asks for %q, which a member may: %v, and the spec says %v", one.Name, action, theirTools[one.Name], !theirTools[one.Name])
			}
			said := h.asks(token, one.Name, one.args())
			changed := kept.Changed()
			if roles.As(role).Can(action) {
				may = append(may, one.Name)
				if !strings.HasPrefix(said, "200") || strings.Contains(said, `"refused"`) {
					t.Errorf("ORG-AC12 the agent of %s may %s, and %s says %.300s", role, action, one.Name, said)
				}
				if (action != roles.Read && action != roles.Rules && !slices.Contains([]string{"list_tags", "get_form", "try_block_rule"}, one.Name) || one.Name == "add_block_rule") && changed == "" {
					t.Errorf("ORG-AC12 with %s the agent of %s changed nothing: %.300s", one.Name, role, said)
				}
			} else {
				if !strings.HasPrefix(said, "200") || !strings.Contains(said, `"refused"`) || !couldDo.MatchString(said) || strings.Contains(said, "scope") {
					t.Errorf("ORG-AC12 the agent of %s may not %s, and %s says %.300s; want who could", role, action, one.Name, said)
				}
				if changed != "" {
					t.Errorf("ORG-AC12 %s is refused to the agent of %s, and changed\n%s", one.Name, role, changed)
				}
			}
			// Whoever may change a form sees where it writes to, and nobody else does. The
			// address of a chat no agent is told.
			if shows := strings.Contains(said, notifies); shows != ((one.Name == "list_forms" || one.Name == "get_form") && role != roles.Member) || strings.Contains(said, "zz-secret-chat") {
				t.Errorf("ORG-AC12 %s says to the agent of %s: %.500s", one.Name, role, said)
			}
			kept.Back()
		}
		// What is refused is not offered either.
		slices.Sort(may)
		if told := namesOf(toolsOf(t, h, token)); !slices.Equal(told, may) {
			t.Errorf("ORG-AC12 the agent of %s is told of %q, and may use %q", role, told, may)
		}
	}
}

// TestAnAgentMayDoWhatItsPersonMayDoNow: the same token, while its person has one role after
// another. The tools were made at its first call.
func TestAnAgentMayDoWhatItsPersonMayDoNow(t *testing.T) { // ORG-AC12, ORG-R9, E2
	t.Parallel()
	h := withForms(t)
	h.becomes(h.mia, h.acme, roles.Admin)
	token := h.token(h.mia, h.acme)
	theirs := h.token(h.ada, h.acme)
	n := 0
	deletes := func(when, token, id string, may bool) {
		t.Helper()
		n++
		before := h.has(h.acme, "submissions", "About zz-acme")
		said := h.asks(token, "delete_submission", map[string]any{"submission_id": id})
		if gone := before - h.has(h.acme, "submissions", "About zz-acme"); (gone == 1) != may || may == strings.Contains(said, `"refused"`) || !may && !couldDo.MatchString(said) {
			t.Errorf("ORG-R9 %s its agent may delete: %v; %d went, and it is told %.300s", when, may, gone, said)
		}
		if said := h.asks(token, "list_forms", nil); !strings.Contains(said, "zz-acme-f") {
			t.Errorf("ORG-R9 %s its agent may read, and is told %.300s", when, said)
		}
	}
	deletes("of an admin,", token, "zz-acme-1", true)
	h.becomes(h.mia, h.acme, roles.Member)
	deletes("made a member,", token, "zz-acme-2", false)
	deletes("of the owner beside her,", theirs, "zz-acme-3", true)
	h.becomes(h.mia, h.acme, roles.Admin)
	deletes("made an admin again,", token, "zz-acme-2", true)
}

// TestTwoWhoAskTogetherAreEachThemselves: the pages and the tools of an organization are one
// for everybody in it, so what one may do must never be another's.
func TestTwoWhoAskTogetherAreEachThemselves(t *testing.T) { // ORG-AC12
	t.Parallel()
	h := withForms(t)
	owner, member := h.as(h.ada, h.acme), h.as(h.mia, h.acme)
	owners, members := h.token(h.ada, h.acme), h.token(h.mia, h.acme)
	h.asks(owners, "list_forms", nil) // the tools are made
	const each = 12
	errs := make(chan string, 4*each)
	page := func(who string, v *visitor, want int) {
		for range each {
			if a := v.get(v.root + "/admin/rules"); a.status != want {
				errs <- who + " gets " + http.StatusText(a.status)
				continue
			}
			errs <- ""
		}
	}
	agent := func(who, token string, may bool) {
		for range each {
			if said := h.asks(token, "list_filter_rules", nil); strings.Contains(said, `"refused"`) == may {
				errs <- "the agent of " + who + " is told " + said
				continue
			}
			errs <- ""
		}
	}
	go page("an owner", owner, http.StatusOK)
	go page("a member", member, http.StatusForbidden)
	go agent("an owner", owners, true)
	go agent("a member", members, false)
	for range 4 * each {
		if err := <-errs; err != "" {
			t.Errorf("ORG-AC12 while the other asks too, %.300s", err)
		}
	}
}

// TestTheAgentOfWhoeverIsRemovedLearnsNothing: every tool, with a token that worked a moment
// ago, answers as it does to one that never was.
func TestTheAgentOfWhoeverIsRemovedLearnsNothing(t *testing.T) { // ORG-AC9, ORG-AC14, E2
	t.Parallel()
	h := withForms(t, withApps)
	h.becomes(h.mia, h.acme, roles.Admin)
	token, other := h.token(h.mia, h.acme), h.token(h.mia, h.box)
	_, letIn := h.connected(h.mia, h.acme)
	tools := toolsOf(t, h, token)
	for what, by := range map[string]string{"agent": token, "app": letIn.Access} {
		if said := h.asks(by, "list_forms", nil); !strings.Contains(said, "zz-acme-f") {
			t.Fatalf("while she is an admin her %s is told %.300s", what, said)
		}
	}
	h.settled()
	if err := h.main.RemoveMember(h.acme, h.mia.ID, h.ada.ID); err != nil {
		t.Fatal(err)
	}
	kept, people := h.acmeKept(), dbfail.Keep(t, h.main.DB())
	for _, one := range tools {
		madeUp := h.asks("dsf_zz-made-up", one.Name, one.args())
		for what, by := range map[string]string{"agent": token, "app": letIn.Access} {
			if said := h.asks(by, one.Name, one.args()); said != madeUp || !strings.HasPrefix(said, "401") {
				t.Errorf("ORG-AC14 removed, her %s asks for %s and is told %.300s, and one with a made-up token %.300s", what, one.Name, said, madeUp)
			}
		}
	}
	h.settled()
	if changed := kept.Changed() + people.Changed(); changed != "" {
		t.Errorf("ORG-AC14 the agent or the app of somebody who was removed changed\n%s", changed)
	}
	if said := h.asks(other, "list_forms", nil); !strings.Contains(said, "zz-box-f") {
		t.Errorf("ORG-AC14 in her other organization her agent is told %.300s", said)
	}
}

// TestWhoeverIsRemovedWhileTheyAskIsNobody: the token is good when it is looked up, and its
// person is out when their role is.
func TestWhoeverIsRemovedWhileTheyAskIsNobody(t *testing.T) { // ORG-AC14, E2
	t.Parallel()
	h := theService(t, withAgents)
	token := h.token(h.mia, h.acme)
	people, asked := h.main.For(h.acme), 0
	verify := verifyMCPToken(people, ratelimit.NewLoginGuard(5, time.Minute, time.Now), func(userID string) (roles.Who, error) {
		if asked++; asked == 1 {
			if err := h.main.RemoveMember(h.acme, userID, h.ada.ID); err != nil {
				t.Fatal(err)
			}
		}
		return inOrganization{h.main, h.acme}.Who(userID)
	})
	r := chi.NewRouter()
	r.Use(bearerOnly("", verify)...)
	reached := false
	r.Handle("/mcp", http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached = true }))
	ask := func(token string) string {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, mcpRequest(initialize, token))
		return fmt.Sprint(w.Code, w.Header(), w.Body)
	}
	hers, madeUp := ask(token), ask("dsf_zz-made-up")
	if asked != 1 {
		t.Fatalf("the role was asked for %d times, so she was not removed in between", asked)
	}
	if hers != madeUp || !strings.HasPrefix(hers, "401") || reached {
		t.Errorf("E2 removed while her agent asks, it is told\n%s\nand one with a made-up token\n%s", hers, madeUp)
	}
}

// TestWhoCanHelpIsReadOrIsAnError: an answer that names nobody, or half of them, is none.
func TestWhoCanHelpIsReadOrIsAnError(t *testing.T) { // E15
	t.Parallel()
	h := theService(t, nil)
	h.settled()
	of := inOrganization{h.main, h.acme}
	var name string
	var can []string
	var err error
	do := func() { name, can, err = of.Organization() }
	n := dbfail.Watch(t, h.main.DB()).Each(t, do, func(when string) {
		if err == nil || name != "" || len(can) > 0 {
			t.Errorf("E15 %s it says %q and %q, and the error is %v", when, name, can, err)
		}
	})
	if n < 2 || err != nil || name != "Acme zz-acme" || !slices.Equal(can, []string{h.ada.Username}) {
		t.Errorf("with every query answered, %d of them, it says %q, %q and %v", n, name, can, err)
	}
}

// TestARoleThatCanNotBeRead: whichever query of the main database fails, nobody does what
// their role does not allow, and nobody is refused in silence.
func TestARoleThatCanNotBeRead(t *testing.T) { // ORG-AC12, E15
	t.Parallel()
	// The door says the one, and who checks the sign-in behind it the other.
	broke := func(a answer) bool {
		return a.status >= 500 && (strings.Contains(a.words, "Something went wrong") || strings.Contains(a.body, "can't be checked right now"))
	}
	for _, role := range []roles.Role{roles.Owner, roles.Member} {
		t.Run(string(role), func(t *testing.T) {
			t.Parallel()
			h := withForms(t)
			h.becomes(h.mia, h.acme, role)
			mia, token := h.as(h.mia, h.acme), h.token(h.mia, h.acme)
			must(t, mia.get(mia.root+"/admin"), http.StatusOK)
			h.asks(token, "list_forms", nil)
			h.settled()
			kept := h.acmeKept()
			q := dbfail.Watch(t, h.main.DB())
			ways := map[string]func() (done, trouble bool, said string){
				"a page that is sent to": func() (bool, bool, string) {
					a := mia.post(mia.root+"/admin/submissions/zz-acme-1/delete", nil)
					return a.status < 400, broke(a), a.body
				},
				"a page that is opened": func() (bool, bool, string) {
					a := mia.get(mia.root + "/admin/forms/zz-acme-f/edit")
					return a.status < 400, broke(a), a.body
				},
				"an agent": func() (bool, bool, string) {
					said := h.asks(token, "delete_submission", map[string]any{"submission_id": "zz-acme-1"})
					return strings.HasPrefix(said, "200") && !strings.Contains(said, `"refused"`), strings.HasPrefix(said, "5"), said
				},
			}
			for _, way := range slices.Sorted(maps.Keys(ways)) {
				var done, trouble bool
				var said string
				do := func() { done, trouble, said = ways[way](); h.settled() }
				check := func(when string) {
					changed := kept.Changed()
					kept.Back()
					switch {
					case strings.Contains(said, dbfail.Word):
						t.Errorf("E15 %s, %s of %s is told why: %.200q", way, when, role, said)
					case role == roles.Member && (changed != "" || strings.Contains(said, "zz-secret")):
						t.Errorf("E15 %s, %s of a member does what they may not: %.300q\n%s", when, way, said, changed)
					case role == roles.Owner && !trouble && !done:
						t.Errorf("E15 %s, %s of an owner is refused, and not told that something went wrong: %.300q", when, way, said)
					case role == roles.Owner && trouble && changed != "":
						t.Errorf("E15 %s, %s of an owner says that something went wrong, and did it\n%s", when, way, changed)
					}
				}
				if n := q.Each(t, do, check); n < 2 {
					t.Errorf("%s takes %d queries of the main database, so the role is not among them", way, n)
				}
				kept.Back() // the last time nothing was refused
				q.During(func(int) bool { return true }, do)
				check("with nothing of it")
				if !trouble {
					t.Errorf("E15 with nothing of the main database, %s of %s is told %.300q, want that something went wrong", way, role, said)
				}
			}
		})
	}
}
