package service

import (
	"fmt"

	"github.com/barancezayirli/formward/internal/dbconn"
)

// Leavers are the addresses of those who are out of an organization and may still get the
// new messages of its forms: every address each had while they were in it, but one that a
// member has now. It is noted in the write that takes somebody out, and stays until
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

// AddressesOf is every address a member had while they were in an organization, the one they
// have now too, but one that another member has: what Leavers holds once they are out.
func (m *Main) AddressesOf(organization, userID string) ([]string, error) {
	out, err := all(m.db, func(sc dbconn.RowScanner) (email string, err error) {
		return email, sc.Scan(&email)
	}, `SELECT email FROM (
    SELECT username AS email FROM users WHERE id = ?
    UNION SELECT email FROM former_emails WHERE organization_id = ? AND user_id = ?)
WHERE email COLLATE NOCASE NOT IN (SELECT u.username FROM members m JOIN users u ON u.id = m.user_id
    WHERE m.organization_id = ? AND m.user_id <> ?)`, userID, organization, userID, organization, userID)
	if err != nil {
		return nil, fmt.Errorf("list the addresses of a member: %w", err)
	}
	return out, nil
}
