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
