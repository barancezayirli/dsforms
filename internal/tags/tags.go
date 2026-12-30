// Package tags says what a tag on a message may be, whoever puts it there. It reads and writes
// nothing.
package tags

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Longest is how many letters, digits, blanks and signs a tag has at most.
const Longest = 40

// signs are the characters of a tag that are no letter, digit or blank.
const signs = "-_/&.'"

// Tag is one that may be put on a message.
type Tag struct {
	Key  string // by which it is kept and compared: the name in small letters
	Name string // as it is shown, each row of blanks as one
}

// Refusal says why a name is no tag, as a sentence for whoever typed it. It has nothing of what
// they typed.
type Refusal string

func (r Refusal) Error() string { return string(r) }

var (
	errEmpty   = Refusal("A tag needs at least one letter or digit.")
	errLong    = Refusal(fmt.Sprintf("A tag has %d characters at most.", Longest))
	errLetters = Refusal("A tag has only letters, digits, blanks and - _ / & . ' in it.")
)

// Clean is the tag that somebody typed. The error is a Refusal.
func Clean(name string) (Tag, error) {
	shown := joined(name)
	switch {
	case shown == "":
		return Tag{}, errEmpty
	case !utf8.ValidString(shown) || !seen(shown):
		return Tag{}, errLetters
	case utf8.RuneCountInString(shown) > Longest:
		return Tag{}, errLong
	}
	return Tag{Key: strings.ToLower(shown), Name: shown}, nil
}

// Key is what the tag of this name is kept by, also where no tag can have the name.
func Key(name string) string { return strings.ToLower(joined(name)) }

// joined is a name without the blanks at its ends, and each row of them as one. A blank is the
// space alone: a line break or a tabulator stays, and is refused.
func joined(name string) string {
	return strings.Join(strings.FieldsFunc(name, func(r rune) bool { return r == ' ' }), " ")
}

// seen says whether every character of a name is one that a tag has, and that somebody sees: a
// mark stands on a letter or a digit.
func seen(name string) bool {
	onLetter := false
	for _, r := range name {
		switch {
		case unicode.In(r, unicode.Other_Default_Ignorable_Code_Point, unicode.Variation_Selector):
			return false
		case unicode.IsMark(r):
			if !onLetter {
				return false
			}
		case unicode.IsLetter(r), unicode.IsDigit(r):
			onLetter = true
		case r == ' ', strings.ContainsRune(signs, r):
			onLetter = false
		default:
			return false
		}
	}
	return true
}
