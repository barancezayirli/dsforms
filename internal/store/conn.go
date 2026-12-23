package store

import (
	"context"
	"database/sql/driver"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/barancezayirli/formward/internal/sqlfile"
	"modernc.org/sqlite"
)

// driverConn is what database/sql uses of the driver's connection.
type driverConn interface {
	driver.Conn
	driver.ConnBeginTx
	driver.ConnPrepareContext
	driver.ExecerContext
	driver.QueryerContext
	driver.Pinger
	driver.SessionResetter
	driver.Validator
	// NewRestore begins to copy the database at an address over this one.
	NewRestore(address string) (*sqlite.Backup, error)
}

// guarded is one connection of a pool. A write on it stands in the pool's queue.
type guarded struct {
	driverConn
	pool  *connector
	limit time.Duration // the longest a write waits for its turn: its busy_timeout
	inTx  bool
}

// guard wraps a connection that was just opened.
func (c *connector) guard(ctx context.Context, conn driver.Conn) (driver.Conn, error) {
	all, ok := conn.(driverConn)
	if !ok {
		return nil, errors.New("the SQLite driver lacks something the store needs")
	}
	limit, err := oneNumber(ctx, all, "PRAGMA busy_timeout")
	if err != nil {
		return nil, err
	}
	return &guarded{driverConn: all, pool: c, limit: time.Duration(limit) * time.Millisecond}, nil
}

// waits is how long SQLite waits for others on this connection from now on.
func (g *guarded) waits(limit time.Duration) error {
	_, err := g.driverConn.ExecContext(context.Background(), fmt.Sprint("PRAGMA busy_timeout = ", max(limit, 0).Milliseconds()), nil)
	return err
}

// waitsAsAlways is after a statement that was given another wait.
func (g *guarded) waitsAsAlways() {
	if err := g.waits(g.limit); err != nil {
		log.Printf("a connection could not be given its wait again: %v", err)
	}
}

// enter waits in the queue for a statement outside a transaction, or for a
// transaction, and gives SQLite what is left of the limit. leave ends the write.
func (g *guarded) enter(ctx context.Context) (leave func(), err error) {
	from := time.Now()
	if err := g.pool.turns.join(ctx, g.limit); err != nil {
		return nil, err
	}
	waited := time.Since(from)
	if waited < 10*time.Millisecond {
		return g.pool.turns.leave, nil
	}
	if err := g.waits(g.limit - waited); err != nil {
		g.pool.turns.leave()
		return nil, err
	}
	return func() {
		g.waitsAsAlways()
		g.pool.turns.leave()
	}, nil
}

// refusal is an error a person is told in a sentence of ours, with its cause kept.
type refusal struct{ sentence, cause error }

func (r refusal) Error() string   { return r.sentence.Error() }
func (r refusal) Unwrap() []error { return []error{r.sentence, r.cause} }

// why puts a sentence in the place of SQLite's own error for a write that was not
// done.
func why(err error) error {
	var coded interface{ Code() int }
	if errors.As(err, &coded) && coded.Code()&0xff == 5 { // SQLITE_BUSY
		return refusal{errBusy, err}
	}
	return err
}

func (g *guarded) ExecContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	if !g.inTx && writes(query) {
		leave, err := g.enter(ctx)
		if err != nil {
			return nil, err
		}
		defer leave()
	}
	result, err := g.driverConn.ExecContext(ctx, query, args)
	return result, why(err)
}

func (g *guarded) BeginTx(ctx context.Context, opts driver.TxOptions) (driver.Tx, error) {
	leave, err := g.enter(ctx)
	if err != nil {
		return nil, err
	}
	tx, err := g.driverConn.BeginTx(ctx, opts)
	if err != nil {
		leave()
		return nil, why(err)
	}
	g.inTx = true
	return guardedTx{tx, g, leave}, nil
}

type guardedTx struct {
	driver.Tx
	conn  *guarded
	leave func()
}

func (t guardedTx) end() {
	t.conn.inTx = false
	t.leave()
}

func (t guardedTx) Commit() error {
	defer t.end()
	err := t.Tx.Commit()
	if err != nil {
		// SQLite leaves some refused transactions open, with the turn still theirs.
		// Where it did not, there is none to roll back, and that is what it says.
		_ = t.Tx.Rollback()
	}
	return why(err)
}

func (t guardedTx) Rollback() error {
	defer t.end()
	return t.Tx.Rollback()
}

// CopyFrom puts the database at path in the place of everything in this one. It is one
// write, with its turn like any other: it happens whole or not at all, and every
// connection and program that has this database open goes on in the new one. The two
// have pages of the same size.
//
// Nothing that is copied in is sent by itself: the emails to waitlists that are
// under way in the file at path are ended there first, because a copy does not
// know whom they reached since.
func (s *Store) CopyFrom(path string) error {
	if err := endWaitingEmails(path); err != nil {
		return fmt.Errorf("%w: ending the emails that wait in it: %w", sqlfile.ErrNotMadeReady, err)
	}
	conn, err := s.db.Conn(context.Background())
	if err != nil {
		return fmt.Errorf("copy into the database: %w", err)
	}
	defer conn.Close()
	err = conn.Raw(func(c any) error {
		g, ok := c.(*guarded)
		if !ok {
			return errors.New("it has no file")
		}
		return g.copyFrom(path)
	})
	if err != nil {
		return fmt.Errorf("copy into the database: %w", err)
	}
	return nil
}

func (g *guarded) copyFrom(path string) error {
	leave, err := g.enter(context.Background())
	if err != nil {
		return err
	}
	defer leave()
	// A statement, because only that makes SQLite count its wait for the turn anew. The
	// copy is none, and would go on with the count of whoever waited here last.
	if _, err := oneNumber(context.Background(), g.driverConn, "PRAGMA busy_timeout"); err != nil {
		return err
	}
	all, err := g.NewRestore(sqlfile.Address(path, "mode=rw"))
	if err != nil {
		return why(err)
	}
	if _, err := all.Step(-1); err != nil {
		_ = all.Finish() // it takes the copy back, and says the same again
		return why(err)
	}
	if err := all.Finish(); err != nil {
		return why(err)
	}
	g.emptyLog()
	return nil
}

// emptyLog writes the log, which holds the whole database after a copy, into the file
// and gives its room back. That needs a moment without readers, for which it does not
// wait: nobody could write meanwhile. SQLite uses the log again when it stays.
func (g *guarded) emptyLog() {
	defer g.waitsAsAlways()
	err := g.waits(0)
	if err == nil {
		_, err = g.driverConn.ExecContext(context.Background(), "PRAGMA wal_checkpoint(TRUNCATE)", nil)
	}
	if err != nil {
		log.Printf("the log could not be written into the data file: %v", err)
	}
}
