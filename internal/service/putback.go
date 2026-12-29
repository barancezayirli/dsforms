package service

import (
	"database/sql"
	"fmt"

	"github.com/barancezayirli/formward/internal/dbconn"
)

// MonthTally is what was counted in one month.
type MonthTally struct {
	Month string
	Tally
}

// PutBack is the main database's side of an organization that is put back from a copy. It
// has the turn to write from BeginPutBack until Commit or Close, which is while the write to
// the organization's own database ends: nobody is taken out of it meanwhile, and a copy of
// the service that is made at the same time waits for the addresses (AfterOthers). Nobody
// waits for it while that database's rows are written.
type PutBack struct {
	m            *Main
	tx           *sql.Tx
	organization string

	// Departed are the addresses of those who are out of the organization, to which none of
	// its forms sends: every address each had while they were in it, but one that a member
	// has now, and one that said yes since (a removal ends the yes there was before).
	Departed []string
	// Known are the addresses that the organization knows, and it is never nil: what each
	// member has or had, and those from outside that were asked for their yes or said it.
	// A form of the copy that writes to another one writes to nobody, also where nothing
	// is kept any more of whose it was.
	Known []string
}

// BeginPutBack takes the turn to write.
func (m *Main) BeginPutBack(organization string) (*PutBack, error) {
	tx, err := m.db.Begin()
	if err != nil {
		return nil, fmt.Errorf("put back organization %s: %w", organization, err)
	}
	p := &PutBack{m: m, tx: tx, organization: organization}
	if err := stays(tx, organization); err != nil {
		p.Close()
		return nil, fmt.Errorf("put back organization %s: %w", organization, err)
	}
	p.Departed, err = dbconn.All(tx, dbconn.Text,
		`SELECT email FROM (SELECT email FROM leavers WHERE organization_id = ?1
		UNION SELECT email FROM former_emails WHERE organization_id = ?1
			AND user_id NOT IN (SELECT user_id FROM members WHERE organization_id = ?1)
			AND email NOT IN (SELECT u.username FROM members m JOIN users u ON u.id = m.user_id WHERE m.organization_id = ?1))
		WHERE email COLLATE NOCASE NOT IN
			(SELECT email FROM notice_addresses WHERE organization_id = ?1 AND (said_yes IS NOT NULL OR said_no IS NOT NULL))`,
		organization)
	if err != nil {
		p.Close()
		return nil, fmt.Errorf("put back organization %s: who left it: %w", organization, err)
	}
	known, err := dbconn.All(tx, dbconn.Text,
		`SELECT u.username FROM members m JOIN users u ON u.id = m.user_id WHERE m.organization_id = ?1
		UNION SELECT email FROM former_emails WHERE organization_id = ?1
			AND user_id IN (SELECT user_id FROM members WHERE organization_id = ?1)
		UNION SELECT email FROM notice_addresses WHERE organization_id = ?1
			-- but not the row that stays of who left, which has no answer any more
			AND (said_yes IS NOT NULL OR said_no IS NOT NULL OR email NOT IN (SELECT email FROM former_emails
				WHERE organization_id = ?1 AND user_id NOT IN (SELECT user_id FROM members WHERE organization_id = ?1)))`,
		organization)
	if err != nil {
		p.Close()
		return nil, fmt.Errorf("put back organization %s: whom it knows: %w", organization, err)
	}
	p.Known = append([]string{}, known...)
	return p, nil
}

// Addresses notes that the forms and waitlists of present answer under their addresses, and
// that those of gone lead to nothing. It is kept by Commit, and whatever refuses it does so
// here, before the organization's own write ends. No plan is asked:
// all that was there comes back. An address that is another organization's stays theirs:
// taken names those of present for which that is so.
func (p *PutBack) Addresses(present []Address, gone []string) (taken []Address, err error) {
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
		if _, err := p.tx.Exec(markGone, 1, id, p.organization); err != nil {
			return nil, fmt.Errorf("note that the address %s is gone: %w", id, err)
		}
	}
	return taken, nil
}

// Counted are the counts of the months that the main database has of the organization.
func (p *PutBack) Counted() ([]MonthTally, error) {
	out, err := dbconn.All(p.tx, func(sc dbconn.RowScanner) (t MonthTally, err error) {
		return t, sc.Scan(&t.Month, &t.Accepted, &t.Held)
	},
		"SELECT month, accepted, held FROM usage WHERE organization_id = ? ORDER BY month", p.organization)
	if err != nil {
		return nil, fmt.Errorf("the counts of organization %s: %w", p.organization, err)
	}
	return out, nil
}

// Commit keeps what Addresses noted, and gives the turn on.
func (p *PutBack) Commit() error {
	if err := p.tx.Commit(); err != nil {
		return fmt.Errorf("note the addresses: %w", err)
	}
	return nil
}

// Close gives the turn on. After Commit it does nothing.
func (p *PutBack) Close() { dbconn.Undo(p.tx, "put back organization "+p.organization) }
