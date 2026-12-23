package store

import (
	"context"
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
// know whom they reached since.
func (s *Store) CopyFrom(path string) error {
	if err := endWaitingEmails(path); err != nil {
		return fmt.Errorf("%w: ending the emails that wait in it: %w", sqlfile.ErrNotMadeReady, err)
	}
	conn, err := s.db.Conn(context.Background())
	if err != nil {
		return fmt.Errorf("copy into the database: %w", err)
	}
	defer conn.Close()
	err = conn.Raw(func(c any) error {
		g, ok := c.(*dbconn.Guarded)
		if !ok {
			return errors.New("it has no file")
		}
		return g.CopyOver(path)
	})
	if err != nil {
		return fmt.Errorf("copy into the database: %w", err)
	}
	return nil
}
