package service

import (
	"database/sql"
	"fmt"
	"time"

	"github.com/barancezayirli/formward/internal/dbconn"
)

// Which owner was told of which limit of a month. A limit is noted once, with a row for each
// owner of that moment, and each row is sent by itself: claimed right before, so that no two
// send it, and settled once nothing more is to be sent.

// The two emails of a limit: few of a month are left, and messages wait.
const (
	NearLimit = "near"
	OverLimit = "over"
)

// limitTries is after how many failed attempts an email of a limit is given up: as many as
// a notice of a message has (store.SendTries).
const limitTries = 3

// LimitEmail is the email to one owner about one limit of a month.
type LimitEmail struct {
	Organization, Month, Kind string
	Limit                     int // the number in force
	User                      string
}

// NoteLimit notes that these owners are to be told of a limit, unless that one is noted: the
// same kind, month and number, or with anyNumber the same kind and month at all. Whoever
// becomes an owner later has no email of it.
func (m *Main) NoteLimit(e LimitEmail, owners []string, anyNumber bool) error {
	err := m.write(func(tx *sql.Tx) error {
		var noted bool
		if err := tx.QueryRow("SELECT EXISTS (SELECT 1 FROM limit_emails WHERE organization_id = ? AND month = ? AND kind = ? AND (? OR bound = ?))",
			e.Organization, e.Month, e.Kind, anyNumber, e.Limit).Scan(&noted); err != nil || noted {
			return err
		}
		for _, user := range owners {
			if _, err := tx.Exec("INSERT INTO limit_emails (organization_id, month, kind, bound, user_id) VALUES (?, ?, ?, ?, ?)",
				e.Organization, e.Month, e.Kind, e.Limit, user); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("note a limit of organization %q: %w", e.Organization, err)
	}
	return nil
}

// dueLimits is how many are listed at once: more than any organization has owners.
const dueLimits = 500

// LimitsDue is what of an organization is still to be sent, of those that failed no more
// than tried times and that nobody has claimed.
func (m *Main) LimitsDue(organization string, tried int) ([]LimitEmail, error) {
	out, err := all(m.db, func(row dbconn.RowScanner) (e LimitEmail, err error) {
		err = row.Scan(&e.Organization, &e.Month, &e.Kind, &e.Limit, &e.User)
		return e, err
	}, "SELECT organization_id, month, kind, bound, user_id FROM limit_emails WHERE organization_id = ? AND settled = 0"+
		" AND tries <= ? AND claimed_until < ? ORDER BY month, kind DESC, bound, user_id LIMIT ?",
		organization, tried, dbconn.Timestamp(m.now()), dueLimits)
	if err != nil {
		return nil, fmt.Errorf("list the emails of limits: %w", err)
	}
	return out, nil
}

// oneLimit picks the row of a LimitEmail, with key.
const oneLimit = " WHERE organization_id = ? AND month = ? AND kind = ? AND bound = ? AND user_id = ?"

func (e LimitEmail) key(before ...any) []any {
	return append(before, e.Organization, e.Month, e.Kind, e.Limit, e.User)
}

// ClaimLimit claims an email until a moment, and says false when there is nothing to send
// any more or somebody else has it.
func (m *Main) ClaimLimit(e LimitEmail, until time.Time, tried int) (bool, error) {
	res, err := m.db.Exec("UPDATE limit_emails SET claimed_until = ?"+oneLimit+" AND settled = 0 AND tries <= ? AND claimed_until < ?",
		append(e.key(dbconn.Timestamp(until)), tried, dbconn.Timestamp(m.now()))...)
	var n int64
	if err == nil {
		n, err = res.RowsAffected()
	}
	if err != nil {
		return false, fmt.Errorf("claim the email of a limit: %w", err)
	}
	return n == 1, nil
}

// SettleLimit notes that nothing more is to be sent: it was, it may have been, or it says
// nothing that is so any more.
func (m *Main) SettleLimit(e LimitEmail) error {
	if _, err := m.db.Exec("UPDATE limit_emails SET settled = 1, claimed_until = ''"+oneLimit, e.key()...); err != nil {
		return fmt.Errorf("settle the email of a limit: %w", err)
	}
	return nil
}

// LimitSent notes that an email was sent, or may have arrived: this number is told, and is
// not noted for its owner again.
func (m *Main) LimitSent(e LimitEmail) error { panic("todo") }

// UnclaimLimit gives a claim back: nothing was tried.
func (m *Main) UnclaimLimit(e LimitEmail) error {
	if _, err := m.db.Exec("UPDATE limit_emails SET claimed_until = ''"+oneLimit, e.key()...); err != nil {
		return fmt.Errorf("give the email of a limit back: %w", err)
	}
	return nil
}

// LimitFailed counts an attempt that failed and gives the claim back. With the last there
// is the email is given up, and it says 1.
func (m *Main) LimitFailed(e LimitEmail) (givenUp int, err error) {
	err = m.write(func(tx *sql.Tx) error {
		return tx.QueryRow("UPDATE limit_emails SET tries = tries + 1, claimed_until = '', settled = tries + 1 >= ?"+oneLimit+" RETURNING settled",
			e.key(limitTries)...).Scan(&givenUp)
	})
	if err != nil {
		return 0, fmt.Errorf("count a failed email of a limit: %w", err)
	}
	return givenUp, nil
}
