package service

import (
	"fmt"
	"time"

	"github.com/barancezayirli/formward/internal/dbconn"
)

// AddressOf is what a visitor's request is sent to.
type AddressOf string

const (
	AForm     AddressOf = "form"
	AWaitlist AddressOf = "waitlist"
)

// AddAddress notes whose a form or a waitlist is, before that is made in the organization's
// own database. An id is for one of them: ErrAddressTaken.
func (m *Main) AddAddress(organization string, of AddressOf, id string) error {
	res, err := m.db.Exec("INSERT INTO addresses (id, organization_id, kind, added_at) SELECT ?, id, ?, ? FROM organizations WHERE id = ?",
		id, of, dbconn.Timestamp(m.now()), organization)
	if err != nil {
		return failed("add address", err)
	}
	if err := changed(res, nil, noOrganization(organization)); err != nil {
		return fmt.Errorf("add address: %w", err)
	}
	return nil
}

// AddressGone notes that the form or waitlist was deleted. Its id stays the organization's, so
// that a visitor gets the right page, and counts toward no limit.
func (m *Main) AddressGone(organization, id string) error {
	res, err := m.db.Exec("UPDATE addresses SET gone = 1 WHERE id = ? AND organization_id = ?", id, organization)
	if err := changed(res, err, ErrNotFound); err != nil {
		return fmt.Errorf("address gone: %w", err)
	}
	return nil
}

// OrganizationAt is whose a form or a waitlist is or was.
func (m *Main) OrganizationAt(id string) (organization string, err error) {
	if err := m.db.QueryRow("SELECT organization_id FROM addresses WHERE id = ?", id).Scan(&organization); err != nil {
		return "", fmt.Errorf("organization at an address: %w", err)
	}
	return organization, nil
}

// Address is a form or a waitlist that is not gone.
type Address struct {
	ID    string
	Of    AddressOf
	Since time.Time // when it was added, which is before it is made
}

// Addresses is the forms and waitlists of an organization that are not gone, the oldest first.
func (m *Main) Addresses(organization string) ([]Address, error) {
	out, err := all(m.db, func(sc dbconn.RowScanner) (a Address, err error) { return a, sc.Scan(&a.ID, &a.Of, &a.Since) },
		"SELECT id, kind, added_at FROM addresses WHERE organization_id = ? AND gone = 0 ORDER BY added_at, id", organization)
	if err != nil {
		return nil, fmt.Errorf("list addresses: %w", err)
	}
	return out, nil
}
