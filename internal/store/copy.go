package store

import (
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
// know whom they reached since. So are the steps that wait for a message.
func (s *Store) CopyFrom(path string) error {
	if err := endWaitingEmails(path); err != nil {
		return fmt.Errorf("%w: ending the emails that wait in it: %w", sqlfile.ErrNotMadeReady, err)
	}
	if err := endWaitingRuns(path); err != nil {
		return fmt.Errorf("%w: ending the steps that wait in it: %w", sqlfile.ErrNotMadeReady, err)
	}
	// Who left since the copy was made stays out (leaving.go).
	// That reads the database in service and writes the copy. Only what the copy's own tables
	// refuse lies with the copy: anything else is as if it had not been tried.
	if err := s.conn().Attached(sqlfile.Address(path, "mode=rw"), carryLeaving); err != nil {
		if dbconn.Constraint(err) {
			return fmt.Errorf("%w: carrying over who left: %w", sqlfile.ErrNotMadeReady, err)
		}
		return fmt.Errorf("carrying over who left: %w", err)
	}
	if err := s.conn().CopyOver(path); err != nil {
		return fmt.Errorf("copy into the database: %w", err)
	}
	return nil
}
