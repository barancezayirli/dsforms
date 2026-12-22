package store

import (
	"errors"
	"fmt"
	"time"
)

// Deleting held submissions as a set: all that a filter selects, or all that a
// page showed. The queue itself is in quarantine.go.

// HeldFilter selects quarantined submissions for a set-based delete. The zero
// value selects nothing: Forms is a FormScope, whose zero value matches no form,
// so a filter built without a scope can never mean "all of them".
type HeldFilter struct {
	Forms FormScope
	// HeldBefore, when set, keeps only spam that entered quarantine strictly
	// before it, by quarantinedSinceExpr: when the message was held, on arrival or by
	// someone marking it as spam, and not when it was submitted.
	HeldBefore time.Time
	// Shown, when set, keeps only what stands at the mark or after it in the
	// list's order: nothing that came since the mark was taken.
	Shown *HeldMark
}

// where is the one place a set-based held query's WHERE clause is built, so the
// admin's empty-quarantine, the retention sweep, the MCP clear and the listing
// a client reads before clearing cannot drift apart on what "held" or "older
// than" means. (DeleteHeld, which deletes by id, builds its own.)
func (f HeldFilter) where() (string, []any) {
	clause, args := f.Forms.clause("form_id")
	clause = " WHERE is_held = 1" + clause
	if !f.HeldBefore.IsZero() {
		clause += " AND " + quarantinedSinceExpr + " < ?"
		args = append(args, sqliteTimestamp(f.HeldBefore))
	}
	if f.Shown != nil {
		clause += " AND (" + quarantinedSinceExpr + " < ? OR (" + quarantinedSinceExpr + " = ? AND id >= ?))"
		args = append(args, f.Shown.Since, f.Shown.Since, f.Shown.ID)
	}
	return clause, args
}

// deleteHeldWhere deletes everything f selects on q and reports how many went.
func deleteHeldWhere(q execQuerier, f HeldFilter) (int, error) {
	where, args := f.where()
	res, err := q.Exec("DELETE FROM submissions"+where, args...)
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, err
	}
	return int(n), nil
}

// CountMismatchError is ClearHeld refusing: the quarantine does not hold the
// number of submissions the caller expected, so nothing was deleted.
type CountMismatchError struct {
	Expected, Actual int
}

func (e *CountMismatchError) Error() string {
	return fmt.Sprintf("quarantine holds %d matching submissions, not %d; nothing was deleted", e.Actual, e.Expected)
}

// HeldMark is the newest held submission at one moment, and how many there
// were: what a page that offers to delete them all was drawn from.
type HeldMark struct {
	Since, ID string
	Count     int
}

// NewestHeld takes the mark of the whole quarantine, in one statement so that
// the newest and the number belong to the same moment. With nothing held the
// mark is empty.
func (s *Store) NewestHeld() (HeldMark, error) {
	var m HeldMark
	err := s.conn().QueryRow("SELECT CAST("+quarantinedSinceExpr+" AS TEXT), id, COUNT(*) OVER ()"+
		" FROM submissions WHERE is_held = 1 ORDER BY "+quarantinedSinceExpr+" DESC, id LIMIT 1").
		Scan(&m.Since, &m.ID, &m.Count)
	if errors.Is(err, ErrNotFound) {
		return HeldMark{}, nil
	}
	if err != nil {
		return HeldMark{}, fmt.Errorf("newest held: %w", err)
	}
	return m, nil
}

// ClearShownHeld deletes what was held when the mark was taken, and says how
// many went and how many are held still. It refuses, with a
// *CountMismatchError, when more than the mark's number would go. Both numbers
// are read in the transaction that deletes: after it there is nothing left to
// fail, so what was done is never reported as not done.
func (s *Store) ClearShownHeld(m HeldMark) (deleted, left int, err error) {
	deleted, err = s.clearHeld(HeldFilter{Forms: AllForms(), Shown: &m}, func(q execQuerier, actual int) error {
		held, err := countHeldWhere(q, HeldFilter{Forms: AllForms()})
		if err != nil {
			return err
		}
		if actual > m.Count {
			left = held
			return &CountMismatchError{Expected: m.Count, Actual: actual}
		}
		left = held - actual
		return nil
	})
	return deleted, left, err
}

// ClearHeld deletes every held submission f selects, but only if there are
// exactly expected of them, and reports how many went.
//
// The count and the delete share one transaction, which is the point of the
// guard: if spam was held, restored or deleted after the caller counted, the
// number it brings no longer matches and nothing goes. It is a check on the
// count, not on identity — one restore and one arrival in between leave the
// number unchanged — so it narrows the window; it does not prove the caller
// saw every row. Quarantine can hold false positives, which is why a caller
// should list with the same filter before clearing.
func (s *Store) ClearHeld(f HeldFilter, expected int) (int, error) {
	return s.clearHeld(f, func(_ execQuerier, actual int) error {
		if actual != expected {
			return &CountMismatchError{Expected: expected, Actual: actual}
		}
		return nil
	})
}

// clearHeld deletes what f selects when agreed allows the number there is.
func (s *Store) clearHeld(f HeldFilter, agreed func(q execQuerier, actual int) error) (int, error) {
	tx, err := s.conn().Begin()
	if err != nil {
		return 0, fmt.Errorf("clear held: begin: %w", err)
	}
	defer tx.Rollback() //nolint:errcheck // no-op once Commit succeeds

	actual, err := countHeldWhere(tx, f)
	if err != nil {
		return 0, fmt.Errorf("clear held: count: %w", err)
	}
	if err := agreed(tx, actual); err != nil {
		return 0, err
	}
	n, err := deleteHeldWhere(tx, f)
	if err != nil {
		return 0, fmt.Errorf("clear held: delete: %w", err)
	}
	// The transaction holds the write lock from BEGIN, so these cannot differ.
	// That rests on one DSN flag (_txlock=immediate); if it is ever lost, this
	// refuses and rolls back rather than deleting a number nobody agreed to.
	if n != actual {
		return 0, fmt.Errorf("clear held: counted %d but deleted %d; nothing was committed", actual, n)
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("clear held: commit: %w", err)
	}
	return n, nil
}

// DeleteAllHeld empties the quarantine in one statement and reports how many
// rows went.
//
// Enumerating ids to delete them all is both slower and bounded by SQLite's
// parameter limit; a set-based DELETE has neither problem. The returned count is
// what the operator is shown, so it must be the real RowsAffected rather than
// the length of a list we happened to fetch first.
func (s *Store) DeleteAllHeld() (int, error) {
	n, err := deleteHeldWhere(s.conn(), HeldFilter{Forms: AllForms()})
	if err != nil {
		return 0, fmt.Errorf("delete all held: %w", err)
	}
	return n, nil
}
