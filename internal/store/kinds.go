package store

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/dbconn"
)

// There are two kinds of data file (decision record 0004). An organization's carries
// workID in PRAGMA application_id, the number SQLite keeps for the program a file
// belongs to, from before its first table. An install's has none, as it never had.
const workID = 0x46776457 // "FwdW"

// kind is what a data file is opened as.
type kind struct {
	// admits refuses a file of another kind, by its number and whether it has a
	// table of people.
	admits  func(id int32, people bool) error
	prepare func(*sql.DB) (*Store, error)
	// create makes the file of a new one.
	create func(name string) error
}

var (
	install = kind{admits: asInstall, prepare: prepare, create: dbconn.Create}
	// An organization's is on a computer of the hosted service, for its owner alone.
	work = kind{admits: asWork, prepare: prepareWork, create: dbconn.CreatePrivate}
	// One that was made before, and so carries its number: an empty file in its place is
	// not one.
	madeWork = kind{admits: asMadeWork, prepare: prepareWork}
)

func asInstall(id int32, _ bool) error {
	switch id {
	case 0:
		return nil
	case workID:
		return errors.New("this is the database of an organization, not of an install")
	}
	return fmt.Errorf("this file belongs to another program: its application_id is %d", id)
}

func asWork(id int32, people bool) error {
	switch {
	case id == workID:
		return nil
	case id != 0:
		return fmt.Errorf("this file belongs to another program: its application_id is %d", id)
	case people:
		return errors.New("this is the database of an install, not of an organization")
	}
	return nil
}

func asMadeWork(id int32, _ bool) error {
	if id == workID {
		return nil
	}
	return fmt.Errorf("this is not the database of an organization: its application_id is %d", id)
}

// look asks the file at path what it is, before anything is written into it.
func look(path string, as kind) error {
	return dbconn.Look(path, func(db *sql.DB, id int32) error {
		args := make([]any, len(access.Tables))
		for i, table := range access.Tables {
			args[i] = table
		}
		var people bool
		if err := db.QueryRow("SELECT EXISTS (SELECT 1 FROM sqlite_master WHERE type = 'table' AND name IN (?"+
			strings.Repeat(",?", len(args)-1)+"))", args...).Scan(&people); err != nil {
			return fmt.Errorf("open database: %w", err)
		}
		return as.admits(id, people)
	})
}

// prepareWork migrates a database of an organization that was just opened. Its number
// comes first, so that one a start left half made is known for what it is.
func prepareWork(db *sql.DB) (*Store, error) {
	if err := dbconn.Mark(db, workID); err != nil {
		return nil, err
	}
	if err := migrateWork(db); err != nil {
		return nil, err
	}
	return &Store{Accounts: access.In(db), db: db}, nil
}
