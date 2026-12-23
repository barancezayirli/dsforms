package mcpserver

import (
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/store"
)

// TestListQuarantineSaysWhichTextIsHidden: a held one over the allowance says that its text
// is kept back, and why, and one that can be read has no such field.
func TestListQuarantineSaysWhichTextIsHidden(t *testing.T) { // ORG-AC21, E8
	t.Parallel()
	h := newHarness(t, "read")
	h.seed(t) // spam1 can be read
	out, err := h.store.TakeHeldSubmission(store.Submission{ID: "dim", FormID: "contact", RawData: `{"message":"zz-kept-back"}`},
		9, 6, nil, store.Allow(time.Now(), 0, 0, 14))
	if err != nil || out != store.HeldHidden {
		t.Fatalf("it is %q, %v", out, err)
	}
	res := call(t, h.connect(t), "list_quarantine", nil)
	said := map[string]string{}
	for _, one := range decode[listQuarantineOut](t, res).Submissions {
		said[one.ID] = one.TextHidden
	}
	if len(said) != 2 || said["spam1"] != "" || !strings.Contains(said["dim"], "plan") {
		t.Errorf("of each it says %q", said)
	}
	if n := strings.Count(resultText(res), `"text_hidden"`); n != 1 {
		t.Errorf("the field stands %d times in the answer, want for the hidden one alone", n)
	}
}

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
