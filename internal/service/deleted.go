package service

import (
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/barancezayirli/formward/internal/dbconn"
)

// Which organizations an owner deleted: the id and when, in the table deleted_organizations. A
// subscription at Stripe is ended for being nobody's only where its organization is in it. One
// that this database never had may be a customer of ours all the same, with an older folder put
// back, or another business on the same account.

// noteDeleted notes it in the write that deletes the organization, so that neither is there
// without the other. A second time changes nothing.
func noteDeleted(tx *sql.Tx, organization string, at time.Time) error {
	if organization == "" {
		return errors.New("it isn't said which organization was deleted")
	}
	_, err := tx.Exec("INSERT INTO deleted_organizations (id, deleted_at) VALUES (?, ?) ON CONFLICT (id) DO NOTHING",
		organization, dbconn.Timestamp(at))
	return err
}

// NoteDeleted is noteDeleted in a write of its own.
func (m *Main) NoteDeleted(organization string) error {
	if err := m.write(func(tx *sql.Tx) error { return noteDeleted(tx, organization, m.now()) }); err != nil {
		return fmt.Errorf("note that an organization was deleted: %w", err)
	}
	return nil
}

// DeletedAt is when an owner deleted this organization, and zero where nobody did.
func (m *Main) DeletedAt(organization string) (time.Time, error) {
	panic("todo")
}

// WasDeleted says whether an owner deleted this organization. One that never was here wasn't.
// when, where one is given, is told since when.
func (m *Main) WasDeleted(organization string, when ...*time.Time) (bool, error) {
	var at time.Time
	err := m.db.QueryRow("SELECT deleted_at FROM deleted_organizations WHERE id = ?", organization).Scan(&at)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("whether organization %q was deleted: %w", organization, err)
	}
	for _, one := range when {
		*one = at
	}
	return true, nil
}
