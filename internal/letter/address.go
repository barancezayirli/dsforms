package letter

import (
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/barancezayirli/formward/internal/sender"
)

// A name is whatever a stranger typed, and an email program makes a link of what
// looks like an address. So there is no list of endings: a name with an address
// in it is left out, and in any other no dot is left between two words.

const (
	nonJoiner = '\u200c'
	joiner    = '\u200d'
	selector  = '\ufe0f' // makes a picture of a sign
	blackFlag = '\U0001F3F4'
)

// flagLetter says that r is one of the letters of a flag, such as England's.
func flagLetter(r rune) bool { return r >= 0xE0020 && r <= 0xE007F }

// visible is a name without what nobody sees. What is part of a word or of a
// picture that is seen stays: the joiners between letters or emoji, the selector
// behind a sign, and the letters of a flag.
func visible(name string) string {
	in := []rune(name)
	// next[i] is the first character from i on that is seen by itself.
	next := make([]rune, len(in)+1)
	for i := len(in) - 1; i >= 0; i-- {
		if next[i] = next[i+1]; !sender.Unseen(in[i]) {
			next[i] = in[i]
		}
	}
	joins := func(r rune) bool { return unicode.In(r, unicode.L, unicode.M, unicode.S) }
	var out strings.Builder
	var last rune // the last character that is seen by itself
	flag := false // in the letters of a flag
	for i, r := range in {
		flag = flagLetter(r) && (flag || i > 0 && in[i-1] == blackFlag)
		switch {
		case !sender.Unseen(r):
			last = r
		case r == joiner || r == nonJoiner:
			if !joins(last) || !joins(next[i]) {
				continue
			}
		case r == selector:
			keycap := strings.ContainsRune("0123456789#*", last) && next[i] == '\u20e3'
			if !keycap && !unicode.IsSymbol(last) && !strings.ContainsRune("‼⁉〰〽", last) {
				continue
			}
		case !flag:
			continue
		}
		out.WriteRune(r)
	}
	return out.String()
}

var www = regexp.MustCompile(`(?i)www[` + sender.Dots + `]`)

// holdsAddress says whether a text holds something that leads somewhere: an
// address with a scheme or an "@", one with "www.", or a dot with a lower-case
// letter or a digit behind it and a word before it.
func holdsAddress(s string) bool {
	r := slices.DeleteFunc([]rune(s), sender.Hidden)
	seen := string(r)
	if strings.Contains(seen, "://") || strings.Contains(seen, "@") || www.MatchString(seen) {
		return true
	}
	inWord := func(c rune) bool { return unicode.In(c, unicode.L, unicode.M, unicode.Nd) || c == '-' || c == '_' }
	for i := 1; i+1 < len(r); i++ {
		if strings.ContainsRune(sender.Dots, r[i]) && inWord(r[i-1]) && (unicode.IsLower(r[i+1]) || unicode.IsDigit(r[i+1])) {
			return true
		}
	}
	return false
}

// apartAtDots puts a blank behind each dot that a letter, number, accent or symbol
// follows, so that "Dr.Who" reads "Dr. Who" and is no address.
func apartAtDots(s string) string {
	var out strings.Builder
	dot := false
	for _, r := range s {
		if dot && unicode.In(r, unicode.L, unicode.N, unicode.M, unicode.S) {
			out.WriteByte(' ')
		}
		if !sender.Hidden(r) {
			dot = strings.ContainsRune(sender.Dots, r)
		}
		out.WriteRune(r)
	}
	return out.String()
}

// quotesAway has no sign in a name that would end the quotes it stands in, and no address
// that an email program makes a link of.
var quotesAway = strings.NewReplacer("“", "'", "”", "'", "„", "'", "‟", "'",
	`"`, "'", "＂", "'", "«", "'", "»", "'", "❝", "'", "❞", "'", "〝", "'", "〞", "'", "〟", "'", "://", ": //", "@", " @ ")

// NameInASentence is a name that somebody gave, as it can stand between “ and ” in a
// sentence of an email that others get: one line of what can be seen, with no quotes of
// these and nothing that is made a link of.
func NameInASentence(name string) string {
	return apartAtDots(quotesAway.Replace(visible(strings.Join(strings.Fields(name), " "))))
}
