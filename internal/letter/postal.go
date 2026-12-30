package letter

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/barancezayirli/formward/internal/sender"
)

// A postal address at the foot of an email to a waitlist holds so many lines and so many
// characters at most.
const (
	PostalLines   = 6
	PostalLongest = 300
)

// Postal is a typed postal address as it is kept: with "\n" between its lines, without what is
// blank at its ends, and else as typed. wrong is a sentence for whoever typed it, "" where the
// address is good; then there is no address.
func Postal(typed string) (address, wrong string) {
	address = sender.TrimBlank(strings.ReplaceAll(typed, "\r\n", "\n"))
	lines := strings.Split(address, "\n")
	// A tab is a blank like another, and every other sign that ends a line is refused.
	unshown := func(r rune) bool { return r != '\n' && r != '\t' && sender.Breaks(r) }
	switch {
	case address == "":
		return "", "Type the address people can write to."
	case strings.ContainsFunc(address, unshown), sender.Visible(address) != address:
		return "", "The address has a character that can't be shown. Type it again."
	case slices.ContainsFunc(lines, sender.Blank):
		return "", "Leave no empty line in the address."
	case len(lines) > PostalLines:
		return "", fmt.Sprintf("The address has too many lines: at most %d.", PostalLines)
	case utf8.RuneCountInString(address) > PostalLongest:
		return "", fmt.Sprintf("The address is too long: at most %d characters.", PostalLongest)
	case sender.HoldsLink(address):
		return "", "Leave out links and email addresses. If there is none, put a space after each dot or colon."
	}
	return address, ""
}
