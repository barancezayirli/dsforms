package service

import (
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/barancezayirli/formward/internal/dbconn"
)

// What the main database keeps for the work that nobody asks for: when the last nightly
// round was, whom to look at after a change, and who has emails to send.

// LastRound is when the last nightly round that reached every organization was done, and the
// zero time before the first.
func (m *Main) LastRound() (time.Time, error) {
	var at time.Time
	err := m.db.QueryRow("SELECT done_at FROM rounds").Scan(&at)
	if errors.Is(err, sql.ErrNoRows) {
		return time.Time{}, nil
	}
	if err != nil {
		return time.Time{}, fmt.Errorf("last round: %w", err)
	}
	return at.UTC(), nil
}

// RoundDone notes that a round was done at a moment. One that comes late never makes it
// earlier. But one that is noted as later than it is now was left by a clock that was
// ahead, and gives way.
func (m *Main) RoundDone(at time.Time) error {
	err := m.write(func(tx *sql.Tx) error {
		if _, err := tx.Exec("INSERT INTO rounds (id, done_at) VALUES (1, ?) ON CONFLICT (id) DO UPDATE SET done_at = "+
			"CASE WHEN done_at > ? THEN excluded.done_at ELSE max(done_at, excluded.done_at) END",
			dbconn.Timestamp(at), dbconn.Timestamp(m.now())); err != nil {
			return err
		}
		// News of Stripe that was looked at is forgotten after a month.
		if _, err := tx.Exec("DELETE FROM stripe_news WHERE looked = 1 AND noted_at < ?", dbconn.Timestamp(at.Add(-newsKept))); err != nil {
			return err
		}
		// Nor is what is done with: warnings that were told, and emails of payments.
		old := at.Add(-notesKept)
		if _, err := tx.Exec("DELETE FROM stripe_warnings WHERE told_at < ? AND substr(trouble, 1, length(?)) <> ?",
			dbconn.Timestamp(old), OwedByHand, OwedByHand); err != nil {
			return err
		}
		if _, err := tx.Exec("DELETE FROM payment_emails WHERE since < ? AND settled = 1", inNanos(old)); err != nil {
			return err
		}
		// A note of money that was settled after its organization was deleted would keep its id.
		// One of a payment for nobody stays as long as news of it may come again, which would
		// have it told twice.
		_, err := tx.Exec("DELETE FROM second_subscriptions WHERE paid_back = 1 AND told = 1 "+
			"AND (organization IN (SELECT id FROM deleted_organizations) OR organization = '' AND noted_at < ?)",
			dbconn.Timestamp(at.Add(-newsKept)))
		return err
	})
	if err != nil {
		return fmt.Errorf("note the round: %w", err)
	}
	return nil
}

// Look is a note that what an organization may do was changed. It is made in the write that
// changes it.
type Look struct {
	Organization string
	Change       int64 // another one after each change
}

// ToLookAt is the organizations that were noted and not looked at since, the longest noted first.
func (m *Main) ToLookAt() ([]Look, error) {
	out, err := dbconn.All(m.db, func(sc dbconn.RowScanner) (l Look, err error) { return l, sc.Scan(&l.Organization, &l.Change) },
		"SELECT organization_id, change FROM to_look_at ORDER BY since, organization_id")
	if err != nil {
		return nil, fmt.Errorf("list whom to look at: %w", err)
	}
	return out, nil
}

// LookedAt takes a note away. One of a later change stays.
func (m *Main) LookedAt(l Look) error {
	if _, err := m.db.Exec("DELETE FROM to_look_at WHERE organization_id = ? AND change = ?", l.Organization, l.Change); err != nil {
		return fmt.Errorf("looked at: %w", err)
	}
	return nil
}

// DueNote is a note that an organization has something to send from a moment on: an email to a
// waitlist (mail_due), or a step of a message (steps_due).
type DueNote struct {
	Organization string
	Due          time.Time
	Note         int64 // another one each time it is noted
}

// DueMail is the note of an email to a waitlist.
type DueMail = DueNote

// noteDue is the write of a note, with a number that no other note of the organization has had,
// so that whoever takes a note away takes the one that was read and no later one. When one
// that is due earlier is there, that moment stays.
func noteDue(table, organization string, at time.Time) func(tx *sql.Tx) error {
	return func(tx *sql.Tx) error {
		res, err := tx.Exec("INSERT INTO "+table+" (organization_id, due, note) SELECT id, ?, random() FROM organizations WHERE id = ? AND leaving_at IS NULL "+
			"ON CONFLICT (organization_id) DO UPDATE SET due = min(due, excluded.due), note = excluded.note",
			dbconn.Timestamp(at), organization)
		return dbconn.Reached(res, err, noOrganization(organization))
	}
}

// dueNow is the notes whose moment has come, the longest due first. One that a clock which was
// ahead put off has come too (dbconn.Due).
func (m *Main) dueNow(table string) ([]DueNote, error) {
	at, far := dbconn.Moment(m.now())
	return dbconn.All(m.db, scanDue, "SELECT "+dueColumns+" FROM "+table+" WHERE "+dbconn.Due("due")+" ORDER BY due, organization_id",
		at, far)
}

// MailDue notes that an organization has an email to a waitlist to send at a moment.
func (m *Main) MailDue(organization string, at time.Time) error {
	if err := m.writeNotes(noteDue("mail_due", organization, at))[0]; err != nil {
		return fmt.Errorf("note an email that is due: %w", err)
	}
	return nil
}

// StepsDue notes that an organization has a step of a message to be done at a moment.
func (m *Main) StepsDue(organization string, at time.Time) error {
	if err := m.writeNotes(noteDue("steps_due", organization, at))[0]; err != nil {
		return fmt.Errorf("note a step that is due: %w", err)
	}
	return nil
}

// StepsDueOfMany is StepsDue of many in one write, for a round that waits until they are
// written. One that can't be noted keeps no other out. The answer has why, by organization,
// and is empty when all are noted.
func (m *Main) StepsDueOfMany(organizations []string, at time.Time) (failed map[string]error) {
	failed = map[string]error{}
	if len(organizations) == 0 {
		return failed
	}
	notes := make([]func(tx *sql.Tx) error, len(organizations))
	for i, organization := range organizations {
		notes[i] = noteDue("steps_due", organization, at)
	}
	for i, err := range m.writeNotes(notes...) {
		if err != nil {
			failed[organizations[i]] = fmt.Errorf("note a step that is due: %w", err)
		}
	}
	return failed
}

// StepsToDo is the notes of steps whose moment has come, the longest due first.
func (m *Main) StepsToDo() ([]DueNote, error) {
	out, err := m.dueNow("steps_due")
	if err != nil {
		return nil, fmt.Errorf("list the steps that are due: %w", err)
	}
	return out, nil
}

// MailNext has the note of an email say a later moment, where all that is left of it waits until
// then. One that was noted again since stays as it is.
func (m *Main) MailNext(d DueMail, at time.Time) error {
	err := m.writeNotes(func(tx *sql.Tx) error {
		_, err := tx.Exec("UPDATE mail_due SET due = ? WHERE organization_id = ? AND note = ?", dbconn.Timestamp(at), d.Organization, d.Note)
		return err
	})[0]
	if err != nil {
		return fmt.Errorf("note when an email is due next: %w", err)
	}
	return nil
}

// StepsNext has a note say when the next is due, and takes it away for the zero time. One
// that was noted again since stays as it is.
func (m *Main) StepsNext(d DueNote, at time.Time) error {
	err := m.writeNotes(func(tx *sql.Tx) (err error) {
		if at.IsZero() {
			_, err = tx.Exec("DELETE FROM steps_due WHERE organization_id = ? AND note = ?", d.Organization, d.Note)
		} else {
			_, err = tx.Exec("UPDATE steps_due SET due = ? WHERE organization_id = ? AND note = ?", dbconn.Timestamp(at), d.Organization, d.Note)
		}
		return err
	})[0]
	if err != nil {
		return fmt.Errorf("note when a step is due next: %w", err)
	}
	return nil
}

const dueColumns = "organization_id, due, note"

func scanDue(sc dbconn.RowScanner) (d DueNote, err error) {
	err = sc.Scan(&d.Organization, &d.Due, &d.Note)
	return d, err
}

// MailToSend is the notes whose moment has come, the longest due first.
func (m *Main) MailToSend() ([]DueMail, error) {
	out, err := m.dueNow("mail_due")
	if err != nil {
		return nil, fmt.Errorf("list the emails that are due: %w", err)
	}
	return out, nil
}

// MailNote is the note of one organization, whenever it is due, and false when it has none.
func (m *Main) MailNote(organization string) (DueMail, bool, error) {
	d, found, err := m.noteOf("mail_due", organization)
	if err != nil {
		return DueMail{}, false, fmt.Errorf("the note of an email that is due: %w", err)
	}
	return d, found, nil
}

// StepsNote is MailNote for the note of steps, which StepsNext takes away.
func (m *Main) StepsNote(organization string) (DueNote, bool, error) {
	d, found, err := m.noteOf("steps_due", organization)
	if err != nil {
		return DueNote{}, false, fmt.Errorf("the note of a step that is due: %w", err)
	}
	return d, found, nil
}

func (m *Main) noteOf(table, organization string) (DueNote, bool, error) {
	d, err := scanDue(m.db.QueryRow("SELECT "+dueColumns+" FROM "+table+" WHERE organization_id = ?", organization))
	if errors.Is(err, sql.ErrNoRows) {
		return DueNote{}, false, nil
	}
	return d, err == nil, err
}

// MailSent takes a note away. When it was noted again since, it stays.
func (m *Main) MailSent(d DueMail) error {
	err := m.writeNotes(func(tx *sql.Tx) error {
		_, err := tx.Exec("DELETE FROM mail_due WHERE organization_id = ? AND note = ?", d.Organization, d.Note)
		return err
	})[0]
	if err != nil {
		return fmt.Errorf("take a note of an email away: %w", err)
	}
	return nil
}
