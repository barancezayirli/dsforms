package service

import (
	"database/sql"
	"fmt"

	"github.com/barancezayirli/formward/internal/dbconn"
	"github.com/barancezayirli/formward/internal/plan"
)

// The emails about messages and to waitlists that an organization sent in a month, each to one
// address (PAY-R17). One is counted before it is sent, where one is left, and given back when
// it surely was not sent.

// TakeEmail counts one email of this month. ok is false where none is left, and nothing is
// counted then. of is what GiveEmailBack gives back: an email belongs to the month in which it
// was counted.
//
// That none is left is said by reading alone: an email that waits asks again and again, and
// takes no turn to write by it.
func (m *Main) TakeEmail(organization string) (of MonthOf, ok bool, err error) {
	used, err := m.EmailsUsed(organization)
	if err != nil {
		return MonthOf{}, false, fmt.Errorf("count an email of organization %q: %w", organization, err)
	}
	has, err := m.InForce(organization)
	if err != nil {
		return MonthOf{}, false, fmt.Errorf("count an email of organization %q: %w", organization, err)
	}
	if used >= has.Emails {
		return MonthOf{}, false, nil
	}
	err = m.write(func(tx *sql.Tx) error {
		may, err := m.inForce(tx.QueryRow, organization)
		if err != nil {
			return err
		}
		of = MonthOf{Organization: organization, Month: plan.Month(m.now())}
		// One statement takes it, and only while one is left.
		res, err := tx.Exec("INSERT INTO emails_used (organization_id, month, emails) SELECT ?, ?, 1 WHERE ? > 0 "+
			"ON CONFLICT (organization_id, month) DO UPDATE SET emails = emails + 1 WHERE emails < ?",
			of.Organization, of.Month, may.Emails, may.Emails)
		n, err := dbconn.Changed(res, err)
		ok = n > 0
		return err
	})
	if err != nil {
		return MonthOf{}, false, fmt.Errorf("count an email of organization %q: %w", organization, err)
	}
	return of, ok, nil
}

// GiveEmailBack takes one that surely was not sent from the count of its month.
func (m *Main) GiveEmailBack(of MonthOf) error {
	_, err := m.db.Exec("UPDATE emails_used SET emails = emails - 1 WHERE organization_id = ? AND month = ? AND emails > 0",
		of.Organization, of.Month)
	if err != nil {
		return fmt.Errorf("give back an email of organization %q: %w", of.Organization, err)
	}
	return nil
}

// EmailsUsed is how many emails of this month are counted.
func (m *Main) EmailsUsed(organization string) (n int, err error) {
	err = m.db.QueryRow("SELECT COALESCE(n.emails, 0) FROM organizations o "+
		"LEFT JOIN emails_used n ON n.organization_id = o.id AND n.month = ? WHERE o.id = ?",
		plan.Month(m.now()), organization).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("emails used by organization %q: %w", organization, err)
	}
	return n, nil
}
