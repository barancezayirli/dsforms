package service

import (
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/barancezayirli/formward/internal/dbconn"
	"github.com/barancezayirli/formward/internal/sender"
)

// Which owner was told of which limit of a month. A limit is noted once, with a row for each
// owner of that moment, and each row is sent by itself: claimed right before, so that no two
// send it, and settled once nothing more is to be sent.

// The emails of a limit: few of a month are left, and messages wait. Of the emails of a
// month: few are left, and all are used.
const (
	NearLimit     = "near"
	OverLimit     = "over"
	NearEmails    = "emails-near"
	EmailsAllUsed = "emails-over"
)

// LimitEmail is the email to one owner about one limit of a month.
type LimitEmail struct {
	Organization, Month, Kind string
	Limit                     int // the number in force
	User                      string
}

// NoteLimit notes that these owners are to be told of a limit: of this kind, month and number.
// The number noted takes the place of every other of the month and kind, of which nothing more
// is to be sent. One that was noted before is to be sent again to who was never told it and was
// not given up. Whoever becomes an owner after it was noted has no email of it.
//
// With anyNumber, for a month that has ended, an owner who was told any number hears no more,
// and another number is not noted while one is still to be told or was given up.
//
// Every message from there on asks, so what is noted already takes no turn to write.
func (m *Main) NoteLimit(e LimitEmail, owners []string, anyNumber bool) error {
	n := limitNote{e, owners, anyNumber}
	does, err := n.read(m.db)
	if err == nil && does.something() {
		err = m.write(n.write)
	}
	if err != nil {
		return fmt.Errorf("note a limit of organization %q: %w", e.Organization, err)
	}
	return nil
}

type limitNote struct {
	e         LimitEmail
	owners    []string
	anyNumber bool
}

// noting is what a note has to change.
type noting struct{ add, settle, revive bool }

func (n noting) something() bool { return n.add || n.settle || n.revive }

const (
	// ofKind picks the rows of an organization, month and kind.
	ofKind = " WHERE organization_id = ? AND month = ? AND kind = ?"
	// told says of an owner that an email of the month and kind reached them.
	told = "user_id IN (SELECT user_id FROM limit_emails" + ofKind + " AND sent = 1)"
)

func (n limitNote) kind(more ...any) []any {
	return append([]any{n.e.Organization, n.e.Month, n.e.Kind}, more...)
}

// revivable picks the rows of the number that are to be sent after all.
func (n limitNote) revivable() (where string, args []any) {
	where = ofKind + " AND bound = ? AND settled = 1 AND sent = 0 AND tries < ? AND user_id" + dbconn.InList +
		" AND NOT (? AND " + told + ")"
	args = n.kind(n.e.Limit, sender.SendTries)
	return where, append(append(args, dbconn.List(n.owners), n.anyNumber), n.kind()...)
}

func (n limitNote) read(db interface {
	QueryRow(string, ...any) *sql.Row
}) (noting, error) {
	where, args := n.revivable()
	var noted, pending, holds, revive bool
	err := db.QueryRow("SELECT EXISTS (SELECT 1 FROM limit_emails"+ofKind+" AND bound = ?),"+
		" EXISTS (SELECT 1 FROM limit_emails"+ofKind+" AND bound <> ? AND settled = 0),"+
		" EXISTS (SELECT 1 FROM limit_emails"+ofKind+" AND bound <> ? AND sent = 0 AND (settled = 0 OR tries >= ?)),"+
		" EXISTS (SELECT 1 FROM limit_emails"+where+")",
		slices.Concat(n.kind(n.e.Limit), n.kind(n.e.Limit), n.kind(n.e.Limit, sender.SendTries), args)...).Scan(&noted, &pending, &holds, &revive)
	if !noted {
		add := !(n.anyNumber && holds)
		return noting{add: add, settle: add && pending}, err
	}
	return noting{settle: pending, revive: revive}, err
}

func (n limitNote) write(tx *sql.Tx) error {
	does, err := n.read(tx)
	if err != nil {
		return err
	}
	if does.settle {
		if _, err := tx.Exec("UPDATE limit_emails SET settled = 1"+ofKind+" AND bound <> ?", n.kind(n.e.Limit)...); err != nil {
			return err
		}
	}
	if does.revive {
		where, args := n.revivable()
		if _, err := tx.Exec("UPDATE limit_emails SET settled = 0"+where, args...); err != nil {
			return err
		}
	}
	if !does.add {
		return nil
	}
	// Nobody is told of the limits of one that is being deleted.
	if err := stays(tx, n.e.Organization); errors.Is(err, ErrNotFound) {
		return nil
	} else if err != nil {
		return err
	}
	for _, user := range n.owners {
		// One who hears no more has a settled row, so that the number is noted all the same.
		if _, err := tx.Exec("INSERT INTO limit_emails (organization_id, month, kind, bound, user_id, settled)"+
			" SELECT ?, ?, ?, ?, ?, ? AND EXISTS (SELECT 1 FROM limit_emails"+ofKind+" AND user_id = ? AND sent = 1)",
			slices.Concat(n.kind(n.e.Limit, user, n.anyNumber), n.kind(user))...); err != nil {
			return err
		}
	}
	return nil
}

// dueLimits is how many are listed at once: more than any organization has owners.
const dueLimits = 500

// LimitsDue is what of an organization is still to be sent, of those that failed no more
// than tried times and that nobody has claimed.
func (m *Main) LimitsDue(organization string, tried int) ([]LimitEmail, error) {
	at, far := dbconn.Moment(m.now())
	out, err := dbconn.All(m.db, func(row dbconn.RowScanner) (e LimitEmail, err error) {
		err = row.Scan(&e.Organization, &e.Month, &e.Kind, &e.Limit, &e.User)
		return e, err
	}, "SELECT organization_id, month, kind, bound, user_id FROM limit_emails WHERE organization_id = ? AND settled = 0"+
		" AND tries <= ? AND "+dbconn.Unclaimed("claimed_until")+" ORDER BY month, kind, bound, user_id LIMIT ?",
		organization, tried, at, far, dueLimits)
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

// ownerEmail is the row of an email to one owner that goes out once: of a limit, or of a
// payment that failed. Each is claimed right before it is sent, so that no two send it.
type ownerEmail struct {
	table, where string
	key          []any
	failed       string // what else a refused try writes, "" for nothing
}

func (e LimitEmail) row() ownerEmail {
	return ownerEmail{table: "limit_emails", where: oneLimit, key: e.key()}
}

func (m *Main) claimEmail(e ownerEmail, until time.Time, tried int) (bool, error) {
	at, far := dbconn.Moment(m.now())
	n, err := dbconn.Changed(m.db.Exec("UPDATE "+e.table+" SET claimed_until = ?"+e.where+" AND settled = 0 AND tries <= ? AND "+dbconn.Unclaimed("claimed_until"),
		slices.Concat([]any{dbconn.Timestamp(until)}, e.key, []any{tried, at, far})...))
	return n == 1, err
}

// setEmail writes what became of an email.
func (m *Main) setEmail(e ownerEmail, set string) error {
	_, err := m.db.Exec("UPDATE "+e.table+" SET "+set+e.where, e.key...)
	return err
}

const (
	settledEmail   = "settled = 1, claimed_until = ''"
	sentEmail      = "sent = 1, settled = 1, claimed_until = ''"
	unclaimedEmail = "claimed_until = ''"
)

func (m *Main) emailFailed(e ownerEmail) (givenUp int, err error) {
	err = m.write(func(tx *sql.Tx) error {
		return tx.QueryRow("UPDATE "+e.table+" SET tries = tries + 1, claimed_until = '', settled = settled OR tries + 1 >= ?"+e.failed+e.where+" RETURNING tries >= ?",
			slices.Concat([]any{sender.SendTries}, e.key, []any{sender.SendTries})...).Scan(&givenUp)
	})
	return givenUp, err
}

// ClaimLimit claims an email until a moment, and says false when there is nothing to send
// any more or somebody else has it.
func (m *Main) ClaimLimit(e LimitEmail, until time.Time, tried int) (bool, error) {
	mine, err := m.claimEmail(e.row(), until, tried)
	if err != nil {
		return false, fmt.Errorf("claim the email of a limit: %w", err)
	}
	return mine, nil
}

// SettleLimit notes that nothing is to be sent: it says nothing that is so any more. The
// number can be noted again.
func (m *Main) SettleLimit(e LimitEmail) error {
	if err := m.setEmail(e.row(), settledEmail); err != nil {
		return fmt.Errorf("settle the email of a limit: %w", err)
	}
	return nil
}

// LimitSent notes that an email was sent, or may have arrived: this number is told, and is
// not noted for its owner again.
func (m *Main) LimitSent(e LimitEmail) error {
	if err := m.setEmail(e.row(), sentEmail); err != nil {
		return fmt.Errorf("note the email of a limit as sent: %w", err)
	}
	return nil
}

// UnclaimLimit gives a claim back: nothing was tried.
func (m *Main) UnclaimLimit(e LimitEmail) error {
	if err := m.setEmail(e.row(), unclaimedEmail); err != nil {
		return fmt.Errorf("give the email of a limit back: %w", err)
	}
	return nil
}

// LimitFailed counts an attempt that failed and gives the claim back. With the last there
// is the email is given up, and it says 1. What is settled stays settled.
func (m *Main) LimitFailed(e LimitEmail) (givenUp int, err error) {
	if givenUp, err = m.emailFailed(e.row()); err != nil {
		return 0, fmt.Errorf("count a failed email of a limit: %w", err)
	}
	return givenUp, nil
}
