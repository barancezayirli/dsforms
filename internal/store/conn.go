package store

import (
	"context"
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"time"

	"github.com/barancezayirli/formward/internal/sqlfile"
	"modernc.org/sqlite"
)

// A write can wait for its turn while a restore replaces the data file, and would
// then go into the file that was set aside and be said to be stored. So each
// write is asked about at the moment it is committed, and refused when:
//
//   - it began before DropWaiting, which a restore calls while it has the turn
//     to write: whatever waits for that restore is not committed behind it;
//   - the restore has since closed the pool, as it does before it renames the
//     files;
//   - its file is no longer the data, nor set aside by a restore that may still
//     put it back. This is what holds for a command beside the server.

// A restore lets go of the turn a moment before it closes the pool. closeWait is
// how long a statement that begins after DropWaiting waits for that closing, so
// that it is not committed in between.
const closeWait = 2 * time.Second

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
	began uint64 // the pool's count of drops when the write under way began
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
	g := &guarded{driverConn: all, pool: c, limit: time.Duration(limit) * time.Millisecond, began: c.drops.Load()}
	hooks.RegisterCommitHook(g.mayCommit)
	return g, nil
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

// DropWaiting has every write that has begun on this pool refused. A restore
// reaches it through sql.Conn.Raw.
func (g *guarded) DropWaiting() {
	g.pool.droppedAt.Store(time.Now().UnixNano())
	g.pool.drops.Add(1)
}

// begin notes where a statement outside a transaction, or a transaction, begins.
func (g *guarded) begin(ctx context.Context) {
	g.began, g.refused = g.pool.drops.Load(), nil
	if g.began == 0 {
		return
	}
	if left := time.Until(time.Unix(0, g.pool.droppedAt.Load()).Add(closeWait)); left > 0 {
		select {
		case <-g.pool.closed:
		case <-ctx.Done(): // the statement says so itself
		case <-time.After(left):
		}
	}
}

func (c *connector) isClosed() bool {
	select {
	case <-c.closed:
		return true
	default:
		return false
	}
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
	if !g.inTx {
		g.begin(ctx)
		if writes(query) {
			leave, err := g.enter(ctx)
			if err != nil {
				return nil, err
			}
			defer leave()
		}
	}
	result, err := g.driverConn.ExecContext(ctx, query, args)
	return result, g.why(err)
}

// QueryContext keeps the place of a write that gives rows back until they are
// closed, which is when it is committed at the latest.
func (g *guarded) QueryContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	if !g.inTx {
		g.begin(ctx)
	}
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
	g.begin(ctx)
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
	var err error
	switch drops := g.pool.drops.Load(); {
	case g.began != drops:
		err = errors.New("a restore took its turn while the write waited")
	case drops > 0 && g.pool.isClosed():
		err = errors.New("a restore is replacing the database")
	default:
		err = g.pool.kept()
	}
	if err != nil {
		g.refused = err
		return 1
	}
	return 0
}

// kept fails unless the pool's file is the data, or is set aside by a restore.
// One that has been removed, or replaced without either, takes no more writes.
func (c *connector) kept() error {
	for _, name := range []string{c.name, c.name + sqlfile.Aside} {
		now, err := os.Stat(name)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return fmt.Errorf("look at the data file: %w", err)
		}
		if os.SameFile(c.file, now) {
			return nil
		}
	}
	return movedError{c.name}
}

// Close is what database/sql calls when the pool is closed.
func (c *connector) Close() error {
	c.closing.Do(func() { close(c.closed) })
	return nil
}
