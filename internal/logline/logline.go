// Package logline is what a line of the log may name of what came from outside.
package logline

import "github.com/google/uuid"

// ID is how a line of the log names an id that came with a request and that nothing was
// found by yet: as it is where it has the form of our ids, a UUID with its dashes, and
// otherwise not at all, since it can be anything that somebody typed.
func ID(id string) string {
	if len(id) == 36 && uuid.Validate(id) == nil {
		return id
	}
	return "(no id of ours)"
}
