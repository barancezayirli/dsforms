package store

import (
	"database/sql"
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

	db   *sql.DB
	pool *connector // of db, nil with no file

	// The last use of each token that has one waiting to be written.
	touchMu  sync.Mutex
	touching map[string]time.Time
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
	db, pool, err := openFile(path)
	if err != nil {
		return nil, err
	}
	s, err := prepare(db)
	if err != nil {
		return nil, errors.Join(err, db.Close())
	}
	s.pool = pool
	return s, nil
}

// OpenWork opens the database of an organization, making it when it is not there. It
// holds forms, messages and waitlists as an install's does, and nothing about people.
func OpenWork(path string) (*Store, error) { panic("todo") }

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
func (s *Store) Close() error { return s.db.Close() }

// DB returns the underlying *sql.DB for backup operations.
func (s *Store) DB() *sql.DB { return s.db }

// conn is what the queries of this package go through.
func (s *Store) conn() *sql.DB { return s.db }

// BringUpToDate gives the database at path, which is not the one in service, all
// that a start of this version gives one.
func (s *Store) BringUpToDate(path string) error {
	db, _, err := openFile(path)
	if err != nil {
		return err
	}
	return errors.Join(migrate(db), db.Close())
}

// Usable refuses a database, brought up to date, that lacks what an empty one gets from this version: a
// column, or the numbers SQLite gives the rows of a table. It also refuses one with no
// person in it, since nobody could sign in. More than ours is fine.
func (s *Store) Usable(path string) (err error) {
	ours, err := sql.Open("sqlite", "file::memory:")
	if err != nil {
		return fmt.Errorf("%w: %w", sqlfile.ErrOwnDatabase, err)
	}
	defer func() {
		if closeErr := ours.Close(); closeErr != nil {
			err = errors.Join(err, fmt.Errorf("%w: %w", sqlfile.ErrOwnDatabase, closeErr))
		}
	}()
	ours.SetMaxOpenConns(1) // each has a memory of its own
	if err := migrate(ours); err != nil {
		return fmt.Errorf("making an empty database to compare with: %w: %w", sqlfile.ErrOwnDatabase, err)
	}
	if _, err := ours.Exec("ATTACH ? AS theirs", sqlfile.Address(path, "mode=rw")); err != nil {
		return fmt.Errorf("comparing its tables with ours: %w", err)
	}
	var lacks sql.NullString
	if err := ours.QueryRow(`
		WITH ours AS (SELECT name, wr FROM pragma_table_list
			WHERE schema = 'main' AND type = 'table' AND name NOT LIKE 'sqlite_%')
		SELECT group_concat(what, ', ') FROM (
			SELECT ours.name || '.' || c.name AS what FROM ours, pragma_table_info(ours.name, 'main') c
				WHERE lower(c.name) NOT IN (SELECT lower(name) FROM pragma_table_info(ours.name, 'theirs'))
			UNION ALL
			SELECT 'numbers for the rows of ' || ours.name FROM ours JOIN pragma_table_list t
				ON t.schema = 'theirs' AND lower(t.name) = lower(ours.name) AND t.wr > ours.wr
			UNION ALL
			SELECT 'anybody in users' WHERE NOT EXISTS (SELECT 1 FROM theirs.users))`).Scan(&lacks); err != nil {
		return fmt.Errorf("comparing its tables with ours: %w", err)
	}
	if lacks.Valid {
		return fmt.Errorf("it does not have %s", lacks.String)
	}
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
