package store

// Everything of a database as it was at one moment, for the file with everything of an
// organization (internal/takeout). Every read is one of one transaction that only reads:
// whoever writes meanwhile does not wait for it. As everywhere, of what waits only the number
// is told, and of a held one above the allowance too.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/barancezayirli/formward/internal/dbconn"
	"github.com/barancezayirli/formward/internal/screen"
)

// Whole is a database at one moment. Close it, also after an error of its reads.
type Whole struct{ tx *sql.Tx }

// ReadWhole begins to read s as it is now. ctx ends it, and every read after that fails.
// It is no method of Store, whose methods each say one thing as it is at their call.
func ReadWhole(ctx context.Context, s *Store) (*Whole, error) {
	moment, err := dbconn.Reading(ctx, s.db)
	if err != nil {
		return nil, fmt.Errorf("read the whole database: %w", err)
	}
	w := &Whole{moment}
	// The moment is that of the first read.
	var forms int
	if err := moment.QueryRow("SELECT COUNT(*) FROM forms").Scan(&forms); err != nil {
		return nil, errors.Join(fmt.Errorf("read the whole database: %w", err), w.Close())
	}
	return w, nil
}

// Close lets the moment go.
func (w *Whole) Close() error {
	if err := w.tx.Rollback(); err != nil && !errors.Is(err, sql.ErrTxDone) {
		return fmt.Errorf("end reading the whole database: %w", err)
	}
	return nil
}

// Forms is every form, newest first.
func (w *Whole) Forms() ([]Form, error) {
	out, err := formRows(w.tx, "")
	if err != nil {
		return nil, fmt.Errorf("forms: %w", err)
	}
	return out, nil
}

// Waitlists is every waitlist, newest first.
func (w *Whole) Waitlists() ([]Waitlist, error) {
	out, err := dbconn.All(w.tx, func(row dbconn.RowScanner) (l Waitlist, err error) {
		return l, row.Scan(&l.ID, &l.Name, &l.Redirect, &l.ConfirmSubject, &l.ConfirmBody, &l.CreatedAt)
	}, "SELECT id, name, redirect, confirm_subject, confirm_body, created_at FROM waitlists ORDER BY created_at DESC, id")
	if err != nil {
		return nil, fmt.Errorf("waitlists: %w", err)
	}
	return out, nil
}

// Rules is every filter rule.
func (w *Whole) Rules() ([]screen.Rule, error) {
	out, err := filterRules(w.tx)
	if err != nil {
		return nil, fmt.Errorf("filter rules: %w", err)
	}
	return out, nil
}

// LeftOut is how many there are of what nothing else is told of.
type LeftOut struct{ Messages, SignUps, Held int }

// LeftOut counts the messages and sign-ups that wait, and the held ones that can't be read.
func (w *Whole) LeftOut() (n LeftOut, err error) {
	err = w.tx.QueryRow(`SELECT
		(SELECT COUNT(*) FROM submissions WHERE is_held = ?),
		(SELECT COUNT(*) FROM waitlist_entries WHERE `+offList+`),
		(SELECT COUNT(*) FROM submissions WHERE is_held = ? AND unread_text = 1)`, stateWaits, stateHeld).
		Scan(&n.Messages, &n.SignUps, &n.Held)
	if err != nil {
		return n, fmt.Errorf("count what is left out: %w", err)
	}
	return n, nil
}

// Messages does do with each message of a form in its inbox, newest first, as it is read.
func (w *Whole) Messages(formID string, do func(Submission) error) error {
	return dbconn.Each(w.tx, scanHeld, do,
		"SELECT "+heldColumns+" FROM submissions WHERE form_id = ? AND is_held = 0 ORDER BY created_at DESC, id", formID)
}

// Held does the same with each held one that can be read.
func (w *Whole) Held(formID string, do func(Submission) error) error {
	return dbconn.Each(w.tx, scanHeld, do,
		"SELECT "+heldColumns+" FROM submissions WHERE form_id = ? AND is_held = 1 AND unread_text = 0 ORDER BY created_at DESC, id", formID)
}

// Reasons is why a message is held.
func (w *Whole) Reasons(id string) ([]SpamSignal, error) {
	out, err := dbconn.All(w.tx, scanSignal, reasonsOf, id)
	if err != nil {
		return nil, fmt.Errorf("submission signals: %w", err)
	}
	return out, nil
}

// SignUps does do with each sign-up of a waitlist, the first to join first. Its position
// counts all who signed up before it, those that wait too.
func (w *Whole) SignUps(waitlistID string, do func(WaitlistEntry) error) error {
	return dbconn.Each(w.tx, scanEntry, do, `SELECT id, waitlist_id, email, data, ip, created_at, position FROM (
		SELECT e.*, e.rowid AS n, ROW_NUMBER() OVER (ORDER BY e.rowid) AS position FROM waitlist_entries e WHERE e.waitlist_id = ?)
		WHERE `+onList+` ORDER BY n`, waitlistID)
}

// Sent does do with each email that was sent to a waitlist, the first first.
func (w *Whole) Sent(do func(Broadcast) error) error {
	return dbconn.Each(w.tx, func(row dbconn.RowScanner) (b Broadcast, err error) {
		return b, row.Scan(&b.ID, &b.WaitlistID, &b.Subject, &b.Body, &b.Status, &b.CreatedAt)
	}, do, "SELECT id, waitlist_id, subject, body, status, created_at FROM broadcasts ORDER BY created_at, id")
}

// SentTo is one person that an email to a waitlist was for, and what became of it.
type SentTo struct {
	BroadcastID, WaitlistID, Email, Status, Error string
	Attempts                                      int
	UpdatedAt                                     time.Time
}

// Recipients does do with each person of each of those emails.
func (w *Whole) Recipients(do func(SentTo) error) error {
	return dbconn.Each(w.tx, func(row dbconn.RowScanner) (s SentTo, err error) {
		return s, row.Scan(&s.BroadcastID, &s.WaitlistID, &s.Email, &s.Status, &s.Error, &s.Attempts, &s.UpdatedAt)
	}, do, `SELECT d.broadcast_id, b.waitlist_id, d.email, d.status, d.error, d.attempts, d.updated_at
		FROM deliveries d JOIN broadcasts b ON b.id = d.broadcast_id ORDER BY b.created_at, b.id, d.rowid`)
}

// Size is how many bytes the database takes, with what its log still holds.
func Size(s *Store) (size int64, err error) {
	if err := s.db.QueryRow("SELECT page_count * page_size FROM pragma_page_count(), pragma_page_size()").Scan(&size); err != nil {
		return 0, fmt.Errorf("size of the database: %w", err)
	}
	return size, nil
}
