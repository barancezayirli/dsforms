package store

import (
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/barancezayirli/formward/internal/dbconn"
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
	LeftCount  int // those of them who left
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
	Position   int // computed signup rank; set only by ListEntries/ListEntriesPaged. TakeEntry returns position separately, not via this field.
	CreatedAt  time.Time
	LeftAt     time.Time // when they left, zero for who gets the emails
	By         JoinedBy  // who signs them up; asked by TakeEntry alone, and not stored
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
	out, err := dbconn.All(s.conn(), func(row dbconn.RowScanner) (ws WaitlistSummary, err error) {
		return ws, row.Scan(&ws.ID, &ws.Name, &ws.Redirect, &ws.ConfirmSubject, &ws.ConfirmBody, &ws.CreatedAt, &ws.EntryCount, &ws.LeftCount)
	}, `
		SELECT w.id, w.name, w.redirect, w.confirm_subject, w.confirm_body, w.created_at,
		       COUNT(e.id) AS entry_count,
		       COUNT(CASE WHEN e.left_at <> '' THEN 1 END) AS left_count
		FROM waitlists w
		LEFT JOIN waitlist_entries e ON e.waitlist_id = w.id AND e.`+onList+`
		GROUP BY w.id
		ORDER BY w.created_at DESC, w.id DESC
	`)
	if err != nil {
		return nil, fmt.Errorf("list waitlists: %w", err)
	}
	return out, nil
}

// UpdateWaitlist updates a waitlist's editable fields.
// Returns ErrNotFound if no waitlist with the given ID exists.
func (s *Store) UpdateWaitlist(wl Waitlist) error {
	res, err := s.conn().Exec(
		"UPDATE waitlists SET name = ?, redirect = ?, confirm_subject = ?, confirm_body = ? WHERE id = ?",
		wl.Name, wl.Redirect, wl.ConfirmSubject, wl.ConfirmBody, wl.ID,
	)
	if err := dbconn.Reached(res, err, ErrNotFound); err != nil {
		return fmt.Errorf("update waitlist: %w", err)
	}
	return nil
}

// DeleteWaitlist deletes a waitlist and its entries/broadcasts (cascade).
// Returns ErrNotFound if no waitlist with the given ID exists.
func (s *Store) DeleteWaitlist(id string) error {
	// Its people go with it, so the runs that put them there are noted in the same write.
	return s.write("delete waitlist", func(tx *sql.Tx) error {
		if err := noteTakenOff(tx, "e.waitlist_id = ?", id); err != nil {
			return err
		}
		res, err := tx.Exec("DELETE FROM waitlists WHERE id = ?", id)
		return dbconn.Reached(res, err, ErrNotFound)
	})
}

// CountEntries returns the number of entries on a waitlist.
func (s *Store) CountEntries(waitlistID string) (int, error) {
	var n int
	err := s.conn().QueryRow("SELECT COUNT(*) FROM waitlist_entries WHERE waitlist_id = ? AND "+onList, waitlistID).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("count entries: %w", err)
	}
	return n, nil
}

// CountSubscribed is how many of them an email to everyone goes to: those who have not left.
func (s *Store) CountSubscribed(waitlistID string) (int, error) {
	var n int
	err := s.conn().QueryRow("SELECT COUNT(*) FROM waitlist_entries WHERE waitlist_id = ? AND left_at = '' AND "+onList, waitlistID).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("count who gets the emails: %w", err)
	}
	return n, nil
}

// scanEntry reads one entry row (with a trailing position column).
func scanEntry(row dbconn.RowScanner) (e WaitlistEntry, err error) {
	var rawData string
	var left string
	if err := row.Scan(&e.ID, &e.WaitlistID, &e.Email, &rawData, &e.IP, &e.CreatedAt, &left, &e.Position); err != nil {
		return e, err
	}
	e.LeftAt = dbconn.TimeValue(left)
	e.RawData = rawData
	e.Data = decodeData("entry", e.ID, rawData)
	return e, nil
}

// scanEntries asks q for entries, with a query of entrySelectWithPosition.
func scanEntries(q dbconn.Querier, query string, args ...any) ([]WaitlistEntry, error) {
	entries, err := dbconn.All(q, scanEntry, query, args...)
	if err != nil {
		return nil, fmt.Errorf("scan entries: %w", err)
	}
	return entries, nil
}

const entrySelectWithPosition = `
	SELECT e.id, e.waitlist_id, e.email, e.data, e.ip, e.created_at, CAST(e.left_at AS TEXT),
	       (SELECT COUNT(*) FROM waitlist_entries e2
	        WHERE e2.waitlist_id = e.waitlist_id AND e2.rowid <= e.rowid) AS position
	FROM waitlist_entries e
	WHERE e.waitlist_id = ? AND e.` + onList

// ListEntriesPaged returns a page of entries in the order of their position, the
// first to join first.
func (s *Store) ListEntriesPaged(waitlistID string, limit, offset int) ([]WaitlistEntry, error) {
	entries, err := scanEntries(s.conn(), entrySelectWithPosition+" ORDER BY e.rowid LIMIT ? OFFSET ?", waitlistID, limit, offset)
	if err != nil {
		return nil, fmt.Errorf("list entries paged: %w", err)
	}
	return entries, nil
}

// ListEntries returns all entries for a waitlist (newest first) with positions.
func (s *Store) ListEntries(waitlistID string) ([]WaitlistEntry, error) {
	entries, err := scanEntries(s.conn(), entrySelectWithPosition+" ORDER BY e.rowid DESC", waitlistID)
	if err != nil {
		return nil, fmt.Errorf("list entries: %w", err)
	}
	return entries, nil
}

// forgetInRecords takes the person of a sign-up that is being removed out of what is kept of the
// emails to its list, in whichever case their address was written, but for a spelling that another
// sign-up of the list has. What waited to go to them goes, and what was sent stays, as nobody's:
// without the address, and without the reason a mail server gave, which may name it.
func forgetInRecords(tx *sql.Tx, waitlistID, id, email string) error {
	const theirs = ` broadcast_id IN (SELECT id FROM broadcasts WHERE waitlist_id = ?1)
		AND email = ?2 COLLATE NOCASE
		AND email NOT IN (SELECT email FROM waitlist_entries WHERE waitlist_id = ?1 AND id <> ?3)`
	if _, err := tx.Exec("DELETE FROM deliveries WHERE (status = '"+DeliveryStatusPending+"' OR "+underWay+") AND"+theirs,
		waitlistID, email, id); err != nil {
		return fmt.Errorf("its waiting emails: %w", err)
	}
	if _, err := tx.Exec("UPDATE deliveries SET email = '', error = '' WHERE"+theirs, waitlistID, email, id); err != nil {
		return fmt.Errorf("the record of its emails: %w", err)
	}
	return nil
}

// DeleteEntry deletes a single waitlist entry scoped to its waitlist, and with
// it every email of that waitlist that still waits to go to them: both, or
// neither. What was sent or given up stays, as what happened, without saying to whom (forgetInRecords).
// Returns ErrNotFound if no matching entry exists.
func (s *Store) DeleteEntry(waitlistID, id string) error {
	return s.write("delete entry", func(tx *sql.Tx) error {
		// Of who left, a hash stays.
		var email, left string
		err := tx.QueryRow("SELECT email, CAST(left_at AS TEXT) FROM waitlist_entries WHERE id = ? AND waitlist_id = ? AND "+onList,
			id, waitlistID).Scan(&email, &left)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("the sign-up: %w", err)
		}
		if left != "" {
			if _, err := tx.Exec("INSERT OR IGNORE INTO waitlist_left (waitlist_id, person, left_at) VALUES (?, ?, ?)",
				waitlistID, person(waitlistID, email), left); err != nil {
				return fmt.Errorf("that they left: %w", err)
			}
		}
		if err := forgetInRecords(tx, waitlistID, id, email); err != nil {
			return err
		}
		// Of who left, a step says that they left, and finds that by itself.
		if left == "" {
			if err := noteTakenOff(tx, "e.id = ? AND e.waitlist_id = ?", id, waitlistID); err != nil {
				return err
			}
		}
		res, err := tx.Exec("DELETE FROM waitlist_entries WHERE id = ? AND waitlist_id = ? AND "+onList, id, waitlistID)
		return dbconn.Reached(res, err, ErrNotFound)
	})
}
