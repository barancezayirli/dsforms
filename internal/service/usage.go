package service

import (
	"database/sql"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/barancezayirli/formward/internal/dbconn"
	"github.com/barancezayirli/formward/internal/plan"
)

// Tally is how many messages came in one month, as the organization's own database counts.
type Tally struct{ Accepted, Held int }

// CopyTally copies an organization's own tally of a month ("2027-01", as plan.Month gives it).
// A copy that comes late never makes a number smaller.
func (m *Main) CopyTally(organization, month string, t Tally) error {
	return copyTally(m.db, organization, month, t)
}

func copyTally(to dbconn.ExecQuerier, organization, month string, t Tally) error {
	if at, err := time.Parse("2006-01", month); err != nil || plan.Month(at) != month {
		return fmt.Errorf("copy tally: %q is no month", month)
	}
	if t.Accepted < 0 || t.Held < 0 {
		return errors.New("copy tally: a count below zero")
	}
	res, err := to.Exec("INSERT INTO usage (organization_id, month, accepted, held) SELECT id, ?, ?, ? FROM organizations WHERE id = ? "+
		"ON CONFLICT (organization_id, month) DO UPDATE SET accepted = max(accepted, excluded.accepted), held = max(held, excluded.held)",
		month, t.Accepted, t.Held, organization)
	if err := changed(res, err, noOrganization(organization)); err != nil {
		return fmt.Errorf("copy tally: %w", err)
	}
	return nil
}

// MonthOf is one month of one organization.
type MonthOf struct{ Organization, Month string }

// CopyTallies is CopyTally of many in one write, for whoever has read them one after another and
// waits until they are written: the round of a night. One that can't be written keeps no other
// out. The answer has why, by organization, and is empty when all are written.
func (m *Main) CopyTallies(all map[MonthOf]Tally) (failed map[string]error) {
	return m.copyTallies(func() map[MonthOf]Tally { return all })
}

// copyTallies writes what take gives, which is asked once the turn to write is there.
func (m *Main) copyTallies(take func() map[MonthOf]Tally) (failed map[string]error) {
	failed = map[string]error{}
	fails := func(of MonthOf, err error) {
		failed[of.Organization] = errors.Join(failed[of.Organization], fmt.Errorf("copy the count of %s: %w", of.Month, err))
	}
	var all map[MonthOf]Tally
	err := m.write(func(tx *sql.Tx) error {
		all = take()
		for of, t := range all {
			if err := copyTally(tx, of.Organization, of.Month, t); err != nil {
				fails(of, err)
			}
		}
		return nil
	})
	if err != nil {
		if all == nil {
			all = take() // the turn did not come: these are lost, and said
		}
		for of := range all {
			fails(of, err)
		}
	}
	return failed
}

// CopyTallyLater is CopyTally without holding anything up: one write has the newest tally of
// every organization that asked by the time its turn comes, and one that can't be written, which
// the log names, keeps no other out. A stop waits for it (Work).
func (m *Main) CopyTallyLater(organization, month string, t Tally) {
	m.tallies.Later(m.Work, "count", MonthOf{organization, month}, t, func(take func() map[MonthOf]Tally) {
		for organization, err := range m.copyTallies(take) {
			log.Printf("organization %s: %v", organization, err)
		}
	})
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
		COALESCE(t.accepted, 0), COALESCE(t.held, 0)
		FROM organizations o LEFT JOIN usage t ON t.organization_id = o.id AND t.month = ?
		WHERE o.id = ?`,
		AForm, plan.Month(now), organization).Scan(&u.Forms, &u.Messages, &u.Held)
	if err == nil {
		u.Users, err = m.people(m.db.QueryRow, organization, "")
	}
	if err != nil {
		return plan.Usage{}, fmt.Errorf("usage of organization %q: %w", organization, err)
	}
	return u, nil
}

// Forms is how many forms an organization has, as Usage counts them.
func (m *Main) Forms(organization string) (n int, err error) {
	err = m.db.QueryRow("SELECT COUNT(*) FROM addresses WHERE organization_id = ? AND kind = ? AND gone = 0", organization, AForm).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("forms of organization %q: %w", organization, err)
	}
	return n, nil
}

// People is how many people an organization has, with the invites that wait, as Usage
// counts them.
func (m *Main) People(organization string) (int, error) {
	n, err := m.people(m.db.QueryRow, organization, "")
	if err != nil {
		return 0, fmt.Errorf("people of organization %q: %w", organization, err)
	}
	return n, nil
}
