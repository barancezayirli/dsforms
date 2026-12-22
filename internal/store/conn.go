package store

import (
	"context"
	"database/sql/driver"
	"errors"
	"fmt"
	"io/fs"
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

// guarded is one connection of a pool, which notes when each write began.
type guarded struct {
	driverConn
	pool  *connector
	inTx  bool
	began uint64 // the pool's count of drops when the write under way began
	// refused is why the write under way was not committed.
	refused error
}

// guard wraps a connection that was just opened.
func (c *connector) guard(conn driver.Conn) (driver.Conn, error) {
	all, ok := conn.(driverConn)
	hooks, asks := conn.(sqlite.HookRegisterer)
	if !ok || !asks {
		return nil, errors.New("the SQLite driver cannot be asked about a write")
	}
	g := &guarded{driverConn: all, pool: c, began: c.drops.Load()}
	hooks.RegisterCommitHook(g.mayCommit)
	return g, nil
}

// DropWaiting has every write that has begun on this pool refused. A restore
// reaches it through sql.Conn.Raw.
func (g *guarded) DropWaiting() {
	g.pool.droppedAt.Store(time.Now().UnixNano())
	g.pool.drops.Add(1)
}

// begin notes where a statement outside a transaction, or a transaction, begins.
func (g *guarded) begin(ctx context.Context) {
	if g.inTx {
		return
	}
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
func (s *Store) waiting() int { panic("todo") }

// why puts the reason of a refusal in the place of SQLite's own error for it,
// which only says that a constraint failed.
func (g *guarded) why(err error) error {
	if err != nil && g.refused != nil {
		return fmt.Errorf("nothing was stored: %w", g.refused)
	}
	return err
}

func (g *guarded) ExecContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	g.begin(ctx)
	result, err := g.driverConn.ExecContext(ctx, query, args)
	return result, g.why(err)
}

func (g *guarded) QueryContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	g.begin(ctx)
	return g.driverConn.QueryContext(ctx, query, args)
}

func (g *guarded) BeginTx(ctx context.Context, opts driver.TxOptions) (driver.Tx, error) {
	g.begin(ctx)
	tx, err := g.driverConn.BeginTx(ctx, opts)
	if err != nil {
		return nil, err
	}
	g.inTx = true
	return guardedTx{tx, g}, nil
}

type guardedTx struct {
	driver.Tx
	conn *guarded
}

func (t guardedTx) Commit() error {
	defer func() { t.conn.inTx = false }()
	return t.conn.why(t.Tx.Commit())
}

func (t guardedTx) Rollback() error {
	defer func() { t.conn.inTx = false }()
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
