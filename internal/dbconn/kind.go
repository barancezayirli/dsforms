package dbconn

import (
	"database/sql"
	"errors"
	"fmt"
)

// Look asks the data file at path, which is there, what it is, before anything is
// written into it: ask gets its application_id, the number SQLite keeps for the
// program a file belongs to (see Mark), and the database to ask the rest.
func Look(path string, ask func(db *sql.DB, number int32) error) (err error) {
	db, err := OpenToLook(path)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, db.Close()) }()
	var number int32
	if err := db.QueryRow("PRAGMA application_id").Scan(&number); err != nil {
		return fmt.Errorf("open database: %w", err)
	}
	return ask(db, number)
}

// Mark gives a database the number of its kind, when it does not have it. It comes
// before the first table, so that one a start left half made is known for what it is.
func Mark(db ExecQuerier, number int32) error {
	var has int32
	if err := db.QueryRow("PRAGMA application_id").Scan(&has); err != nil {
		return fmt.Errorf("mark the database: %w", err)
	}
	if has == number {
		return nil
	}
	if _, err := db.Exec(fmt.Sprint("PRAGMA application_id = ", number)); err != nil {
		return fmt.Errorf("mark the database: %w", err)
	}
	return nil
}
