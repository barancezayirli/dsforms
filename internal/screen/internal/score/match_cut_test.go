package score

import (
	"strings"
	"testing"
)

// TestWhatIsKeptOfAMatchEndsBetweenSigns: the text that is kept beside a reason has at most maxMatchRunes, as it
// stands, and is not said to go on.
func TestWhatIsKeptOfAMatchEndsBetweenSigns(t *testing.T) { // D4 of the end of phase 5, T58
	t.Parallel()
	link := "http://zz.example/"
	upTo := func(n int) string { return link + strings.Repeat("a", n-len(link)) }
	for value, want := range map[string]string{
		upTo(maxMatchRunes):                                upTo(maxMatchRunes),
		upTo(maxMatchRunes + 1):                            upTo(maxMatchRunes),
		upTo(maxMatchRunes-1) + "e\u0301 and more":         upTo(maxMatchRunes - 1),
		upTo(maxMatchRunes-3) + "👩\u200d👩\u200d👧 and more": upTo(maxMatchRunes - 3),
	} {
		_, signals := DetailFields(map[string]string{"name": value}, nil, nil)
		got := ""
		for _, one := range signals {
			if one.Check == CheckURLInName {
				got = one.Match
			}
		}
		if got != want {
			t.Errorf("T58 of the name %+q is kept %+q, want %+q", value, got, want)
		}
	}
}

// TestWhatIsKeptOfRandomLettersIsCutAlike, which is the other text that is kept.
func TestWhatIsKeptOfRandomLettersIsCutAlike(t *testing.T) { // D4 of the end of phase 5, T58
	t.Parallel()
	random := strings.Repeat("xQzKvWpJtRbNmGhD", maxMatchRunes/16+2)
	_, signals := DetailFields(map[string]string{"message": random}, nil, nil)
	for _, one := range signals {
		if one.Check != CheckGibberish {
			continue
		}
		if want := string([]rune(random)[:maxMatchRunes]); one.Match != want && one.Match != strings.ToLower(want) {
			t.Errorf("T58 of %q is kept %q, want %q", random, one.Match, want)
		}
		return
	}
	t.Fatalf("%q is not taken for random letters, so this tests nothing: %+v", random, signals)
}
