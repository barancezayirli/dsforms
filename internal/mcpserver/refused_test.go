package mcpserver

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/screen"
	"github.com/barancezayirli/formward/internal/store"
)

// toolCall is a good call of a tool, with the scope that it needs.
type toolCall struct {
	tool, scope string
	args        map[string]any
	everyForm   bool // refused to a token that is for some forms alone
}

// changes says whether the tool does more than ask.
func (c toolCall) changes() bool {
	return c.scope != "read" && !slices.Contains([]string{"list_tags", "get_form", "try_block_rule"}, c.tool)
}

// ofOurs is what the agent is told where the database fails: of one message among several beside that message.
func (c toolCall) ofOurs(text string) string {
	if c.tool == "tag_submissions" {
		return "This could not be saved. Call again for this one."
	}
	return text
}

// everyToolIsCalled fails for a tool on the list that has no line in toolCalls.
func (h *harness) everyToolIsCalled(t *testing.T) {
	t.Helper()
	tools, err := h.connect(t).ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range tools.Tools {
		if !slices.ContainsFunc(toolCalls, func(c toolCall) bool { return c.tool == tool.Name }) {
			t.Errorf("T15-AC2 the tool %s is not looked at: it needs a line in toolCalls", tool.Name)
		}
	}
}

// toolCalls is one of every tool, or some.
var toolCalls = []toolCall{
	{"list_forms", "read", nil, false},
	{"list_submissions", "read", map[string]any{"status": "all"}, false},
	{"list_submissions", "read", map[string]any{"status": "all", "tag": "Hot", "limit": 1}, false},
	{"list_submissions", "read", map[string]any{"status": "all", "untagged": true}, false},
	{"get_submission", "read", map[string]any{"submission_id": "spam1"}, false},
	{"get_submission", "read", map[string]any{"submission_id": "s2"}, false},
	{"search_submissions", "read", map[string]any{"query": "pricing"}, false},
	{"list_quarantine", "read", map[string]any{"form_id": "contact"}, false},
	{"get_stats", "read", nil, false},
	{"list_filter_rules", "read", nil, true},
	{"mark_read", "write", map[string]any{"submission_id": "s2"}, false},
	{"mark_read", "write", map[string]any{"submission_id": "s1", "read": false}, false},
	{"mark_all_read", "write", map[string]any{"form_id": "contact"}, false},
	{"mark_spam", "write", map[string]any{"submission_id": "s2"}, false},
	{"add_block_rule", "write", map[string]any{"type": "email", "value": "eve@example.com"}, true},
	{"delete_submission", "delete", map[string]any{"submission_id": "s1"}, false},
	{"delete_quarantined", "delete", map[string]any{"submission_ids": []string{"spam1"}}, false},
	{"empty_quarantine", "delete", map[string]any{"form_id": "contact", "expected_count": 1}, false},
	{"list_tags", "tag", map[string]any{"form_id": "contact"}, false},
	{"tag_submissions", "tag", map[string]any{"submission_ids": []string{"s2"}, "tag": "Lead"}, false},
	{"tag_submissions", "tag", map[string]any{"submission_ids": []string{"s1"}, "tag": "Hot", "remove": true}, false},
	{"get_form", "setup", map[string]any{"form_id": "contact"}, false},
	{"create_form", "setup", map[string]any{"name": "Orders", "fields": []map[string]any{{"name": "email", "kind": "email", "required": true}}}, true},
	{"change_form", "setup", map[string]any{"form_id": "contact", "title": "Ask us"}, false},
	{"add_action", "setup", map[string]any{"form_id": "contact", "kind": "webhook", "to": "https://hooks.example.com/orders"}, false},
	{"set_freebie", "setup", map[string]any{"form_id": "contact", "link": "https://boxworks.example/prices", "subject": "Your price list", "text": "Here it is."}, false},
	{"try_block_rule", "setup", map[string]any{"type": "email", "value": "eve@example.com"}, true},
}

// kept is what the tools can change, as the database has it.
func (h *harness) kept(t *testing.T) string {
	t.Helper()
	var b strings.Builder
	for _, id := range []string{"s1", "s2", "spam1"} {
		sub, err := h.store.GetSubmission(id)
		_, held := h.store.GetHeldSubmission(id)
		fmt.Fprintf(&b, "%s there:%v read:%v held:%v tags:%q\n", id, err == nil, sub.Read, held == nil, h.tagsOn(t, id))
	}
	var set string // what the tools of "setup" change
	if err := h.store.DB().QueryRow(`SELECT (SELECT group_concat(name || ' ' || ready_title, ', ') FROM forms) || ', with ' || (SELECT count(*) FROM steps) || ' actions and ' ||
		(SELECT count(*) FROM freebies) || ' freebies'`).Scan(&set); err != nil {
		t.Fatal(err)
	}
	fmt.Fprintln(&b, set)
	rules, err := h.store.ListFilterRules()
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rules {
		fmt.Fprintf(&b, "%s %s %s\n", r.Kind, r.Type, r.Value)
	}
	return b.String()
}

// again puts everything back to where it was.
func (h *harness) again(t *testing.T) {
	t.Helper()
	rules, err := h.store.ListFilterRules()
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rules {
		if _, err := h.store.DeleteFilterRule(r.ID); err != nil {
			t.Fatal(err)
		}
	}
	if err := h.store.DeleteForm("contact"); err != nil {
		t.Fatal(err)
	}
	h.seed(t)
	h.tags(t, "Hot", "s1", "s2")
	if _, err := h.store.AddFilterRule(screen.KindBlock, screen.TypeDomain, "example.ru", ""); err != nil {
		t.Fatal(err)
	}
}

// An agent acts on what it is told. When the database can't be read it is told
// that the request failed: never an empty list or a zero, never that something
// was done which was not, and never the error itself, which is for the log. It
// stands alone, since it reads what the whole process logs. The tools are tried beside
// each other, and the calls of one after another: a line of the log names its tool.
func TestAnAgentIsToldThatARequestFailedWhicheverQueryFails(t *testing.T) { // T15-AC2, TAG-R5
	logged := ownprocess.LogOf(t)
	newHarness(t, thePermissions...).everyToolIsCalled(t)
	calls := map[string][]toolCall{}
	for _, c := range toolCalls {
		calls[c.tool] = append(calls[c.tool], c)
	}
	for tool, its := range calls {
		t.Run(tool, func(t *testing.T) {
			t.Parallel()
			for _, c := range its {
				c.failsAtEach(t, logged)
			}
		})
	}
}

// failsAtEach makes the call with each of its queries refused in turn.
func (c toolCall) failsAtEach(t *testing.T, logged *ownprocess.Said) {
	t.Helper()
	h := newHarness(t, thePermissions...)
	h.seed(t)
	h.again(t)
	first := dbfail.Keep(t, h.store.DB())
	session := h.connect(t)
	before := h.kept(t)
	good := call(t, session, c.tool, c.args)
	if good.IsError {
		t.Fatalf("T15-AC2 %s fails with every query answered: %s", c.tool, resultText(good))
	}
	after, whole := h.kept(t), resultText(good)
	if changes := c.changes(); (after != before) != changes {
		t.Fatalf("T15-AC2 %s changes something: %v, want %v\nbefore:\n%s\nafter:\n%s", c.tool, after != before, changes, before, after)
	}

	q := dbfail.Watch(t, h.store.DB())
	var failed bool
	var said string
	failures, until := 0, 0 // the log until this call
	q.Each(t, func() {
		if c.changes() {
			q.Unwatched(first.Back)
		}
		until = len(logged.String())
		res := call(t, session, c.tool, c.args)
		failed, said = res.IsError, resultText(res)
	}, func(refused string) {
		now := before
		q.Unwatched(func() {
			if first.Changed() != "" { // or there is nothing to read
				now = h.kept(t)
			}
		})
		if failed {
			failures++
			if now != before {
				t.Errorf("T15-AC2 %s, %s: the agent is told %q, but it was done:\n%s", c.tool, refused, said, now)
			}
			if want := c.ofOurs(notDone); !strings.Contains(said, want) || strings.Contains(said, dbfail.Word) {
				t.Errorf("TAG-R5 %s, %s: the agent is told %q, want %q and nothing of the error", c.tool, refused, said, want)
			}
			if in := logged.String()[until:]; !regexp.MustCompile(`mcp: (` + c.tool + `\b|whose agent ).*` + dbfail.Word).MatchString(in) {
				t.Errorf("T15-AC2 %s, %s: the agent is told that it failed, and the log says %q, want the error", c.tool, refused, in)
			}
			return
		}
		if now != after {
			t.Errorf("T15-AC2 %s, %s: the agent is told that it was done, and it was not:\n%s", c.tool, refused, now)
		}
		if !c.changes() && said != whole {
			t.Errorf("T15-AC2 %s, %s: the agent is told %.300q as if that were all, want a failure", c.tool, refused, said)
		}
	})
	if failures == 0 {
		t.Errorf("T15-AC2 %s never fails, whichever query is refused", c.tool)
	}
}

// A tool is hidden from a token that may not use it, and refuses it as well. Here
// every token is shown every tool, as if the list were wrong.
func TestEachToolRefusesATokenThatMayNotUseIt(t *testing.T) { // T15-AC2
	t.Parallel()
	shown := func(h *harness) {
		every := h.server.byScope[serverKey(AllScopes, false)]
		if every == nil {
			t.Fatal("there is no server with every tool")
		}
		for key := range h.server.byScope {
			h.server.byScope[key] = every
		}
	}
	for _, scope := range thePermissions {
		var others []string
		for _, s := range thePermissions {
			if s != scope {
				others = append(others, s)
			}
		}
		t.Run("a token without "+scope, func(t *testing.T) {
			t.Parallel()
			h := newHarness(t, others...)
			h.seed(t)
			shown(h)
			session, before := h.connect(t), h.kept(t)
			for _, c := range toolCalls {
				if c.scope != scope {
					continue
				}
				res := call(t, session, c.tool, c.args)
				if want := fmt.Sprintf("does not carry the %q scope", scope); !res.IsError || !strings.Contains(resultText(res), want) {
					t.Errorf("T15-AC2 %s without %s: %.200q, want it refused", c.tool, scope, resultText(res))
				}
			}
			if now := h.kept(t); now != before {
				t.Errorf("T15-AC2 a token without %s changed:\n%s", scope, now)
			}
		})
	}
	t.Run("a token for one form", func(t *testing.T) {
		t.Parallel()
		h := newHarnessScoped(t, []string{"contact"}, thePermissions...)
		h.seed(t)
		shown(h)
		session, before := h.connect(t), h.kept(t)
		for _, c := range toolCalls {
			if !c.everyForm {
				continue
			}
			if res := call(t, session, c.tool, c.args); !res.IsError || !strings.Contains(resultText(res), "limited to particular forms") {
				t.Errorf("T15-AC2 %s for one form alone: %.200q, want it refused", c.tool, resultText(res))
			}
		}
		if now := h.kept(t); now != before {
			t.Errorf("T15-AC2 a token for one form changed the rules of all:\n%s", now)
		}
	})
}

// An agent that asks for no number of rows, or for one that makes no sense, gets a
// page, and one that asks for everything gets the largest page there is.
func TestAnAgentGetsAPageHoweverManyRowsItAsksFor(t *testing.T) { // T15-AC2
	t.Parallel()
	h := newHarness(t, "read", "delete")
	if err := h.store.CreateForm(store.Form{ID: "contact", Name: "Contact"}); err != nil {
		t.Fatal(err)
	}
	const rows = 104
	at := time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC)
	for i := range rows {
		sub := store.Submission{ID: fmt.Sprintf("s%03d", i), FormID: "contact", RawData: `{"message":"pricing"}`, CreatedAt: at.Add(-time.Duration(i) * time.Minute)}
		if _, err := h.store.TakeSubmission(sub, store.NoLimit()); err != nil {
			t.Fatal(err)
		}
		sub.ID = fmt.Sprintf("h%03d", i)
		if _, err := h.store.TakeHeldSubmission(sub, 9, 6, nil, store.NoLimit()); err != nil {
			t.Fatal(err)
		}
	}
	session := h.connect(t)
	for _, list := range []struct {
		tool, first string
		args        map[string]any
	}{
		{"list_submissions", "s", map[string]any{}},
		{"search_submissions", "s", map[string]any{"query": "pricing"}},
		{"list_quarantine", "h", map[string]any{}},
	} {
		for _, tt := range []struct {
			name          string
			limit, offset any
			rows, from    int
		}{
			{"no number", nil, nil, 25, 0},
			{"0", 0, nil, 25, 0},
			{"a negative number", -1, nil, 25, 0},
			{"1", 1, nil, 1, 0},
			{"the most there is", 100, nil, 100, 0},
			{"one more", 101, nil, 100, 0},
			{"a million", 1000000, nil, 100, 0},
			{"from the third", 2, 2, 2, 2},
			{"from before the first", 2, -5, 2, 0},
			{"from the last page", 100, 100, 4, 100},
			{"from behind the last", 100, 104, 0, 104},
		} {
			args := map[string]any{}
			for k, v := range list.args {
				args[k] = v
			}
			if tt.limit != nil {
				args["limit"] = tt.limit
			}
			if tt.offset != nil {
				if list.tool == "search_submissions" {
					continue // it has no pages
				}
				args["offset"] = tt.offset
			}
			out := decode[struct {
				Submissions []struct{ ID string }
				Total       int
			}](t, call(t, session, list.tool, args))
			if len(out.Submissions) != tt.rows {
				t.Errorf("T15-AC2 %s, %s: %d rows, want %d", list.tool, tt.name, len(out.Submissions), tt.rows)
				continue
			}
			for i, sub := range out.Submissions {
				if want := fmt.Sprintf("%s%03d", list.first, tt.from+i); sub.ID != want && list.tool != "list_quarantine" {
					t.Errorf("T15-AC2 %s, %s: row %d is %s, want %s", list.tool, tt.name, i, sub.ID, want)
					break
				}
			}
			if list.tool == "list_quarantine" && out.Total != rows {
				t.Errorf("T15-AC2 %s, %s: %d in all, want %d", list.tool, tt.name, out.Total, rows)
			}
		}
	}

	// A list of messages to delete is not cut to a page: some would stay, unsaid.
	ids := make([]string, 0, rows)
	for i := range rows {
		ids = append(ids, fmt.Sprintf("h%03d", i))
	}
	if res := call(t, session, "delete_quarantined", map[string]any{"submission_ids": ids[:101]}); !res.IsError || !strings.Contains(resultText(res), "at most 100") {
		t.Errorf("T15-AC2 101 messages to delete: %.200q, want it refused", resultText(res))
	}
	if n, err := h.store.CountHeld(store.HeldFilter{Forms: access.AllForms()}); err != nil || n != rows {
		t.Errorf("T15-AC2 %d are held after that, want all %d (%v)", n, rows, err)
	}
	if out := decode[deleteCountOut](t, call(t, session, "delete_quarantined", map[string]any{"submission_ids": ids[:100]})); !out.OK || out.Deleted != 100 {
		t.Errorf("T15-AC2 100 messages to delete: %+v, want all of them gone", out)
	}
}

// The log of quarantine names the token that moved a message. A long name is cut at a
// whole letter, and one that fits is not cut, however many bytes its letters take.
func TestALongTokenNameIsCutAtAWholeLetter(t *testing.T) { // T15-AC2
	t.Parallel()
	for name, want := range map[string]string{
		strings.Repeat("é", 88):                      "admin (" + strings.Repeat("é", 88) + ")", // 96 letters in all
		strings.Repeat("é", 89):                      "admin (" + strings.Repeat("é", 89),
		strings.Repeat("é", 90):                      "admin (" + strings.Repeat("é", 89),
		strings.Repeat("é", 88) + "e\u0301 and more": "admin (" + strings.Repeat("é", 88), // the letter goes with its mark (T58)
	} {
		h := newHarnessNamed(t, name, "read", "write")
		h.seed(t)
		if res := call(t, h.connect(t), "mark_spam", map[string]any{"submission_id": "s2"}); res.IsError {
			t.Fatal(resultText(res))
		}
		signals, err := h.store.SubmissionSignals("s2")
		if err != nil || len(signals) != 1 {
			t.Fatalf("the breakdown is %+v, %v", signals, err)
		}
		if got := signals[0].Match; got != want {
			t.Errorf("T15-AC2 the token of %d letters is recorded as %q, want %q", len([]rune(name)), got, want)
		}
	}
}
