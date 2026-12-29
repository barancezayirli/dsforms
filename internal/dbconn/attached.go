package dbconn

import (
	"context"
	"database/sql"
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
	return d.attached(held, address, do)
}

// Attached is DB.Attached in a turn that is held.
func (t Turn) Attached(address string, do func(tx *sql.Tx) error) error {
	return t.d.attached(t.lent(), address, do)
}

func (d *DB) attached(held context.Context, address string, do func(tx *sql.Tx) error) (err error) {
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
	defer Undo(tx, "with a second database")
	if err := do(tx); err != nil {
		return err
	}
	return tx.Commit()
}
