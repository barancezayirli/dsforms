package service

import (
	"errors"
	"fmt"
)

// LastUsed is the organization somebody used last, of those they are still in; when they
// have used none of these, another of theirs. It is ErrNotFound for whoever is in none.
func (m *Main) LastUsed(userID string) (organization string, err error) {
	if err := m.db.QueryRow("SELECT organization_id FROM members WHERE user_id = ? ORDER BY used DESC, since, organization_id LIMIT 1",
		userID).Scan(&organization); err != nil {
		return "", fmt.Errorf("organization used last: %w", err)
	}
	return organization, nil
}

// SetLastUsed keeps that somebody uses an organization now. It is ErrNoMember for anybody
// who is no member, and then nothing changes. It writes only when this is another one than
// before, so that looking at a page again does not wait for its turn to write.
func (m *Main) SetLastUsed(organization, userID string) error {
	var last bool
	// A count of members' own, and not a time: two in one second are still told apart.
	if err := m.db.QueryRow(`SELECT used > 0 AND used = (SELECT MAX(used) FROM members WHERE user_id = ?)
		FROM members WHERE organization_id = ? AND user_id = ?`, userID, organization, userID).Scan(&last); err != nil {
		return fmt.Errorf("set the organization used last: %w", noMember(err))
	}
	if last {
		return nil
	}
	res, err := m.db.Exec(`UPDATE members SET used = (SELECT MAX(used) FROM members WHERE user_id = ?) + 1
		WHERE organization_id = ? AND user_id = ?`, userID, organization, userID)
	if err := changed(res, err, ErrNoMember); err != nil {
		return fmt.Errorf("set the organization used last: %w", err)
	}
	return nil
}

// SetLastUsedLater is SetLastUsed without holding up the request: it lets nobody in, so a
// failure is a log line. At most one such write waits for each person, and it keeps the
// organization that was the last when its turn comes. A stop waits for it.
func (m *Main) SetLastUsedLater(organization, userID string) { panic("todo") }

// noMember names the error of a member that is not there.
func noMember(err error) error {
	if errors.Is(err, ErrNotFound) {
		return broken{ErrNoMember, err}
	}
	return err
}
