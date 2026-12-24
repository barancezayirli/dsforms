package store

import (
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/barancezayirli/formward/internal/dbconn"
)

// What is still to be told of a message that was given back or let in, and of a sign-up
// that was let in. Each way of sending is noted and claimed by itself: whoever sends claims
// it right before handing it over, for a while that ends by itself, so that no two send it
// at once and a program that ends keeps nothing claimed for good. It is noted after it was
// sent: what a program that ended had sent and not noted goes once more, rather than never.
// Sending, marking as spam and giving back may run beside each other: none of them but the
// sender touches a claim.

// Way is one of the ways in which a message is told of.
type Way int

const (
	ByEmail Way = iota
	ByChat
)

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
	SendTries = 3
)

// messageOwed and entryOwed are true of what still has something to be told.
const (
	messageOwed = "is_held = 0 AND (notified = 0 OR chat_notice = 1)"
	entryOwed   = "confirm_owed = 1 AND " + onList
)

// MarkChatTold notes that the chat was told of a message.
func (s *Store) MarkChatTold(id string) error {
	if _, err := s.conn().Exec("UPDATE submissions SET chat_notice = ?, chat_until = '' WHERE id = ? AND "+arrived, chatTold, id); err != nil {
		return fmt.Errorf("mark chat told: %w", err)
	}
	return nil
}

// OwedMessages is a Piece of the messages that are still to be told of, those after the row
// after in the order they were stored, and the row of the last. It reads no message.
func (s *Store) OwedMessages(after int) (ids []string, last int, err error) {
	rows, err := s.conn().Query("SELECT id, rowid FROM submissions WHERE "+messageOwed+" AND rowid > ? ORDER BY rowid LIMIT ?", after, Piece)
	return owed("owed messages", after, rows, err)
}

// OwedEntries is a Piece of the sign-ups that are owed their confirmation, as OwedMessages.
func (s *Store) OwedEntries(after int) (ids []string, last int, err error) {
	rows, err := s.conn().Query("SELECT id, rowid FROM waitlist_entries WHERE "+entryOwed+" AND rowid > ? ORDER BY rowid LIMIT ?", after, Piece)
	return owed("owed sign-ups", after, rows, err)
}

// owed reads the ids and rows of a Piece.
func owed(what string, after int, rows *sql.Rows, err error) ([]string, int, error) {
	if err != nil {
		return nil, after, fmt.Errorf("%s: %w", what, err)
	}
	defer rows.Close()
	var ids []string
	last := after
	for rows.Next() {
		var id string
		if err := rows.Scan(&id, &last); err != nil {
			return nil, after, fmt.Errorf("%s: %w", what, err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, after, fmt.Errorf("%s: %w", what, err)
	}
	return ids, last, nil
}

// ClaimMessage claims one way of one message that is still to be told of that way, and that
// failed no more than tried times, and reads the message as it is now. It says false when
// there is no such one, or somebody else has it.
func (s *Store) ClaimMessage(id string, way Way, now time.Time, tried int) (sub Submission, ok bool, err error) {
	until, at := dbconn.Timestamp(now.Add(SendingFor)), dbconn.Timestamp(now)
	err = s.write("claim message", func(tx *sql.Tx) error {
		// Claimed where it is owed, failed no more than tried times, and no claim lasts.
		var row dbconn.RowScanner
		switch way {
		case ByChat:
			row = tx.QueryRow("UPDATE submissions SET chat_until = ? WHERE id = ? AND is_held = 0 AND chat_notice = 1"+
				" AND chat_tries <= ? AND chat_until < ? RETURNING "+heldColumns, until, id, tried, at)
		default:
			row = tx.QueryRow("UPDATE submissions SET sending_until = ? WHERE id = ? AND is_held = 0 AND notified = 0"+
				" AND send_tries <= ? AND sending_until < ? RETURNING "+heldColumns, until, id, tried, at)
		}
		sub, err = scanHeld(row)
		ok = err == nil
		if errors.Is(err, ErrNotFound) {
			return nil
		}
		return err
	})
	if err != nil {
		return Submission{}, false, err
	}
	return sub, ok, nil
}

// Unclaim gives a claim back: nothing was handed over, and so nothing was tried.
func (s *Store) Unclaim(id string, way Way) error {
	free := "UPDATE submissions SET sending_until = '' WHERE id = ? AND " + arrived
	if way == ByChat {
		free = "UPDATE submissions SET chat_until = '' WHERE id = ? AND " + arrived
	}
	if _, err := s.conn().Exec(free, id); err != nil {
		return fmt.Errorf("give a claim back: %w", err)
	}
	return nil
}

// SendFailed counts an attempt that failed for one way of a message, and gives the claim
// back. With the last attempt there is, the way is given up, and it says 1.
func (s *Store) SendFailed(id string, way Way) (givenUp int, err error) {
	err = s.write("send failed", func(tx *sql.Tx) error {
		var n int
		var err error
		switch way {
		case ByChat:
			n, err = changed(tx.Exec("UPDATE submissions SET chat_tries = chat_tries + 1, chat_until = '', chat_notice = 1 + (chat_tries + 1 >= ?)"+
				" WHERE id = ? AND chat_notice = 1 AND "+arrived, SendTries, id))
		default:
			n, err = changed(tx.Exec("UPDATE submissions SET send_tries = send_tries + 1, sending_until = '', notified = send_tries + 1 >= ?"+
				" WHERE id = ? AND notified = 0 AND "+arrived, SendTries, id))
		}
		if err != nil || n == 0 {
			return err
		}
		given := "SELECT count(*) FROM submissions WHERE id = ? AND notified = 1"
		if way == ByChat {
			given = "SELECT count(*) FROM submissions WHERE id = ? AND chat_notice = 2"
		}
		return tx.QueryRow(given, id).Scan(&givenUp)
	})
	if err != nil {
		return 0, err
	}
	return givenUp, nil
}

// EntryFailed is SendFailed for a confirmation.
func (s *Store) EntryFailed(id string) (givenUp int, err error) {
	err = s.write("confirmation failed", func(tx *sql.Tx) error {
		n, err := changed(tx.Exec("UPDATE waitlist_entries SET send_tries = send_tries + 1, sending_until = '', "+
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

// ClaimEntry is ClaimMessage for a sign-up, with its position as the list has it.
func (s *Store) ClaimEntry(id string, now time.Time, tried int) (e WaitlistEntry, ok bool, err error) {
	err = s.write("claim sign-up", func(tx *sql.Tx) error {
		var waitlist string
		err := tx.QueryRow("UPDATE waitlist_entries SET sending_until = ? WHERE id = ? AND "+entryOwed+
			" AND send_tries <= ? AND sending_until < ? RETURNING waitlist_id",
			dbconn.Timestamp(now.Add(SendingFor)), id, tried, dbconn.Timestamp(now)).Scan(&waitlist)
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

// OweEmail has a message that was stored as told of owed its email after all: whether one
// may go out could not be said when it was to be sent.
func (s *Store) OweEmail(id string) error {
	if _, err := s.conn().Exec("UPDATE submissions SET notified = 0 WHERE id = ? AND "+arrived, id); err != nil {
		return fmt.Errorf("owe the email of a message: %w", err)
	}
	return nil
}

// OweConfirmation is OweEmail for the confirmation of a sign-up.
func (s *Store) OweConfirmation(id string) error {
	if _, err := s.conn().Exec("UPDATE waitlist_entries SET confirm_owed = 1 WHERE id = ? AND "+onList, id); err != nil {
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

// UnclaimEntry is Unclaim for a sign-up.
func (s *Store) UnclaimEntry(id string) error {
	if _, err := s.conn().Exec("UPDATE waitlist_entries SET sending_until = '' WHERE id = ? AND "+onList, id); err != nil {
		return fmt.Errorf("give a claim back: %w", err)
	}
	return nil
}

// Claimed says whether somebody has a claim that lasts on anything that is owed.
func (s *Store) Claimed(now time.Time) (claimed bool, err error) {
	at := dbconn.Timestamp(now)
	err = s.conn().QueryRow("SELECT (SELECT count(*) FROM (SELECT 1 FROM submissions WHERE "+messageOwed+
		" AND (sending_until >= ? OR chat_until >= ?) LIMIT 1)) + (SELECT count(*) FROM (SELECT 1 FROM waitlist_entries WHERE "+entryOwed+
		" AND sending_until >= ? LIMIT 1)) > 0", at, at, at).Scan(&claimed)
	if err != nil {
		return false, fmt.Errorf("is anything claimed: %w", err)
	}
	return claimed, nil
}
