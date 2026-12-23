package mcpserver

import (
	"testing"

	"github.com/barancezayirli/formward/internal/store"
)

// goesAfterTheRead is the store of a message that somebody deletes right after it was
// read: the next that is asked for it finds nothing.
type goesAfterTheRead struct {
	*store.Store
	t *testing.T
}

func (s goesAfterTheRead) GetSubmission(id string) (store.Submission, error) {
	sub, err := s.Store.GetSubmission(id)
	if err == nil {
		if err := s.Store.DeleteSubmission(id); err != nil {
			s.t.Error(err)
		}
	}
	return sub, err
}

// TestAMessageThatGoesWhileAToolWorksOnItIsNotThere is for each tool that changes one
// message: an agent is told the same as of a message that never was, not that it was
// changed, and nothing of the program's own words.
func TestAMessageThatGoesWhileAToolWorksOnItIsNotThere(t *testing.T) { // T15-AC2, fix-end R4
	t.Parallel()
	tried := 0
	for _, c := range toolCalls {
		id, one := c.args["submission_id"].(string)
		if !one || c.scope == "read" {
			continue
		}
		tried++
		t.Run(c.tool, func(t *testing.T) {
			t.Parallel()
			h := newHarness(t, c.scope)
			h.seed(t)
			h.server.store = goesAfterTheRead{h.store, t}
			session := h.connect(t)
			for range 2 { // the second time it is gone before the tool begins
				if res := call(t, session, c.tool, c.args); !res.IsError || resultText(res) != `no submission with id "`+id+`"` {
					t.Errorf("%s %v: error %v, %q", c.tool, c.args, res.IsError, resultText(res))
				}
			}
		})
	}
	if tried < 4 {
		t.Fatalf("%d calls were tried, want those to mark read, unread and as spam, and to delete", tried)
	}
}
