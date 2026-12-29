package store

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/barancezayirli/formward/internal/dbconn"
	"github.com/barancezayirli/formward/internal/sqlfile"
)

// Who leaves a waitlist by the link in their emails, and who comes back (ACT-R20, ACT-R21).
//
// Who left keeps their row, with when they left. Where the owner removes the row, a hash of the
// address is all that stays (waitlist_left), so that no step of a form adds them again.

// JoinedBy is who puts an address on a waitlist.
type JoinedBy int

const (
	// ThePerson typed the address on the website, or somebody did in their place.
	ThePerson JoinedBy = iota
	// AStep is a step of a form, which never brings back who left.
	AStep
)

// person is how an address is kept where nothing else of it may be: A to Z folded, as
// NOCASE compares, and hashed with the list it left.
func person(waitlistID, email string) string {
	folded := strings.Map(func(r rune) rune {
		if r >= 'A' && r <= 'Z' {
			return r + 'a' - 'A'
		}
		return r
	}, email)
	sum := sha256.Sum256([]byte(waitlistID + "\x00" + folded))
	return hex.EncodeToString(sum[:])
}

// LeaveKey is the key of the link by which this person of a waitlist leaves it. The first call
// makes it, right before the first email to them. ErrNotFound says that they get no email: they
// left, or are not on the list.
func (s *Store) LeaveKey(waitlistID, email string) (string, error) {
	// Their own spelling first: the two of an old list have a link each.
	const of = "SELECT rowid, leave_key FROM waitlist_entries WHERE waitlist_id = ? AND email = ? COLLATE NOCASE AND " +
		onList + " AND left_at = '' ORDER BY email = ? COLLATE BINARY DESC, rowid LIMIT 1"
	var row int64
	var key string
	// Asked first, so that an email whose link is made waits for no write.
	err := s.conn().QueryRow(of, waitlistID, email, email).Scan(&row, &key)
	if err == nil && key == "" {
		err = s.write("make a link to leave", func(tx *sql.Tx) error {
			if err := tx.QueryRow(of, waitlistID, email, email).Scan(&row, &key); err != nil || key != "" {
				return err
			}
			var err error
			if key, err = randomKey(); err != nil {
				return err
			}
			_, err = tx.Exec("UPDATE waitlist_entries SET leave_key = ? WHERE rowid = ?", key, row)
			return err
		})
	}
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return "", ErrNotFound
	case err != nil:
		return "", fmt.Errorf("the link to leave: %w", err)
	}
	return key, nil
}

// linked is the address of whoever on a waitlist has this link, and when they left.
func linked(q dbconn.ExecQuerier, waitlistID, key string) (email string, left time.Time, err error) {
	if key == "" {
		return "", time.Time{}, ErrNotFound
	}
	var at string
	err = q.QueryRow("SELECT email, CAST(left_at AS TEXT) FROM waitlist_entries WHERE waitlist_id = ? AND leave_key = ? AND leave_key <> '' AND "+onList,
		waitlistID, key).Scan(&email, &at)
	if errors.Is(err, sql.ErrNoRows) {
		return "", time.Time{}, ErrNotFound
	}
	return email, dbconn.TimeValue(at), err
}

// onHere is true where the person of an address is on a waitlist: ?1 is the list, ?2 the
// address in any spelling.
const onHere = "EXISTS (SELECT 1 FROM waitlist_entries WHERE waitlist_id = ?1 AND email = ?2 COLLATE NOCASE AND left_at = '')"

// Linked is whoever has this link: their address, and when they left, which is zero for who
// is on the list. It changes nothing. ErrNotFound says that nobody on this waitlist has it.
func (s *Store) Linked(waitlistID, key string) (WaitlistEntry, error) {
	email, left, err := linked(s.conn(), waitlistID, key)
	if errors.Is(err, ErrNotFound) {
		return WaitlistEntry{}, ErrNotFound
	}
	// A person who is on the list in another spelling has not left.
	if err == nil && !left.IsZero() {
		var on bool
		if err = s.conn().QueryRow("SELECT "+onHere, waitlistID, email).Scan(&on); on {
			left = time.Time{}
		}
	}
	if err != nil {
		return WaitlistEntry{}, fmt.Errorf("whose link: %w", err)
	}
	return WaitlistEntry{WaitlistID: waitlistID, Email: email, LeftAt: left}, nil
}

// EntryOf is the sign-up of an address that is on a waitlist, the oldest where the list has
// both spellings, with its position: who came back is the one that was typed the first time.
// ErrNotFound says that there is none.
func (s *Store) EntryOf(waitlistID, email string) (WaitlistEntry, error) {
	e, err := scanEntry(s.conn().QueryRow(entrySelectWithPosition+" AND e.email = ? COLLATE NOCASE AND e.left_at = '' ORDER BY e.rowid LIMIT 1",
		waitlistID, email))
	if errors.Is(err, sql.ErrNoRows) {
		return WaitlistEntry{}, ErrNotFound
	}
	if err != nil {
		return WaitlistEntry{}, fmt.Errorf("the sign-up of an address: %w", err)
	}
	return e, nil
}

// Leave takes whoever has this link off the emails of a waitlist, and with them every other
// spelling of their address in capitals. Doing it again changes nothing and is no error.
// ErrNotFound says that nobody on this waitlist has the link.
func (s *Store) Leave(waitlistID, key string, now time.Time) error {
	return s.write("leave a waitlist", func(tx *sql.Tx) error {
		email, _, err := linked(tx, waitlistID, key)
		if err != nil {
			return err
		}
		if _, err := tx.Exec("UPDATE waitlist_entries SET left_at = CASE WHEN left_at = '' THEN ? ELSE left_at END, "+
			"confirm_owed = 0, sending_until = '' WHERE waitlist_id = ? AND email = ? COLLATE NOCASE",
			dbconn.Timestamp(now), waitlistID, email); err != nil {
			return err
		}
		// What waits to go to them, also what the mail server has: it is not tried again.
		_, err = tx.Exec("DELETE FROM deliveries WHERE (status = '"+DeliveryStatusPending+"' OR "+underWay+")"+
			" AND broadcast_id IN (SELECT id FROM broadcasts WHERE waitlist_id = ?) AND email = ? COLLATE NOCASE",
			waitlistID, email)
		return err
	})
}

// comeBack has the oldest sign-up of an address be on the list again, and forgets that the
// address left.
func comeBack(tx *sql.Tx, waitlistID, email string) error {
	if _, err := tx.Exec("UPDATE waitlist_entries SET left_at = '' WHERE rowid = "+
		"(SELECT MIN(rowid) FROM waitlist_entries WHERE waitlist_id = ? AND email = ? COLLATE NOCASE)", waitlistID, email); err != nil {
		return err
	}
	return forget(tx, waitlistID, email)
}

func forget(tx *sql.Tx, waitlistID, email string) error {
	_, err := tx.Exec("DELETE FROM waitlist_left WHERE waitlist_id = ? AND person = ?", waitlistID, person(waitlistID, email))
	return err
}

// JoinAgain puts whoever has this link back in their old place. ErrNotFound as with Leave.
func (s *Store) JoinAgain(waitlistID, key string) error {
	return s.write("join a waitlist again", func(tx *sql.Tx) error {
		email, _, err := linked(tx, waitlistID, key)
		if err != nil {
			return err
		}
		return comeBack(tx, waitlistID, email)
	})
}

// removedLeft says whether this address left the list and was removed from it since.
func removedLeft(q dbconn.ExecQuerier, waitlistID, email string) (there bool, err error) {
	err = q.QueryRow("SELECT EXISTS (SELECT 1 FROM waitlist_left WHERE waitlist_id = ? AND person = ?)",
		waitlistID, person(waitlistID, email)).Scan(&there)
	return there, err
}

// Left says whether the person of an address left this waitlist and has not come back, also
// where the owner removed them since.
func (s *Store) Left(waitlistID, email string) (bool, error) {
	var on, off bool
	err := s.conn().QueryRow("SELECT "+
		onHere+", "+
		"EXISTS (SELECT 1 FROM waitlist_entries WHERE waitlist_id = ?1 AND email = ?2 COLLATE NOCASE AND left_at <> '') OR "+
		"EXISTS (SELECT 1 FROM waitlist_left WHERE waitlist_id = ?1 AND person = ?3)",
		waitlistID, email, person(waitlistID, email)).Scan(&on, &off)
	if err != nil {
		return false, fmt.Errorf("has left: %w", err)
	}
	return off && !on, nil
}

// carryLeaving gives the copy that is attached as "other" what the data here, "main", knows of
// leaving and the copy can't: who left since it was made, and the links in the emails that went
// out since (design E54). Of the lists that are in both. A person is one however their address
// is written: who left here and is on the list here in no spelling is out in every spelling of
// the copy. Nothing that the copy is owed is sent: it does not know what went out since.
//
// What is known here is taken first, on its own, so that what fails there is never taken for the
// copy's. What fails after that is marked sqlfile.ErrNotMadeReady: it was met in writing the copy.
func carryLeaving(tx *sql.Tx) error {
	if err := keepHere(tx); err != nil {
		return fmt.Errorf("what is known here: %w", err)
	}
	if err := writeLeaving(tx); err != nil {
		return fmt.Errorf("%w: %w", sqlfile.ErrNotMadeReady, err)
	}
	for _, query := range []string{"DROP TABLE temp.here_entries", "DROP TABLE temp.here_left"} {
		if _, err := tx.Exec(query); err != nil {
			return err
		}
	}
	return nil
}

// keepHere puts what the database in service knows of leaving aside, for as long as tx lasts.
// Each statement that reads it reads nothing else, and takes no value that is none of its column:
// whatever fails is this database's or the machine's.
func keepHere(tx *sql.Tx) error {
	for _, query := range []string{
		"CREATE TEMP TABLE here_entries (waitlist_id TEXT NOT NULL, email TEXT NOT NULL, leave_key TEXT NOT NULL, left_at TEXT NOT NULL)",
		"INSERT INTO temp.here_entries SELECT waitlist_id, email, leave_key, CAST(left_at AS TEXT) FROM main.waitlist_entries",
		"CREATE INDEX temp.here_entries_written ON here_entries (waitlist_id, email)",
		"CREATE INDEX temp.here_entries_spelled ON here_entries (waitlist_id, email COLLATE NOCASE)",
		"CREATE TEMP TABLE here_left (waitlist_id TEXT NOT NULL, person TEXT NOT NULL, left_at TEXT NOT NULL)",
		"INSERT INTO temp.here_left SELECT waitlist_id, person, CAST(left_at AS TEXT) FROM main.waitlist_left",
	} {
		if _, err := tx.Exec(query); err != nil {
			return err
		}
	}
	return nil
}

// writeLeaving is the part of carryLeaving that writes the copy, from what keepHere put aside.
func writeLeaving(tx *sql.Tx) error {
	const (
		of = " FROM temp.here_entries m WHERE m.waitlist_id = other.waitlist_entries.waitlist_id AND m.email = other.waitlist_entries.email"
		on = "NOT EXISTS (SELECT 1 FROM temp.here_entries o WHERE o.waitlist_id = m.waitlist_id AND o.email = m.email COLLATE NOCASE AND o.left_at = '')"
	)
	for _, query := range []string{
		"UPDATE other.waitlist_entries SET confirm_owed = 0, sending_until = ''",
		"UPDATE other.waitlist_entries SET leave_key = m.leave_key" + of + " AND m.leave_key <> ''",
		// Where the copy writes them otherwise, and has no link of its own.
		"UPDATE other.waitlist_entries SET leave_key = m.leave_key" + of + " COLLATE NOCASE AND m.leave_key <> '' AND other.waitlist_entries.leave_key = ''",
		// Written the same, a row is here as it is in the copy, whoever else is on the list.
		"UPDATE other.waitlist_entries SET left_at = m.left_at" + of + " AND m.left_at <> ''",
		"UPDATE other.waitlist_entries SET left_at = m.left_at" + of + " COLLATE NOCASE AND m.left_at <> '' AND other.waitlist_entries.left_at = '' AND " + on,
		"INSERT OR IGNORE INTO other.waitlist_left (waitlist_id, person, left_at) " +
			"SELECT waitlist_id, person, left_at FROM temp.here_left WHERE waitlist_id IN (SELECT id FROM other.waitlists)",
	} {
		if _, err := tx.Exec(query); err != nil {
			return err
		}
	}
	// Who left and is not in the copy at all: they came and left since it was made.
	type leaver struct{ list, email, at string }
	gone, err := dbconn.All(tx, func(row dbconn.RowScanner) (l leaver, err error) {
		return l, row.Scan(&l.list, &l.email, &l.at)
	}, `SELECT waitlist_id, email, left_at FROM temp.here_entries m
		WHERE left_at <> '' AND waitlist_id IN (SELECT id FROM other.waitlists) AND `+on+`
		AND NOT EXISTS (SELECT 1 FROM other.waitlist_entries o WHERE o.waitlist_id = m.waitlist_id AND o.email = m.email COLLATE NOCASE)`)
	if err != nil {
		return err
	}
	for _, l := range gone {
		if _, err := tx.Exec("INSERT OR IGNORE INTO other.waitlist_left (waitlist_id, person, left_at) VALUES (?, ?, ?)",
			l.list, person(l.list, l.email), l.at); err != nil {
			return err
		}
	}
	return markRemoved(tx)
}

// markRemoved has who left and was removed, here or before the copy was made, be somebody who
// left in the copy too, where they are still on its list and are not on the list here.
func markRemoved(tx *sql.Tx) error {
	type one struct {
		row         int64
		list, email string
	}
	on, err := dbconn.All(tx, func(row dbconn.RowScanner) (o one, err error) {
		return o, row.Scan(&o.row, &o.list, &o.email)
	}, `SELECT rowid, waitlist_id, email FROM other.waitlist_entries
		WHERE left_at = '' AND waitlist_id IN (SELECT waitlist_id FROM other.waitlist_left)`)
	if err != nil {
		return err
	}
	for _, o := range on {
		if _, err := tx.Exec("UPDATE other.waitlist_entries SET left_at = "+
			"(SELECT left_at FROM other.waitlist_left WHERE waitlist_id = ?1 AND person = ?2) WHERE rowid = ?3 AND "+
			"EXISTS (SELECT 1 FROM other.waitlist_left WHERE waitlist_id = ?1 AND person = ?2) AND "+
			"NOT EXISTS (SELECT 1 FROM temp.here_entries WHERE waitlist_id = ?1 AND email = ?4 COLLATE NOCASE AND left_at = '')",
			o.list, person(o.list, o.email), o.row, o.email); err != nil {
			return err
		}
	}
	return nil
}

// randomKey is 128 bits by chance, as they stand in an address.
func randomKey() (string, error) {
	random := make([]byte, 16)
	if _, err := rand.Read(random); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(random), nil
}
