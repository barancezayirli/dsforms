package service

import (
	"database/sql"
	"errors"
	"fmt"
	"log"
	"maps"
	"time"

	"github.com/barancezayirli/formward/internal/dbconn"
	"github.com/barancezayirli/formward/internal/plan"
)

// Tally is how many messages came in one month, as the organization's own database counts.
type Tally struct{ Accepted, Held int }

// CopyTally copies an organization's own tally of a month ("2027-01", as plan.Month gives it).
// A copy that comes late never makes a number smaller.
func (m *Main) CopyTally(organization, month string, t Tally) error {
	return m.write(func(tx *sql.Tx) error { return m.copyTally(tx, organization, month, t) })
}

func (m *Main) copyTally(to dbconn.ExecQuerier, organization, month string, t Tally) error {
	if at, err := time.Parse("2006-01", month); err != nil || plan.Month(at) != month {
		return fmt.Errorf("copy tally: %q is no month", month)
	}
	if t.Accepted < 0 || t.Held < 0 {
		return errors.New("copy tally: a count below zero")
	}
	if err := m.countArrived(to, organization, month, t); err != nil {
		return fmt.Errorf("copy tally: %w", err)
	}
	res, err := to.Exec("INSERT INTO usage (organization_id, month, accepted, held) SELECT id, ?, ?, ? FROM organizations WHERE id = ? "+
		"ON CONFLICT (organization_id, month) DO UPDATE SET accepted = max(accepted, excluded.accepted), held = max(held, excluded.held)",
		month, t.Accepted, t.Held, organization)
	if err := dbconn.Reached(res, err, noOrganization(organization)); err != nil {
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
	mine := maps.Clone(all)
	failed, err := m.copyTallies(func() map[MonthOf]Tally { return mine })
	for of := range mine { // none of these is written
		failed[of.Organization] = errors.Join(failed[of.Organization], fmt.Errorf("copy the count of %s: %w", of.Month, err))
	}
	return failed
}

// copyTallies writes what take gives, which is asked once the turn to write is there. One
// that is refused by itself is answered by its organization, and taken out of what take
// gave, as each is that was written. Where the write failed as a whole the error says why,
// and all that was not refused is left in there.
func (m *Main) copyTallies(take func() map[MonthOf]Tally) (refused map[string]error, err error) {
	refused = map[string]error{}
	var all map[MonthOf]Tally
	err = m.write(func(tx *sql.Tx) error {
		all = take()
		for of, t := range all {
			// One that is refused halfway leaves nothing of itself behind, neither the month's count nor the day's.
			if _, err := tx.Exec("SAVEPOINT one_tally"); err != nil {
				return err
			}
			err := m.copyTally(tx, of.Organization, of.Month, t)
			end := "RELEASE one_tally"
			if err != nil {
				end = "ROLLBACK TO one_tally; RELEASE one_tally"
			}
			if _, ended := tx.Exec(end); ended != nil {
				return errors.Join(err, ended)
			}
			if err != nil {
				refused[of.Organization] = errors.Join(refused[of.Organization], fmt.Errorf("copy the count of %s: %w", of.Month, err))
				delete(all, of)
			}
		}
		return nil
	})
	if err == nil {
		clear(all)
	} else if all == nil {
		take() // the turn did not come
	}
	return refused, err
}

// CopyTallyLater is CopyTally without holding anything up: one write has the newest tally of
// every organization that asked by the time its turn comes, and one that can't be written, which
// the log names, keeps no other out. Where the whole write fails what it had goes with the
// next one (underway.Gathered). A stop waits for it (Work).
func (m *Main) CopyTallyLater(organization, month string, t Tally) {
	m.tallies.Later(m.Work, "count", MonthOf{organization, month}, t, func(take func() map[MonthOf]Tally) {
		refused, err := m.copyTallies(take)
		for organization, err := range refused {
			log.Printf("organization %s: %v", organization, err)
		}
		if err != nil {
			log.Printf("copy the counts of %d months: %v", len(take()), err)
		}
	})
}

// Usage is what an organization uses: the forms that are there, people with the invites that
// wait, and the messages of this month.
func (m *Main) Usage(organization string) (plan.Usage, error) {
	now := m.now()
	var u plan.Usage
	err := m.db.QueryRow(`SELECT
		(`+formsThere+`),
		COALESCE(t.accepted, 0), COALESCE(t.held, 0), COALESCE(n.emails, 0)
		FROM organizations o LEFT JOIN usage t ON t.organization_id = o.id AND t.month = ?
		LEFT JOIN emails_used n ON n.organization_id = o.id AND n.month = ?
		WHERE o.id = ?`,
		organization, AForm, plan.Month(now), plan.Month(now), organization).Scan(&u.Forms, &u.Messages, &u.Held, &u.Emails)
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
	n, err = formsOf(m.db.QueryRow, organization)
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
