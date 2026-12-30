package service

import (
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/barancezayirli/formward/internal/sender"
)

// longestReason is as long as a reason is told, in signs.
const longestReason = 500

// Why a reason can't be told to the owners of an organization. Each is told as it is to whoever wrote the reason, and
// repeats nothing of it.
var (
	ErrReasonLink   = errors.New("the reason has a link, an address or a domain in it, and it goes into an email of ours")
	ErrReasonHidden = errors.New("the reason has signs in it that nobody sees")
	ErrReasonLong   = errors.New("the reason is too long")
)

// ReasonToTell is a reason as the owners of an organization are told it, without the blanks around it, or why they can't
// be: ErrNoReason or one of these. Every way to suspend asks it.
func ReasonToTell(typed string) (string, error) {
	why := sender.TrimBlank(typed)
	shown := seen(why) // judged too
	switch {
	case sender.Blank(shown):
		return "", ErrNoReason
	case utf8.RuneCountInString(why) > longestReason:
		return "", ErrReasonLong
	// A line break is nothing hidden. A sign that turns the direction is one of those that nobody sees.
	case !utf8.ValidString(why) || strings.ContainsFunc(why, func(r rune) bool { return !unicode.IsSpace(r) && sender.Hidden(r) }):
		return "", ErrReasonHidden
	case link.MatchString(why) || link.MatchString(shown):
		return "", ErrReasonLink
	}
	return why, nil
}
