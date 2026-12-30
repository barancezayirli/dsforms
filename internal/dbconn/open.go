package dbconn

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/barancezayirli/formward/internal/sqlfile"
	_ "modernc.org/sqlite"
)

// ourOptions are what every connection to a data file is opened with.
//
// busy_timeout and _txlock=immediate are what make concurrent writers queue
// instead of failing. In WAL mode with a pool, two deferred transactions can
// both read, and the second to write then gets SQLITE_BUSY at once — no wait,
// no retry. An OAuth code presented twice at once turned that into a replay
// that revoked nothing, and a form submission arriving mid-exchange into a 500.
// Immediate transactions take the write lock at BEGIN, and the timeout makes
// a waiting writer wait rather than fail.
//
// The wait is turnWait, long enough that a rush of visitors, who are written one
// after another, is all stored.
//
// mode=rw is what keeps SQLite from making a file that is not there.
const turnWait = 30 * time.Second

var ourOptions = "mode=rw&_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)&_pragma=busy_timeout(" +
	strconv.FormatInt(turnWait.Milliseconds(), 10) + ")&_txlock=immediate"

// idleConnections is how many connections a pool keeps for the next to ask. SQLite
// looks at the log as it opens one, and on a slow disk that waits for seconds behind a
// restore; who has a connection reads on. Measured, each takes 0.2 MB, and up to 5 MB
// once it has read much of a large database.
const idleConnections = 16

// Connector opens every connection of one pool.
type Connector struct {
	address string
	turns   turns
	// of is the queue of another pool of the same file, which this one stands in, nil for its own.
	of    *turns
	limit atomic.Int64 // how long a write of this pool waits, as its connections say
	// names puts a statement by other names before SQLite reads it (see OpenFileRenamed), nil for none.
	names atomic.Pointer[strings.Replacer]
}

func (c *Connector) Driver() driver.Driver { return driverOf{registered, c} }

// registered is the "sqlite" driver itself, not another of its kind: what is
// hooked onto it then holds for these connections too.
var registered = func() driver.Driver {
	db, err := sql.Open("sqlite", "")
	if err != nil {
		panic(err) // the import below registers it
	}
	defer db.Close()
	return db.Driver()
}()

// Connect opens one connection.
func (c *Connector) Connect(ctx context.Context) (driver.Conn, error) {
	conn, err := registered.Open(c.address)
	if err != nil {
		return nil, why(err)
	}
	g, err := c.guard(ctx, conn)
	if err != nil {
		return nil, errors.Join(err, conn.Close())
	}
	return g, nil
}

// oneNumber is the answer of a statement that gives one number, or none.
func oneNumber(ctx context.Context, conn driver.QueryerContext, query string) (n int64, err error) {
	rows, err := conn.QueryContext(ctx, query, nil)
	if err != nil {
		return 0, err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	row := make([]driver.Value, 1)
	if err := rows.Next(row); err != nil && !errors.Is(err, io.EOF) {
		return 0, err
	}
	n, _ = row[0].(int64)
	return n, nil
}

// openedWith is what a connection to the data file at name is opened with.
func openedWith(name, options string) string {
	all := ourOptions
	for _, option := range strings.Split(options, "&") {
		if option != "" && !strings.HasPrefix(option, "mode=") {
			all += "&" + option
		}
	}
	return sqlfile.Address(name, all)
}

// there is path's file under its clean name, when it is there.
func there(path string) (name, options string, err error) {
	name, options, _ = sqlfile.Parse(path)
	name, err = sqlfile.Clean(name)
	if err != nil {
		return "", "", fmt.Errorf("open database: %w", err)
	}
	// SQLite would refuse it too, and not say which file.
	if _, err := os.Stat(name); err != nil {
		return "", "", fmt.Errorf("open database: %w", err)
	}
	return name, options, nil
}

// OpenToLook opens a data file that is there, to ask what it is before it is opened
// for use: nothing about it is set, so it is left in the journal mode it has.
func OpenToLook(path string) (*sql.DB, error) {
	name, _, err := there(path)
	if err != nil {
		return nil, err
	}
	// Not mode=ro, which could not roll back what a killed write left behind.
	db, err := sql.Open("sqlite", sqlfile.Address(name,
		"mode=rw&_pragma=busy_timeout("+strconv.FormatInt(turnWait.Milliseconds(), 10)+")"))
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	if err := ping(db, turnWait); err != nil {
		return nil, errors.Join(fmt.Errorf("open database: %w", why(err)), db.Close())
	}
	return db, nil
}

// OpenFile makes the pool for a data file that is there. path is a file's name,
// or a file: address whose options are kept.
func OpenFile(path string) (*sql.DB, *Connector, error) {
	name, options, err := there(path)
	if err != nil {
		return nil, nil, err
	}
	pool := &Connector{address: openedWith(name, options)}
	db := sql.OpenDB(pool)
	db.SetMaxIdleConns(idleConnections)
	if err := ping(db, turnWait); err != nil {
		return nil, nil, errors.Join(fmt.Errorf("open database: %w", err), db.Close())
	}
	return db, pool, nil
}

// ping opens the first connection of a pool. A file that is not in WAL mode yet is
// made one by it, and of two that do that at once SQLite refuses one straight away,
// whatever its busy_timeout. That one asks again, for as long as wait says; after
// that the refusal is the answer.
func ping(db *sql.DB, wait time.Duration) error {
	over := time.Now().Add(wait)
	for pause := time.Millisecond; ; pause = min(2*pause, 100*time.Millisecond) {
		err := db.Ping()
		if err == nil || !Busy(err) || time.Now().After(over) {
			return err
		}
		time.Sleep(pause)
	}
}

// Create makes the file at name, which is a plain path, when nothing has that name.
func Create(name string) error { return unlessThere(create(name, 0o644)) }

// CreatePrivate is Create for a file that the account which runs the program reads, and
// no other, from the moment it is there. SQLite gives what it keeps beside a file, its
// log and the rest, the rights of the file.
func CreatePrivate(name string) error { return unlessThere(create(name, 0o600)) }

// CreatePrivateNew is CreatePrivate that fails, with fs.ErrExist, where something has the name.
// For whoever takes the file away again when what follows fails.
func CreatePrivateNew(name string) error { return create(name, 0o600) }

// unlessThere is create's answer for whom a file that is there is as good.
func unlessThere(err error) error {
	if errors.Is(err, fs.ErrExist) {
		return nil
	}
	return err
}

// create makes the file, and fails where something has the name.
func create(name string, mode fs.FileMode) error {
	// Made here and nowhere else, and only if nothing has the name: the pool
	// itself never makes a file.
	f, err := os.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
	if err == nil {
		err = f.Close()
	}
	if err != nil {
		return fmt.Errorf("create database: %w", err)
	}
	return nil
}
