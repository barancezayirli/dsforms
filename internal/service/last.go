package service

import (
	"database/sql"
	"errors"
	"fmt"
	"log"

	"github.com/barancezayirli/formward/internal/dbconn"
)

// LastUsed is the organization somebody used last, of those they are still in; when they
// have used none of these, another of theirs. It is ErrNotFound for whoever is in none.
// Those where their role is a preferred one come before the others, in the same order.
func (m *Main) LastUsed(userID string, preferred ...Role) (organization string, err error) {
	if err := m.db.QueryRow("SELECT organization_id FROM members WHERE user_id = ? ORDER BY role"+dbconn.InList+
		" DESC, used DESC, since, organization_id LIMIT 1", userID, dbconn.List(preferred)).Scan(&organization); err != nil {
		return "", fmt.Errorf("organization used last: %w", err)
	}
	return organization, nil
}

// LastUsedOpen is LastUsed of those that are not suspended. It is ErrNotFound where none of theirs is open.
func (m *Main) LastUsedOpen(userID string) (organization string, err error) {
	if err := m.db.QueryRow("SELECT m.organization_id FROM members m JOIN organizations o ON o.id = m.organization_id "+
		"WHERE m.user_id = ? AND NOT "+isSuspended+" ORDER BY m.used DESC, m.since, m.organization_id LIMIT 1", userID).Scan(&organization); err != nil {
		return "", fmt.Errorf("open organization used last: %w", err)
	}
	return organization, nil
}

// SetLastUsed keeps that somebody uses an organization now. It is ErrNoMember for anybody
// who is no member, and then nothing changes. It writes only when this is another one than
// before, so that looking at a page again does not wait for its turn to write.
// Exported for the tests of other packages: the program calls it nowhere.
func (m *Main) SetLastUsed(organization, userID string) error {
	last, err := isLastUsed(m.db.QueryRow, organization, userID)
	if err != nil || last {
		return err
	}
	return setLastUsed(m.db, organization, userID)
}

// isLastUsed says whether an organization is the one a member used last, as row reads it.
func isLastUsed(row func(string, ...any) *sql.Row, organization, userID string) (last bool, err error) {
	// A count of members' own, and not a time: two in one second are still told apart.
	if err := row(`SELECT used > 0 AND used = (SELECT MAX(used) FROM members WHERE user_id = ?)
		FROM members WHERE organization_id = ? AND user_id = ?`, userID, organization, userID).Scan(&last); err != nil {
		return false, fmt.Errorf("set the organization used last: %w", noMember(err))
	}
	return last, nil
}

func setLastUsed(to dbconn.ExecQuerier, organization, userID string) error {
	res, err := to.Exec(`UPDATE members SET used = (SELECT MAX(used) FROM members WHERE user_id = ?) + 1
		WHERE organization_id = ? AND user_id = ?`, userID, organization, userID)
	if err := dbconn.Reached(res, err, ErrNoMember); err != nil {
		return fmt.Errorf("set the organization used last: %w", err)
	}
	return nil
}

// SetLastUsedLater is SetLastUsed without holding up the request: it lets nobody in, so a
// failure is a log line. One write has all people who came meanwhile, and keeps of each the
// organization that was the last when its turn comes. Where the whole write fails what it had
// goes with the next one (underway.Gathered). A stop waits for it.
func (m *Main) SetLastUsedLater(organization, userID string) {
	m.lastUses.Later(m.Work, "organization used last", userID, organization, func(newest func() map[string]string) {
		var all map[string]string
		err := m.write(func(tx *sql.Tx) error {
			all = newest() // read here, with the turn to write
			for userID, organization := range all {
				last, err := isLastUsed(tx.QueryRow, organization, userID)
				if err == nil && !last {
					err = setLastUsed(tx, organization, userID)
				}
				// Who is no member keeps none of the others out.
				if err != nil {
					log.Printf("keeping the organization that user %s used last: %v", userID, err)
					delete(all, userID)
				}
			}
			return nil
		})
		if err != nil {
			log.Printf("keeping the organization that %d users used last: %v", len(newest()), err)
			return
		}
		clear(all)
	})
}

// noMember names the error of a member that is not there.
func noMember(err error) error {
	if errors.Is(err, ErrNotFound) {
		return broken{ErrNoMember, err}
	}
	return err
}
