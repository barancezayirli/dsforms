package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"time"
)

// Waitlist represents an email-keyed signup list.
type Waitlist struct {
	ID             string
	Name           string
	Redirect       string
	ConfirmSubject string
	ConfirmBody    string
	CreatedAt      time.Time
}

// WaitlistSummary is a Waitlist with its entry count.
type WaitlistSummary struct {
	Waitlist
	EntryCount int
}

// WaitlistEntry represents one person on a waitlist. Email is the identity;
// any extra submitted fields are stored as JSON in Data.
type WaitlistEntry struct {
	ID         string
	WaitlistID string
	Email      string
	Data       map[string]string
	RawData    string // raw JSON stored in the DB; Data is its decoded form
	IP         string
	Position   int // computed signup rank; set only by ListEntries/ListEntriesPaged. CreateEntry returns position separately, not via this field.
	CreatedAt  time.Time
}

// CreateWaitlist creates a new waitlist.
func (s *Store) CreateWaitlist(wl Waitlist) error {
	_, err := s.conn().Exec(
		"INSERT INTO waitlists (id, name, redirect, confirm_subject, confirm_body) VALUES (?, ?, ?, ?, ?)",
		wl.ID, wl.Name, wl.Redirect, wl.ConfirmSubject, wl.ConfirmBody,
	)
	if err != nil {
		return fmt.Errorf("create waitlist: %w", err)
	}
	return nil
}

// GetWaitlist returns a waitlist by ID.
func (s *Store) GetWaitlist(id string) (Waitlist, error) {
	var wl Waitlist
	err := s.conn().QueryRow(
		"SELECT id, name, redirect, confirm_subject, confirm_body, created_at FROM waitlists WHERE id = ?",
		id,
	).Scan(&wl.ID, &wl.Name, &wl.Redirect, &wl.ConfirmSubject, &wl.ConfirmBody, &wl.CreatedAt)
	if err != nil {
		return Waitlist{}, fmt.Errorf("get waitlist: %w", err)
	}
	return wl, nil
}

// ListWaitlists returns all waitlists with entry counts.
func (s *Store) ListWaitlists() ([]WaitlistSummary, error) {
	rows, err := s.conn().Query(`
		SELECT w.id, w.name, w.redirect, w.confirm_subject, w.confirm_body, w.created_at,
		       COUNT(e.id) AS entry_count
		FROM waitlists w
		LEFT JOIN waitlist_entries e ON e.waitlist_id = w.id
		GROUP BY w.id
		ORDER BY w.created_at DESC, w.id DESC
	`)
	if err != nil {
		return nil, fmt.Errorf("list waitlists: %w", err)
	}
	defer rows.Close()

	var out []WaitlistSummary
	for rows.Next() {
		var ws WaitlistSummary
		if err := rows.Scan(&ws.ID, &ws.Name, &ws.Redirect, &ws.ConfirmSubject, &ws.ConfirmBody, &ws.CreatedAt, &ws.EntryCount); err != nil {
			return nil, fmt.Errorf("list waitlists: %w", err)
		}
		out = append(out, ws)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list waitlists: %w", err)
	}
	return out, nil
}

// UpdateWaitlist updates a waitlist's editable fields.
// Returns ErrNotFound if no waitlist with the given ID exists.
func (s *Store) UpdateWaitlist(wl Waitlist) error {
	result, err := s.conn().Exec(
		"UPDATE waitlists SET name = ?, redirect = ?, confirm_subject = ?, confirm_body = ? WHERE id = ?",
		wl.Name, wl.Redirect, wl.ConfirmSubject, wl.ConfirmBody, wl.ID,
	)
	if err != nil {
		return fmt.Errorf("update waitlist: %w", err)
	}
	n, _ := result.RowsAffected()
	if n == 0 {
		return fmt.Errorf("update waitlist: %w", ErrNotFound)
	}
	return nil
}

// DeleteWaitlist deletes a waitlist and its entries/broadcasts (cascade).
// Returns ErrNotFound if no waitlist with the given ID exists.
func (s *Store) DeleteWaitlist(id string) error {
	result, err := s.conn().Exec("DELETE FROM waitlists WHERE id = ?", id)
	if err != nil {
		return fmt.Errorf("delete waitlist: %w", err)
	}
	n, _ := result.RowsAffected()
	if n == 0 {
		return fmt.Errorf("delete waitlist: %w", ErrNotFound)
	}
	return nil
}

// CreateEntry puts a sign-up on a waitlist, unless its address is there already.
// Addresses that differ only in A to Z and a to z are one person's, and the one
// that was typed first is kept. It returns the position of that person, the
// oldest where the list has both spellings, and whether they were there.
func (s *Store) CreateEntry(e WaitlistEntry) (position int, alreadyJoined bool, err error) {
	if e.Email == "" {
		return 0, false, fmt.Errorf("create entry: email must not be empty")
	}
	rawData := e.RawData
	if rawData == "" {
		rawData = "{}"
	}
	// One transaction, which has the turn to write from its start: of two who
	// join at once, the second finds the first. And a sign-up is not kept when
	// its place can't be told, or the visitor would hear that it was not taken
	// and never get the confirmation.
	tx, err := s.conn().Begin()
	if err != nil {
		return 0, false, fmt.Errorf("create entry: %w", err)
	}
	defer func() {
		if undo := tx.Rollback(); undo != nil && !errors.Is(undo, sql.ErrTxDone) {
			log.Printf("create entry: rollback: %v", undo)
		}
	}()
	// NOCASE folds A to Z alone, and not LIKE: _ and % are letters of an address.
	var row int64
	err = tx.QueryRow(`SELECT rowid FROM waitlist_entries
		WHERE waitlist_id = ? AND email = ? COLLATE NOCASE ORDER BY rowid LIMIT 1`,
		e.WaitlistID, e.Email).Scan(&row)
	switch {
	case err == nil:
		alreadyJoined = true
	case errors.Is(err, sql.ErrNoRows):
		res, err := tx.Exec(
			"INSERT INTO waitlist_entries (id, waitlist_id, email, data, ip) VALUES (?, ?, ?, ?, ?)",
			e.ID, e.WaitlistID, e.Email, rawData, e.IP,
		)
		if err != nil {
			return 0, false, fmt.Errorf("create entry: %w", err)
		}
		if row, err = res.LastInsertId(); err != nil {
			return 0, false, fmt.Errorf("create entry: its row: %w", err)
		}
	default:
		return 0, false, fmt.Errorf("create entry: look for the address: %w", err)
	}

	err = tx.QueryRow("SELECT COUNT(*) FROM waitlist_entries WHERE waitlist_id = ? AND rowid <= ?",
		e.WaitlistID, row).Scan(&position)
	if err != nil {
		return 0, alreadyJoined, fmt.Errorf("create entry: position: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return 0, alreadyJoined, fmt.Errorf("create entry: commit: %w", err)
	}
	return position, alreadyJoined, nil
}

// CountEntries returns the number of entries on a waitlist.
func (s *Store) CountEntries(waitlistID string) (int, error) {
	var n int
	err := s.conn().QueryRow("SELECT COUNT(*) FROM waitlist_entries WHERE waitlist_id = ?", waitlistID).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("count entries: %w", err)
	}
	return n, nil
}

// scanEntries reads entry rows (with a trailing position column) into structs.
func scanEntries(rows *sql.Rows) ([]WaitlistEntry, error) {
	var out []WaitlistEntry
	for rows.Next() {
		var e WaitlistEntry
		var rawData string
		if err := rows.Scan(&e.ID, &e.WaitlistID, &e.Email, &rawData, &e.IP, &e.CreatedAt, &e.Position); err != nil {
			return nil, fmt.Errorf("scan entry: %w", err)
		}
		e.RawData = rawData
		if err := json.Unmarshal([]byte(rawData), &e.Data); err != nil {
			log.Printf("warning: failed to unmarshal entry %s data: %v", e.ID, err)
			e.Data = map[string]string{"_raw": rawData}
		}
		if e.Data == nil {
			e.Data = map[string]string{}
		}
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("scan entries: %w", err)
	}
	return out, nil
}

const entrySelectWithPosition = `
	SELECT e.id, e.waitlist_id, e.email, e.data, e.ip, e.created_at,
	       (SELECT COUNT(*) FROM waitlist_entries e2
	        WHERE e2.waitlist_id = e.waitlist_id AND e2.rowid <= e.rowid) AS position
	FROM waitlist_entries e
	WHERE e.waitlist_id = ?`

// ListEntriesPaged returns a page of entries in the order of their position, the
// first to join first.
func (s *Store) ListEntriesPaged(waitlistID string, limit, offset int) ([]WaitlistEntry, error) {
	rows, err := s.conn().Query(entrySelectWithPosition+" ORDER BY e.rowid LIMIT ? OFFSET ?", waitlistID, limit, offset)
	if err != nil {
		return nil, fmt.Errorf("list entries paged: %w", err)
	}
	defer rows.Close()
	return scanEntries(rows)
}

// ListEntries returns all entries for a waitlist (newest first) with positions.
func (s *Store) ListEntries(waitlistID string) ([]WaitlistEntry, error) {
	rows, err := s.conn().Query(entrySelectWithPosition+" ORDER BY e.rowid DESC", waitlistID)
	if err != nil {
		return nil, fmt.Errorf("list entries: %w", err)
	}
	defer rows.Close()
	return scanEntries(rows)
}

// DeleteEntry deletes a single waitlist entry scoped to its waitlist, and with
// it every email of that waitlist that still waits to go to them: both, or
// neither. What was sent or given up stays, as what happened.
// Returns ErrNotFound if no matching entry exists.
func (s *Store) DeleteEntry(waitlistID, id string) error {
	tx, err := s.conn().Begin()
	if err != nil {
		return fmt.Errorf("delete entry: %w", err)
	}
	defer tx.Rollback()

	_, err = tx.Exec(`
		DELETE FROM deliveries
		WHERE (status = 'pending' OR `+underWay+`)
		  AND broadcast_id IN (SELECT id FROM broadcasts WHERE waitlist_id = ?)
		  AND email = (SELECT email FROM waitlist_entries WHERE id = ? AND waitlist_id = ?)`,
		waitlistID, id, waitlistID)
	if err != nil {
		return fmt.Errorf("delete entry: its waiting emails: %w", err)
	}
	result, err := tx.Exec("DELETE FROM waitlist_entries WHERE id = ? AND waitlist_id = ?", id, waitlistID)
	if err != nil {
		return fmt.Errorf("delete entry: %w", err)
	}
	n, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("delete entry: %w", err)
	}
	if n == 0 {
		return fmt.Errorf("delete entry: %w", ErrNotFound)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("delete entry: %w", err)
	}
	return nil
}
