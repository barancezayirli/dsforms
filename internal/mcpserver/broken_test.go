package mcpserver

import (
	"context"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// breaks is a store whose every method breaks the tool that calls it, some of them with words
// of a message in what they break with.
type breaks struct{ Store }

const written = "zz-words of a visitor"

func (breaks) ListForms(access.FormScope) ([]store.FormSummary, error) { panic(written) }
func (breaks) GetSubmission(string) (store.Submission, error)          { panic(written) }
func (breaks) SubmissionSignals(string) ([]store.SpamSignal, error)    { panic(written) }
func (breaks) SearchSubmissions(string, access.FormScope, int) ([]store.SearchResult, error) {
	panic(written)
}

// TestAToolThatBreaksIsAnErrorOfThatCall: the program goes on, and so do the agent that asked
// and every other. The library runs each tool beside the request, where nothing else catches it.
func TestAToolThatBreaksIsAnErrorOfThatCall(t *testing.T) { // ORG-AC15, ORG-AC29
	t.Parallel()
	for _, one := range []struct {
		name  string
		stand func(t *testing.T) *harness
	}{
		{"of the service", func(t *testing.T) *harness { return newHarnessFor(t, roles.As(roles.Owner), "read", "write", "delete") }},
		{"of an install", func(t *testing.T) *harness { return newHarness(t, "read", "write", "delete") }},
	} {
		t.Run(one.name, func(t *testing.T) {
			t.Parallel()
			if !ownprocess.Is(t) { // where it is not caught, it ends the process
				return
			}
			h, beside := one.stand(t), one.stand(t)
			h.seed(t)
			beside.seed(t)
			session, other := h.connect(t), beside.connect(t)
			works := func(when string, s *mcp.ClientSession) {
				t.Helper()
				if res := call(t, s, "list_forms", nil); res.IsError || !strings.Contains(resultText(res), "contact") {
					t.Errorf("ORG-AC15 %s, its tools say %q", when, resultText(res))
				}
			}
			works("before anything broke", session)
			asked := map[string]bool{}
			for _, c := range toolCalls {
				asked[c.tool] = true
				h.server.store = breaks{}
				var res *mcp.CallToolResult
				var err error
				said := ownprocess.Logged(func() {
					res, err = session.CallTool(context.Background(), &mcp.CallToolParams{Name: c.tool, Arguments: c.args})
				})
				h.server.store = h.store
				var told string
				switch {
				case err != nil:
					told = err.Error()
				case res.IsError:
					told = resultText(res)
				default:
					t.Errorf("ORG-AC15 %s broke, and is answered as if it had not: %q", c.tool, resultText(res))
				}
				for _, word := range []string{written, "panic", "nil pointer", "runtime error", "goroutine", ".go:"} {
					if strings.Contains(told, word) {
						t.Errorf("ORG-AC15 %s broke, and the agent is told %q", c.tool, told)
					}
				}
				if !strings.Contains(said, c.tool) {
					t.Errorf("ORG-AC15 %s broke, and the log does not name it: %.300q", c.tool, said)
				}
				if strings.Contains(said, written) {
					t.Errorf("ORG-AC15 %s broke, and the log has the words of a visitor in it: %.300q", c.tool, said)
				}
				works("after "+c.tool+" broke", session)
				works("of another organization, after "+c.tool+" broke here", other)
			}
			for tool := range toolActions {
				if !asked[tool] {
					t.Errorf("%s was not asked", tool)
				}
			}
		})
	}
}
