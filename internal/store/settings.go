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
	return s.write("choose the name", func(tx *sql.Tx) error { return keepSetting(tx, madeWith, value) })
}

// keepSetting keeps a value under its name, over the one that was there.
func keepSetting(tx *sql.Tx, name, value string) error {
	_, err := tx.Exec("INSERT INTO settings (name, value) VALUES (?, ?) ON CONFLICT (name) DO UPDATE SET value = excluded.value",
		name, value)
	return err
}

// postalAddress is what stands at the foot of every email to a waitlist.
const postalAddress = "postal_address"

// Postal is the postal address that stands in every email to a waitlist, "" where none is kept.
func (s *Store) Postal() (string, error) { return postalIn(s.conn()) }

// Postal is Store.Postal at the moment of the whole.
func (w *Whole) Postal() (string, error) { return postalIn(w.tx) }

func postalIn(from interface {
	QueryRow(query string, args ...any) *sql.Row
}) (address string, err error) {
	err = from.QueryRow("SELECT value FROM settings WHERE name = ?", postalAddress).Scan(&address)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", fmt.Errorf("the postal address: %w", err)
	}
	return address, nil
}

// keepPostal does in the transaction of an email to a waitlist what was typed beside it, see
// Broadcast.Postal.
func keepPostal(tx *sql.Tx, typed *string, needs bool) error {
	switch {
	case typed != nil && *typed != "":
		if err := keepSetting(tx, postalAddress, *typed); err != nil {
			return fmt.Errorf("keep the postal address: %w", err)
		}
		return nil
	case !needs && typed != nil:
		_, err := tx.Exec("DELETE FROM settings WHERE name = ?", postalAddress)
		if err != nil {
			return fmt.Errorf("take the postal address away: %w", err)
		}
		return nil
	case !needs:
		return nil
	case typed != nil:
		return ErrNoPostal
	}
	kept, err := postalIn(tx)
	if err == nil && kept == "" {
		return ErrNoPostal
	}
	return err
}
