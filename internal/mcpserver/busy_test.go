package mcpserver

import (
	"context"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/barancezayirli/formward/internal/dbfail"
)

// An agent that meets a held-up database is told that it is busy and to try again, by
// a tool that reads and by one that writes, and never in SQLite's words.
func TestAnAgentIsToldThatTheDatabaseIsBusy(t *testing.T) { // ORG-AC31
	t.Parallel()
	h := newHarness(t, "read", "write")
	h.seed(t)
	session := h.connect(t)
	q := dbfail.Watch(t, h.store.DB())
	q.With(dbfail.Held)
	for _, call := range []*mcp.CallToolParams{
		{Name: "list_forms"},
		{Name: "get_stats"},
		{Name: "mark_read", Arguments: map[string]any{"submission_id": "s2"}},
	} {
		var said strings.Builder
		var failed bool
		q.During(func(int) bool { return true }, func() {
			result, err := session.CallTool(context.Background(), call)
			if err != nil {
				t.Fatalf("%s: %v", call.Name, err)
			}
			failed = result.IsError
			for _, c := range result.Content {
				if text, ok := c.(*mcp.TextContent); ok {
					said.WriteString(text.Text)
				}
			}
		})
		if !failed || !strings.Contains(said.String(), "busy") || !strings.Contains(said.String(), "try again") {
			t.Errorf("ORG-AC31 %s: failed is %v, and it says %q", call.Name, failed, said.String())
		}
		if strings.Contains(said.String(), "locking protocol") {
			t.Errorf("ORG-AC31 %s says SQLite's words: %q", call.Name, said.String())
		}
	}
}
