package dbfail

import (
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"runtime"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/barancezayirli/formward/internal/sqlfile"
)

// program is one that has the file open. Its writes wait for each other in turn, before the
// first of them asks for a connection.
type program struct {
	db   *sql.DB
	turn *sync.Mutex
}

func (p program) DB() *sql.DB { return p.db }

// TestTogetherNobodyWritesBeforeAllHaveBegun, whether the writes of one program wait with a
// connection or before they have one, and each answer comes back in its place.
func TestTogetherNobodyWritesBeforeAllHaveBegun(t *testing.T) { // ORG-AC19
	t.Parallel()
	for how, queued := range map[string]bool{"each with a connection": false, "in turn, and then with a connection": true} {
		t.Run(how, func(t *testing.T) {
			t.Parallel()
			path := sqlfile.Address(filepath.Join(t.TempDir(), "own.db"), "_pragma=journal_mode(WAL)&_pragma=busy_timeout(30000)&_txlock=immediate")
			var programs []program
			open := func() program {
				db, err := sql.Open("sqlite", path)
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { db.Close() })
				p := program{db, new(sync.Mutex)}
				programs = append(programs, p)
				return p
			}
			first := open()
			if _, err := first.db.Exec("CREATE TABLE a (n INTEGER)"); err != nil {
				t.Fatal(err)
			}
			const all = 5
			var begun, written atomic.Int32
			refusal := errors.New("the fourth says no")
			var things []func(program) error
			for i := range all {
				things = append(things, func(p program) error {
					// The last one is slow: the others have waited for some time when it begins, or
					// one did not wait and has written.
					for waited := 0; i == all-1 && waited < 50 && written.Load() == 0; time.Sleep(time.Millisecond) {
						if !slices.ContainsFunc(programs[:min(i, len(programs))], func(p program) bool { return p.db.Stats().InUse == 0 }) {
							waited++
						}
					}
					begun.Add(1)
					if queued {
						p.turn.Lock()
						defer p.turn.Unlock()
					}
					if (i == 0) != (p == first) {
						t.Errorf("number %d is not done by a program of its own", i)
					}
					if _, err := p.db.Exec("INSERT INTO a VALUES (?)", i); err != nil {
						return err
					}
					if n := begun.Load(); n != all {
						t.Errorf("ORG-AC19 number %d has written when %d of %d have begun", i, n, all)
					}
					written.Add(1)
					if i == 3 {
						return refusal
					}
					return nil
				})
			}
			for i, got := range Together(t, first, open, things...) {
				if want := map[int]error{3: refusal}[i]; got != want {
					t.Errorf("ORG-AC19 number %d answers %v, want %v", i, got, want)
				}
			}
			var rows int
			if err := first.db.QueryRow("SELECT COUNT(DISTINCT n) FROM a").Scan(&rows); err != nil || rows != all {
				t.Errorf("ORG-AC19 %d of them have written, %v; want %d", rows, err, all)
			}
		})
	}
}

// TestWhoeverHoldsTheTurnLetsGoOfAll: nobody else writes until then, and after it the files
// beside the data file go with the last program that has it open.
func TestWhoeverHoldsTheTurnLetsGoOfAll(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "own.db")
	db, err := sql.Open("sqlite", sqlfile.Address(path, "_pragma=journal_mode(WAL)&_pragma=busy_timeout(0)"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec("CREATE TABLE a (n INTEGER)"); err != nil {
		t.Fatal(err)
	}
	letGo := HoldTurn(t, path)
	if _, err := db.Exec("INSERT INTO a VALUES (1)"); err == nil {
		t.Error("another writes though the turn is taken")
	}
	letGo()
	letGo() // which may come twice
	if _, err := db.Exec("INSERT INTO a VALUES (2)"); err != nil {
		t.Errorf("nobody has the turn, and a write is refused: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if left, _ := filepath.Glob(path + "-*"); len(left) > 0 {
		t.Errorf("all are closed, and there are still %v", left)
	}
}

// ended is a test that notes why it was ended.
type ended struct {
	testing.TB
	why string
}

func (e *ended) Fatal(args ...any) {
	e.why = fmt.Sprint(args...)
	runtime.Goexit()
}

// TestNoTurnIsHeldOnSynctestsClock: on Linux that clock stands still while SQLite waits, so it is
// refused on every system, also to what the test has begun beside itself.
func TestNoTurnIsHeldOnSynctestsClock(t *testing.T) { // T40
	t.Parallel()
	path := filepath.Join(t.TempDir(), "own.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec("CREATE TABLE a (n INTEGER)"); err != nil {
		t.Fatal(err)
	}
	synctest.Test(t, func(t *testing.T) {
		one, over := &ended{TB: t}, make(chan struct{})
		go func() {
			defer close(over)
			HoldTurn(one, path)
		}()
		<-over
		if one.why == "" {
			t.Error("a turn to write is held on synctest's clock, and nobody says that it can't be")
		}
	})
}
