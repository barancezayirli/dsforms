package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/barancezayirli/formward/internal/dbconn"
)

// What waited and was let in is news to whoever sees its form or its waitlist. The column
// came_in of each keeps how many had come in after each release, and up to where each person
// was told: so it is said once to each, as one number for all that came in meanwhile, and
// nothing from before they joined. It stays news for a month: after that nothing is said, and
// what comes in then is counted anew.

type news struct {
	In   int            `json:"in"`
	Last time.Time      `json:"last"`
	Told map[string]int `json:"told,omitempty"` // by the id of a person
	// Releases are how many had come in after each, the oldest first.
	Releases []release `json:"releases,omitempty"`
}

type release struct {
	At time.Time `json:"at"`
	In int       `json:"in"`
	// Oldest is when the oldest of its messages came, zero where that was not noted.
	Oldest time.Time `json:"oldest,omitzero"`
}

// oldestAfter is when the oldest came that is among those after the first from, zero where
// that is not known of each release of them.
func (n news) oldestAfter(from int) (oldest time.Time) {
	for _, one := range n.Releases {
		switch {
		case one.In <= from:
		case one.Oldest.IsZero():
			return time.Time{}
		case oldest.IsZero() || one.Oldest.Before(oldest):
			oldest = one.Oldest
		}
	}
	return oldest
}

// by is how many had come in by then.
func (n news) by(then time.Time) (in int) {
	for _, one := range n.Releases {
		if one.At.After(then) {
			break
		}
		in = one.In
	}
	return in
}

// stale says that what came in last is no news any more.
func (n news) stale(now time.Time) bool { return n.Last.AddDate(0, 1, 0).Before(now) }

// of is the table and the row that keep the news of a form, or else of a waitlist.
func of(formID, waitlistID string) (table, id string) {
	if waitlistID != "" {
		return "waitlists", waitlistID
	}
	return "forms", formID
}

func readNews(q dbconn.ExecQuerier, table, id string) (n news, err error) {
	var kept string
	if err := q.QueryRow("SELECT came_in FROM "+table+" WHERE id = ?", id).Scan(&kept); err != nil {
		return n, fmt.Errorf("what came in: %w", err)
	}
	return newsOf(kept)
}

// newsOf reads what a row keeps, which is "" where nothing has come in.
func newsOf(kept string) (n news, err error) {
	if kept == "" {
		return n, nil
	}
	if err := json.Unmarshal([]byte(kept), &n); err != nil {
		return n, fmt.Errorf("what came in, as it was kept: %w", err)
	}
	return n, nil
}

func keepNews(q dbconn.ExecQuerier, table, id string, n news) error {
	kept, err := json.Marshal(n)
	if err != nil {
		return fmt.Errorf("what came in: %w", err)
	}
	if _, err := q.Exec("UPDATE "+table+" SET came_in = ? WHERE id = ?", string(kept), id); err != nil {
		return fmt.Errorf("keep what came in: %w", err)
	}
	return nil
}

// noteCameIn adds so many to what came in to a form or a waitlist, in the write that lets
// them in.
func noteCameIn(tx *sql.Tx, formID, waitlistID string, many int, now time.Time) error {
	table, id := of(formID, waitlistID)
	n, err := readNews(tx, table, id)
	if err != nil {
		return err
	}
	if n.stale(now) {
		n = news{}
	}
	n.In, n.Last = n.In+many, now.UTC()
	// The pieces of one release are one.
	one := release{At: n.Last, In: n.In}
	if last := len(n.Releases) - 1; last >= 0 && n.Releases[last].At.Equal(n.Last) {
		one.Oldest, n.Releases = n.Releases[last].Oldest, n.Releases[:last]
	}
	n.Releases = append(n.Releases, one)
	return keepNews(tx, table, id, n)
}

// noteOldest notes, after noteCameIn in the same write, when the oldest of the messages came
// that it has just added to a form.
func noteOldest(tx *sql.Tx, formID string, oldest time.Time) error {
	table, id := of(formID, "")
	n, err := readNews(tx, table, id)
	if err != nil || len(n.Releases) == 0 {
		return err
	}
	if one := &n.Releases[len(n.Releases)-1]; one.Oldest.IsZero() || oldest.Before(one.Oldest) {
		one.Oldest = oldest.UTC()
	}
	return keepNews(tx, table, id, n)
}

// LetInSince is how many messages were let into the forms from a moment on, as far as what
// came in of each is still kept.
func (s *Store) LetInSince(since time.Time) (in int, err error) {
	rows, err := s.conn().Query("SELECT came_in FROM forms WHERE came_in <> ''")
	if err != nil {
		return 0, fmt.Errorf("how many were let in: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var kept string
		if err := rows.Scan(&kept); err != nil {
			return 0, fmt.Errorf("how many were let in: %w", err)
		}
		n, err := newsOf(kept)
		if err != nil {
			return 0, err
		}
		in += n.In - n.by(since.Add(-time.Nanosecond))
	}
	if err := rows.Err(); err != nil {
		return 0, fmt.Errorf("how many were let in: %w", err)
	}
	return in, nil
}

// CameIn is what came in that somebody is told of.
type CameIn struct {
	Many int
	Last time.Time // when the last of what came in did
	// Oldest is when the oldest of these messages was sent in, zero where that is not known.
	Oldest time.Time
}

// TellCameIn is what came in to a form, or else to a waitlist, that the person has not been
// told of, and keeps that they now have been. With an error they have not. since is when they
// joined, asked only where something came in: what did before is not for them.
func (s *Store) TellCameIn(formID, waitlistID, userID string, since func() (time.Time, error), now time.Time) (CameIn, error) {
	table, id := of(formID, waitlistID)
	// Asked before the turn to write: most looks have nothing to be told.
	n, err := readNews(s.conn(), table, id)
	if err != nil || n.stale(now) || n.In <= n.Told[userID] {
		return CameIn{}, err
	}
	joined, err := since()
	if err != nil {
		return CameIn{}, fmt.Errorf("tell what came in: since when: %w", err)
	}
	var told CameIn
	err = s.write("tell what came in", func(tx *sql.Tx) error {
		n, err := readNews(tx, table, id)
		if err != nil || n.stale(now) {
			return err
		}
		from := max(n.Told[userID], n.by(joined))
		rest := n.In - from
		if rest <= 0 {
			return nil
		}
		if n.Told == nil {
			n.Told = map[string]int{}
		}
		n.Told[userID], told = n.In, CameIn{Many: rest, Last: n.Last, Oldest: n.oldestAfter(from)}
		return keepNews(tx, table, id, n)
	})
	if err != nil {
		return CameIn{}, err
	}
	return told, nil
}
