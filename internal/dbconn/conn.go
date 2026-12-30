package dbconn

import (
	"context"
	"database/sql/driver"
	"errors"
	"fmt"
	"log"
	"strings"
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

// Guarded is one connection of a pool. A write on it stands in the pool's queue.
type Guarded struct {
	driverConn
	pool  *Connector
	limit time.Duration // the longest a write waits for its turn: its busy_timeout
	inTx  bool
}

// guard wraps a connection that was just opened.
func (c *Connector) guard(ctx context.Context, conn driver.Conn) (driver.Conn, error) {
	all, ok := conn.(driverConn)
	if !ok {
		return nil, errors.New("the SQLite driver lacks something the store needs")
	}
	limit, err := oneNumber(ctx, all, "PRAGMA busy_timeout")
	if err != nil {
		return nil, err
	}
	wait := time.Duration(limit) * time.Millisecond
	c.limit.Store(int64(wait))
	return &Guarded{driverConn: all, pool: c, limit: wait}, nil
}

// waits is how long SQLite waits for others on this connection from now on.
func (g *Guarded) waits(limit time.Duration) error {
	_, err := g.driverConn.ExecContext(context.Background(), fmt.Sprint("PRAGMA busy_timeout = ", max(limit, 0).Milliseconds()), nil)
	return err
}

// waitsAsAlways is after a statement that was given another wait.
func (g *Guarded) waitsAsAlways() {
	if err := g.waits(g.limit); err != nil {
		log.Printf("a connection could not be given its wait again: %v", err)
	}
}

// insists asks SQLite again where it says busy before the connection's wait is over by the
// clock: it waits in naps and counts each as slept in full, and on Linux a signal ends one
// early. So the limit goes by the clock and stays what it is. ask has to leave nothing done
// where it fails. Nothing inside a transaction is asked here: what SQLite refuses there for
// another reason than waiting, such as a deadlock, would never come right.
func (g *Guarded) insists(ctx context.Context, ask func() error) (err error) {
	from := time.Now()
	if err = ask(); !Busy(err) {
		return err
	}
	// What the connection may wait from the start of that ask: what was left of the limit.
	ms, failed := oneNumber(context.Background(), g.driverConn, "PRAGMA busy_timeout")
	if failed != nil {
		return errors.Join(err, failed)
	}
	was := time.Duration(ms) * time.Millisecond
	asked := false
	defer func() {
		if !asked {
			return
		}
		if failed := g.waits(was); failed != nil {
			log.Printf("a connection could not be given its wait again: %v", failed)
		}
	}()
	for pause := time.Millisecond; Busy(err); pause = min(2*pause, 100*time.Millisecond) {
		left := was - time.Since(from)
		if left <= 0 {
			break
		}
		// SQLite may say busy without a nap, and is not to be asked over and over at once.
		select {
		case <-ctx.Done():
		case <-time.After(min(pause, left)):
		}
		if over := ctx.Err(); over != nil {
			return over
		}
		asked = true
		// SQLite takes whole ones, so what is left is rounded up.
		if failed := g.waits(was - time.Since(from) + time.Millisecond - 1); failed != nil {
			return errors.Join(err, failed)
		}
		err = ask()
	}
	return err
}

// alone says that a query is one statement. Of several, those before the one that was busy are
// done, and would be done again. A semicolon within a text counts too, which only means that
// such a statement is asked once.
func alone(query string) bool {
	return !strings.Contains(strings.TrimRight(query, "; \t\r\n"), ";")
}

// enter waits in the queue for a statement outside a transaction, or for a
// transaction, unless the context has its place there already (see DB), and gives
// SQLite what is left of the limit. leave ends the write.
func (g *Guarded) enter(ctx context.Context) (leave func(), err error) {
	from, done := time.Now(), g.pool.queue().leave
	if p, ok := claim(ctx, g.pool); ok {
		from, done = p.from, p.done
	} else if err := g.pool.queue().join(ctx, g.limit); err != nil {
		return nil, err
	}
	waited := time.Since(from)
	if waited < 10*time.Millisecond {
		return done, nil
	}
	if err := g.waits(g.limit - waited); err != nil {
		done()
		return nil, err
	}
	return func() {
		g.waitsAsAlways()
		done()
	}, nil
}

// refusal is an error a person is told in a sentence of ours, with its cause kept.
type refusal struct{ sentence, cause error }

func (r refusal) Error() string   { return r.sentence.Error() }
func (r refusal) Unwrap() []error { return []error{r.sentence, r.cause} }

// why puts a sentence in the place of SQLite's own error for what was not done
// because the database was busy.
func why(err error) error {
	if Busy(err) {
		return refusal{errBusy, err}
	}
	return err
}

func (g *Guarded) ExecContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	query = g.renamed(query)
	var result driver.Result
	ask := func() (err error) {
		result, err = g.driverConn.ExecContext(ctx, query, args)
		return err
	}
	if g.inTx || !writes(query) {
		err := ask()
		return result, why(err)
	}
	leave, err := g.enter(ctx)
	if err != nil {
		return nil, err
	}
	defer leave()
	if alone(query) {
		err = g.insists(ctx, ask)
	} else {
		err = ask()
	}
	return result, why(err)
}

// QueryContext is a read, which waits in no queue.
func (g *Guarded) QueryContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	rows, err := g.driverConn.QueryContext(ctx, g.renamed(query), args)
	return rows, why(err)
}

// BeginTx waits in the queue but for a transaction that only reads, which SQLite begins
// without the turn to write: whoever writes meanwhile does it at once, and the transaction
// goes on reading what was there at its first read.
func (g *Guarded) BeginTx(ctx context.Context, opts driver.TxOptions) (driver.Tx, error) {
	if opts.ReadOnly {
		tx, err := g.driverConn.BeginTx(ctx, opts)
		if err != nil {
			return nil, why(err)
		}
		g.inTx = true
		return guardedTx{tx, g, func() {}}, nil
	}
	leave, err := g.enter(ctx)
	if err != nil {
		return nil, err
	}
	var tx driver.Tx
	err = g.insists(ctx, func() (err error) {
		tx, err = g.driverConn.BeginTx(ctx, opts)
		return err
	})
	if err != nil {
		leave()
		return nil, why(err)
	}
	g.inTx = true
	return guardedTx{tx, g, leave}, nil
}

type guardedTx struct {
	driver.Tx
	conn  *Guarded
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

func (g *Guarded) CopyOver(path string) error { return g.copyOver(context.Background(), path) }

func (g *Guarded) copyOver(ctx context.Context, path string) error {
	leave, err := g.enter(ctx)
	if err != nil {
		return err
	}
	defer leave()
	// A statement, because only that makes SQLite count its wait for the turn anew. The
	// copy is none, and would go on with the count of whoever waited here last.
	if _, err := oneNumber(context.Background(), g.driverConn, "PRAGMA busy_timeout"); err != nil {
		return err
	}
	if err := g.insists(ctx, func() error { return g.copies(path) }); err != nil {
		return why(err)
	}
	g.emptyLog()
	return nil
}

// copies is one try at the copy. One that fails changes nothing.
func (g *Guarded) copies(path string) error {
	all, err := g.NewRestore(sqlfile.Address(path, "mode=rw"))
	if err != nil {
		return err
	}
	if _, err := all.Step(-1); err != nil {
		_ = all.Finish() // it takes the copy back, and says the same again
		return err
	}
	return all.Finish()
}

// emptyLog writes the log, which holds the whole database after a copy, into the file
// and gives its room back. That needs a moment without readers, for which it does not
// wait: nobody could write meanwhile. SQLite uses the log again when it stays.
func (g *Guarded) emptyLog() {
	defer g.waitsAsAlways()
	err := g.waits(0)
	if err == nil {
		_, err = g.driverConn.ExecContext(context.Background(), "PRAGMA wal_checkpoint(TRUNCATE)", nil)
	}
	if err != nil {
		log.Printf("the log could not be written into the data file: %v", err)
	}
}
