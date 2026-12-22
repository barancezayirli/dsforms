package store

import (
	"database/sql"
	"fmt"
	"log"
	"sync"
	"time"

	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
	_ "modernc.org/sqlite"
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
	// mu guards db, which Reopen replaces while the server is serving. Read
	// through conn(); write only in Reopen.
	mu sync.RWMutex
	db *sql.DB
}

// fileDSN is the connection string for a database file, used by New and
// Reopen alike so the two cannot drift.
//
// busy_timeout and _txlock=immediate are what make concurrent writers queue
// instead of failing. In WAL mode with a pool, two deferred transactions can
// both read, and the second to write then gets SQLITE_BUSY at once — no wait,
// no retry. An OAuth code presented twice at once turned that into a replay
// that revoked nothing, and a form submission arriving mid-exchange into a 500.
// Immediate transactions take the write lock at BEGIN, and the timeout makes
// a waiting writer wait rather than fail.
func fileDSN(path string) string {
	return path + "?_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_txlock=immediate"
}

// New opens a SQLite database and runs migrations.
func New(path string) (*Store, error) {
	dsn := fileDSN(path)
	if path == ":memory:" {
		// Use file URI for in-memory so pragmas apply correctly.
		dsn = "file::memory:?_pragma=foreign_keys(1)"
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}

	if path == ":memory:" {
		// database/sql pools connections, and every new connection to an
		// in-memory database gets its own private, empty one. A second
		// connection would therefore see no tables at all — "no such table:
		// submissions" from a perfectly valid query. Capping the pool at one
		// keeps every caller on the same database.
		//
		// This only affects tests; the file-backed path keeps WAL concurrency.
		db.SetMaxOpenConns(1)
	}

	if err := runMigrations(db); err != nil {
		return nil, err
	}
	if err := runAlterMigrations(db); err != nil {
		return nil, err
	}
	if err := runSearchMigrations(db); err != nil {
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

// Open opens a data file that is there, which New would also do, and never makes
// one. path is a file's name, whatever characters are in it, or a file: address,
// whose options are kept.
func Open(path string) (*Store, error) {
	panic("todo")
}

// Close closes the underlying database connection.
func (s *Store) Close() error {
	return s.conn().Close()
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
	return s.db
}

// Reopen opens a new database at path, confirms it is healthy, then closes the
// old connection. If the old connection was already closed (e.g. by Import),
// that close error is intentionally ignored.
func (s *Store) Reopen(path string) error {
	newDB, err := sql.Open("sqlite", fileDSN(path))
	if err != nil {
		return fmt.Errorf("reopen: open new db: %w", err)
	}
	if err := newDB.Ping(); err != nil {
		newDB.Close()
		return fmt.Errorf("reopen: ping: %w", err)
	}
	if err := runMigrations(newDB); err != nil {
		newDB.Close()
		return fmt.Errorf("reopen: %w", err)
	}
	if err := runAlterMigrations(newDB); err != nil {
		newDB.Close()
		return fmt.Errorf("reopen: %w", err)
	}
	// A restored backup arrives carrying whatever search index that file had —
	// possibly none, if it predates this feature — so the index is resynced on
	// reopen as well as on a normal open.
	if err := runSearchMigrations(newDB); err != nil {
		newDB.Close()
		return fmt.Errorf("reopen: %w", err)
	}
	// Swap under the write lock, so no reader can observe the field mid-change.
	s.mu.Lock()
	defer s.mu.Unlock()
	// Close old connection; ignore error — may already be closed by Import.
	if s.db != nil {
		s.db.Close()
	}
	s.db = newDB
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
