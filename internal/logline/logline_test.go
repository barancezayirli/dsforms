package logline

import "testing"

func TestIDGivesBackOnlyAnIDOfOurForm(t *testing.T) { // ORG-AC34
	t.Parallel()
	const ours, none = "0a0a0a0a-0a0a-4a0a-8a0a-000000000001", "(no id of ours)"
	for id, want := range map[string]string{
		ours: ours, "": none, "zz@asked.example": none, "0a0a0a0a0a0a4a0a8a0a000000000001": none,
		"urn:uuid:" + ours: none, "{" + ours + "}": none, ours + "\n": none, "zz@asked.example.zz@asked.examples": none,
	} {
		if got := ID(id); got != want {
			t.Errorf("ID(%q) = %q, want %q", id, got, want)
		}
	}
}
