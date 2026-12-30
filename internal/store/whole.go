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
	"io"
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

// Freebies is what each form gives, by the form's id.
func (w *Whole) Freebies() (map[string]Freebie, error) {
	all, err := dbconn.All(w.tx, scanFreebie, "SELECT "+freebieColumns+" FROM freebies")
	if err != nil {
		return nil, fmt.Errorf("freebies: %w", err)
	}
	of := make(map[string]Freebie, len(all))
	for _, one := range all {
		of[one.FormID] = one
	}
	return of, nil
}

// FreebieFile writes the file of one of them into into, piece by piece.
func (w *Whole) FreebieFile(f Freebie, into io.Writer) error { return copyFile(w.tx, f, into) }

// Gifts does do with who got a freebie, of each form in the order they got it.
func (w *Whole) Gifts(do func(Gift) error) error {
	return dbconn.Each(w.tx, scanGift, do, "SELECT "+giftColumns+" FROM gifts ORDER BY form_id, rowid")
}

// Steps is the steps of a form from top to bottom, those that are off too.
func (w *Whole) Steps(formID string) ([]Step, error) {
	out, err := stepsOf(w.tx, formID)
	if err != nil {
		return nil, fmt.Errorf("steps: %w", err)
	}
	return out, nil
}

// Tags is the tags of a message, in the order they were put there.
func (w *Whole) Tags(messageID string) ([]Tagged, error) {
	all, err := tagsOf(w.tx, []string{messageID})
	if err != nil {
		return nil, fmt.Errorf("tags: %w", err)
	}
	return all[messageID], nil
}

// Runs is what each step did of a message, from top to bottom.
func (w *Whole) Runs(messageID string) ([]Run, error) {
	out, err := runsOf(w.tx, messageID)
	if err != nil {
		return nil, fmt.Errorf("runs: %w", err)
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

// The messages of a form in its inbox, and the held ones that can be read.
const (
	ofInbox = "form_id = ? AND is_held = 0"
	ofHeld  = "form_id = ? AND is_held = 1 AND unread_text = 0"
)

// Messages does do with each message of a form in its inbox, newest first, as it is read.
func (w *Whole) Messages(formID string, do func(Submission) error) error {
	return w.newestFirst(ofInbox, formID, do)
}

// Held does the same with each held one that can be read.
func (w *Whole) Held(formID string, do func(Submission) error) error {
	return w.newestFirst(ofHeld, formID, do)
}

// MessagesAsTheyCome is Messages in no order, for what needs none.
func (w *Whole) MessagesAsTheyCome(formID string, do func(Submission) error) error {
	return dbconn.Each(w.tx, scanHeld, do, "SELECT "+heldColumns+" FROM submissions WHERE "+ofInbox, formID)
}

// HeldAsTheyCome is Held in no order.
func (w *Whole) HeldAsTheyCome(formID string, do func(Submission) error) error {
	return dbconn.Each(w.tx, scanHeld, do, "SELECT "+heldColumns+" FROM submissions WHERE "+ofHeld, formID)
}

// newestFirst reads the messages of a form one by one. What a message holds is large, and
// SQLite would write all of it once more into a file of the system's to sort it: what names the
// rows alone is put in order.
func (w *Whole) newestFirst(which, formID string, do func(Submission) error) error {
	rows, err := dbconn.All(w.tx, func(row dbconn.RowScanner) (rowid int64, err error) {
		var id string
		return rowid, row.Scan(&id, &rowid)
	}, "SELECT id, rowid FROM submissions WHERE "+which+" ORDER BY created_at DESC, id", formID)
	if err != nil {
		return err
	}
	for _, rowid := range rows {
		if err := dbconn.Each(w.tx, scanHeld, do, "SELECT "+heldColumns+" FROM submissions WHERE rowid = ?", rowid); err != nil {
			return err
		}
	}
	return nil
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
// counts all who signed up before it, those that wait too. It is counted here, and each is read
// by itself: a count of SQLite's would carry what they sent into a file of the system's.
func (w *Whole) SignUps(waitlistID string, do func(WaitlistEntry) error) error {
	type one struct {
		id string
		on bool
	}
	all, err := dbconn.All(w.tx, func(row dbconn.RowScanner) (e one, err error) {
		return e, row.Scan(&e.id, &e.on)
	}, "SELECT id, "+onList+" FROM waitlist_entries WHERE waitlist_id = ? ORDER BY rowid", waitlistID)
	if err != nil {
		return err
	}
	for i, e := range all {
		if !e.on {
			continue
		}
		if err := dbconn.Each(w.tx, scanEntry, do,
			"SELECT id, waitlist_id, email, data, ip, created_at, CAST(left_at AS TEXT), ? FROM waitlist_entries WHERE id = ?", i+1, e.id); err != nil {
			return err
		}
	}
	return nil
}

// SignUpsAsTheyCome is SignUps in no order and without their positions.
func (w *Whole) SignUpsAsTheyCome(waitlistID string, do func(WaitlistEntry) error) error {
	return dbconn.Each(w.tx, scanEntry, do,
		"SELECT id, waitlist_id, email, data, ip, created_at, CAST(left_at AS TEXT), 0 FROM waitlist_entries WHERE waitlist_id = ? AND "+onList, waitlistID)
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
	if size, err = dbconn.Size(s.db); err != nil {
		return 0, fmt.Errorf("size of the database: %w", err)
	}
	return size, nil
}
