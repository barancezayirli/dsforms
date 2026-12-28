package store

import (
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/barancezayirli/formward/internal/dbconn"
	"github.com/barancezayirli/formward/internal/fields"
	"github.com/barancezayirli/formward/internal/sender"
)

// UsualTrap is fields.UsualTrap, which a new form has.
const UsualTrap = fields.UsualTrap

// FieldRules is which fields a form accepts, all of one moment. What can't be read, or is not
// whole, is an error, and never as if any field were accepted. Returns ErrNotFound if no form with
// the given ID exists.
func (s *Store) FieldRules(form string) (fields.Rules, error) {
	rules, _, err := accepting(s.conn(), form)
	return rules, err
}

// Accepting is FieldRules and the name of the form's trap, both of the same moment: a message is
// judged by one of each that were saved together.
func (s *Store) Accepting(form string) (fields.Rules, string, error) {
	return accepting(s.conn(), form)
}

// FieldRules is Store.FieldRules at this moment.
func (w *Whole) FieldRules(form string) (fields.Rules, error) {
	rules, _, err := accepting(w.tx, form)
	return rules, err
}

// fieldRow is a form beside one of its chosen fields, or beside none.
type fieldRow struct {
	chosen   bool
	trap     string
	name     any // nil where there is no field
	kind     sql.NullString
	required sql.NullBool
}

// accepting reads in one statement, which sees one moment.
func accepting(q dbconn.Querier, form string) (rules fields.Rules, trap string, err error) {
	rows, err := dbconn.All(q, func(sc dbconn.RowScanner) (r fieldRow, err error) {
		return r, sc.Scan(&r.chosen, &r.trap, &r.name, &r.kind, &r.required)
	}, `SELECT f.chosen_fields, f.trap, ff.name, ff.kind, ff.required
		FROM forms f LEFT JOIN form_fields ff ON ff.form_id = f.id
		WHERE f.id = ? ORDER BY ff.place`, form)
	if err != nil {
		return fields.Rules{}, "", fmt.Errorf("fields of form: %w", err)
	}
	if len(rows) == 0 {
		return fields.Rules{}, "", fmt.Errorf("fields of form: %w", ErrNotFound)
	}
	rules.Any, trap = !rows[0].chosen, rows[0].trap
	for _, r := range rows {
		if r.name == nil {
			continue
		}
		name, isText := r.name.(string)
		kind := fields.Kind(r.kind.String)
		if !isText || !slices.Contains(fields.Kinds, kind) || !r.required.Valid {
			return fields.Rules{}, "", errors.New("fields of form: a chosen field is damaged")
		}
		rules.List = append(rules.List, fields.Field{Name: name, Kind: kind, Required: r.required.Bool})
	}
	if !rules.Any && len(rules.List) == 0 {
		return fields.Rules{}, "", errors.New("fields of form: only the chosen ones are accepted, and there are none")
	}
	return rules, trap, nil
}

// SaveFields has a form accept what rules say, and names its trap: the one way to save them,
// judged and written in one write. Names are stored without blanks around them. Where
// fields.Check refuses, nothing is saved and the error is a fields.Mistakes. With Any the list is
// kept beside it for later, unless it has mistakes: then the stored one stays. Returns
// ErrNotFound if no form with the given ID exists.
func (s *Store) SaveFields(form string, rules fields.Rules, trap string) error {
	trap = sender.TrimBlank(trap)
	rules.List = slices.Clone(rules.List)
	for i := range rules.List {
		rules.List[i].Name = sender.TrimBlank(rules.List[i].Name)
	}
	return s.write("save fields", func(tx *sql.Tx) error {
		var was string
		if err := tx.QueryRow("SELECT trap FROM forms WHERE id = ?", form).Scan(&was); errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		// Only a new name is held against the messages: under the one that it has nothing is kept.
		filled := false
		if trap != was && trap != UsualTrap {
			var err error
			if filled, err = filledIn(tx, form, trap); err != nil {
				return err
			}
		}
		mistakes := fields.Check(rules, trap, filled)
		if mistakes.Refused() {
			if mistakes.Any {
				mistakes.Rows, mistakes.List = nil, ""
			}
			return mistakes
		}
		if _, err := tx.Exec("UPDATE forms SET chosen_fields = ?, trap = ? WHERE id = ?", !rules.Any, trap, form); err != nil {
			return err
		}
		if mistakes.KeepStored() {
			return nil
		}
		if _, err := tx.Exec("DELETE FROM form_fields WHERE form_id = ?", form); err != nil {
			return err
		}
		for i, f := range rules.List {
			if _, err := tx.Exec("INSERT INTO form_fields (form_id, place, name, kind, required) VALUES (?, ?, ?, ?, ?)",
				form, i+1, f.Name, f.Kind, f.Required); err != nil {
				return err
			}
		}
		return nil
	})
}

// FieldFilledIn says that an accepted message of a form has a field of this name filled in, by
// the key that fields.Rules.Judge goes by.
func (s *Store) FieldFilledIn(form, name string) (bool, error) {
	filled, err := filledIn(s.conn(), form, name)
	if err != nil {
		return false, fmt.Errorf("field filled in: %w", err)
	}
	return filled, nil
}

// blanks are the characters of sender.IsBlank, for SQLite, which knows the space alone.
var blanks = func() string {
	var b strings.Builder
	for r := range rune(0x10000) {
		if sender.IsBlank(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}()

// filledIn reads the names once each, and no message into the program.
func filledIn(q dbconn.Querier, form, name string) (found bool, err error) {
	err = dbconn.Each(q, dbconn.Text, func(key string) error {
		found = found || fields.Same(key, name)
		return nil
	}, "SELECT DISTINCT j.key FROM submissions s, json_each(s.data) j WHERE s.form_id = ? AND s.is_held = ? AND trim(j.value, ?) <> ''",
		form, stateInbox, blanks)
	return found, err
}

// LackedByLast are the required fields that the last accepted message of a form does not have at
// all, by the owner's names: the form on the website may not have them.
func (s *Store) LackedByLast(form string) ([]string, error) {
	rules, err := s.FieldRules(form)
	if err != nil {
		return nil, fmt.Errorf("lacked by the last message: %w", err)
	}
	last, err := s.ListSubmissionsPaged(form, 1, 0)
	if err != nil {
		return nil, fmt.Errorf("lacked by the last message: %w", err)
	}
	if len(last) == 0 {
		return nil, nil
	}
	return rules.Lacking(last[0].Data), nil
}
