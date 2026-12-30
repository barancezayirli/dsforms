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

	db *sql.DB
}

// New opens a data file, making it when it is not there, and runs migrations.
func New(path string) (*Store, error) { return start(path, install) }

// Open opens a data file that is there, which New would also do, and never makes
// one. path is a file's name, whatever characters are in it, or a file: address,
// whose options are kept.
func Open(path string) (*Store, error) { return open(path, install) }

// OpenWork opens the database of an organization, making it when it is not there. It
// holds forms, messages and waitlists as an install's does, and nothing about people:
// what its Accounts are asked of their tables fails, as it has none.
func OpenWork(path string) (*Store, error) { return start(path, work) }

// OpenWorkThere is OpenWork for a database that was made before. It makes no file, and
// puts no table into an empty one.
//
// Hundreds of these are open at once, and SQLite gives no page back that a connection has
// read, so each connection keeps few. What is read again comes from the system's memory. It
// is about 110 MB less with a thousand open.
func OpenWorkThere(path string) (*Store, error) {
	// In the address, so that every connection of the pool has it.
	return open(sqlfile.With(path, "_pragma=cache_size(10)"), madeWork)
}

// start opens the database at path, making its file when it is not there.
func start(path string, as kind) (*Store, error) {
	name, _, memory := sqlfile.Parse(path)
	if memory {
		return inMemory(path, as)
	}
	name, err := sqlfile.Clean(name)
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	if err := as.create(name); err != nil {
		return nil, err
	}
	return open(path, as)
}

// open opens the data file at path, which is there, when it is of the kind asked for.
// Another's is left as it was.
func open(path string, as kind) (*Store, error) {
	if err := look(path, as); err != nil {
		return nil, err
	}
	db, _, err := dbconn.OpenFile(path)
	if err != nil {
		return nil, err
	}
	s, err := as.prepare(db)
	if err != nil {
		return nil, errors.Join(err, db.Close())
	}
	return s, nil
}

// inMemory is a database with no file, which the tests use.
func inMemory(path string, as kind) (*Store, error) {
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
	s, err := as.prepare(db)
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
	if err := migrateTables(db); err != nil {
		return err
	}
	// The first start after the update sends no old notices.
	return stepsFromSettings(db, oldNotice)
}

// migrateWork brings the tables of forms, messages and waitlists up to date. What an
// organization still owed waits, as it was promised.
func migrateWork(db *sql.DB) error {
	if err := migrateTables(db); err != nil {
		return err
	}
	return stepsFromSettings(db, 0)
}

func migrateTables(db *sql.DB) error {
	if err := runMigrations(db); err != nil {
		return err
	}
	if err := runAlterMigrations(db); err != nil {
		return err
	}
	if err := offForBefore(db); err != nil {
		return err
	}
	if err := noteHadMessages(db); err != nil {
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
func (s *Store) conn() *dbconn.DB { return dbconn.Queued(s.db) }

// BringUpToDate gives the database at path, which is not the one in service, all
// that a start of this version gives one.
func (s *Store) BringUpToDate(path string) error {
	db, _, err := dbconn.OpenFile(path)
	if err != nil {
		return err
	}
	return errors.Join(migrate(db), db.Close())
}

// againstEmpty has compare look at the database at path, attached as "theirs" to an empty
// one of this version, which migrate makes.
func againstEmpty(path string, migrate func(*sql.DB) error, compare func(ours *sql.DB) error) (err error) {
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
	return compare(ours)
}

// Usable refuses a database, brought up to date, that lacks what an empty one gets from this version: a
// column, or the numbers SQLite gives the rows of a table. It also refuses one with no
// person in it, since nobody could sign in. More than ours is fine.
func (s *Store) Usable(path string) error {
	return againstEmpty(path, migrate, func(ours *sql.DB) error {
		// A restore copies the number too, and Open would refuse the file it is then in.
		var id int32
		if err := ours.QueryRow("PRAGMA theirs.application_id").Scan(&id); err != nil {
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
		if err := asInstall(id, false); err != nil {
			return fmt.Errorf("its application_id is %d: %w", id, err)
		}
		return soundWork(ours)
	})
}
