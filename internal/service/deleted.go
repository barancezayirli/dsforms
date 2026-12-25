package service

import (
	"database/sql"
	"time"
)

// Which organizations an owner deleted: the id and when, in the table deleted_organizations. A
// subscription at Stripe is ended for being nobody's only where its organization is in it. One
// that this database never had may be a customer of ours all the same, with an older folder put
// back, or another business on the same account.

// noteDeleted notes it in the write that deletes the organization, so that neither is there
// without the other. A second time changes nothing.
func noteDeleted(tx *sql.Tx, organization string, at time.Time) error { panic("todo") }

// NoteDeleted is noteDeleted in a write of its own.
func (m *Main) NoteDeleted(organization string) error { panic("todo") }

// WasDeleted says whether an owner deleted this organization. One that never was here wasn't.
func (m *Main) WasDeleted(organization string) (bool, error) { panic("todo") }
