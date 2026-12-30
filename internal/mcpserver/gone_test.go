package mcpserver

import (
	"testing"
	"time"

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
		if !one || !c.changes() {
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

// TestAMessageThatGoesWhileItIsTaggedIsNotThere: it has a row as one that never was, and those beside
// it are done.
func TestAMessageThatGoesWhileItIsTaggedIsNotThere(t *testing.T) { // TAG-AC7, T15-AC2
	t.Parallel()
	for _, remove := range []bool{false, true} {
		h := newHarness(t, "tag")
		h.seed(t)
		h.server.store = goesBeforeItsTag{h.store, t, "s1"}
		if remove {
			h.tags(t, "Lead", "s2")
		}
		got := decode[taggedAnswer](t, call(t, h.connect(t), "tag_submissions", map[string]any{"submission_ids": []string{"s1", "s2"}, "tag": "Lead", "remove": remove}))
		if len(got.Results) != 2 || got.Changed != 1 || got.Results[0].OK || got.Results[0].Message != `no submission with id "s1"` || !got.Results[1].OK {
			t.Errorf("TAG-AC7 taken off: %v, with one that goes meanwhile it says %+v, want that it is not there, and the other done", remove, got)
		}
	}
}

// goesBeforeItsTag is the store of a message that somebody deletes after the tool looked whose it
// is, and before it is tagged.
type goesBeforeItsTag struct {
	*store.Store
	t  *testing.T
	id string
}

func (s goesBeforeItsTag) goes(id string) {
	if id != s.id {
		return
	}
	if err := s.DeleteSubmission(id); err != nil {
		s.t.Error(err)
	}
}

func (s goesBeforeItsTag) Tag(id, name string, byAgent bool, now time.Time) (bool, error) {
	s.goes(id)
	return s.Store.Tag(id, name, byAgent, now)
}

func (s goesBeforeItsTag) Untag(id, name string, now time.Time) (bool, error) {
	s.goes(id)
	return s.Store.Untag(id, name, now)
}
