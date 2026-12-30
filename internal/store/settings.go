package store

import (
	"database/sql"
	"errors"
	"fmt"
)

// The settings of this data: what its owner chose about how it is shown to visitors.

// madeWith is whether visitors see the name of the service.
const madeWith = "made_with"

// NameChosen is what was chosen about that name. chosen is false where nobody has, and on
// says nothing then.
func (s *Store) NameChosen() (on, chosen bool, err error) {
	var value string
	err = s.conn().QueryRow("SELECT value FROM settings WHERE name = ?", madeWith).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return false, false, nil
	}
	if err != nil {
		return false, false, fmt.Errorf("what was chosen about the name: %w", err)
	}
	return value == "on", true, nil
}

// ChooseName keeps whether visitors see that name.
func (s *Store) ChooseName(on bool) error {
	value := "off"
	if on {
		value = "on"
	}
	return s.write("choose the name", func(tx *sql.Tx) error {
		_, err := tx.Exec("INSERT INTO settings (name, value) VALUES (?, ?) ON CONFLICT (name) DO UPDATE SET value = excluded.value",
			madeWith, value)
		return err
	})
}

// Postal is the postal address that stands in every email to a waitlist, "" where none is kept.
func (s *Store) Postal() (string, error) { panic("todo") }
