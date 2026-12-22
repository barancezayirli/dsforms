package main

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/barancezayirli/formward/internal/sqlfile"
	"github.com/barancezayirli/formward/internal/store"
	"modernc.org/sqlite"
)

// queries counts what is asked of one database, and refuses the ones it is told
// to, whichever they are: no test has to know which queries a page is made of.
// While it watches, each query (or transaction) opens a connection of its own.
type queries struct {
	mu   sync.Mutex
	n    int
	fail func(n int) bool
}

// errDatabase has a word in it that no page may show.
var errDatabase = errors.New("zz-disk: the database can't be read")

var watched sync.Map // the path of a data file → its *queries

func init() {
	sqlite.RegisterConnectionHook(func(_ sqlite.ExecQuerierContext, dsn string) error {
		path, _, _ := sqlfile.Parse(dsn)                           // the store opens a file: address
		if whole, err := filepath.EvalSymlinks(path); err == nil { // as SQLite names it
			path = whole
		}
		found, ok := watched.Load(path)
		if !ok {
			return nil
		}
		q := found.(*queries)
		q.mu.Lock()
		defer q.mu.Unlock()
		q.n++
		if q.fail != nil && q.fail(q.n) {
			return errDatabase
		}
		return nil
	})
}

// watchQueries starts to watch the database of s, after the test has filled it.
func watchQueries(t *testing.T, s *store.Store) *queries {
	t.Helper()
	var seq int
	var name, path string
	if err := s.DB().QueryRow("PRAGMA database_list").Scan(&seq, &name, &path); err != nil || path == "" {
		t.Fatalf("the path of the data file: %q, %v", path, err)
	}
	// With a shared cache a new connection does not read the whole schema again,
	// which was half the time of these tests.
	if err := s.Reopen(sqlfile.Address(path, "cache=shared")); err != nil {
		t.Fatal(err)
	}
	// One stays open, or closing the last would write the log back each time.
	open, err := s.DB().Conn(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	s.DB().SetMaxIdleConns(0)
	q := &queries{}
	watched.Store(path, q)
	t.Cleanup(func() {
		watched.Delete(path)
		open.Close()
	})
	return q
}

// during does one thing while the queries that fail says are refused, counted
// from 1, and returns how many were asked. A nil fail refuses none.
func (q *queries) during(fail func(n int) bool, do func()) int {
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

// eachRefused asks for one thing again and again, as v: each time another of its
// queries is refused, with all after it, and then alone. It ends when there is
// none left to refuse, which is the only time that what was asked for is done.
// It hands every answer to check, but for those of the sign-in check, which
// sends v to sign in again.
func (q *queries) eachRefused(v *visitor, ask func() answer, check func(where string, a answer)) {
	v.t.Helper()
	session := v.cookie("formward_session")
	defer v.hold("formward_session", session)
	const most = 50
	checked := 0
	for n := 1; n <= most; n++ {
		for _, on := range []bool{true, false} {
			v.hold("formward_session", session) // a refused sign-in check takes it away
			var a answer
			asked := q.during(func(at int) bool { return at == n || on && at > n }, func() { a = ask() })
			if asked < n {
				if checked < 2 {
					v.t.Fatalf("%d answers looked at, of %d queries: this test does not reach the page", checked, asked)
				}
				return
			}
			if strings.HasPrefix(a.to, "/admin/login") {
				continue
			}
			checked++
			where := fmt.Sprintf("%s, with query %d refused", a.path, n)
			if on {
				where += " and all after it"
			}
			if strings.Contains(a.body, "zz-disk") {
				v.t.Errorf("%s: the page shows the database's own words", where)
			}
			check(where, a)
		}
	}
	v.t.Fatalf("more than %d queries", most)
}
