package service

import (
	"database/sql"
	"errors"
	"fmt"
	"log"

	"github.com/barancezayirli/formward/internal/dbconn"
)

// PutBack is the main database's side of an organization that is put back from a copy. It
// has the turn to write from BeginPutBack until Addresses or Close, which is while the
// organization's own database is written: nobody is taken out of it meanwhile, and a copy
// of the service that is made at the same time waits for the addresses (AfterOthers).
type PutBack struct {
	m            *Main
	tx           *sql.Tx
	organization string

	// Departed are the addresses of those who are out of the organization, to which none of
	// its forms sends: every address each had while they were in it, but one that a member
	// has now.
	Departed []string
}

// BeginPutBack takes the turn to write.
func (m *Main) BeginPutBack(organization string) (*PutBack, error) {
	tx, err := m.db.Begin()
	if err != nil {
		return nil, fmt.Errorf("put back organization %s: %w", organization, err)
	}
	p := &PutBack{m: m, tx: tx, organization: organization}
	p.Departed, err = all(tx, func(sc dbconn.RowScanner) (email string, err error) { return email, sc.Scan(&email) },
		`SELECT email FROM leavers WHERE organization_id = ?
		UNION SELECT email FROM former_emails WHERE organization_id = ?
			AND user_id NOT IN (SELECT user_id FROM members WHERE organization_id = ?)
			AND email NOT IN (SELECT u.username FROM members m JOIN users u ON u.id = m.user_id WHERE m.organization_id = ?)`,
		organization, organization, organization, organization)
	if err != nil {
		p.Close()
		return nil, fmt.Errorf("put back organization %s: who left it: %w", organization, err)
	}
	return p, nil
}

// Addresses notes that the forms and waitlists of present answer under their addresses, and
// that those of gone lead to nothing, in one write, and gives the turn on. No plan is asked:
// all that was there comes back. An address that is another organization's stays theirs:
// taken names those of present for which that is so.
func (p *PutBack) Addresses(present []Address, gone []string) (taken []Address, err error) {
	defer p.Close()
	for _, a := range present {
		if _, err := p.tx.Exec("INSERT INTO addresses (id, organization_id, kind, added_at) VALUES (?, ?, ?, ?) "+
			"ON CONFLICT (id) DO UPDATE SET gone = 0 WHERE organization_id = excluded.organization_id",
			a.ID, p.organization, a.Of, dbconn.Timestamp(p.m.now())); err != nil {
			return nil, fmt.Errorf("note the address %s: %w", a.ID, err)
		}
		var whose string
		if err := p.tx.QueryRow("SELECT organization_id FROM addresses WHERE id = ?", a.ID).Scan(&whose); err != nil {
			return nil, fmt.Errorf("whose is the address %s: %w", a.ID, err)
		}
		if whose != p.organization {
			taken = append(taken, a)
		}
	}
	for _, id := range gone {
		if _, err := p.tx.Exec("UPDATE addresses SET gone = 1 WHERE id = ? AND organization_id = ?", id, p.organization); err != nil {
			return nil, fmt.Errorf("note that the address %s is gone: %w", id, err)
		}
	}
	if err := p.tx.Commit(); err != nil {
		return nil, fmt.Errorf("note the addresses: %w", err)
	}
	return taken, nil
}

// Close gives the turn on. After Addresses it does nothing.
func (p *PutBack) Close() {
	if err := p.tx.Rollback(); err != nil && !errors.Is(err, sql.ErrTxDone) {
		log.Printf("put back organization %s: rollback: %v", p.organization, err)
	}
}
