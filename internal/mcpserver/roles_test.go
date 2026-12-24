package mcpserver

import (
	"context"
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/roles"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// A tool asks what whoever made the token may do now, beside the scopes of the token. That
// each role gets what the spec says, with a token of the service, is in the tests of the
// whole program (roles_test.go beside main.go).

// theirRole is what somebody is told who may not do something: who could.
var theirRole = regexp.MustCompile(`\bowner\b.*\badmin\b|\bowners\b.*\badmins\b`)

// argsFor is something for every argument that a tool takes, of what seed makes.
func argsFor(t *testing.T, schema any) map[string]any {
	t.Helper()
	raw, err := json.Marshal(schema)
	if err != nil {
		t.Fatal(err)
	}
	var in struct {
		Properties map[string]any `json:"properties"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		t.Fatal(err)
	}
	have := map[string]any{"form_id": "contact", "submission_id": "s2", "submission_ids": []string{"spam1"}, "expected_count": 1,
		"query": "pricing", "type": "keyword", "value": "casino"}
	args := map[string]any{}
	for name := range in.Properties {
		if v, ok := have[name]; ok {
			args[name] = v
		}
	}
	return args
}

// TestEveryToolSaysWhatItAsksFor: one that is added and says nothing is named here, from the
// tools that an agent is told of.
func TestEveryToolSaysWhatItAsksFor(t *testing.T) { // ORG-AC12
	t.Parallel()
	h := newHarness(t, "read", "write", "delete")
	names := toolNames(t, h.connect(t))
	if len(names) < 14 {
		t.Fatalf("only %d tools are there, so this looks at few: %q", len(names), names)
	}
	for _, name := range names {
		if action, ok := ActionOf(name); !ok || !slices.Contains(roles.Actions, action) {
			t.Errorf("ORG-AC12 nobody said who may use the tool %s: ActionOf gives %q, %v", name, action, ok)
		}
	}
	if action, ok := ActionOf("no_such_tool"); ok {
		t.Errorf("ORG-AC12 a tool that is not there asks for %q", action)
	}
}

// TestATokenOfNobodyDoesNothing: what is missing where the role should be, or can't be
// understood, is never "yes".
func TestATokenOfNobodyDoesNothing(t *testing.T) { // ORG-AC12, E15
	t.Parallel()
	all, err := newHarness(t, "read", "write", "delete").connect(t).ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for what, who := range map[string]any{"nothing": nil, "nobody": roles.Who{}, "a role that is not there": roles.As("Owner"),
		"a word": "owner", "a role, and not who": roles.Owner, "a pointer": ptr(roles.As(roles.Owner))} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			h := newHarnessFor(t, who, "read", "write", "delete")
			h.seed(t)
			before := dbfail.Keep(t, h.store.DB())
			session := h.connect(t)
			if names := toolNames(t, session); len(names) != 0 {
				t.Errorf("ORG-AC12 with %s in the place of the role an agent is told of %q", what, names)
			}
			for _, tool := range all.Tools {
				res := call(t, session, tool.Name, argsFor(t, tool.InputSchema))
				if !res.IsError || !theirRole.MatchString(resultText(res)) {
					t.Errorf("ORG-AC12 with %s in the place of the role, %s answers %.200q", what, tool.Name, resultText(res))
				}
			}
			if changed := before.Changed(); changed != "" {
				t.Errorf("ORG-AC12 with %s in the place of the role this changed:\n%s", what, changed)
			}
		})
	}
}

// TestARoleGivesNoScope: an owner's token does what its scopes say, and no more.
func TestARoleGivesNoScope(t *testing.T) { // ORG-R9
	t.Parallel()
	read := toolNames(t, newHarness(t, "read").connect(t))
	h := newHarnessFor(t, roles.As(roles.Owner), "read")
	h.seed(t)
	session := h.connect(t)
	if got := toolNames(t, session); !slices.Equal(got, read) || slices.Contains(got, "delete_submission") {
		t.Errorf("ORG-R9 a token of an owner that may only read is told of %q, want %q", got, read)
	}
	res, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "delete_submission", Arguments: map[string]any{"submission_id": "s2"}})
	if err == nil && !res.IsError {
		t.Errorf("ORG-R9 a token of an owner that may only read deletes: %q", resultText(res))
	}
	if _, err := h.store.GetSubmission("s2"); err != nil {
		t.Errorf("ORG-R9 the message is gone: %v", err)
	}
}

// TestAToolThatIsNotThereIsNotThereForAnyone: an agent is told that there is no such tool,
// as one of an install is, and never who could use it. So it is with one that is there and
// that nobody said a role for.
func TestAToolThatIsNotThereIsNotThereForAnyone(t *testing.T) { // ORG-AC12
	t.Parallel()
	const forgotten = "zz_forgotten"
	said := func(session *mcp.ClientSession, tool string) string {
		res, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: tool})
		if err == nil {
			return "an answer: " + resultText(res)
		}
		return err.Error()
	}
	install := newHarness(t, "read", "write", "delete").connect(t)
	for what, who := range map[string]any{"an owner": roles.As(roles.Owner), "an admin": roles.As(roles.Admin), "a member": roles.As(roles.Member), "nobody": nil} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			h := newHarnessFor(t, who, "read", "write", "delete")
			for _, srv := range h.server.byScope {
				mcp.AddTool(srv(), &mcp.Tool{Name: forgotten}, func(context.Context, *mcp.CallToolRequest, struct{}) (*mcp.CallToolResult, any, error) {
					t.Errorf("ORG-AC12 %s reaches a tool that nobody said a role for", what)
					return &mcp.CallToolResult{}, nil, nil
				})
			}
			session := h.connect(t)
			if names := toolNames(t, session); slices.Contains(names, forgotten) {
				t.Errorf("ORG-AC12 %s is told of the tool that nobody said a role for", what)
			}
			for _, tool := range []string{"no_such_tool", "Delete_Submission", forgotten} {
				if got, want := said(session, tool), said(install, tool); got != want || !strings.Contains(got, "unknown tool") {
					t.Errorf("ORG-AC12 %s asks for %q and is told %q, an install's agent %q", what, tool, got, want)
				}
			}
		})
	}
}

// TestAListOfToolsThatARoleDecidesIsForItsCallerAlone: something between that keeps answers
// must not give one person's to another. An install's is the same for everybody.
func TestAListOfToolsThatARoleDecidesIsForItsCallerAlone(t *testing.T) { // ORG-AC12, ORG-AC29
	t.Parallel()
	scope := func(h *harness) string {
		t.Helper()
		list, err := h.connect(t).ListTools(context.Background(), nil)
		if err != nil {
			t.Fatal(err)
		}
		return list.CacheScope
	}
	for what, who := range map[string]any{"an owner": roles.As(roles.Owner), "an admin": roles.As(roles.Admin), "a member": roles.As(roles.Member), "nobody": nil} {
		if got := scope(newHarnessFor(t, who, "read", "write", "delete")); got != "private" {
			t.Errorf("ORG-AC12 the list for %s may be kept for %q, want private", what, got)
		}
	}
	if got := scope(newHarness(t, "read", "write", "delete")); got != "public" {
		t.Errorf("ORG-AC29 the list of an install may be kept for %q, want public, as ever", got)
	}
}
