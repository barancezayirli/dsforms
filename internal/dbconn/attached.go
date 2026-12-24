package dbconn

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
)

// Attached is one write that can read a second database, the one at address, as
// "other". do runs in it, and what it wrote is committed when it gives no error. The
// write has its turn like any other.
func (d *DB) Attached(address string, do func(tx *sql.Tx) error) (err error) {
	held, done, err := d.take(context.Background())
	if err != nil {
		return err
	}
	defer done()
	conn, err := d.DB.Conn(held)
	if err != nil {
		return err
	}
	defer func() {
		if closeErr := conn.Close(); closeErr != nil && err == nil {
			log.Printf("giving a connection back: %v", closeErr)
		}
	}()
	if _, err := conn.ExecContext(held, "ATTACH DATABASE ? AS other", address); err != nil {
		return fmt.Errorf("attach: %w", err)
	}
	// What was committed stays so, whatever becomes of the connection.
	defer func() {
		if _, detachErr := conn.ExecContext(context.Background(), "DETACH DATABASE other"); detachErr != nil {
			log.Printf("a second database could not be detached: %v", detachErr)
		}
	}()
	tx, err := conn.BeginTx(held, nil)
	if err != nil {
		return why(err)
	}
	defer func() {
		if undo := tx.Rollback(); undo != nil && !errors.Is(undo, sql.ErrTxDone) {
			log.Printf("rollback: %v", undo)
		}
	}()
	if err := do(tx); err != nil {
		return err
	}
	return tx.Commit()
}
