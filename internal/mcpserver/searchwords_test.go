package mcpserver

import (
	"fmt"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/store"
)

func TestSearchCountsItsFirst50DifferentWords(t *testing.T) { // GRD-AC22
	t.Parallel()
	h := newHarness(t, "read")
	h.seed(t)
	var words []string
	for i := range 50 {
		words = append(words, fmt.Sprintf("word%02d", i))
	}
	fifty := strings.Join(words, " ")
	if _, err := h.store.TakeSubmission(store.Submission{ID: "fifty", FormID: "contact", RawData: `{"message":"` + fifty + `"}`}, store.NoLimit()); err != nil {
		t.Fatal(err)
	}
	session := h.connect(t)
	for query, want := range map[string]int{
		fifty + " absent":                               1,
		fifty + strings.Repeat(" absent", 20_000):       1,
		strings.Join(words[:49], " ") + " absent":       0,
		strings.Repeat(words[0]+" ", 60) + " " + "gone": 0,
		// Joined with anything they are the same words.
		strings.Join(words, "-") + "-absent":                       1,
		strings.Join(words, "@") + ".absent.absent":                1,
		strings.Join(words, ".") + strings.Repeat(".absent", 2000): 1,
		strings.Join(words[:49], "'") + "'absent":                  0,
	} {
		out := decode[listSubmissionsOut](t, call(t, session, "search_submissions", map[string]any{"query": query}))
		if len(out.Submissions) != want {
			t.Errorf("GRD-AC22 a query of %d words that ends in %q finds %d, want %d", len(strings.Fields(query)), query[len(query)-12:], len(out.Submissions), want)
		}
	}
}
