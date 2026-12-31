package dbconn

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"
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
	var out []T
	err := Each(q, scan, func(one T) error {
		out = append(out, one)
		return nil
	}, query, args...)
	if err != nil {
		return nil, err
	}
	return out, nil
}

// Each asks q one question and does do with each row of the answer as it is read, for an
// answer that is not to be held whole. It ends at the first error, do's too, which is given
// back as it is. A nil error says that every row was read and done with.
func Each[T any](q Querier, scan func(RowScanner) (T, error), do func(T) error, query string, args ...any) error {
	rows, err := q.Query(query, args...)
	if err != nil {
		return err
	}
	defer rows.Close()

	for rows.Next() {
		one, err := scan(rows)
		if err != nil {
			return err
		}
		if err := do(one); err != nil {
			return err
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	return rows.Close()
}

// Write does all that do writes, or nothing of it: a *DB gives it its turn from the start,
// so what do reads stays so until it ends. do's error is given back as it is. what names the
// write where it could not begin or end, and in the log where it could not be undone.
func Write(db interface{ Begin() (*sql.Tx, error) }, what string, do func(tx *sql.Tx) error) error {
	tx, err := db.Begin()
	if err != nil {
		return fmt.Errorf("%s: begin: %w", what, err)
	}
	defer Undo(tx, what)
	if err := do(tx); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("%s: commit: %w", what, err)
	}
	return nil
}

// Undo takes back what tx wrote, where it has not ended, and logs under what that it could
// not. It is for a defer. SQLite undoes some failed writes itself, one that finds the disk
// full for one: there is nothing to take back then, and whoever wrote has the failure.
func Undo(tx interface{ Rollback() error }, what string) {
	if err := tx.Rollback(); err != nil && !errors.Is(err, sql.ErrTxDone) &&
		!strings.Contains(err.Error(), "cannot rollback - no transaction is active") {
		log.Printf("%s: rollback: %v", what, err)
	}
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

// InList follows what has to be one of a list, and its sign is bound to List of them: one
// value however many they are, and SQLite takes 32,766 values in a statement.
const InList = " IN (SELECT value FROM json_each(?))"

// List is a list as InList takes it. One that nobody made, or that could not be written, has
// nothing in it: "null" would leave every row out under NOT IN.
func List[T ~string | ~int](values []T) string {
	b, err := json.Marshal(values)
	if err != nil || len(values) == 0 {
		return "[]"
	}
	return string(b)
}

// Reading begins a transaction that only reads. It takes no turn to write, so whoever writes
// meanwhile does not wait for it.
func Reading(ctx context.Context, db *sql.DB) (*sql.Tx, error) {
	return db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
}
