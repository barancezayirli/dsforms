package store

import (
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/barancezayirli/formward/internal/dbconn"
	"github.com/barancezayirli/formward/internal/sqlfile"
)

// A copy of an organization's database says whose it is and of when, in a table that only
// a copy gets. The database in service is never given it: making a table there would fail
// the writes of whoever has it open.

// labelTable is the table a copy says it in.
const labelTable = "formward_copy"

var (
	// ErrNoCopy says that a file is not the database of an organization.
	ErrNoCopy = errors.New("this is not a copy of an organization")
	// ErrNoLabel says that the database of an organization does not say whose it is.
	ErrNoLabel = errors.New("it does not say whose copy it is")
)

// Label is what a copy of an organization says of itself.
type Label struct {
	Organization string
	Made         time.Time
}

// inCopy does something with a copy, which is not a database in service.
func inCopy(path string, do func(*sql.DB) error) (err error) {
	db, err := sql.Open("sqlite", sqlfile.Address(path, "mode=rw"))
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, db.Close()) }()
	db.SetMaxOpenConns(1)
	return do(db)
}

// SetLabel has the copy at path say whose it is.
func SetLabel(path string, l Label) error {
	err := inCopy(path, func(db *sql.DB) error {
		tx, err := db.Begin()
		if err != nil {
			return err
		}
		defer tx.Rollback() //nolint:errcheck // no-op once Commit succeeds
		// The database may have been a copy before, put in place with all it had.
		for _, one := range []string{
			"DROP TABLE IF EXISTS " + labelTable,
			"CREATE TABLE " + labelTable + " (organization_id TEXT NOT NULL, made_at TEXT NOT NULL)",
		} {
			if _, err := tx.Exec(one); err != nil {
				return err
			}
		}
		if _, err := tx.Exec("INSERT INTO "+labelTable+" VALUES (?, ?)", l.Organization, dbconn.Timestamp(l.Made)); err != nil {
			return err
		}
		return tx.Commit()
	})
	if err != nil {
		return fmt.Errorf("say whose the copy is: %w", err)
	}
	return nil
}

// LabelOf is what the file at path, which is not a database in service, says of itself.
// ErrNoCopy says that it is no organization's database, and ErrNoLabel that it does not
// say whose.
func LabelOf(path string) (l Label, err error) {
	err = inCopy(path, func(db *sql.DB) error {
		var number int32
		if err := db.QueryRow("PRAGMA application_id").Scan(&number); err != nil {
			return err
		}
		if number != workID {
			return ErrNoCopy
		}
		var labelled bool
		if err := db.QueryRow("SELECT EXISTS (SELECT 1 FROM sqlite_master WHERE type = 'table' AND name = ?)", labelTable).Scan(&labelled); err != nil {
			return err
		}
		if !labelled {
			return ErrNoLabel
		}
		var made string
		err := db.QueryRow("SELECT organization_id, made_at FROM "+labelTable).Scan(&l.Organization, &made)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNoLabel
		}
		if err != nil {
			return err
		}
		l.Made, err = time.Parse(time.DateTime, made)
		return err
	})
	if err != nil {
		return Label{}, fmt.Errorf("whose copy is it: %w", err)
	}
	return l, nil
}
