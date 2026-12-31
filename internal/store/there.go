package store

import (
	"database/sql"
	"errors"
)

// isThere is ErrNotFound where a table, "forms" or "waitlists", has no row of this id.
func isThere(tx *sql.Tx, table, id string) error {
	var there bool
	if err := tx.QueryRow("SELECT EXISTS (SELECT 1 FROM "+table+" WHERE id = ?)", id).Scan(&there); err != nil {
		return err
	}
	if !there {
		return ErrNotFound
	}
	return nil
}

// goneOr is ErrNotFound for a write that failed because what it belongs to was deleted since it was looked at,
// and err for any other, also where that can't be told.
func goneOr(tx *sql.Tx, table, id string, err error) error {
	if gone := isThere(tx, table, id); errors.Is(gone, ErrNotFound) {
		return ErrNotFound
	}
	return err
}
