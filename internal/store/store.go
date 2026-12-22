package store

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/barancezayirli/formward/internal/sqlfile"
	"github.com/barancezayirli/formward/internal/underway"
	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
)

// ErrNotFound is what every lookup here returns when the row does not exist.
//
// It names a contract that used to be unwritten. Handlers tested against
// ErrNotFound directly, which was a private arrangement between two concrete
// types in one binary — and then the handler interfaces made the store
// pluggable, so "returns a database/sql sentinel" became a load-bearing term of
// eleven published interfaces that stated it nowhere. An implementation that did
// not happen to use database/sql would turn every 404 into a 500.
//
// It is ErrNotFound rather than a wrapper, so nothing changes today: existing
// errors.Is checks keep matching, and callers that already had the sentinel
// still work. What it buys is a name the store owns, in the package whose
// contract it is. If the store ever stops returning the raw sentinel, this is
// the one place that changes.
var ErrNotFound = sql.ErrNoRows

// Store wraps the SQLite database connection.
type Store struct {
	// Work counts what the store does in the background. Set it before use; nil
	// counts nothing.
	Work *underway.Work

	// mu guards db, which Reopen replaces while the server is serving. Read
	// through conn(); write only in Reopen.
	mu   sync.RWMutex
	db   *sql.DB
	pool *connector // of db, nil with no file
	// options are those of the address the store was opened with, which a
	// reopening after a restore keeps.
	options string

	// The last use of each token that has one waiting to be written.
	touchMu  sync.Mutex
	touching map[string]time.Time

	closing bool // Close has been called; guarded by mu
}

// New opens a data file, making it when it is not there, and runs migrations.
func New(path string) (*Store, error) {
	name, _, memory := sqlfile.Parse(path)
	if memory {
		return inMemory(path)
	}
	name, err := sqlfile.Clean(name)
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	// Made here and nowhere else, and only if nothing has the name: the pool
	// itself never makes a file.
	f, err := os.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	switch {
	case err == nil:
		if err := f.Close(); err != nil {
			return nil, fmt.Errorf("create database: %w", err)
		}
	case !errors.Is(err, fs.ErrExist):
		return nil, fmt.Errorf("create database: %w", err)
	}
	return Open(path)
}

// Open opens a data file that is there, which New would also do, and never makes
// one. path is a file's name, whatever characters are in it, or a file: address,
// whose options are kept.
func Open(path string) (*Store, error) {
	db, pool, options, err := openFile(path, "")
	if err != nil {
		return nil, err
	}
	s, err := prepare(db)
	if err != nil {
		return nil, errors.Join(err, db.Close())
	}
	s.pool, s.options = pool, options
	return s, nil
}

// inMemory is a database with no file, which the tests use.
func inMemory(path string) (*Store, error) {
	dsn := path + "&_pragma=foreign_keys(1)"
	switch {
	case path == ":memory:":
		// Use file URI for in-memory so pragmas apply correctly.
		dsn = "file::memory:?_pragma=foreign_keys(1)"
	case !strings.Contains(path, "?"):
		dsn = path + "?_pragma=foreign_keys(1)"
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	// database/sql pools connections, and every new connection to an
	// in-memory database gets its own private, empty one. A second
	// connection would therefore see no tables at all — "no such table:
	// submissions" from a perfectly valid query. Capping the pool at one
	// keeps every caller on the same database.
	db.SetMaxOpenConns(1)
	s, err := prepare(db)
	if err != nil {
		return nil, errors.Join(err, db.Close())
	}
	return s, nil
}

// migrate brings the schema of an open database up to date.
func migrate(db *sql.DB) error {
	if err := runMigrations(db); err != nil {
		return err
	}
	if err := runAlterMigrations(db); err != nil {
		return err
	}
	return runSearchMigrations(db)
}

// prepare migrates a database that was just opened, and gives one without a
// person its first admin.
func prepare(db *sql.DB) (*Store, error) {
	if err := migrate(db); err != nil {
		return nil, err
	}
	var count int
	if err := db.QueryRow("SELECT COUNT(*) FROM users").Scan(&count); err != nil {
		return nil, fmt.Errorf("count users: %w", err)
	}

	if count == 0 {
		hash, err := bcrypt.GenerateFromPassword([]byte("admin"), passwordCost())
		if err != nil {
			return nil, fmt.Errorf("hash default password: %w", err)
		}
		id := uuid.New().String()
		_, err = db.Exec(
			"INSERT INTO users (id, username, password, is_default_password) VALUES (?, ?, ?, 1)",
			id, "admin", string(hash),
		)
		if err != nil {
			return nil, fmt.Errorf("seed default user: %w", err)
		}
	}

	var hasDefault int
	if err := db.QueryRow("SELECT COUNT(*) FROM users WHERE is_default_password = 1").Scan(&hasDefault); err == nil && hasDefault > 0 {
		log.Println("⚠  WARNING: Default admin credentials are active (admin/admin). Change your password immediately at /admin/users.")
	}

	return &Store{db: db}, nil
}

// Close closes the underlying database connection.
func (s *Store) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closing = true
	return s.db.Close()
}

// DB returns the underlying *sql.DB for backup operations.
func (s *Store) DB() *sql.DB {
	return s.conn()
}

// conn reads the current handle under the lock.
//
// Every access to s.db goes through here, because Reopen replaces it while the
// server is live. Reading the field directly is a data race in the plain Go
// sense — verified with -race between Reopen's write and a concurrent read — and
// the /healthz probe turned it from a coincidence into something exercised every
// few seconds rather than only when a request happened to overlap a restore.
//
// The lock covers the pointer read, not the query that follows. A request that
// takes the handle immediately before a restore swaps it will use the old one
// and get "sql: database is closed" — an honest error, and unavoidable when the
// database is being replaced underneath live traffic. What it will not do is
// read a half-written pointer.
func (s *Store) conn() *sql.DB {
	s.mu.RLock()
	defer s.mu.RUnlock()
	// A pool that another than Close has closed is a restore's doing, and what
	// database/sql would say of it is not for a person.
	if s.pool != nil && s.pool.closed.Load() && !s.closing {
		return away
	}
	return s.db
}

// away is what there is while a restore has the data closed: nothing is done with
// it, and it says why.
var away = sql.OpenDB(awayConnector{})

type awayConnector struct{}

func (awayConnector) Connect(context.Context) (driver.Conn, error) {
	return nil, errors.New("The data is closed for a restore. Wait and try again.")
}

func (awayConnector) Driver() driver.Driver { return registered }

// BringUpToDate gives the database at path, which is not the one in service, all
// that this version needs, so that a restore has nothing to write into it once it
// has the data's name. It is opened as the data is, so that an option that writes
// has written before then too.
func (s *Store) BringUpToDate(path string) error {
	db, _, _, err := openFile(path, s.options)
	if err != nil {
		return err
	}
	return errors.Join(migrate(db), db.Close())
}

// Reopen opens a new database at path, confirms it is healthy, then closes the
// old connection. If the old connection was already closed (e.g. by Import),
// that close error is intentionally ignored.
func (s *Store) Reopen(path string) error {
	// Never makes the file: an empty one here would be reported as a restore or
	// a rollback that worked.
	name, query, _ := sqlfile.Parse(path)
	options := s.options
	if query != "" {
		options = query
	}
	// With our own options alone: the restore still has the turn to write, and an
	// option of the address that writes would wait for it.
	newDB, pool, _, err := openFile(name, "")
	if err != nil {
		return fmt.Errorf("reopen: %w", err)
	}
	// A restored backup arrives carrying whatever search index that file had —
	// possibly none, if it predates this feature — so the index is resynced on
	// reopen as well as on a normal open.
	if err := migrate(newDB); err != nil {
		newDB.Close()
		return fmt.Errorf("reopen: %w", err)
	}
	// Every connection from here on has the address's options, the idle ones too.
	pool.address = openedWith(pool.name, options)
	newDB.SetMaxIdleConns(0)
	newDB.SetMaxIdleConns(2)
	// Swap under the write lock, so no reader can observe the field mid-change.
	s.mu.Lock()
	defer s.mu.Unlock()
	// Close old connection; ignore error — may already be closed by Import.
	if s.db != nil {
		s.db.Close()
	}
	s.db, s.pool = newDB, pool
	return nil
}

// sqliteTime is the text layout SQLite's own datetime('now') produces. Times
// written from Go must use it: created_at columns are TEXT, so ORDER BY compares
// them as strings and a different layout (RFC3339's "T" separator, say) would
// sort inconsistently against rows written by the column default.
const sqliteTime = "2006-01-02 15:04:05"

// sqliteTimestamp renders t in the layout SQLite's own datetime('now') produces.
//
// Every timestamp written from Go goes through this. Handing the driver a
// time.Time instead stringifies it with an offset ("2026-09-09T17:22:49.9-07:00"
// or "… +0000 UTC" depending on the value), which date() and datetime() cannot
// parse — and since these columns are TEXT, a range comparison against a
// differently-formatted value is a string comparison that is silently
// meaningless. That has been the cause of three separate bugs here.
//
// The .UTC() is unconditional rather than left to the caller. Several call sites
// were correct only because the value could be traced back to a time.Now().UTC()
// a few lines up, which is not a property anyone should have to re-derive.
func sqliteTimestamp(t time.Time) string {
	return t.UTC().Format(sqliteTime)
}
