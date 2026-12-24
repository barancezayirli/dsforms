package service

import (
	"database/sql"
	"errors"
	"fmt"

	"github.com/barancezayirli/formward/internal/dbconn"
	"github.com/barancezayirli/formward/internal/sqlfile"
)

// MadeIn is the organizations that a copy of the main database at path says have a
// database. It only reads the copy.
func MadeIn(path string) (ids []string, err error) {
	db, err := sql.Open("sqlite", sqlfile.Address(path, "mode=ro"))
	if err != nil {
		return nil, fmt.Errorf("read the copy of the main database: %w", err)
	}
	defer func() { err = errors.Join(err, db.Close()) }()
	ids, err = all(db, func(sc dbconn.RowScanner) (id string, err error) { return id, sc.Scan(&id) },
		"SELECT id FROM organizations WHERE to_make = 0 ORDER BY id")
	if err != nil {
		return nil, fmt.Errorf("read the copy of the main database: %w", err)
	}
	return ids, nil
}

// AfterOthers returns once whoever had the turn to write when it was asked has given it
// on: a restore writes the addresses of an organization before it does.
func (m *Main) AfterOthers() error {
	if err := m.write(func(*sql.Tx) error { return nil }); err != nil {
		return fmt.Errorf("wait for who writes to the main database: %w", err)
	}
	return nil
}
