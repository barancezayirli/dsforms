package handler

import (
	"slices"
	"strings"
	"unicode"

	"github.com/barancezayirli/formward/internal/sender"
	"github.com/barancezayirli/formward/internal/setup"
)

// An address that somebody else chose, as it is read by whoever is asked about it: as it is
// called. The name of its server is in the letters of a computer, so that a foreign letter shows
// as one, its path and query are escaped as they are sent, and no sign turns a text round or
// takes no room.

// readableAddress is a web or email address as it is shown (setup.Readable).
var readableAddress, escaped = setup.Readable, setup.Escaped

// mostLetters is how many foreign signs of an address are named.
const mostLetters = 5

// otherLetters says which signs an email address has before its "@" that are no plain sign of a
// keyboard from a to z: a foreign or a wide letter or digit, an accent, a sign that nobody sees.
// Each stands once, and one that can't be seen as it is sent. It is "" where there is none. Such a
// sign can pass for another, or for none.
func otherLetters(address string) string {
	at := strings.LastIndex(address, "@")
	if at < 0 || strings.Contains(address, "://") {
		return ""
	}
	var found []string
	for _, r := range address[:at] {
		if r >= ' ' && r < 0x7f {
			continue
		}
		sign := string(r)
		if !unicode.IsGraphic(r) || unicode.IsSpace(r) || unicode.IsMark(r) || sender.Unseen(r) {
			sign = escaped(sign)
		}
		if !slices.Contains(found, sign) && len(found) < mostLetters {
			found = append(found, sign)
		}
	}
	if found == nil {
		return ""
	}
	return hasOtherLetters + strings.Join(found, ", ")
}

// withLetters is a sentence about an address, with that line after it.
func withLetters(said, address string) string {
	if line := otherLetters(address); line != "" {
		return said + " " + line + "."
	}
	return said
}
