package store

import (
	"database/sql"
	"fmt"

	"github.com/barancezayirli/formward/internal/sqlfile"
)

// CopyFrom puts the database at path in the place of everything in this one. It is one
// write, with its turn like any other: it happens whole or not at all, and every
// connection and program that has this database open goes on in the new one. The two
// have pages of the same size.
//
// Nothing that is copied in is sent by itself: the emails to waitlists that are
// under way in the file at path are ended there first, because a copy does not
// know whom they reached since. So are the steps that wait for a message.
func (s *Store) CopyFrom(path string) error {
	if err := endWaitingEmails(path); err != nil {
		return fmt.Errorf("%w: ending the emails that wait in it: %w", sqlfile.ErrNotMadeReady, err)
	}
	if err := endWaitingRuns(path); err != nil {
		return fmt.Errorf("%w: ending the steps that wait in it: %w", sqlfile.ErrNotMadeReady, err)
	}
	// Who left since the copy was made stays out (leaving.go).
	// Attaching it, and beginning and ending the write, are of the database in service. What
	// fails in between reads both and writes the copy: it is sorted as what else makes the
	// copy ready is, so that only what is the machine's is not the copy's (internal/backup).
	carried := false
	err := s.conn().Attached(sqlfile.Address(path, "mode=rw"), func(tx *sql.Tx) error {
		err := carryLeaving(tx)
		carried = err != nil
		return err
	})
	switch {
	case carried:
		return fmt.Errorf("%w: carrying over who left: %w", sqlfile.ErrNotMadeReady, err)
	case err != nil:
		return fmt.Errorf("carrying over who left: %w", err)
	}
	if err := s.conn().CopyOver(path); err != nil {
		return fmt.Errorf("copy into the database: %w", err)
	}
	return nil
}
