package mcpserver

import (
	"context"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// The tests in this file drive the real protocol: a real SDK client, over HTTP,
// through the real bearer middleware, against a real SQLite store. There is no
// fake store and no hand-rolled JSON-RPC, because the things most likely to be
// wrong here — the scope gate, the tool schemas, the wire shapes — are exactly
// what a mock would assume rather than check.

// ---------------------------------------------------------------------------
// Scope
// ---------------------------------------------------------------------------

// TestToolsListIsScopedToTheToken. A client shown a tool it will then be refused
// has been told two different things, and a model handed a delete tool it cannot
// call will spend its turn discovering that.
func TestToolsListIsScopedToTheToken(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name          string
		scopes        []string
		wantSome      []string
		wantNoneOf    []string
		wantEmptyList bool
	}{
		{
			name:       "read only",
			scopes:     []string{"read"},
			wantSome:   []string{"get_stats", "get_submission", "list_forms", "list_submissions"},
			wantNoneOf: []string{"mark_read", "mark_spam", "add_block_rule", "delete_submission", "delete_quarantined"},
		},
		{
			name:       "read and write",
			scopes:     []string{"read", "write"},
			wantSome:   []string{"list_submissions", "mark_spam", "mark_read", "add_block_rule"},
			wantNoneOf: []string{"delete_submission", "delete_quarantined"},
		},
		{
			name:     "everything",
			scopes:   thePermissions,
			wantSome: []string{"list_submissions", "mark_spam", "delete_submission", "delete_quarantined", "tag_submissions"},
		},
		{
			name:       "write without read",
			scopes:     []string{"write"},
			wantSome:   []string{"mark_spam"},
			wantNoneOf: []string{"list_submissions", "get_stats"},
		},
		{
			name:          "no scopes at all",
			scopes:        nil,
			wantEmptyList: true,
		},
		{
			name:          "only an unrecognised scope",
			scopes:        []string{"superuser"},
			wantEmptyList: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			h := newHarness(t, tt.scopes...)
			got := toolNames(t, h.connect(t))

			if tt.wantEmptyList {
				if len(got) != 0 {
					t.Fatalf("a token with scopes %v was offered %v; it must be offered nothing", tt.scopes, got)
				}
				return
			}
			for _, want := range tt.wantSome {
				if !slices.Contains(got, want) {
					t.Errorf("tool %q missing from %v", want, got)
				}
			}
			for _, banned := range tt.wantNoneOf {
				if slices.Contains(got, banned) {
					t.Errorf("tool %q offered to a token with scopes %v", banned, tt.scopes)
				}
			}
		})
	}
}

// TestAReadTokenCannotCallAWriteTool asserts the refusal at the *call*, which is
// the part that matters. Absence from tools/list is a courtesy; a client is free
// to call any name it likes.
func TestAReadTokenCannotCallAWriteTool(t *testing.T) {
	t.Parallel()
	h := newHarness(t, "read")
	h.seed(t)
	session := h.connect(t)

	for _, name := range []string{"mark_spam", "mark_read", "add_block_rule", "delete_submission", "delete_quarantined"} {
		t.Run(name, func(t *testing.T) {
			res, err := session.CallTool(context.Background(), &mcp.CallToolParams{
				Name:      name,
				Arguments: map[string]any{"submission_id": "s1", "form_id": "contact", "type": "email", "value": "x@example.com", "submission_ids": []string{"spam1"}},
			})
			// Either shape is a refusal: the SDK reports an unregistered tool as
			// a protocol error, and the in-handler gate as a tool error. What
			// must never happen is a success.
			if err != nil {
				return
			}
			if !res.IsError {
				t.Fatalf("a read-only token successfully called %s: %s", name, resultText(res))
			}
		})
	}

	// And nothing was actually written.
	sub, err := h.store.GetSubmission("s1")
	if err != nil {
		t.Fatalf("GetSubmission: %v", err)
	}
	if sub.IsHeld {
		t.Error("s1 was quarantined by a read-only token")
	}
	rules, err := h.store.ListFilterRules()
	if err != nil {
		t.Fatalf("ListFilterRules: %v", err)
	}
	if len(rules) != 0 {
		t.Errorf("a read-only token added %d filter rules", len(rules))
	}
	held, err := h.store.GetHeldSubmission("spam1")
	if err != nil {
		t.Fatalf("the quarantined submission was deleted by a read-only token: %v", err)
	}
	if held.ID != "spam1" {
		t.Errorf("unexpected held submission %q", held.ID)
	}
}

// TestRequireScopeIsTheGateNotTheListing tests the in-handler check directly.
//
// It is the half of the defence that survives a wiring mistake in the other
// half — if serverFor ever returned the wrong prebuilt server, this is what
// still refuses — so it is worth a test that does not go through serverFor
// at all.
func TestRequireScopeIsTheGateNotTheListing(t *testing.T) {
	t.Parallel()

	withScopes := func(scopes ...string) *mcp.CallToolRequest {
		return &mcp.CallToolRequest{Extra: &mcp.RequestExtra{TokenInfo: &auth.TokenInfo{Scopes: scopes}}}
	}

	tests := []struct {
		name    string
		req     *mcp.CallToolRequest
		want    Scope
		wantErr bool
	}{
		{"has it", withScopes("read"), ScopeRead, false},
		{"has it among others", withScopes("read", "delete"), ScopeDelete, false},
		{"does not have it", withScopes("read"), ScopeWrite, true},
		{"no scopes", withScopes(), ScopeRead, true},
		{"unrecognised scope only", withScopes("superuser"), ScopeRead, true},
		{"no token info", &mcp.CallToolRequest{Extra: &mcp.RequestExtra{}}, ScopeRead, true},
		{"no extra at all", &mcp.CallToolRequest{}, ScopeRead, true},
		{"nil request", nil, ScopeRead, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			err := requireScope(tt.req, tt.want)
			if tt.wantErr && err == nil {
				t.Errorf("requireScope(%v) = nil, want a refusal", tt.want)
			}
			if !tt.wantErr && err != nil {
				t.Errorf("requireScope(%v) = %v, want nil", tt.want, err)
			}
		})
	}
}

// TestEveryScopeSubsetHasAServer. A missing key makes serverFor return nil, which
// the SDK answers with a bare 400 — a valid token silently unable to do anything,
// with nothing in the response to say why.
func TestEveryScopeSubsetHasAServer(t *testing.T) {
	t.Parallel()
	s := New(nil, "test", Options{})

	// One per scope subset, twice: whether a token is bounded to particular
	// forms decides which tools it is offered as much as its scopes do.
	want := 2
	for range AllScopes {
		want *= 2
	}
	if len(s.byScope) != want {
		t.Errorf("built %d servers for %d scopes, want %d (one per subset, bounded and not)",
			len(s.byScope), len(AllScopes), want)
	}
	// Spot-check the corners, since those are the ones a subset generator that
	// silently drops a case is most likely to lose.
	for _, key := range []string{"", "read,write,delete", "tag", "read,write,delete,tag,setup", "|forms", "read,write,delete,tag,setup|forms"} {
		if _, ok := s.byScope[key]; !ok {
			t.Errorf("no server built for the key %q", key)
		}
	}
	// A tool that can't be described is a panic of the SDK, which has to show here and not when
	// the first token with these rights comes.
	for key, server := range s.byScope {
		if server() == nil {
			t.Errorf("the server for the key %q is nil", key)
		}
	}
}

// TestServerForRefusesWithoutTokenInfo. Mounting this handler without its bearer
// middleware must not serve an unauthenticated client the whole tool set.
func TestServerForRefusesWithoutTokenInfo(t *testing.T) {
	t.Parallel()
	s := New(nil, "test", Options{})
	if got := s.serverFor(httptest.NewRequest("POST", "/mcp", nil)); got != nil {
		t.Fatal("serverFor returned a server for a request carrying no token info")
	}
}
