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
