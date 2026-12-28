package store

import (
	"database/sql"
	"errors"
	"fmt"
	"slices"

	"github.com/barancezayirli/formward/internal/dbconn"
	"github.com/barancezayirli/formward/internal/fields"
)

// UsualTrap is the name of the field that people don't see, until somebody renames it.
const UsualTrap = "_honeypot"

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

// SaveFields has a form accept what rules say, and names its trap, in one write. With Any the list
// is kept beside it for later. Returns ErrNotFound if no form with the given ID exists.
func (s *Store) SaveFields(form string, rules fields.Rules, trap string) error {
	return s.write("save fields", func(tx *sql.Tx) error {
		res, err := tx.Exec("UPDATE forms SET chosen_fields = ?, trap = ? WHERE id = ?", !rules.Any, trap, form)
		if err := dbconn.Reached(res, err, ErrNotFound); err != nil {
			return err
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
