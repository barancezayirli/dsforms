// Package tags says what a tag on a message may be, whoever puts it there. It reads and writes
// nothing.
package tags

import "errors"

// Longest is how many letters, digits, blanks and signs a tag has at most.
const Longest = 40

// Tag is one that may be put on a message.
type Tag struct {
	Key  string // by which it is kept and compared: the name in small letters
	Name string // as it is shown, each row of blanks as one
}

// Clean is the tag that somebody typed. The error is a sentence for them, and has nothing of
// what they typed.
func Clean(name string) (Tag, error) {
	return Tag{}, errors.New("tags are not built yet")
}

// Key is what the tag of this name is kept by, also where no tag can have the name.
func Key(name string) string { return "" }
