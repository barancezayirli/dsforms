package letter

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/barancezayirli/formward/internal/sender"
)

const (
	// longestName is the most characters of a name that stands in an email to a stranger, and
	// mostDigits the most numbers in it: a phone number is no name.
	longestName = 60
	mostDigits  = 4

	lineBreaks = "\n\r\v\f\u0085\u2028\u2029"
	slashes    = "/\uff0f\u2044\u2215"
)

// Name is what of a typed name may stand in an email to a stranger, "" where that is nothing: one line
// of up to 60 characters with at most four digits, and nothing that reads as an address. No proof is
// asked that the address is one's own, so a name that says more than a name is left out whole. What is
// judged is what is sent; the blanks behind dots don't count to the length.
func Name(typed string) string {
	if strings.ContainsAny(typed, lineBreaks) {
		return ""
	}
	name := strings.Join(strings.Fields(sender.Visible(typed)), " ")
	digits := 0
	for _, r := range name {
		if unicode.IsNumber(r) {
			digits++
		}
	}
	if utf8.RuneCountInString(name) > longestName || digits > mostDigits ||
		strings.ContainsAny(name, slashes) || sender.HoldsAddress(name) {
		return ""
	}
	return apartAtDots(name)
}
