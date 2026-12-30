package setup

import (
	"maps"
	"slices"

	"github.com/barancezayirli/formward/internal/fields"
	"github.com/barancezayirli/formward/internal/store"
)

// What a step to Twenty can be chosen from: the fields of a form, and the places of every Twenty.

// MessagesRead is how many of the latest messages name fields.
const MessagesRead = 50

// usualFields are offered where a form has not chosen which fields it accepts.
var usualFields = []string{"name", "email", "company", "message"}

// TwentyPlaces are the places that every Twenty has.
func TwentyPlaces() []string {
	return []string{store.ToName, store.ToEmail, store.ToCompany, store.ToNote}
}

// Offered are the fields of a form that can be chosen: those that it has chosen, or else the
// usual ones and those of latest, its latest messages that were let in. fits says whether there
// is room for one more beside those in sofar, which the usual ones are added to unasked but for
// being counted; nil takes every name. more says that some had no room.
func Offered(rules fields.Rules, latest []store.Submission, fits func(sofar []string, name string) bool) (all []string, more bool) {
	if !rules.Any {
		for _, f := range rules.List {
			all = append(all, f.Name)
		}
		return all, false
	}
	for _, name := range usualFields {
		if fits != nil {
			fits(all, name)
		}
		all = append(all, name)
	}
	for _, one := range latest {
		for _, name := range slices.Sorted(maps.Keys(one.Data)) {
			switch {
			case name == "" || slices.Contains(all, name):
			case fits == nil || fits(all, name):
				all = append(all, name)
			default:
				more = true
			}
		}
	}
	return all, more
}
