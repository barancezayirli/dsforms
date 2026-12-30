package store

import (
	"database/sql"
	"fmt"
	"time"

	"github.com/barancezayirli/formward/internal/dbconn"
	"github.com/barancezayirli/formward/internal/screen"
)

// A data file from before the steps gets them from the three settings of its forms, once
// (design/phase-4-after-a-submit.md §2).

// oldNotice is how old a message may be whose notice is still sent by an install that was just
// updated.
const oldNotice = 24 * time.Hour

// stepsFromSettings gives every form that has not been looked at its steps, and every message of
// it that was still to be told of its runs, all in one write. With an age, what is older than
// it fails, to be tried by hand. With no such form nothing is written.
func stepsFromSettings(db *sql.DB, age time.Duration) error {
	q := dbconn.Queued(db)
	var waiting bool
	if err := q.QueryRow("SELECT EXISTS (SELECT 1 FROM forms WHERE steps_made = 0)").Scan(&waiting); err != nil {
		return fmt.Errorf("steps from settings: %w", err)
	}
	if !waiting {
		return nil
	}
	now := time.Now()
	before := "" // no date is before it
	if age > 0 {
		before = dbconn.Timestamp(now.Add(-age))
	}
	return dbconn.Write(q, "steps from settings", func(tx *sql.Tx) error {
		// Asked again with the turn to write: another program may have done it meanwhile.
		forms, err := dbconn.All(tx, func(row dbconn.RowScanner) (f Form, err error) {
			return f, row.Scan(&f.ID, (*address)(&f.EmailTo), &f.WebhookURL, &f.WebhookFormat, &f.Redirect)
		}, "SELECT id, email_to, webhook_url, webhook_format, redirect FROM forms WHERE steps_made = 0")
		if err != nil {
			return fmt.Errorf("steps from settings: %w", err)
		}
		for _, f := range forms {
			if err := convert(tx, f, before, now); err != nil {
				return fmt.Errorf("steps of form %s: %w", f.ID, err)
			}
		}
		return nil
	})
}

func convert(tx *sql.Tx, f Form, before string, now time.Time) error {
	if err := addSettings(tx, f); err != nil {
		return err
	}
	at := dbconn.Timestamp(now)
	// What was let in and not told of. The two columns name what of it: the email, the chat.
	const owes = "CASE s.kind WHEN 'email' THEN m.notified = 0 ELSE m.chat_notice = 1 END"
	const runs = "INSERT INTO runs (id, submission_id, step_id, kind, place, state, why, ended_at) " +
		"SELECT " + newRunID + ", m.id, s.id, s.kind, s.place, "
	const of = " FROM submissions m JOIN steps s ON s.form_id = m.form_id AND s.kind <> 'page' AND " + ofEvery + " " +
		"WHERE m.form_id = ? AND m.is_held = ? AND "
	if _, err := tx.Exec(runs+"CASE WHEN m.created_at < ? THEN 'failed' ELSE 'waits' END, "+
		"CASE WHEN m.created_at < ? THEN ? ELSE '' END, CASE WHEN m.created_at < ? THEN ? ELSE '' END"+of+owes+
		" ORDER BY m.rowid, s.place", before, before, WhyOld, before, at, f.ID, stateInbox); err != nil {
		return err
	}
	// One that was marked as spam while it was still to be told: that goes on when it is given
	// back, as before.
	if _, err := tx.Exec(runs+"'left_out', ?, ?"+of+owes+" AND EXISTS (SELECT 1 FROM spam_signals WHERE submission_id = m.id AND rule = ?)",
		WhySpam, at, f.ID, stateHeld, string(screen.CheckManual)); err != nil {
		return err
	}
	_, err := tx.Exec("UPDATE forms SET steps_made = 1 WHERE id = ?", f.ID)
	return err
}
