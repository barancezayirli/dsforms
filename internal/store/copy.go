package store

import (
	"database/sql"
	"errors"
	"fmt"

	"github.com/barancezayirli/formward/internal/dbconn"
	"github.com/barancezayirli/formward/internal/sqlfile"
)

// CopyFrom puts the database at path in the place of everything in this one. It is one
// write, with its turn like any other: it happens whole or not at all, and every
// connection and program that has this database open goes on in the new one. The two
// have pages of the same size.
//
// Nothing that is copied in is sent by itself: the emails to waitlists that are
// under way in the file at path are ended there first, because a copy does not
// know whom they reached since. So are the steps that wait for a message. And its usage data is
// off there.
func (s *Store) CopyFrom(path string) error {
	if err := endWaitingEmails(path); err != nil {
		return fmt.Errorf("%w: ending the emails that wait in it: %w", sqlfile.ErrNotMadeReady, err)
	}
	if err := endWaitingRuns(path); err != nil {
		return fmt.Errorf("%w: ending the steps that wait in it: %w", sqlfile.ErrNotMadeReady, err)
	}
	if err := endUsageData(path); err != nil {
		return fmt.Errorf("%w: turning off the usage data in it: %w", sqlfile.ErrNotMadeReady, err)
	}
	// Who left since the copy was made stays out (leaving.go).
	// What carryLeaving meets in writing the copy it marks as what else makes the copy ready;
	// the rest is of the database in service (internal/backup).
	// Both in one turn: who leaves or comes back meanwhile does so after the copy is in.
	return s.conn().InOneTurn(func(turn dbconn.Turn) error {
		if err := turn.Attached(sqlfile.Address(path, "mode=rw"), carryLeaving); err != nil {
			return fmt.Errorf("carrying over who left: %w", err)
		}
		if err := turn.CopyOver(path); err != nil {
			return fmt.Errorf("copy into the database: %w", err)
		}
		return nil
	})
}

// inStaged opens the database at path, which is not the one in service, as the program opens its data, for what is
// ended in it before it is put in place. (inCopy opens a copy as it is, for what is said of it.)
func inStaged(path string, does func(*sql.DB) error) (err error) {
	db, _, err := dbconn.OpenFile(path)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, db.Close()) }()
	return does(db)
}
