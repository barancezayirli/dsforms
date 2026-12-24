package dbconn

import (
	"database/sql"
	"errors"
	"fmt"
	"log"
)

// The three shapes of what is asked of a database: many rows read, several statements
// that are one write, and a statement that says how many rows it reached.

// Querier is *DB, *sql.DB or *sql.Tx, for what reads rows.
type Querier interface {
	Query(string, ...any) (*sql.Rows, error)
}

// All asks q one question and scans every row of the answer, or gives none: a list that
// left out a row that can't be read would be shorter without a word.
func All[T any](q Querier, scan func(RowScanner) (T, error), query string, args ...any) ([]T, error) {
	rows, err := q.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []T
	for rows.Next() {
		one, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, one)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// Write does all that do writes, or nothing of it: a *DB gives it its turn from the start,
// so what do reads stays so until it ends. do's error is given back as it is. what names the
// write where it could not begin or end, and in the log where it could not be undone.
func Write(db interface{ Begin() (*sql.Tx, error) }, what string, do func(tx *sql.Tx) error) error {
	tx, err := db.Begin()
	if err != nil {
		return fmt.Errorf("%s: begin: %w", what, err)
	}
	defer func() {
		if undo := tx.Rollback(); undo != nil && !errors.Is(undo, sql.ErrTxDone) {
			log.Printf("%s: rollback: %v", what, undo)
		}
	}()
	if err := do(tx); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("%s: commit: %w", what, err)
	}
	return nil
}

// Changed is how many rows a statement changed, from what Exec gave.
func Changed(res sql.Result, err error) (int, error) {
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	return int(n), err
}

// Reached is the answer of a statement that has to reach a row: nothing, where it did not.
func Reached(res sql.Result, err, nothing error) error {
	n, err := Changed(res, err)
	if err == nil && n == 0 {
		return nothing
	}
	return err
}

// Text scans a row of one text, for All.
func Text(row RowScanner) (t string, err error) { return t, row.Scan(&t) }
