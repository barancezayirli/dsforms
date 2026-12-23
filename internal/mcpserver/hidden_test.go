package mcpserver

import (
	"testing"

	"github.com/barancezayirli/formward/internal/store"
)

// unread is the Limits of a plan that can't be read.
type unread struct{}

func (unread) Allowance() store.Allowance { return store.Allowance{} }

// TestAnAgentWithAPlanThatCanNotBeReadLetsNothingInAndLosesNothing: what it marks as spam is
// held, with all its text, and no other message moves.
func TestAnAgentWithAPlanThatCanNotBeReadLetsNothingInAndLosesNothing(t *testing.T) { // ORG-AC21, ORG-AC29, E15
	t.Parallel()
	h := newHarnessOpts(t, Options{Limits: unread{}}, "test-token", "read", "write")
	h.seed(t)
	are := func(where string) (n int) {
		t.Helper()
		if err := h.store.DB().QueryRow("SELECT count(*) FROM submissions WHERE " + where).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	in, all := are("is_held = 0"), are("true")
	if res := call(t, h.connect(t), "mark_spam", map[string]any{"submission_id": "s1"}); res.IsError {
		t.Errorf("E15 it is refused: %s", resultText(res))
	}
	if n := are("id = 's1' AND is_held = 1 AND instr(data, 'hello') > 0"); n != 1 {
		t.Error("E15 the message that was marked is not held with its text")
	}
	if got := are("is_held = 0"); got != in-1 || are("true") != all {
		t.Errorf("ORG-AC29 %d of %d are in the inbox, want %d of %d", got, are("true"), in-1, all)
	}
}
