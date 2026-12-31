package service

// The numbers of a day. The main database keeps messages by month alone and no history of what failed, so
// each thing that the owner's agent is told of by day is added up as it happens: numbers, with the id of the
// organization where it is one's, and nothing that anybody typed.

import (
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/binary"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/barancezayirli/formward/internal/dbconn"
	"github.com/barancezayirli/formward/internal/plan"
)

const (
	daySignUp        = "sign_up"
	dayAccepted      = "accepted"
	dayHeld          = "held"
	dayFailedStep    = "failed_step"
	dayFailedPayment = "failed_payment"
	dayRefused       = "refused" // an address that refused an email, by its mark
)

// daysKept is how long the numbers of a day stay: longer than the longest month, and than what is looked at
// for misuse. The mark of an address goes sooner, once it is looked at no more, as the privacy page says.
const (
	daysKept  = 62
	marksKept = MisuseDays
)

// addToDay adds to the number of a day. It is called for each count, so what is old is left to LetGoOfDays:
// to look for it reads every row of a month, and nobody else can write meanwhile.
func (m *Main) addToDay(to dbconn.ExecQuerier, at time.Time, what, organization string, mark int64, n int) error {
	if _, err := to.Exec("INSERT INTO daily (day, what, organization_id, mark, n) VALUES (?, ?, ?, ?, ?) "+
		"ON CONFLICT (day, what, organization_id, mark) DO UPDATE SET n = n + excluded.n",
		at.UTC().Format(time.DateOnly), what, organization, mark, n); err != nil {
		return fmt.Errorf("add to the numbers of a day: %w", err)
	}
	return nil
}

// LetGoOfDays removes the numbers of a day, and the marks, that are older than are kept. The daily work calls
// it, whether anything is counted or not.
func (m *Main) LetGoOfDays() error {
	now := m.now()
	if _, err := m.db.Exec("DELETE FROM daily WHERE day < ? OR (what = ? AND day < ?)", now.AddDate(0, 0, -daysKept).Format(time.DateOnly),
		dayRefused, now.AddDate(0, 0, 1-marksKept).Format(time.DateOnly)); err != nil {
		return fmt.Errorf("let go of old days: %w", err)
	}
	return nil
}

// countArrived adds to today what a newer tally of this month has beyond the one that is kept. A tally of
// another month is one that comes late, of which nobody can say on which day its messages came.
func (m *Main) countArrived(to dbconn.ExecQuerier, organization, month string, t Tally) error {
	now := m.now()
	if month != plan.Month(now) {
		return nil
	}
	var there bool
	var was Tally
	if err := to.QueryRow("SELECT EXISTS (SELECT 1 FROM organizations WHERE id = ? AND leaving_at IS NULL), "+
		"COALESCE((SELECT accepted FROM usage WHERE organization_id = ? AND month = ?), 0), "+
		"COALESCE((SELECT held FROM usage WHERE organization_id = ? AND month = ?), 0)",
		organization, organization, month, organization, month).Scan(&there, &was.Accepted, &was.Held); err != nil {
		return fmt.Errorf("read the count before: %w", err)
	}
	if !there {
		return nil
	}
	for what, more := range map[string]int{dayAccepted: t.Accepted - was.Accepted, dayHeld: t.Held - was.Held} {
		if more > 0 {
			if err := m.addToDay(to, now, what, organization, 0, more); err != nil {
				return err
			}
		}
	}
	return nil
}

// CountFailedStep counts a step of a message that is given up. refused is the address that a mail server would
// not take the email for, "" where it is none of that.
func (m *Main) CountFailedStep(organization, refused string) error {
	return m.countFailure("count a step that failed", organization, true, refused)
}

// CountRefused counts an address that a mail server would not take an email for, where the email was no step
// of a message.
func (m *Main) CountRefused(organization, address string) error {
	return m.countFailure("count an address that refused", organization, false, address)
}

// countFailure adds a failed step, an address that refused, or both. The address is kept as a number that only
// says whether two are the same, and no address can be read from it.
func (m *Main) countFailure(doing, organization string, step bool, refused string) error {
	err := m.write(func(tx *sql.Tx) error {
		// Of one that is being deleted, or is gone, nothing is kept any more.
		var there bool
		if err := tx.QueryRow("SELECT EXISTS (SELECT 1 FROM organizations WHERE id = ? AND leaving_at IS NULL)", organization).Scan(&there); err != nil || !there {
			return err
		}
		if step {
			if err := m.addToDay(tx, m.now(), dayFailedStep, organization, 0, 1); err != nil {
				return err
			}
		}
		if refused == "" {
			return nil
		}
		return m.addToDay(tx, m.now(), dayRefused, organization, m.mark(organization, refused), 1)
	})
	if err != nil {
		return failed(doing, err)
	}
	return nil
}

// mark is the number an address of one organization is kept as.
func (m *Main) mark(organization, address string) int64 {
	sum := hmac.New(sha256.New, m.Key)
	_, _ = io.WriteString(sum, organization+"\x00"+strings.ToLower(address)) // a sum refuses nothing
	return int64(binary.BigEndian.Uint64(sum.Sum(nil)) >> 1)
}
