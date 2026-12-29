package dbfail

import (
	"database/sql"
	"fmt"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/barancezayirli/formward/internal/sqlfile"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// HoldTurn keeps the one turn there is to write to a data file, of whatever kind, as another
// program does, until it is told to let go. Then nothing of it is left open.
//
// Not on synctest's clock. On Linux SQLite waits for the turn in a call of the system, during which
// that clock stands still, so a write that gives up after so long by the clock asks for ever.
func HoldTurn(t testing.TB, path string) (letGo func()) {
	t.Helper()
	if onSynctestsClock() {
		t.Fatal("a turn to write is held on synctest's clock: on Linux whoever waits for it waits for ever")
	}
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

// onSynctestsClock says whether whoever asks is in the bubble of a synctest.Test, which the first line
// of a goroutine's stack alone tells.
func onSynctestsClock() bool {
	var stack [100]byte
	first, _, _ := strings.Cut(string(stack[:runtime.Stack(stack[:], false)]), "\n")
	return strings.Contains(first, "synctest")
}

// WhenCounted has a statement done with the write that counts an email of an organization: the last
// moment before the email is handed over, and what another write that had its turn first leaves.
func WhenCounted(t testing.TB, main *sql.DB, statement string) {
	t.Helper()
	for name, when := range map[string]string{"zz-first": "INSERT ON emails_used", "zz-more": "UPDATE ON emails_used WHEN NEW.emails > OLD.emails"} {
		if _, err := main.Exec(fmt.Sprintf(`CREATE TRIGGER "%s" AFTER %s BEGIN %s; END`, name, when, statement)); err != nil {
			t.Fatal(err)
		}
	}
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
	begun := func() (n int) {
		for i := range things {
			if answered[i].Load() || programs[i].DB().Stats().InUse > 0 {
				n++
			}
		}
		return n
	}
	support.Comes(t, fmt.Sprintf("all %d to have begun", len(things)), func() (any, bool) { n := begun(); return n, n == len(things) })
	letGo()
	all.Wait()
	return answers
}
