package screen

import (
	"slices"
	"testing"

	"github.com/barancezayirli/formward/internal/fields"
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

func blocks(ruleType, value string) Rule {
	return Rule{Kind: KindBlock, Type: ruleType, Value: value}
}

// TestAWordThatHasARuleIsCountedOnce: the score that a message has came with the word in it already.
func TestAWordThatHasARuleIsCountedOnce(t *testing.T) { // TAG-R5, E22, T56 W1
	t.Parallel()
	theirs := []Rule{blocks(TypeKeyword, "cheap tea"), blocks(TypeDomain, "evil.example"), blocks(TypeKeyword, "pots")}
	says := map[string]string{"message": "Cheap tea and pots"}
	for word, want := range map[string]bool{"cheap tea": false, " Cheap TEA ": false, "pots": false, "tea": true, "cheap tea and": true, "nobody": false} {
		// One word was counted, and one more reaches the line.
		if got := Caught(blocks(TypeKeyword, word), theirs, says, "", "", 5, 10); got != want {
			t.Errorf("E22 beside their own words a rule for %q would have held it: %v, want %v", word, got, want)
		}
	}
	allows := []Rule{{Kind: KindAllow, Type: TypeKeyword, Value: "cheap tea"}} // which does nothing
	if !Caught(blocks(TypeKeyword, "cheap tea"), allows, says, "", "", 5, 10) {
		t.Error("E22 a word that no block rule is for is taken for one that has a rule")
	}
}

// TestTheRuleThatDoesItAlreadyIsFound: one that is there and catches whatever the other would.
func TestTheRuleThatDoesItAlreadyIsFound(t *testing.T) { // TAG-R5, E22, T56 W1
	t.Parallel()
	word, address, domain := blocks(TypeKeyword, "cheap tea"), blocks(TypeEmail, "eve@evil.example"), blocks(TypeDomain, "spam.example")
	there := []Rule{word, address, domain, blocks(TypeKeyword, "casino"), {Kind: KindAllow, Type: TypeEmail, Value: "ada@lind.example"}, {Kind: KindAllow, Type: TypeDomain, Value: "lind.example"}}
	for _, tt := range []struct {
		tried, want Rule
	}{
		{word, word},
		{blocks(TypeKeyword, "  Cheap TEA "), word},
		{blocks(TypeKeyword, "tea"), Rule{}},
		{blocks(TypeKeyword, "very cheap tea"), Rule{}}, // which adds to the score besides
		{address, address},
		{blocks(TypeEmail, "bob@evil.example"), Rule{}},
		{blocks(TypeDomain, "evil.example"), Rule{}}, // more than the one address
		{domain, domain},
		{blocks(TypeEmail, "eve@spam.example"), domain},
		{blocks(TypeEmail, "eve@mail.spam.example"), domain},
		{blocks(TypeDomain, "mail.spam.example"), domain},
		{blocks(TypeDomain, "notspam.example"), Rule{}},
		{blocks(TypeDomain, "example"), Rule{}},
		{blocks(TypeEmail, "ada@lind.example"), Rule{}}, // an allow rule holds nobody
		{blocks(TypeDomain, "lind.example"), Rule{}},
	} {
		if got, is := ThereAlready(tt.tried, there); got != tt.want || is != (tt.want != Rule{}) {
			t.Errorf("E22 what %s %q would do is done by %+v, %v; want %+v", tt.tried.Type, tt.tried.Value, got, is, tt.want)
		}
		if got, is := ThereAlready(tt.tried, nil); is {
			t.Errorf("E22 where there is no rule %+v does it already", got)
		}
	}
}

// TestWhatIsJoinedIsTakenApartAgain: a rule is tried on each value of a field that was sent several.
func TestWhatIsJoinedIsTakenApartAgain(t *testing.T) { // D3 of the end of phase 5, TAG-R14, E22, E23
	t.Parallel()
	for _, sent := range [][]string{{"ada@lind.example", "eve@evil.example"}, {"a", "b", "c"}, {"a,b", "c"}, {" a ", "b;", "c\nd"}} {
		kept := fields.Joined(sent)
		if got, want := Pieces(kept), append([]string{kept}, sent...); !slices.Equal(got, want) {
			t.Errorf("D3 %q was sent and is kept as %q, and a rule is tried on %q, want %q", sent, kept, got, want)
		}
	}
}
