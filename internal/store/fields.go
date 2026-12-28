package store

import "github.com/barancezayirli/formward/internal/fields"

// UsualTrap is the name of the field that people don't see, until somebody renames it.
const UsualTrap = "_honeypot"

// FieldRules is which fields a form accepts, all of one moment. What can't be read, or is not
// whole, is an error, and never as if any field were accepted. Returns ErrNotFound if no form with
// the given ID exists.
func (s *Store) FieldRules(form string) (fields.Rules, error) { panic("todo") }

// SaveFields has a form accept what rules say, and names its trap, in one write. With Any the list
// is kept beside it for later. Returns ErrNotFound if no form with the given ID exists.
func (s *Store) SaveFields(form string, rules fields.Rules, trap string) error { panic("todo") }
