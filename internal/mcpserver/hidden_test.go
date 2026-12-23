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
