package service

// The versions of the terms that somebody accepted, and when they were told of one.

import (
	"database/sql"
	"errors"
	"time"

	"github.com/barancezayirli/formward/internal/dbconn"
)

// accepts is the row of terms_accepted that stands for having accepted the version ?2: of that
// version, or of one after it, so that going back to the terms before asks nobody. A version is
// a day, and what else stands there is of neither.
const accepts = "(version = ?2 OR version > ?2 AND length(version) = 10 AND version GLOB '[0-9][0-9][0-9][0-9]-[0-9][0-9]-[0-9][0-9]')"

const hasAccepted = "EXISTS (SELECT 1 FROM terms_accepted WHERE user_id = ?1 AND " + accepts + ")"

// ToldOfTerms says whether somebody has accepted this version of the terms, and when the email
// about it went to them: the zero time where none did.
func (m *Main) ToldOfTerms(userID, version string) (accepted bool, told time.Time, err error) {
	if err := m.db.QueryRow("SELECT "+hasAccepted, userID, version).Scan(&accepted); err != nil {
		return false, told, failed("read the accepted terms", err)
	}
	if accepted {
		return true, told, nil
	}
	var at sql.NullTime
	err = m.db.QueryRow("SELECT told_at FROM announced_to WHERE announcement = ? AND user_id = ?", announcementID(newTerms, version), userID).Scan(&at)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return false, told, failed("read when the terms were told", err)
	}
	return false, at.Time, nil
}

// AcceptTerms keeps that somebody accepts this version. Said again, the first moment stays.
func (m *Main) AcceptTerms(userID, version string) error {
	_, err := m.db.Exec("INSERT OR IGNORE INTO terms_accepted (user_id, version, accepted_at) VALUES (?, ?, ?)",
		userID, version, dbconn.Timestamp(m.now()))
	if err != nil {
		return failed("keep what was accepted", err)
	}
	return nil
}
