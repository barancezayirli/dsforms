package store

import (
	"errors"
	"time"
)

// The tags on messages, and what they have a step do (designs/phase-5-tags-and-agents.md §2, E1 to E7).

// MaxTags is how many tags a message has at most.
const MaxTags = 10

// What a tag is refused for, beside what internal/tags says of its name. Each is a sentence for
// whoever put it there. A message that is not there, or waits, is ErrSubmissionGone.
var (
	ErrTagHeld  = errors.New("tags are not built yet")
	ErrTagsFull = errors.New("tags are not built yet")
)

// Tagged is a tag on a message, in the spelling that the form had first.
type Tagged struct {
	Key, Name string
	ByAgent   bool
	At        time.Time
}

// TagCount is how many messages in the inbox of a form have a tag.
type TagCount struct {
	Key, Name string
	Count     int
}

// TagFilter is which messages a list has, by their tags. The zero one has every message.
type TagFilter struct {
	Key  string // those with this tag
	None bool   // those without any
}

var errNotBuilt = errors.New("tags are not built yet")

// Tag puts a tag on a message in the inbox, and has the steps for it wait, in one write. added is
// false where it was there already, and then nothing changes. Whoever calls it notes that a step
// waits before, and tells the runner afterwards.
func (s *Store) Tag(submissionID, name string, byAgent bool, now time.Time) (added bool, err error) {
	return false, errNotBuilt
}

// Untag takes a tag off a message in the inbox. What still waits because of it is left out.
func (s *Store) Untag(submissionID, name string, now time.Time) (gone bool, err error) {
	return false, errNotBuilt
}

// TagsOf is the tags of each of these messages that has any, in the order they were put there.
func (s *Store) TagsOf(ids []string) (map[string][]Tagged, error) { return nil, errNotBuilt }

// TagCounts is the tags in the inbox of a form, the one on the most messages first, and then by key.
func (s *Store) TagCounts(formID string) ([]TagCount, error) { return nil, errNotBuilt }

// What is said of a step that waits for a person.
var (
	// ErrStepWaits says that only TurnOn turns it on.
	ErrStepWaits = errors.New("the step waits until a person turns it on")
	// ErrStepChanged says that the step is another by now than the one that was shown.
	ErrStepChanged = errors.New("the step was changed in the meantime")
)

// TurnOn is a person who turns on a step that waits, as it was shown to them: ErrStepChanged where
// it does something else by now. turned is false where it waits no more, and nothing changes.
func (s *Store) TurnOn(shown Step) (turned bool, err error) { return false, errNotBuilt }
