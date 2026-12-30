package setup

import (
	"github.com/barancezayirli/formward/internal/sender"
	"github.com/barancezayirli/formward/internal/tags"
)

// RunFor is for which messages a step runs, as it was chosen and typed: the key of the tag, or ""
// for every message. What stands in the field counts only where a tag is asked for. What is wrong
// stands at the field "tag".
func RunFor(tagged bool, typed string) (tag string, wrong []Mistake) {
	if !tagged {
		return "", nil
	}
	if sender.Blank(typed) {
		return "", []Mistake{{"tag", noTagTyped}}
	}
	clean, err := tags.Clean(typed)
	if err != nil {
		return "", []Mistake{{"tag", err.Error()}}
	}
	return clean.Key, nil
}
