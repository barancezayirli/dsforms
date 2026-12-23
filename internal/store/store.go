package store

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/dbconn"
	"github.com/barancezayirli/formward/internal/sqlfile"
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
	// Accounts is the people, sessions, tokens and connected apps in the same file.
	*access.Accounts

	db   *sql.DB
	pool *dbconn.Connector // of db, nil with no file
}

// New opens a data file, making it when it is not there, and runs migrations.
func New(path string) (*Store, error) { return start(path, prepare) }

// Open opens a data file that is there, which New would also do, and never makes
// one. path is a file's name, whatever characters are in it, or a file: address,
// whose options are kept.
func Open(path string) (*Store, error) { return open(path, prepare) }

// OpenWork opens the database of an organization, making it when it is not there. It
// holds forms, messages and waitlists as an install's does, and nothing about people:
// whatever is asked of its Accounts is an error.
func OpenWork(path string) (*Store, error) { return start(path, prepareWork) }

// preparation brings a database that was just opened to where a Store of it starts.
type preparation func(*sql.DB) (*Store, error)

// start opens the database at path, making its file when it is not there.
func start(path string, prepare preparation) (*Store, error) {
	name, _, memory := sqlfile.Parse(path)
	if memory {
		return inMemory(path, prepare)
	}
	name, err := sqlfile.Clean(name)
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	if err := dbconn.Create(name); err != nil {
		return nil, err
	}
	return open(path, prepare)
}

// open opens the data file at path, which is there.
func open(path string, prepare preparation) (*Store, error) {
	db, pool, err := dbconn.OpenFile(path)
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

// inMemory is a database with no file, which the tests use.
func inMemory(path string, prepare preparation) (*Store, error) {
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

// migrate brings the schema of an install's database up to date.
func migrate(db *sql.DB) error {
	if err := access.Migrate(db); err != nil {
		return err
	}
	return migrateWork(db)
}

// migrateWork brings the tables of forms, messages and waitlists up to date.
func migrateWork(db *sql.DB) error {
	if err := runMigrations(db); err != nil {
		return err
	}
	if err := runAlterMigrations(db); err != nil {
		return err
	}
	return runSearchMigrations(db)
}

// prepareWork migrates a database of an organization that was just opened.
func prepareWork(db *sql.DB) (*Store, error) {
	if err := migrateWork(db); err != nil {
		return nil, err
	}
	return &Store{Accounts: access.In(db), db: db}, nil
}

// prepare migrates a database that was just opened, and gives one without a
// person its first admin.
func prepare(db *sql.DB) (*Store, error) {
	if err := migrate(db); err != nil {
		return nil, err
	}
	if err := access.FirstAdmin(db); err != nil {
		return nil, err
	}

	return &Store{Accounts: access.In(db), db: db}, nil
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
	db, _, err := dbconn.OpenFile(path)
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
