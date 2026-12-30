package letter

import (
	"strings"
	"unicode"

	"github.com/barancezayirli/formward/internal/sender"
)

// A name is whatever a stranger typed, and an email program makes a link of what
// looks like an address. So there is no list of endings: a name with an address
// in it is left out, and in any other no dot is left between two words.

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
	return apartAtDots(quotesAway.Replace(sender.Visible(strings.Join(strings.Fields(name), " "))))
}
