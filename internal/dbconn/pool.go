package dbconn

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"sync"
	"time"
)

// DB is the pool of one data file, for whoever writes to it: a write waits for its turn
// before it takes a connection. So one connection at most is a writer's, however many
// wait, and the others are there for whoever reads. The connection is handed the place in
// the queue by the context, and does not stand in it again.
type DB struct {
	*sql.DB
	pool *Connector // nil: it has no queue
}

// Queued is a pool that OpenFile made, with its one queue. Any other pool has none, and is
// used as it is: a database with no file has one connection alone.
func Queued(db *sql.DB) *DB {
	of, _ := db.Driver().(driverOf)
	return &DB{db, of.pool}
}

// driverOf is the driver of one pool, which is how the pool's queue is found again.
type driverOf struct {
	driver.Driver
	pool *Connector
}

// place is a turn that a write has, or had, in the queue of one pool.
type place struct {
	from    time.Time // when it began to wait, for what is left of the limit
	claimed bool      // a connection has taken it over
	done    func()    // gives the turn on; again is the same as once
}

type placeOf struct{ pool *Connector }

// claim is the place that the context holds for a pool, the first time it is asked for. A
// second connection, which database/sql may try after a bad one, stands in the queue anew.
func claim(ctx context.Context, pool *Connector) (*place, bool) {
	p, ok := ctx.Value(placeOf{pool}).(*place)
	if !ok || p.claimed {
		return nil, false
	}
	p.claimed = true
	return p, true
}

// take waits for the turn and gives a context that carries it. done gives the turn on,
// which whoever ends the write on the connection does too.
func (d *DB) take(ctx context.Context) (held context.Context, done func(), err error) {
	if d.pool == nil {
		return ctx, func() {}, nil
	}
	p := &place{from: time.Now(), done: sync.OnceFunc(d.pool.queue().leave)}
	if err := d.pool.queue().join(ctx, time.Duration(d.pool.limit.Load())); err != nil {
		return nil, nil, err
	}
	return context.WithValue(ctx, placeOf{d.pool}, p), p.done, nil
}

// Turn is the turn to write, taken for more than one write. They are made one after another,
// and no write of anybody else in this program comes between them.
type Turn struct{ d *DB }

// InOneTurn waits once for the turn and has do make its writes in it.
func (d *DB) InOneTurn(do func(Turn) error) error {
	_, done, err := d.take(context.Background())
	if err != nil {
		return err
	}
	defer done()
	return do(Turn{d})
}

// lent is a place for one write within a turn that is held: the write does not give it on.
func (t Turn) lent() context.Context {
	if t.d.pool == nil {
		return context.Background()
	}
	return context.WithValue(context.Background(), placeOf{t.d.pool}, &place{from: time.Now(), done: func() {}})
}

func (d *DB) Exec(query string, args ...any) (sql.Result, error) {
	return d.ExecContext(context.Background(), query, args...)
}

func (d *DB) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	if !writes(query) {
		return d.DB.ExecContext(ctx, query, args...)
	}
	held, done, err := d.take(ctx)
	if err != nil {
		return nil, err
	}
	defer done()
	return d.DB.ExecContext(held, query, args...)
}

func (d *DB) Begin() (*sql.Tx, error) { return d.BeginTx(context.Background(), nil) }

// BeginTx has the turn until the transaction ends.
func (d *DB) BeginTx(ctx context.Context, opts *sql.TxOptions) (*sql.Tx, error) {
	held, done, err := d.take(ctx)
	if err != nil {
		return nil, err
	}
	tx, err := d.DB.BeginTx(held, opts)
	if err != nil {
		done()
		return nil, err
	}
	return tx, nil
}

// CopyOver puts the database at path in the place of everything in this one, in one write.
// See Guarded.CopyOver.
func (d *DB) CopyOver(path string) error {
	held, done, err := d.take(context.Background())
	if err != nil {
		return err
	}
	defer done()
	return d.copyOver(held, path)
}

// CopyOver is DB.CopyOver in a turn that is held.
func (t Turn) CopyOver(path string) error { return t.d.copyOver(t.lent(), path) }

func (d *DB) copyOver(held context.Context, path string) error {
	conn, err := d.DB.Conn(held)
	if err != nil {
		return err
	}
	defer conn.Close()
	return conn.Raw(func(c any) error {
		g, ok := c.(*Guarded)
		if !ok {
			return errors.New("it has no file")
		}
		return g.copyOver(held, path)
	})
}
