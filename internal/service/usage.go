package service

import (
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/barancezayirli/formward/internal/dbconn"
	"github.com/barancezayirli/formward/internal/plan"
)

// Tally is how many messages came in one month, as the organization's own database counts.
type Tally struct{ Accepted, Held int }

// CopyTally copies an organization's own tally of a month ("2027-01", as plan.Month gives it).
// A copy that comes late never makes a number smaller.
func (m *Main) CopyTally(organization, month string, t Tally) error {
	if at, err := time.Parse("2006-01", month); err != nil || plan.Month(at) != month {
		return fmt.Errorf("copy tally: %q is no month", month)
	}
	if t.Accepted < 0 || t.Held < 0 {
		return errors.New("copy tally: a count below zero")
	}
	res, err := m.db.Exec("INSERT INTO usage (organization_id, month, accepted, held) SELECT id, ?, ?, ? FROM organizations WHERE id = ? "+
		"ON CONFLICT (organization_id, month) DO UPDATE SET accepted = max(accepted, excluded.accepted), held = max(held, excluded.held)",
		month, t.Accepted, t.Held, organization)
	if err := changed(res, err, noOrganization(organization)); err != nil {
		return fmt.Errorf("copy tally: %w", err)
	}
	return nil
}

// Tally is what was copied for a month, and nothing for one without a copy.
func (m *Main) Tally(organization, month string) (Tally, error) {
	var t Tally
	err := m.db.QueryRow("SELECT accepted, held FROM usage WHERE organization_id = ? AND month = ?", organization, month).Scan(&t.Accepted, &t.Held)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return Tally{}, fmt.Errorf("tally: %w", err)
	}
	return t, nil
}

// Usage is what an organization uses: the forms that are there, people with the invites that
// wait, and the messages of this month.
func (m *Main) Usage(organization string) (plan.Usage, error) {
	now := m.now()
	var u plan.Usage
	err := m.db.QueryRow(`SELECT
		(SELECT COUNT(*) FROM addresses WHERE organization_id = o.id AND kind = ? AND gone = 0),
		(SELECT COUNT(*) FROM members WHERE organization_id = o.id)
			+ (SELECT COUNT(*) FROM invites WHERE organization_id = o.id AND until > ?),
		COALESCE(t.accepted, 0), COALESCE(t.held, 0)
		FROM organizations o LEFT JOIN usage t ON t.organization_id = o.id AND t.month = ?
		WHERE o.id = ?`,
		AForm, dbconn.Timestamp(now), plan.Month(now), organization).Scan(&u.Forms, &u.Users, &u.Messages, &u.Held)
	if err != nil {
		return plan.Usage{}, fmt.Errorf("usage of organization %q: %w", organization, err)
	}
	return u, nil
}
