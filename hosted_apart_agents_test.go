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
)

// The proof that two organizations never meet, for the agents: every tool that the program
// lists, asked as the routes are in hosted_apart_test.go.

// callsOfTools says how each tool is called.
var callsOfTools = map[string][]call{
	"list_forms":        {{args: `{}`, no: noID}},
	"get_stats":         {{args: `{"days": 7}`, no: noID}},
	"list_filter_rules": {{args: `{}`, no: noID}},
	"list_submissions": {{args: `{"form_id": "<form>", "status": "all", "limit": 100}`},
		{args: `{"status": "all", "offset": 0}`, no: "it lists what every form has"},
		{args: `{"form_id": "<form>", "status": "all", "untagged": true}`},
		{args: `{"status": "all", "tag": "zz-nobody", "limit": 1}`, no: "a tag is no id, and says nothing of whose it is"},
		{args: `{"status": "all", "after": ""}`, no: "it is where a page ended, and no id: TestWhereAPageEndsIsNoSecretAndNoKey"}},
	"list_tags":          {{args: `{"form_id": "<form>"}`}},
	"tag_submissions":    {{args: `{"submission_ids": ["<message>"], "tag": "Lead", "remove": false}`}, {args: `{"submission_ids": ["<held>"], "tag": "Lead"}`, still: "one that is held takes no tag"}},
	"get_submission":     {{args: `{"submission_id": "<message>"}`}, {args: `{"submission_id": "<held>"}`}},
	"search_submissions": {{args: `{"query": "About <word>", "limit": 100}`}},
	"list_quarantine": {{args: `{"form_id": "<form>", "limit": 100}`},
		{args: `{"older_than_days": 0, "offset": 0}`, no: "it lists what every form has"}},
	"mark_read":     {{args: `{"submission_id": "<message>", "read": true}`}},
	"mark_all_read": {{args: `{"form_id": "<form>"}`}},
	"mark_spam":     {{args: `{"submission_id": "<message>"}`}},
	"add_block_rule": {{args: `{"type": "keyword", "value": "casino <word>", "note": "<word>"}`, idle: "a rule may be of any word"},
		{args: `{"type": "keyword", "value": "zz-new", "note": "<word>"}`, idle: "a note may say anything"}},
	"delete_submission":  {{args: `{"submission_id": "<message>"}`}},
	"delete_quarantined": {{args: `{"submission_ids": ["<held>", "<held2>"]}`, some: true}, {args: `{"submission_ids": ["<message>", "<held2>"]}`, idle: "the first is not held"}},
	"get_form":           {{args: `{"form_id": "<form>"}`}},
	"create_form": {{args: `{"name": "zz-new", "title": "zz-new", "button": "zz-new", "thanks": "zz-new", "colours": "dark", "spam_threshold": 5, "only_these_fields": true, "fields": [{"name": "zz-new", "kind": "text", "required": false}]}`,
		no: "it is a new one, whose id nobody has"}},
	"change_form": {{args: `{"form_id": "<form>", "title": "zz-new", "button": "zz-new", "thanks": "zz-new", "colours": "dark"}`},
		{args: `{"form_id": "<form2>", "take_back": "<step>", "name": "zz-new", "trap": "zz-new", "spam_threshold": 5, "only_these_fields": true, "fields": []}`, idle: "a step of a person is no agent's to take back"}},
	"add_action": {{args: `{"form_id": "<form>", "kind": "webhook", "to": "https://93.184.215.14/zz-new", "tag": "Lead"}`},
		{args: `{"form_id": "<form>", "kind": "waitlist", "to": "<waitlist>"}`},
		{args: `{"form_id": "<form>", "kind": "twenty", "fields": [{"field": "name", "place": "name"}]}`, idle: "no Twenty is connected"}},
	"set_freebie":      {{args: `{"form_id": "<form>", "link": "https://93.184.215.14/zz-new", "link_name": "zz-new", "subject": "zz-new", "text": "zz-new"}`, idle: "a person may give one already, or the plan have none"}},
	"try_block_rule":   {{args: `{"type": "keyword", "value": "casino <word>"}`, idle: "a rule may be of any word"}},
	"empty_quarantine": {{args: `{"form_id": "<form>", "expected_count": 3, "older_than_days": 0}`}},
}

// TestEveryToolIsCalledInTheProof: a tool that is added later, or an argument that may be an
// id, is in the walk below, or it is named here until somebody says how it is called.
func TestEveryToolIsCalledInTheProof(t *testing.T) { // ORG-AC9
	t.Parallel()
	h := theService(t, withAgents)
	tools := toolsOf(t, h, h.token(h.ada, h.acme))
	if len(tools) < 22 {
		t.Errorf("an owner's agent is told of %q, so this tests little", namesOf(tools))
	}
	for name := range callsOfTools {
		if !slices.Contains(namesOf(tools), name) {
			t.Errorf("ORG-AC9 %s is said how to call, and is no tool", name)
		}
	}
	for _, one := range tools {
		calls := callsOfTools[one.Name]
		if len(calls) == 0 {
			t.Errorf("ORG-AC9 nobody said how the tool %s is called with an id: add it to callsOfTools", one.Name)
			continue
		}
		used := ""
		for _, c := range calls {
			used += c.args
			if len(c.kinds()) == 0 && c.no == "" {
				t.Errorf("ORG-AC9 %s is called with no id, and nothing says why: %s", one.Name, c.args)
			}
		}
		for argument := range one.Input.Properties {
			if !strings.Contains(used, `"`+argument+`"`) {
				t.Errorf("ORG-AC9 the tool %s takes %q, and nobody said how it is called with that", one.Name, argument)
			}
		}
	}
}

// asksATool has an agent use a tool, and gives all that it is told.
func (w *twins) asksATool(token, tool, args string) (out outcome) {
	w.t.Helper()
	out.answer = w.usesATool(token, tool, args)
	w.leaves(tool, &out, itsLastUse)
	return out
}

// works fails unless a token lists the forms of her own organization, and nothing of the other: one
// that is refused crosses nowhere, and proves nothing.
func (w *twins) works(when, token string) {
	w.t.Helper()
	got := outcome{answer: w.usesATool(token, "list_forms", `{}`)}
	if found := w.holdsOf(got); got.status != http.StatusOK || !strings.Contains(got.body, w.ids["own"]["form"]) || strings.Contains(got.body, `"isError":true`) || len(found) > 0 {
		w.t.Fatalf("ORG-AC9 %s, a token is told %d %.300q with %q of the other one, want the forms of its own", when, got.status, got.body, found)
	}
}

func (w *twins) usesATool(token, tool, args string) answer {
	n := w.hosted.asked.Add(1) // each comes from a computer of its own, or it asks too often
	req := mcpRequest(fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":%q,"arguments":%s}}`, tool, args), token)
	req.Header.Set("MCP-Protocol-Version", "2025-06-18")
	req.Header.Set("X-Forwarded-For", fmt.Sprintf("198.51.%d.%d", n/200, n%200+1))
	rec := httptest.NewRecorder()
	w.ServeHTTP(rec, req)
	// The names of what a tool does not take come from a map, in any order.
	body := notTaken.ReplaceAllStringFunc(rec.Body.String(), func(names string) string {
		all := strings.Fields(strings.Trim(names, "[]"))
		slices.Sort(all)
		return fmt.Sprint(all)
	})
	return answer{path: tool, status: rec.Code, header: rec.Header(), body: body}
}

var notTaken = regexp.MustCompile(`\[(\\+"[a-z_]+\\+" ?)+\]`)

// itsLastUse is written beside an answer, at one time and not at another.
var itsLastUse = regexp.MustCompile(`(?m)^[+-] (api_tokens|oauth_grants|oauth_access_tokens|oauth_tokens) .*\n`)

// TestNoToolTellsWhetherAnothersIsThere: every tool there is, by a token of somebody who is in
// one organization and by one of somebody who owns both, and by an app that they let in.
func TestNoToolTellsWhetherAnothersIsThere(t *testing.T) { // ORG-AC9, ORG-AC15, ORG-R9, E1
	t.Parallel()
	for who, by := range map[string]struct {
		both bool
		of   func(w *twins) string
	}{
		"a token":                             {false, func(w *twins) string { return w.token }},
		"a token of an owner of both":         {true, func(w *twins) string { return w.token }},
		"an app":                              {false, func(w *twins) string { return w.granted }},
		"an app that an owner of both let in": {true, func(w *twins) string { return w.granted }},
	} {
		t.Run(who, func(t *testing.T) {
			t.Parallel()
			w := twoApart(t, by.both)
			w.both = false // whoever owns the other one too has nothing of it here
			token := by.of(w)
			w.works("before anything is asked", token)
			for _, name := range slices.Sorted(maps.Keys(callsOfTools)) {
				for _, c := range callsOfTools[name] {
					w.walksATool(name, c, token)
				}
			}
			if w.asked < 100 {
				t.Errorf("the tools were asked only %d times", w.asked)
			}
		})
	}
}

// walksATool calls a tool with every id that it takes.
func (w *twins) walksATool(name string, c call, token string) {
	w.t.Helper()
	ask := func(whose string, r request) outcome {
		if !json.Valid([]byte(r.args)) {
			w.t.Fatalf("%s is asked with %s", name, r.args)
		}
		out := w.asksATool(token, name, r.args)
		if out.status != http.StatusOK || whose == "own" && c.idle == "" && strings.Contains(out.body, `"isError":true`) {
			w.t.Errorf("%s, asked with %s, answers %d %.300q", name, r.args, out.status, out.body)
		}
		return out
	}
	w.inEachPlace(name, c, 0, ask)
	if len(c.kinds()) > 0 {
		w.alike(name+" with nothing of one's own", ask, func(whose string) request { return w.fill(c, name, everywhere(whose)) })
	}
	// Every argument that some tool takes an id in, beside its own. Most refuse one that is not theirs.
	w.alike(name+" with others beside it", func(_ string, r request) outcome { return w.asksATool(token, name, r.args) }, func(whose string) request {
		args := map[string]any{}
		r := w.fill(c, name, everywhere("own"))
		if err := json.Unmarshal([]byte(r.args), &args); err != nil {
			w.t.Fatal(err)
		}
		ids := w.ids[whose]
		for argument, value := range map[string]any{"form_id": ids["form"], "submission_id": ids["message"], "submission_ids": []string{ids["held"]}, "organization_id": ids["organization"], "organization": ids["organization"]} {
			if _, has := args[argument]; !has {
				args[argument] = value
			}
		}
		text, err := json.Marshal(args)
		if err != nil {
			w.t.Fatal(err)
		}
		return request{args: string(text), theirs: slices.Collect(maps.Values(ids))}
	})
}

// TestNoAddressOpensForTheTokenOfAnAgent: a token, of a person or of an app, that works where the
// tools are, sent to every address of the other organization and of the service, is answered as
// one that sends none, whoever's it is.
func TestNoAddressOpensForTheTokenOfAnAgent(t *testing.T) { // ORG-AC9, ORG-AC15, ORG-R9
	t.Parallel()
	for who, both := range map[string]bool{"of one": false, "of both": true} {
		t.Run(who, func(t *testing.T) {
			t.Parallel()
			w := twoApart(t, both)
			tokens, asked := map[string]string{"a token": w.token, "an app": w.granted}, 0
			for by, token := range tokens {
				w.works(by+" before anything is asked", token)
			}
			w.settled()
			w.mainBack()
			for _, name := range w.everyRoute() {
				method, path, _ := strings.Cut(name, " ")
				if path == "/mcp" || path == "/service/mcp" || method == http.MethodConnect {
					continue // where the tools are, which are asked above, and in hosted_owner_access_test.go
				}
				for _, c := range callsOfRoute(name) {
					with := func(token string) outcome {
						r := w.fill(c, name, everywhere("other's"))
						r.as = func(req *http.Request) {
							req.Header.Del("Cookie")
							if token != "" {
								req.Header.Set("Authorization", "Bearer "+token)
							}
						}
						return w.does(name, method, r, rootOf(w.box), "")
					}
					none := with("")
					for by, token := range tokens {
						asked++
						got := with(token)
						if is := w.differ(got, none, nil); is != "" {
							t.Errorf("ORG-AC9 %s of the other organization, by %s and with none: %s", name, by, is)
						}
					}
				}
			}
			if asked < 200 {
				t.Errorf("only %d requests were made with a token", asked)
			}
			for by, token := range tokens {
				w.works(by+" after all was asked", token)
			}
		})
	}
}
