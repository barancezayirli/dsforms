package dbfail

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"fmt"
	"io"
	"reflect"
	"sync"
	"testing"
	"unsafe"

	"modernc.org/sqlite"
)

// again gives a watched database connections that were open before. Each query still asks for
// one, which is where it is counted and refused, but SQLite needn't open the file and read the
// whole schema for it: that was most of what a sweep took.
type again struct {
	driver.Connector        // the database's own
	path             string // as watched has it

	mu     sync.Mutex
	free   []*reused
	closed bool
}

// raw is what a database, and our program, uses of the driver's connection.
type raw interface {
	driver.Conn
	driver.ConnBeginTx
	driver.ConnPrepareContext
	driver.ExecerContext
	driver.QueryerContext
	driver.Pinger
	driver.SessionResetter
	driver.Validator
	sqlite.ExecQuerierContext
	NewRestore(address string) (*sqlite.Backup, error)
}

// reused is a connection that waits for the next query when it is closed.
type reused struct {
	raw
	pool  *again
	whole driver.Conn // as the database's own connector gave it
}

func (r *reused) Close() error {
	r.pool.mu.Lock()
	defer r.pool.mu.Unlock()
	if r.pool.closed || !r.IsValid() {
		return r.raw.Close()
	}
	r.pool.free = append(r.pool.free, r)
	return nil
}

func (a *again) take() *reused {
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.free) == 0 {
		return nil
	}
	last := a.free[len(a.free)-1]
	a.free = a.free[:len(a.free)-1]
	return last
}

// Connect counts a query that is given a connection from before, or refuses it. One for which
// there is none opens one, which the hook of every connection counts.
func (a *again) Connect(ctx context.Context) (driver.Conn, error) {
	found, ok := watched.Load(a.path)
	// What sets a wait of its own, or an answer that the program puts other words to, is about
	// a connection that is opened.
	if !ok || found.(*Queries).opens() {
		return a.Connector.Connect(ctx)
	}
	q := found.(*Queries)
	if r := a.take(); r != nil {
		if err := q.comes(r.raw); err != nil {
			_ = r.Close()                                      // it is free again
			return nil, fmt.Errorf("connection hook: %w", err) // as the driver says it
		}
		return r.whole, nil
	}
	conn, err := a.Connector.Connect(ctx)
	if err != nil {
		return nil, err
	}
	if all, ok := conn.(raw); ok && reflect.TypeOf(conn).Elem().PkgPath() == "modernc.org/sqlite" {
		r := &reused{raw: all, pool: a}
		r.whole = r
		return r, nil
	}
	// A connection of our program has the driver's inside, and is what the program looks for.
	if inside := field(conn, "driverConn"); inside.IsValid() {
		if all, ok := inside.Interface().(raw); ok {
			inside.Set(reflect.ValueOf(&reused{raw: all, pool: a, whole: conn}))
		}
	}
	return conn, nil
}

// Close is the end of the database.
func (a *again) Close() (err error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.closed = true
	for _, r := range a.free {
		if e := r.raw.Close(); e != nil {
			err = e
		}
	}
	a.free = nil
	if c, ok := a.Connector.(io.Closer); ok {
		if e := c.Close(); e != nil {
			err = e
		}
	}
	return err
}

// field is a field of what a pointer leads to, also one that its package keeps to itself.
func field(of any, name string) reflect.Value {
	f := reflect.ValueOf(of).Elem().FieldByName(name)
	if !f.IsValid() {
		return f
	}
	return reflect.NewAt(f.Type(), f.Addr().UnsafePointer()).Elem()
}

// reuses has a database keep its connections in this way. open is the one connection of it that
// is in use: with any other, somebody may be asking for one right now, and it is left as it is.
func reuses(t testing.TB, db *sql.DB, path string) {
	t.Helper()
	mu, connector := field(db, "mu"), field(db, "connector")
	if !mu.IsValid() || !connector.IsValid() {
		t.Fatal("database/sql has no mu or no connector any more, by which a sweep keeps its connections")
	}
	// Whoever asks for a connection has had mu right before and takes it right after, and is
	// counted as one in use meanwhile.
	numOpen, idle := field(db, "numOpen"), field(db, "freeConn")
	lock := (*sync.Mutex)(unsafe.Pointer(mu.Addr().Pointer()))
	lock.Lock()
	defer lock.Unlock()
	if _, is := connector.Interface().(*again); is || int(numOpen.Int())-idle.Len() != 1 {
		return
	}
	connector.Set(reflect.ValueOf(&again{Connector: connector.Interface().(driver.Connector), path: path}))
}
