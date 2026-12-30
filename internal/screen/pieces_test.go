package screen

import (
	"slices"
	"testing"
)

// TestAKeptValueIsTriedWholeAndByItsPieces: a rule for one address finds it among several, and a rule for the whole
// value still does.
func TestAKeptValueIsTriedWholeAndByItsPieces(t *testing.T) { // TAG-R5, E22, E23
	t.Parallel()
	for kept, want := range map[string][]string{
		"eve@evil.example": {"eve@evil.example"},
		"ada@lind.example, eve@evil.example, bob@lind.example": {"ada@lind.example, eve@evil.example, bob@lind.example", "ada@lind.example", "eve@evil.example", "bob@lind.example"},
		"a,b":    {"a,b"}, // nobody joins them so
		"Hi, Bo": {"Hi, Bo", "Hi", "Bo"},
		"":       {""},
	} {
		if got := Pieces(kept); !slices.Equal(got, want) {
			t.Errorf("E22 %q is tried as %q, want %q", kept, got, want)
		}
	}
}

// TestAWordThatTheFilterCountsItselfIsKnown: a rule for one adds nothing to any message. The words are those of the
// spam filter's design; any other word adds something, also one that has such a word in it or is a part of one.
func TestAWordThatTheFilterCountsItselfIsKnown(t *testing.T) { // TAG-R5, E22, T56
	t.Parallel()
	for typed, want := range map[string]bool{
		"backlinks": true, "casino": true, "seo service": true,
		"  Backlinks ": true, "SEO Service": true, "\tCASINO\n": true,
		"cheap backlinks": false, "casinos": false, "backlink": false, "seo": false, "seo  service": false,
		"tea": false, "cheap tea": false,
	} {
		word, err := NewRule(KindBlock, TypeKeyword, typed)
		if err != nil {
			t.Fatal(err)
		}
		r := Rule{Kind: KindBlock, Type: TypeKeyword, Value: word}
		if got := CountsAlready(r); got != want {
			t.Errorf("E22 that the filter counts %q itself is %v, want %v", typed, got, want)
		}
		// A message that says nothing else, at a line that one word is enough for.
		if adds := Caught(r, nil, map[string]string{"message": word}, "", "", MaxThreshold, MinThreshold); adds == want {
			t.Errorf("E22 a rule for %q adds to a message that has it: %v, and the filter counts it itself: %v", typed, adds, want)
		}
		if raw := (Rule{Kind: KindBlock, Type: TypeKeyword, Value: typed}); CountsAlready(raw) != want {
			t.Errorf("E22 as it is typed, that the filter counts %q itself is %v, want %v", typed, !want, want)
		}
	}
	for _, r := range []Rule{{Kind: KindBlock, Type: TypeDomain, Value: "casino"}, {Kind: KindBlock, Type: TypeEmail, Value: "casino"}, {}} {
		if CountsAlready(r) {
			t.Errorf("E22 %+v is no rule for a word, and the filter is said to count it", r)
		}
	}
}
