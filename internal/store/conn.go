package store

import (
	"context"
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"log"
	"time"

	"github.com/barancezayirli/formward/internal/sqlfile"
	"modernc.org/sqlite"
)

// A write goes into the file its connection is on, and a restore puts another in
// its place. So each write is asked about at the moment it is committed: one
// whose file is no longer the data's is refused. A restore keeps the turn to
// write until it is finished or undone, so no write is committed in between. What
// it has put under the data's name takes no writes until then either: see
// sqlfile.Restoring.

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
}

// guarded is one connection of a pool. A write on it stands in the pool's queue
// and is asked about as it is committed.
type guarded struct {
	driverConn
	pool  *connector
	limit time.Duration // the longest a write waits for its turn: its busy_timeout
	inTx  bool
	// refused is why the write under way was not committed.
	refused error
}

// guard wraps a connection that was just opened.
func (c *connector) guard(ctx context.Context, conn driver.Conn) (driver.Conn, error) {
	all, ok := conn.(driverConn)
	hooks, asks := conn.(sqlite.HookRegisterer)
	if !ok || !asks {
		return nil, errors.New("the SQLite driver cannot be asked about a write")
	}
	limit, err := oneNumber(ctx, all, "PRAGMA busy_timeout")
	if err != nil {
		return nil, err
	}
	g := &guarded{driverConn: all, pool: c, limit: time.Duration(limit) * time.Millisecond}
	hooks.RegisterCommitHook(g.mayCommit)
	return g, nil
}

// enter waits in the queue for a statement outside a transaction, or for a
// transaction, and gives SQLite what is left of the limit. leave ends the write.
func (g *guarded) enter(ctx context.Context) (leave func(), err error) {
	g.refused = nil
	from := time.Now()
	if err := g.pool.turns.join(ctx, g.limit); err != nil {
		return nil, err
	}
	waited := time.Since(from)
	if waited < 10*time.Millisecond {
		return g.pool.turns.leave, nil
	}
	wait := func(limit time.Duration) error {
		_, err := g.driverConn.ExecContext(context.WithoutCancel(ctx), fmt.Sprint("PRAGMA busy_timeout = ", max(limit, 0).Milliseconds()), nil)
		return err
	}
	if err := wait(g.limit - waited); err != nil {
		g.pool.turns.leave()
		return nil, err
	}
	return func() {
		if err := wait(g.limit); err != nil {
			log.Printf("a connection could not be given its wait again: %v", err)
		}
		g.pool.turns.leave()
	}, nil
}

// waiting is how many writes of this store have begun and do not have the turn yet:
// those in the queue, and the first of it, which asks SQLite. The tests look at it.
func (s *Store) waiting() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.pool.turns.waiting()
}

// refusal is an error a person is told in a sentence of ours, with its cause kept.
type refusal struct{ sentence, cause error }

func (r refusal) Error() string   { return r.sentence.Error() }
func (r refusal) Unwrap() []error { return []error{r.sentence, r.cause} }

// why puts a sentence in the place of SQLite's own error for a write that was not
// done.
func (g *guarded) why(err error) error {
	var coded interface{ Code() int }
	switch {
	case err == nil:
		return nil
	case g.refused != nil:
		return refusal{g.refused, err}
	case errors.As(err, &coded) && coded.Code()&0xff == 5: // SQLITE_BUSY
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
	return result, g.why(err)
}

// QueryContext keeps the place of a write that gives rows back until they are
// closed, which is when it is committed at the latest.
func (g *guarded) QueryContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	if !writes(query) {
		return g.driverConn.QueryContext(ctx, query, args)
	}
	leave := func() {}
	if !g.inTx {
		var err error
		if leave, err = g.enter(ctx); err != nil {
			return nil, err
		}
	}
	rows, err := g.driverConn.QueryContext(ctx, query, args)
	if err != nil {
		leave()
		return nil, g.why(err)
	}
	return guardedRows{rows, g, leave}, nil
}

type guardedRows struct {
	driver.Rows
	conn  *guarded
	leave func()
}

func (r guardedRows) Next(dest []driver.Value) error {
	if err := r.Rows.Next(dest); err != io.EOF {
		return r.conn.why(err)
	}
	return io.EOF
}

func (r guardedRows) Close() error {
	defer r.leave()
	return r.conn.why(r.Rows.Close())
}

func (g *guarded) BeginTx(ctx context.Context, opts driver.TxOptions) (driver.Tx, error) {
	leave, err := g.enter(ctx)
	if err != nil {
		return nil, err
	}
	tx, err := g.driverConn.BeginTx(ctx, opts)
	if err != nil {
		leave()
		return nil, g.why(err)
	}
	g.pool.turns.has()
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
	return t.conn.why(err)
}

func (t guardedTx) Rollback() error {
	defer t.end()
	return t.Tx.Rollback()
}

// mayCommit refuses a write with anything but 0, which rolls it back.
func (g *guarded) mayCommit() int32 {
	// In this order: a restore that ends between the two has either left the file
	// where it is or taken it away, and the second look sees which.
	err := sqlfile.Restoring(g.pool.name)
	if err == nil {
		err = g.pool.same()
	}
	if err != nil {
		g.refused = err
		return 1
	}
	return 0
}

// Close is what database/sql calls when the pool is closed.
func (c *connector) Close() error {
	c.closed.Store(true)
	return nil
}
