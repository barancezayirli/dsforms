package service

import (
	"errors"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/barancezayirli/formward/internal/sender"
)

// What is wrong with the name of an organization.
var (
	ErrNoName       = errors.New("the name is empty")
	ErrLongName     = errors.New("the name has more than 60 letters")
	ErrNameIsALink  = errors.New("the name can be read as a web address")
	ErrNameIsHidden = errors.New("the name has a line break or a sign that nobody sees")
)

const (
	longestName = 60 // letters, as a reader sees them
	// signsInALetter bounds what one letter can be made of, on the average of a name:
	// marks are not counted, and there can be any number of them.
	signsInALetter = 8
)

// breaksOrTurns says that a character ends a line, or changes the direction of what comes
// after it: no name has one, and no email.
func breaksOrTurns(r rune) bool { return sender.Breaks(r) || unicode.Is(unicode.Bidi_Control, r) }

// link is what a mail program makes a link of in a name: an address with a scheme, one
// that begins with "www.", an "@" between letters, or a domain, which ends in two letters
// or more. "Dr. Smith", "A.B. Tools" and "Studio 2.5" are none of these.
var link = regexp.MustCompile(`(?i)://` +
	`|(?:^|[^\pL\pN\pM])www[` + sender.Dots + `]` +
	`|[\pL\pN]\pM*@[\pL\pN]` +
	`|[\pL\pN]\pM*[` + sender.Dots + `]\pL\pM*(?:\pL\pM*)+(?:[^\pL\pN\pM]|$)`)

// ReadName is the name of an organization as it is kept: without the blanks at its ends.
// Everything that takes one asks it, as our emails carry the name.
func ReadName(typed string) (string, error) {
	name := sender.TrimBlank(typed)
	// What an email program would show of it, which is judged too.
	seen := strings.Map(func(r rune) rune {
		if sender.Hidden(r) {
			return -1
		}
		return r
	}, name)
	switch {
	case !utf8.ValidString(name) || strings.ContainsFunc(name, breaksOrTurns):
		return "", ErrNameIsHidden
	case sender.Blank(seen):
		return "", ErrNoName
	case utf8.RuneCountInString(name) > longestName*signsInALetter || sender.Letters(name) > longestName:
		return "", ErrLongName
	case link.MatchString(name) || link.MatchString(seen):
		return "", ErrNameIsALink
	}
	return name, nil
}
