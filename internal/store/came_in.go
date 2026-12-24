package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/barancezayirli/formward/internal/dbconn"
)

// What waited and was let in is news to whoever sees its form or its waitlist. The column
// came_in of each keeps how many came in, when the last did, and up to where each person was
// told: so it is said once to each, as one number for all that came in meanwhile. It stays
// news for a month: after that nothing is said, and what comes in then is counted anew.

type news struct {
	In   int            `json:"in"`
	Last time.Time      `json:"last"`
	Told map[string]int `json:"told,omitempty"` // by the id of a person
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
	return keepNews(tx, table, id, n)
}

// CameIn is what came in that somebody is told of.
type CameIn struct {
	Many int
	Last time.Time // when the last of what came in did
}

// TellCameIn is what came in to a form, or else to a waitlist, that the person has not been
// told of, and keeps that they now have been. With an error they have not. since is when they
// joined, asked only where something came in: what did before is not for them.
func (s *Store) TellCameIn(formID, waitlistID, userID string, since func() (time.Time, error), now time.Time) (CameIn, error) {
	table, id := of(formID, waitlistID)
	untold := func(q dbconn.ExecQuerier) (news, int, error) {
		n, err := readNews(q, table, id)
		if err != nil || n.stale(now) {
			return n, 0, err
		}
		return n, n.In - n.Told[userID], nil
	}
	// Asked before the turn to write: most looks have nothing to be told.
	if _, many, err := untold(s.conn()); err != nil || many <= 0 {
		return CameIn{}, err
	}
	var many int
	err := s.write("tell what came in", func(tx *sql.Tx) error {
		n, rest, err := untold(tx)
		if err != nil || rest <= 0 {
			return err
		}
		if n.Told == nil {
			n.Told = map[string]int{}
		}
		n.Told[userID], many = n.In, rest
		return keepNews(tx, table, id, n)
	})
	if err != nil {
		return CameIn{}, err
	}
	return CameIn{Many: many}, nil
}
