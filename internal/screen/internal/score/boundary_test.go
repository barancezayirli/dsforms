package score

import (
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/sender"
)

func truncateMatch(s string) string { return sender.Head(s, maxMatchRunes) }

// The tests here pin boundaries a mutation sweep found unguarded: flipping the
// comparison at each one kept the whole suite green. A heuristic whose threshold
// nothing asserts can be retuned by accident, and these decide whether a real
// submission is held.

func TestTruncateMatchBoundary(t *testing.T) {
	t.Parallel()
	// The stored match text is submitter-controlled and shown to the operator,
	// so the cut is a real boundary, not decoration.
	for _, n := range []int{maxMatchRunes - 1, maxMatchRunes, maxMatchRunes + 1} {
		in := strings.Repeat("a", n)
		got := truncateMatch(in)
		want := n
		if n > maxMatchRunes {
			want = maxMatchRunes
		}
		if len([]rune(got)) != want {
			t.Errorf("truncateMatch(%d runes) kept %d, want %d", n, len([]rune(got)), want)
		}
		if n <= maxMatchRunes && got != in {
			t.Errorf("truncateMatch altered a value at or under the limit (%d runes)", n)
		}
	}

	t.Run("cuts on runes, not bytes", func(t *testing.T) {
		t.Parallel()
		// Every rune here is multi-byte; a byte-wise cut would split one.
		in := strings.Repeat("é", maxMatchRunes+10)
		got := truncateMatch(in)
		if len([]rune(got)) != maxMatchRunes {
			t.Errorf("kept %d runes, want %d", len([]rune(got)), maxMatchRunes)
		}
		if !isValidUTF8(got) {
			t.Error("truncation split a multi-byte character")
		}
	})

	t.Run("T58 cuts between what a reader sees as signs", func(t *testing.T) {
		t.Parallel()
		for before, sign := range map[int]string{maxMatchRunes - 1: "e\u0301", maxMatchRunes - 3: "👩\u200d👩\u200d👧", maxMatchRunes - 2: "x🇩🇪"} {
			start := strings.Repeat("a", before)
			want := start
			if sign[0] == 'x' {
				want += "x"
			}
			if got := truncateMatch(start + sign + " and more"); got != want {
				t.Errorf("T58 of %d letters and %+q this keeps %+q", before, sign, got[min(len(got), before):])
			}
		}
	})
}

func isValidUTF8(s string) bool {
	for _, r := range s {
		if r == '�' {
			return false
		}
	}
	return true
}

func TestGibberishAloneNeverHolds(t *testing.T) {
	t.Parallel()
	// The check is wrong about a real name now and then: up to 2 in 100 (GRD-AC52).
	// spam.go compensates by weighting the signal at half the threshold.
	//
	// So the invariant worth pinning is that being wrong about one name cannot
	// cost a real submission. A mutation to the weight, or to the boundary that
	// decides how many fields flag, has to fail here.
	score, signals := asks(map[string]string{"name": "Gfngfxr"})
	if len(signals) != 1 || signals[0].Check != CheckGibberish {
		t.Fatalf("the signals of a random name are %+v, want one, gibberish", signals)
	}
	if score >= DefaultThreshold {
		t.Errorf("a single gibberish hit scored %d, at or above the threshold of %d — "+
			"one misjudged name would now quarantine a real submission",
			score, DefaultThreshold)
	}

	// Two independently-flagged fields is the case the weighting does intend to
	// hold, so the compensation must not be so generous that nothing ever does.
	twoScore, _ := asks(map[string]string{"name": "xkcdqwrtplm", "note": "zzzxqjvbn"})
	if twoScore <= score {
		t.Errorf("two gibberish fields scored %d, not more than one field's %d", twoScore, score)
	}
}

func TestGibberishSkipsNonLatinScripts(t *testing.T) {
	t.Parallel()
	// The Latin-ratio guard exists so Cyrillic, CJK and Arabic names are not
	// flagged as synthetic. Its boundary decides whose name gets quarantined.
	for _, s := range []string{
		"Иван Петров",
		"田中太郎",
		"محمد عبدالله",
	} {
		if _, random := randomIn(s); random {
			t.Errorf("%q was flagged as gibberish — a real name in a non-Latin script", s)
		}
	}
}
