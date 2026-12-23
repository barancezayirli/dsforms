package service

import (
	"fmt"

	"github.com/barancezayirli/formward/internal/dbconn"
)

// Leavers are the addresses of those who are out of an organization and may still get the
// new messages of its forms: it is noted in the write that takes somebody out, and stays until
// LeaverDone. Whoever joins again is none. The database notes and drops them by itself.
func (m *Main) Leavers(organization string) ([]string, error) {
	out, err := all(m.db, func(sc dbconn.RowScanner) (email string, err error) {
		return email, sc.Scan(&email)
	}, "SELECT email FROM leavers WHERE organization_id = ? ORDER BY email", organization)
	if err != nil {
		return nil, fmt.Errorf("list leavers: %w", err)
	}
	return out, nil
}

// LeaverDone notes that an address gets no new message of an organization any more.
func (m *Main) LeaverDone(organization, email string) error {
	if _, err := m.db.Exec("DELETE FROM leavers WHERE organization_id = ? AND email = ?", organization, email); err != nil {
		return fmt.Errorf("leaver done: %w", err)
	}
	return nil
}
