package store

import (
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/barancezayirli/formward/internal/dbconn"
)

// What is still to be told of a message that was given back or let in, and of a sign-up
// that was let in. Each way of sending is noted by itself. Whoever sends holds the row
// first, for a while that ends by itself, so that no two send it at once and a program that
// ends keeps nothing held. It is noted after it was sent: what a program that ended had
// sent and not noted goes once more, rather than never.

// What chat_notice says, beside 0 for nothing.
const (
	chatOwed = 1
	chatTold = 2
)

const (
	// sendingFor is how long one is held by whoever sends it, far above what a mail
	// server and a chat are waited for.
	sendingFor = 10 * time.Minute
	// SendTries is after how many failed attempts a notice is given up.
	SendTries = 3
)

// messageOwed and entryOwed are true of what still has something to be told.
const (
	messageOwed = "is_held = 0 AND (notified = 0 OR chat_notice = 1)"
	entryOwed   = "confirm_owed = 1 AND " + onList
)

// MarkChatTold notes that the chat was told of a message.
func (s *Store) MarkChatTold(id string) error {
	if _, err := s.conn().Exec("UPDATE submissions SET chat_notice = ? WHERE id = ? AND "+arrived, chatTold, id); err != nil {
		return fmt.Errorf("mark chat told: %w", err)
	}
	return nil
}

// OwedMessages is a Piece of the messages that are still to be told of, those after the row
// after in the order they were stored, and the row of the last.
func (s *Store) OwedMessages(after int) (ids []string, last int, err error) {
	rows, err := s.conn().Query("SELECT "+heldColumns+", rowid FROM submissions WHERE "+messageOwed+
		" AND rowid > ? ORDER BY rowid LIMIT ?", after, Piece)
	if err != nil {
		return nil, after, fmt.Errorf("owed messages: %w", err)
	}
	defer rows.Close()
	last = after
	for rows.Next() {
		sub, err := scanHeldExtra(rows, &last)
		if err != nil {
			return nil, after, fmt.Errorf("owed messages: %w", err)
		}
		ids = append(ids, sub.ID)
	}
	if err := rows.Err(); err != nil {
		return nil, after, fmt.Errorf("owed messages: %w", err)
	}
	return ids, last, nil
}

// ClaimMessage holds one message that is still to be told of, and that failed no more than
// tried times, and reads it as it is now. It says false when there is no such one, or
// somebody else has it.
func (s *Store) ClaimMessage(id string, now time.Time, tried int) (sub Submission, ok bool, err error) {
	err = s.write("claim message", func(tx *sql.Tx) error {
		sub, err = scanHeld(tx.QueryRow("UPDATE submissions SET sending_until = ? WHERE id = ? AND "+messageOwed+
			" AND send_tries <= ? AND sending_until < ? RETURNING "+heldColumns,
			dbconn.Timestamp(now.Add(sendingFor)), id, tried, dbconn.Timestamp(now)))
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

// SendFailed counts an attempt that failed for a message that somebody holds. With the last
// attempt there is, what is left is given up, and it says how many ways those were. A
// message that nobody held, as every one of an install, is left as it is.
func (s *Store) SendFailed(id string) (givenUp int, err error) {
	err = s.write("send failed", func(tx *sql.Tx) error {
		var tries int
		sub, err := scanHeldExtra(tx.QueryRow("UPDATE submissions SET send_tries = send_tries + 1 WHERE id = ? AND sending_until <> '' AND "+
			messageOwed+" RETURNING "+heldColumns+", send_tries", id), &tries)
		if errors.Is(err, ErrNotFound) || err == nil && tries < SendTries {
			return nil
		}
		if err != nil {
			return err
		}
		if !sub.Notified {
			givenUp++
		}
		if sub.ChatOwed {
			givenUp++
		}
		_, err = tx.Exec("UPDATE submissions SET notified = 1, chat_notice = CASE chat_notice WHEN ? THEN ? ELSE chat_notice END WHERE id = ?",
			chatOwed, chatTold, id)
		return err
	})
	if err != nil {
		return 0, err
	}
	return givenUp, nil
}

// OwedEntries is a Piece of the sign-ups that are owed their confirmation, as OwedMessages.
func (s *Store) OwedEntries(after int) (ids []string, last int, err error) {
	rows, err := s.conn().Query("SELECT id, rowid FROM waitlist_entries WHERE "+entryOwed+" AND rowid > ? ORDER BY rowid LIMIT ?", after, Piece)
	if err != nil {
		return nil, after, fmt.Errorf("owed sign-ups: %w", err)
	}
	defer rows.Close()
	last = after
	for rows.Next() {
		var id string
		if err := rows.Scan(&id, &last); err != nil {
			return nil, after, fmt.Errorf("owed sign-ups: %w", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, after, fmt.Errorf("owed sign-ups: %w", err)
	}
	return ids, last, nil
}

// ClaimEntry is ClaimMessage for a sign-up, with its position as the list has it.
func (s *Store) ClaimEntry(id string, now time.Time, tried int) (e WaitlistEntry, ok bool, err error) {
	err = s.write("claim sign-up", func(tx *sql.Tx) error {
		var waitlist string
		err := tx.QueryRow("UPDATE waitlist_entries SET sending_until = ? WHERE id = ? AND "+entryOwed+
			" AND send_tries <= ? AND sending_until < ? RETURNING waitlist_id",
			dbconn.Timestamp(now.Add(sendingFor)), id, tried, dbconn.Timestamp(now)).Scan(&waitlist)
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

// EntrySent notes that a sign-up is owed no confirmation any more.
func (s *Store) EntrySent(id string) error {
	if _, err := s.conn().Exec("UPDATE waitlist_entries SET confirm_owed = 0 WHERE id = ?", id); err != nil {
		return fmt.Errorf("mark confirmation sent: %w", err)
	}
	return nil
}

// EntryFailed is SendFailed for a confirmation: 1 when it is given up.
func (s *Store) EntryFailed(id string) (givenUp int, err error) {
	err = s.write("confirmation failed", func(tx *sql.Tx) error {
		var owed int
		err := tx.QueryRow("UPDATE waitlist_entries SET send_tries = send_tries + 1, "+
			"confirm_owed = CASE WHEN send_tries + 1 < ? THEN 1 ELSE 0 END WHERE id = ? AND confirm_owed = 1 RETURNING confirm_owed",
			SendTries, id).Scan(&owed)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		givenUp = 1 - owed
		return err
	})
	if err != nil {
		return 0, err
	}
	return givenUp, nil
}
