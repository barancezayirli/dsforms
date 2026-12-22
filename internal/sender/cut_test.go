package sender_test

import (
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/sender"
)

// Signs that typed_test.go doesn't have, at a limit of 40.
func TestCutKeepsASignWhole(t *testing.T) { // GRD-AC20
	t.Parallel()
	w := func(n int) string { return strings.Repeat("w", n) }
	flag := "\U0001F1F3\U0001F1F4"
	for what, tt := range map[string]struct{ in, want string }{
		"the flag of England":           {w(38) + "\U0001F3F4\U000E0067\U000E0062\U000E0065\U000E006E\U000E0067\U000E007F", w(38) + "…"},
		"a Korean letter in parts":      {w(38) + "\u1112\u1161\u11AB", w(38) + "…"},
		"two Hindi letters joined":      {w(38) + "\u0915\u094D\u0937", w(38) + "…"},
		"32 parts to step back over":    {w(8) + "a" + strings.Repeat("\u0301", 40), w(8) + "…"},
		"33 parts":                      {w(7) + "a" + strings.Repeat("\u0301", 40), w(7) + "a" + strings.Repeat("\u0301", 32) + "…"},
		"32 half flags before the half": {w(9) + strings.Repeat(flag, 20), w(9) + strings.Repeat(flag, 15) + "…"},
		"more than 32 half flags":       {w(5) + strings.Repeat(flag, 20), w(5) + strings.Repeat(flag, 17) + "\U0001F1F3…"},
		"a blank before the end":        {w(39) + " more", w(39) + "…"},
	} {
		if got := sender.Cut(tt.in, 40); got != tt.want {
			t.Errorf("GRD-AC20 %s: %+q, want %+q", what, got, tt.want)
		}
	}
}

// T10-N3, T10-5: the start of a text for an email ends at a whole word, unless the
// word is longer than 100 characters. Blanks at the end of the text don't count.
func TestTheStartOfATextEndsAtAWholeWord(t *testing.T) {
	t.Parallel()
	w := func(n int) string { return strings.Repeat("w", n) }
	family := "\U0001F469\u200d\U0001F469\u200d\U0001F467"
	for what, tt := range map[string]struct {
		in, want string
		cut      bool
	}{
		"shorter":                        {"one\r\n two ", "one\r\n two", false},
		"as long":                        {"one " + w(196), "one " + w(196), false},
		"as long, and a line break":      {"one " + w(196) + "\r\n", "one " + w(196), false},
		"as long, and many blanks":       {"one " + w(196) + strings.Repeat("\u00a0\t\n", 200), "one " + w(196), false},
		"nothing but blanks":             {strings.Repeat(" \n", 300), "", false},
		"one more":                       {w(150) + " " + w(50), w(150), true},
		"a word that ends at the limit":  {w(150) + " " + w(49) + " more", w(150) + " " + w(49), true},
		"blanks around the limit":        {w(190) + strings.Repeat("\n", 20) + "more", w(190), true},
		"a word of 100 is kept whole":    {"kept " + w(95) + " " + w(100), "kept " + w(95), true},
		"a word of 101 with 100 before":  {w(99) + " " + w(101), w(99) + " " + w(100), true},
		"a word of 300":                  {w(300), w(200), true},
		"a long word, at a whole sign":   {w(198) + family + w(100), w(198), true},
		"accents count as one character": {strings.Repeat("ğ", 199) + " ğ", strings.Repeat("ğ", 199), true},
	} {
		if got, cut := sender.Excerpt(tt.in, 200); strings.TrimRight(got, " \r\n\t\u00a0") != tt.want || cut != tt.cut {
			t.Errorf("T10-N3 %s: %d characters, cut %v: %+q, want %+q, cut %v", what, len([]rune(got)), cut, got, tt.want, tt.cut)
		}
	}
}
