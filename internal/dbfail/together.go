package dbfail

import (
	"database/sql"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/sqlfile"
)

// HoldTurn keeps the one turn there is to write to a data file, of whatever kind, as another
// program does, until it is told to let go. Then nothing of it is left open.
func HoldTurn(t testing.TB, path string) (letGo func()) {
	t.Helper()
	db, err := sql.Open("sqlite", sqlfile.Address(path, "mode=rw&_pragma=busy_timeout(5000)"))
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	letGo = sync.OnceFunc(func() {
		if err := db.Close(); err != nil { // which ends what it began, and it wrote nothing
			t.Error(err)
		}
	})
	t.Cleanup(letGo)
	if _, err := db.Exec("BEGIN IMMEDIATE"); err != nil {
		t.Fatal(err)
	}
	return letGo
}

// Together has things done at the same moment, each by a program of its own with the same
// data file, such as the server and the commands beside it: first does the first of them, and
// another opens one more. They all begin while somebody else has the turn to write, so all are
// under way before the first of them can change anything. What they answer comes in the order
// of the things.
//
// Two writes of one program would not do: the second may wait for the first before it has a
// connection, where nothing can tell whether it has begun.
func Together[W interface{ DB() *sql.DB }](t testing.TB, first W, another func() W, things ...func(W) error) []error {
	t.Helper()
	programs := []W{first}
	for len(programs) < len(things) {
		programs = append(programs, another())
	}
	var path string
	if err := first.DB().QueryRow("SELECT file FROM pragma_database_list WHERE name = 'main'").Scan(&path); err != nil {
		t.Fatal(err)
	}
	letGo := HoldTurn(t, path)
	answers, answered := make([]error, len(things)), make([]atomic.Bool, len(things))
	var all sync.WaitGroup
	for n, do := range things {
		all.Go(func() {
			answers[n] = do(programs[n])
			answered[n].Store(true)
		})
	}
	// Each has a connection when it has begun, or has answered already.
	const patience = 20 * time.Second // a write waits for longer
	begun := func() (n int) {
		for i := range things {
			if answered[i].Load() || programs[i].DB().Stats().InUse > 0 {
				n++
			}
		}
		return n
	}
	for deadline := time.Now().Add(patience); begun() < len(things); time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("after %s only %d of %d have begun", patience, begun(), len(things))
		}
	}
	letGo()
	all.Wait()
	return answers
}
