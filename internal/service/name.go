package service

import (
	"errors"
	"strings"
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

// seen is what an email program would show of a text.
func seen(text string) string {
	return strings.Map(func(r rune) rune {
		if sender.Hidden(r) {
			return -1
		}
		return r
	}, text)
}

// ReadName is the name of an organization as it is kept: without the blanks at its ends.
// Everything that takes one asks it, as our emails carry the name.
func ReadName(typed string) (string, error) {
	name := sender.TrimBlank(typed)
	shown := seen(name) // judged too
	switch {
	case !utf8.ValidString(name) || strings.ContainsFunc(name, sender.BreaksOrTurns):
		return "", ErrNameIsHidden
	case sender.Blank(shown):
		return "", ErrNoName
	case utf8.RuneCountInString(name) > longestName*signsInALetter || sender.Letters(name) > longestName:
		return "", ErrLongName
	case sender.MailLinks(name) || sender.MailLinks(shown):
		return "", ErrNameIsALink
	}
	return name, nil
}
