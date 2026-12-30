package setup

import (
	"regexp"
	"strings"

	"github.com/barancezayirli/formward/internal/sender"
)

// A text that an agent sets is read by visitors and stands in emails to them, where no person
// has seen it first. So it has no address and no link in it.

// noAddresses is said of a text that has one.
const noAddresses = "Leave out addresses and links: a person can add one on the page." // not drawn

var (
	// scheme is how a link begins, also one with a single slash.
	scheme = regexp.MustCompile(`(?i)\b(?:https?|ftps?|mailto|tel|file|data|javascript):\S|://|\bwww\.`)
	// domain is a name of a server: labels with dots, of which the last is a word of two letters
	// or more, so that "3.50", "e.g." and "at last..." are none.
	domain = regexp.MustCompile(`(?:[\p{L}\p{N}_-]+\.)+(?:\p{L}{2,}|(?i:xn--)[\p{L}\p{N}-]+)`)
	// ipAddress is four numbers with dots.
	ipAddress = regexp.MustCompile(`\b(?:\d{1,3}\.){3}\d{1,3}\b`)
	// otherDot is a full stop of East Asian writing between two Latin letters, which a browser
	// reads as the dot of a name.
	otherDot = regexp.MustCompile(`([A-Za-z0-9-])[。｡．]([A-Za-z])`)
)

// hasAddress says whether a reader, or their mail program, would find an address or a link in a
// text. Signs that nobody sees and wide letters make no other of one.
func hasAddress(text string) bool {
	plain := strings.Map(func(r rune) rune {
		switch {
		case sender.Unseen(r):
			return -1
		case r >= '！' && r <= '～':
			return r - 0xFEE0
		}
		return r
	}, text)
	plain = otherDot.ReplaceAllString(plain, "$1.$2")
	return scheme.MatchString(plain) || domain.MatchString(plain) || ipAddress.MatchString(plain)
}

// NoAddresses says what is wrong with texts that an agent sets, at the field "words": an address
// or a link in one of them.
func NoAddresses(texts ...string) []Mistake {
	for _, one := range texts {
		if hasAddress(one) {
			return []Mistake{{"words", noAddresses}}
		}
	}
	return nil
}
