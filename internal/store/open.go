package store

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"strings"
	"sync"
	"sync/atomic"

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
// after another, is all stored. Only a restore waits less, on a connection of
// its own, so that visitors do not wait behind it.
//
// mode=rw is what keeps SQLite from making a file that is not there.
const (
	turnWait   = "30000" // milliseconds
	ourOptions = "mode=rw&_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)&_pragma=busy_timeout(" + turnWait + ")&_txlock=immediate"
)

// connector opens every connection of one pool, all on the one file that was at
// name when the pool was made.
//
// A look before the pool is made is not enough, for two reasons. The pool opens
// further connections whenever it likes. And SQLite opens the file first and its
// log, by name, only when it first reads: a restore between the two gives a
// connection the old file with the restored one's log, and its first write then
// destroys what was restored.
type connector struct {
	name, address string
	file          os.FileInfo
	turns         turns

	drops     atomic.Uint64 // how often what was waiting to be written was dropped
	droppedAt atomic.Int64  // when that last was, in nanoseconds since 1970
	closed    chan struct{} // closed with the pool
	closing   sync.Once
}

func (c *connector) Driver() driver.Driver { return registered }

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

// movedError is the refusal for a data file that is not the one that was found.
// It is a sentence for a person, so nothing is put in front of it.
type movedError struct{ name string }

func (e movedError) Error() string {
	return e.name + " is not there, or another file is in its place.\n" +
		"If a restore is running, wait and try again."
}

// same fails unless the file at the name is still the one the pool was made for.
func (c *connector) same() error {
	now, err := os.Stat(c.name)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err != nil || !os.SameFile(c.file, now) {
		return movedError{c.name}
	}
	return nil
}

// Connect opens one connection, makes it read so that its log is open, and only
// then makes sure the file is still the same one. A connection that fails that
// is closed before anything is asked of it; SQLite does not checkpoint or remove
// a log on closing a file that has been moved.
func (c *connector) Connect(ctx context.Context) (driver.Conn, error) {
	if err := c.same(); err != nil {
		return nil, err
	}
	conn, err := c.Driver().Open(c.address)
	if err == nil {
		err = firstRead(ctx, conn)
	}
	if moved := c.same(); moved != nil {
		err = moved
	}
	if err != nil {
		if conn != nil {
			err = errors.Join(err, conn.Close())
		}
		return nil, err
	}
	return c.guard(ctx, conn)
}

func firstRead(ctx context.Context, conn driver.Conn) error {
	q, ok := conn.(driver.QueryerContext)
	if !ok {
		return errors.New("the SQLite driver cannot be asked for a first read")
	}
	_, err := oneNumber(ctx, q, "PRAGMA schema_version")
	return err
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

// openFile makes the pool for a data file that is there. path is a file's name,
// or a file: address whose options are kept; options are further ones.
func openFile(path, options string) (*sql.DB, *connector, string, error) {
	name, query, _ := sqlfile.Parse(path)
	if query != "" {
		options = query
	}
	name, err := sqlfile.Clean(name)
	if err != nil {
		return nil, nil, "", fmt.Errorf("open database: %w", err)
	}
	file, err := os.Stat(name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil, "", movedError{name}
	}
	if err != nil {
		return nil, nil, "", fmt.Errorf("open database: %w", err)
	}
	all := ourOptions
	for _, option := range strings.Split(options, "&") {
		if option != "" && !strings.HasPrefix(option, "mode=") {
			all += "&" + option
		}
	}
	pool := &connector{name: name, address: sqlfile.Address(name, all), file: file, closed: make(chan struct{})}
	db := sql.OpenDB(pool)
	if err := db.Ping(); err != nil {
		if !errors.As(err, new(movedError)) {
			err = fmt.Errorf("open database: %w", err)
		}
		return nil, nil, "", errors.Join(err, db.Close())
	}
	return db, pool, options, nil
}
