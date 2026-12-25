package store

import (
	"cmp"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/barancezayirli/formward/internal/dbconn"
)

// Which of those that wait go in next. It asks first which months have room, and then reads
// no more than a Piece of the oldest of each, through the indexes over the month and the
// time: what it costs does not grow with how many wait.

// reader is a database, or one write of it, that lists can be read from.
type reader interface {
	dbconn.ExecQuerier
	Query(query string, args ...any) (*sql.Rows, error)
}

// waiter is one that waits.
type waiter struct {
	id, waitlist string // no waitlist for a message
	month        string // the one it counts in
	came         time.Time
	stored       int
}

// next is who goes in next, the oldest first, messages and sign-ups together, a Piece at
// most. A time says no more than the second: within one, messages go before sign-ups, and
// of each the one stored first. Nobody where there is no room.
func (a Allowance) next(q reader) ([]waiter, error) {
	var all []waiter
	room := map[string]int{} // of the months that wait, by the month in which one counts
	for _, list := range []struct{ month, oldest string }{
		{
			"SELECT substr(waits_until, 1, 7) FROM submissions INDEXED BY idx_submissions_waiting WHERE is_held = 2 AND substr(waits_until, 1, 7) > ? " +
				"ORDER BY substr(waits_until, 1, 7) LIMIT 1",
			"SELECT id, '', created_at, rowid FROM submissions INDEXED BY idx_submissions_waiting WHERE is_held = 2 AND substr(waits_until, 1, 7) = ? " +
				"ORDER BY created_at, rowid LIMIT ?",
		},
		{
			"SELECT substr(waits_until, 1, 7) FROM waitlist_entries INDEXED BY idx_waitlist_entries_waiting WHERE waits_until <> '' AND substr(waits_until, 1, 7) > ? " +
				"ORDER BY substr(waits_until, 1, 7) LIMIT 1",
			"SELECT id, waitlist_id, created_at, rowid FROM waitlist_entries INDEXED BY idx_waitlist_entries_waiting WHERE waits_until <> '' AND substr(waits_until, 1, 7) = ? " +
				"ORDER BY created_at, rowid LIMIT ?",
		},
	} {
		for last := ""; ; {
			err := q.QueryRow(list.month, last).Scan(&last)
			if errors.Is(err, sql.ErrNoRows) {
				break
			}
			if err != nil {
				return nil, fmt.Errorf("which months wait: %w", err)
			}
			// The one before that of its last day.
			ends, err := time.Parse("2006-01", last)
			if err != nil {
				return nil, fmt.Errorf("a month that waits: %w", err)
			}
			month := ends.AddDate(0, -1, 0).Format("2006-01")
			places, known := room[month]
			if !known {
				if places, err = a.places(q, month); err != nil {
					return nil, err
				}
				room[month] = places
			}
			if places == 0 {
				continue
			}
			some, err := dbconn.All(q, func(row dbconn.RowScanner) (w waiter, err error) {
				w.month = month
				return w, row.Scan(&w.id, &w.waitlist, &w.came, &w.stored)
			}, list.oldest, last, places)
			if err != nil {
				return nil, fmt.Errorf("the oldest that wait: %w", err)
			}
			all = append(all, some...)
		}
	}
	// Each list is in its order already; together messages go first within a second.
	slices.SortStableFunc(all, func(x, y waiter) int {
		return cmp.Or(x.came.Compare(y.came), cmp.Compare(min(len(x.waitlist), 1), min(len(y.waitlist), 1)), cmp.Compare(x.stored, y.stored))
	})
	var next []waiter
	for _, w := range all {
		if len(next) < Piece && room[w.month] > 0 {
			room[w.month]--
			next = append(next, w)
		}
	}
	return next, nil
}

// places is how many of a month can be let in by one piece.
func (a Allowance) places(q dbconn.ExecQuerier, month string) (int, error) {
	if a.unlimited {
		return Piece, nil
	}
	used, err := tallyOf(q, month)
	if err != nil {
		return 0, err
	}
	return max(min(a.messages-used.Accepted, Piece), 0), nil
}
