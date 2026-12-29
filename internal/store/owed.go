package store

import (
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/barancezayirli/formward/internal/dbconn"
	"github.com/barancezayirli/formward/internal/sender"
)

// What is still to be told of a sign-up that was let in. It is claimed by whoever sends it,
// right before handing it over, for a while that ends by itself, so that no two send it at
// once and a program that ends keeps nothing claimed for good. It is noted after it was sent:
// what a program that ended had sent and not noted goes once more, rather than never. What is
// still to be told of a message is in its runs (runs.go).

// What chat_notice says, beside 0 for nothing.
const (
	chatOwed = 1
	chatTold = 2
)

const (
	// SendingFor is how long a claim lasts, far above what a mail server and a chat are
	// waited for.
	SendingFor = 10 * time.Minute
	// SendTries is after how many failed attempts a way is given up.
	SendTries = sender.SendTries
	// countedTry marks a claim that counted the one before it as a try.
	countedTry = "a"
)

// entryOwed is true of a sign-up that is still owed its confirmation.
const entryOwed = "confirm_owed = 1 AND left_at = '' AND " + onList

// OwedEntries is a Piece of the sign-ups that are owed their confirmation, those after the row
// after in the order they were stored, and the row of the last. It reads no sign-up.
func (s *Store) OwedEntries(after int) (ids []string, last int, err error) {
	return s.owed("owed sign-ups", after, "SELECT id, rowid FROM waitlist_entries WHERE "+entryOwed+" AND rowid > ? ORDER BY rowid LIMIT ?")
}

// owed reads the ids and rows of a Piece: query picks both, after a row, so many at most.
func (s *Store) owed(what string, after int, query string) ([]string, int, error) {
	last := after
	ids, err := dbconn.All(s.conn(), func(row dbconn.RowScanner) (id string, err error) {
		return id, row.Scan(&id, &last)
	}, query, after, Piece)
	if err != nil {
		return nil, after, fmt.Errorf("%s: %w", what, err)
	}
	return ids, last, nil
}

// EntryFailed counts an attempt that failed for a confirmation, and gives the claim back. With
// the last attempt there is, it is given up, and it says 1.
func (s *Store) EntryFailed(id string) (givenUp int, err error) {
	err = s.write("confirmation failed", func(tx *sql.Tx) error {
		n, err := dbconn.Changed(tx.Exec("UPDATE waitlist_entries SET send_tries = send_tries + 1, sending_until = '', "+
			"confirm_owed = send_tries + 1 < ? WHERE id = ? AND confirm_owed = 1 AND "+onList, SendTries, id))
		if err != nil || n == 0 {
			return err
		}
		return tx.QueryRow("SELECT count(*) FROM waitlist_entries WHERE id = ? AND confirm_owed = 0", id).Scan(&givenUp)
	})
	if err != nil {
		return 0, err
	}
	return givenUp, nil
}

// SettleConfirmations ends what was claimed when an install ended, at its next start: the
// mail server may have had such an email, so it is not sent again. Only one program sends
// them there.
func (s *Store) SettleConfirmations() error {
	if _, err := s.conn().Exec("UPDATE waitlist_entries SET confirm_owed = 0, sending_until = '' WHERE " + entryOwed + " AND sending_until <> ''"); err != nil {
		return fmt.Errorf("settle confirmations: %w", err)
	}
	return nil
}

// ClaimEntry claims a sign-up that is still owed its confirmation, and that failed no more than
// tried times, and reads it with its position as the list has it. It says false when there is
// no such one, or somebody else has it. A claim that ended with nothing written was a try all
// the same: it is counted by whoever claims the sign-up next, who is told apart by the mark
// after the time, so that giving that claim back takes it off again.
func (s *Store) ClaimEntry(id string, now time.Time, tried int) (e WaitlistEntry, ok bool, err error) {
	err = s.write("claim sign-up", func(tx *sql.Tx) error {
		var waitlist string
		at, far := dbconn.Moment(now)
		err := tx.QueryRow("UPDATE waitlist_entries SET send_tries = send_tries + (sending_until <> ''), "+
			"sending_until = ? || CASE WHEN sending_until <> '' THEN ? ELSE '' END WHERE id = ? AND "+entryOwed+
			" AND send_tries <= ? AND send_tries + (sending_until <> '') < ? AND "+dbconn.Unclaimed("sending_until")+" RETURNING waitlist_id",
			dbconn.Timestamp(now.Add(SendingFor)), countedTry, id, tried, SendTries, at, far).Scan(&waitlist)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		e, err = listed(tx, waitlist, id)
		ok = err == nil
		return err
	})
	if err != nil {
		return WaitlistEntry{}, false, err
	}
	return e, ok, nil
}

// OweConfirmation has a sign-up that was stored as told of owed its confirmation after all:
// whether one may go out could not be said when it was to be sent.
func (s *Store) OweConfirmation(id string) error { return s.oweEntry(id, 0) }

// OweTried has a sign-up owed its confirmation after a first try that was not taken. It is
// one write: a claim in between would have a start take it for one that may have arrived.
func (s *Store) OweTried(id string) error { return s.oweEntry(id, 1) }

// oweEntry claims nothing, and owes nothing to who has left.
func (s *Store) oweEntry(id string, tries int) error {
	if _, err := s.conn().Exec("UPDATE waitlist_entries SET confirm_owed = 1, send_tries = ? WHERE id = ? AND left_at = '' AND "+onList, tries, id); err != nil {
		return fmt.Errorf("owe a confirmation: %w", err)
	}
	return nil
}

// EntrySent notes that a sign-up is owed no confirmation any more.
func (s *Store) EntrySent(id string) error {
	if _, err := s.conn().Exec("UPDATE waitlist_entries SET confirm_owed = 0, sending_until = '' WHERE id = ? AND "+onList, id); err != nil {
		return fmt.Errorf("mark confirmation sent: %w", err)
	}
	return nil
}

// UnclaimEntry gives a claim back: nothing was handed over, and so nothing was tried.
func (s *Store) UnclaimEntry(id string) error {
	if _, err := s.conn().Exec("UPDATE waitlist_entries SET send_tries = send_tries - (sending_until LIKE ?), sending_until = '' WHERE id = ? AND "+onList, "%"+countedTry, id); err != nil {
		return fmt.Errorf("give a claim back: %w", err)
	}
	return nil
}

// Claimed says whether somebody has a claim that lasts on a run or on anything that is owed.
func (s *Store) Claimed(now time.Time) (claimed bool, err error) {
	at := dbconn.Timestamp(now)
	err = s.conn().QueryRow("SELECT EXISTS (SELECT 1 FROM runs INDEXED BY idx_runs_waiting WHERE state = 'waits' AND claimed_until >= ?)"+
		" OR EXISTS (SELECT 1 FROM waitlist_entries WHERE "+entryOwed+" AND sending_until >= ?)", at, at).Scan(&claimed)
	if err != nil {
		return false, fmt.Errorf("is anything claimed: %w", err)
	}
	return claimed, nil
}
