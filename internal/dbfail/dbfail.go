// Package dbfail refuses the queries of one database when a test says so, so
// that a test can ask what a person or an agent is told when the data can't be
// read, without knowing which queries that takes.
//
// It exists only for tests, like internal/postbox: nothing but _test.go files
// imports it, so it is never linked into the binary.
package dbfail

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"testing"

	"github.com/barancezayirli/formward/internal/sqlfile"
	"modernc.org/sqlite"
)

// Word is in what a refused query answers, and nobody should ever be shown it.
const Word = "zz-disk"

var errRefused = errors.New(Word + ": the database can't be read")

// Queries counts what is asked of one database, and refuses the ones it is told
// to. A transaction counts as one: it is refused as a whole.
type Queries struct {
	mu   sync.Mutex
	n    int
	fail func(n int) bool
	away bool // the test's own queries are neither counted nor refused
}

var watched sync.Map // the path of a data file → its *Queries

func init() {
	sqlite.RegisterConnectionHook(func(_ sqlite.ExecQuerierContext, dsn string) error {
		path, _, _ := sqlfile.Parse(dsn) // the store opens a file: address
		found, ok := watched.Load(asSQLiteNamesIt(path))
		if !ok {
			return nil
		}
		q := found.(*Queries)
		q.mu.Lock()
		defer q.mu.Unlock()
		if q.away {
			return nil
		}
		q.n++
		if q.fail != nil && q.fail(q.n) {
			return errRefused
		}
		return nil
	})
}

func asSQLiteNamesIt(path string) string {
	if whole, err := filepath.EvalSymlinks(path); err == nil {
		return whole
	}
	return path
}

// NewFile is the address of a data file of the test's own, to open with
// store.New. Its connections share what they have read: a new one does not read
// the whole schema again, which is half the time of a test like these.
func NewFile(t testing.TB) string {
	t.Helper()
	return sqlfile.Address(filepath.Join(t.TempDir(), "own.db"), "cache=shared")
}

// Watch starts to watch a database in a file, after the test has filled it. From
// then on each query opens a connection of its own, which is what can be refused.
func Watch(t testing.TB, db *sql.DB) *Queries {
	t.Helper()
	var seq int
	var name, path string
	if err := db.QueryRow("PRAGMA database_list").Scan(&seq, &name, &path); err != nil || path == "" {
		t.Fatalf("the path of the data file: %q, %v", path, err)
	}
	// One stays open, or closing the last would write the log back each time.
	open, err := db.Conn(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxIdleConns(0)
	q := &Queries{}
	path = asSQLiteNamesIt(path)
	watched.Store(path, q)
	t.Cleanup(func() {
		watched.Delete(path)
		_ = open.Close()
	})
	return q
}

// During does one thing while the queries that fail says are refused, counted
// from 1, and returns how many were asked. A nil fail refuses none.
func (q *Queries) During(fail func(n int) bool, do func()) int {
	set := func(fail func(n int) bool) int {
		q.mu.Lock()
		defer q.mu.Unlock()
		had := q.n
		q.n, q.fail = 0, fail
		return had
	}
	set(fail)
	do()
	return set(nil)
}

// Unwatched does something of the test's own, such as putting back what was
// changed, whose queries are neither counted nor refused.
func (q *Queries) Unwatched(do func()) {
	set := func(away bool) {
		q.mu.Lock()
		defer q.mu.Unlock()
		q.away = away
	}
	set(true)
	defer set(false)
	do()
}

// most is more than anything in the program asks for.
const most = 60

// Each does one thing again and again, each time with another of its queries
// refused: with all after it, and then alone. It ends when none is left to
// refuse. After every time check is told which one it was. It returns how many
// queries the thing takes when none is refused.
func (q *Queries) Each(t testing.TB, do func(), check func(refused string)) int {
	t.Helper()
	for n := 1; n <= most; n++ {
		for _, on := range []bool{true, false} {
			asked := q.During(func(at int) bool { return at == n || on && at > n }, do)
			if asked < n {
				if n == 1 {
					t.Fatal("it asks nothing of the database: this test does not reach it")
				}
				return asked
			}
			which := fmt.Sprintf("with query %d refused", n)
			if on {
				which += " and all after it"
			}
			check(which)
		}
	}
	t.Fatalf("it asks more than %d queries", most)
	return 0
}

// Kept is a database as it was at one moment, to compare with and to go back to.
type Kept struct {
	t      testing.TB
	db     *sql.DB
	tables []string
	// aside is a connection that writes nothing, for SQLite to tell it whether
	// another has, and as the answer when the rows were last as they were kept.
	aside *sql.Conn
	as    int64
}

const copied = "zz_kept_"

// Keep remembers every row there is now. Tables that SQLite keeps for a search
// are left out: they follow from the others.
func Keep(t testing.TB, db *sql.DB) *Kept {
	t.Helper()
	k := &Kept{t: t, db: db}
	rows, err := db.Query(`SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite!_%' ESCAPE '!'
		AND NOT EXISTS (SELECT 1 FROM sqlite_master v WHERE v.sql LIKE 'CREATE VIRTUAL%'
			AND (sqlite_master.name = v.name OR sqlite_master.name LIKE v.name || '!_%' ESCAPE '!'))
		ORDER BY name`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		k.tables = append(k.tables, name)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	k.do(func(exec func(string)) {
		for _, name := range k.tables {
			exec(fmt.Sprintf("CREATE TABLE %s%s AS SELECT * FROM %s", copied, name, name))
		}
	})
	var seq int
	var name, path string
	if err := db.QueryRow("PRAGMA database_list").Scan(&seq, &name, &path); err != nil || path == "" {
		t.Fatalf("the path of the data file: %q, %v", path, err)
	}
	// It has a cache of its own: what one cache shares it does not count.
	own, err := sql.Open("sqlite", sqlfile.Address(path, "mode=ro"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { own.Close() })
	if k.aside, err = own.Conn(context.Background()); err != nil {
		t.Fatal(err)
	}
	k.as = k.version()
	return k
}

// version is another number after anybody has written to the database.
func (k *Kept) version() (n int64) {
	k.t.Helper()
	if err := k.aside.QueryRowContext(context.Background(), "PRAGMA data_version").Scan(&n); err != nil {
		k.t.Fatal(err)
	}
	return n
}

// Back puts every row back to where it was. When nobody has written since, they
// are there, and it does nothing: a sweep asks far more often than it changes.
func (k *Kept) Back() {
	k.t.Helper()
	if k.version() == k.as {
		return
	}
	defer func() { k.as = k.version() }()
	k.do(func(exec func(string)) {
		exec("PRAGMA defer_foreign_keys = ON")
		for _, name := range k.tables {
			exec("DELETE FROM " + name)
		}
		for _, name := range k.tables {
			exec(fmt.Sprintf("INSERT INTO %s SELECT * FROM %s%s", name, copied, name))
		}
	})
}

func (k *Kept) do(steps func(exec func(string))) {
	k.t.Helper()
	tx, err := k.db.Begin()
	if err != nil {
		k.t.Fatal(err)
	}
	defer tx.Rollback()
	steps(func(query string) {
		if _, err := tx.Exec(query); err != nil {
			k.t.Fatalf("%s: %v", query, err)
		}
	})
	if err := tx.Commit(); err != nil {
		k.t.Fatal(err)
	}
}

// Changed is what the rows are now where they are not as they were: a line for
// each that is new or gone, "" when all is as it was.
func (k *Kept) Changed() string {
	k.t.Helper()
	if k.version() == k.as {
		return ""
	}
	var out string
	for _, name := range k.tables {
		for sign, query := range map[string]string{
			"+ ": fmt.Sprintf("SELECT * FROM %s EXCEPT SELECT * FROM %s%s", name, copied, name),
			"- ": fmt.Sprintf("SELECT * FROM %s%s EXCEPT SELECT * FROM %s", copied, name, name),
		} {
			for _, row := range k.rows(query) {
				out += sign + name + " " + row + "\n"
			}
		}
	}
	return out
}

func (k *Kept) rows(query string) (out []string) {
	k.t.Helper()
	rows, err := k.db.Query(query)
	if err != nil {
		k.t.Fatalf("%s: %v", query, err)
	}
	defer rows.Close()
	names, err := rows.Columns()
	if err != nil {
		k.t.Fatal(err)
	}
	for rows.Next() {
		row, into := make([]any, len(names)), make([]any, len(names))
		for i := range row {
			into[i] = &row[i]
		}
		if err := rows.Scan(into...); err != nil {
			k.t.Fatal(err)
		}
		out = append(out, fmt.Sprint(row...))
	}
	if err := rows.Err(); err != nil {
		k.t.Fatal(err)
	}
	return out
}
