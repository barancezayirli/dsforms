package dbfail

import (
	"database/sql"
	"fmt"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/barancezayirli/formward/internal/sqlfile"
)

// On synctest's clock a test that looks at something while a query is asked may sleep, as SQLite does by
// itself where another has its log. Whoever comes meanwhile waits so that the clock goes on. Where it
// does not, nothing ends the test but the time that is up.

// onAClockThatGoesOn does something in a bubble, and ends the program where that takes seconds by the
// clock on the wall: it is a matter of moments.
func onAClockThatGoesOn(t *testing.T, do func(t *testing.T)) {
	t.Helper()
	still := time.AfterFunc(20*time.Second, func() {
		panic(t.Name() + ": the clock stands still, as somebody waits for a lock that it doesn't know of")
	})
	defer still.Stop()
	synctest.Test(t, do)
}

func TestTheClockGoesOnWhileATestLooksAtAQuery(t *testing.T) { // T56
	t.Parallel()
	onAClockThatGoesOn(t, func(t *testing.T) {
		db, do := asks(t)
		q := Watch(t, db)
		began := time.Now()
		var all sync.WaitGroup
		var order []int
		looks := 0
		n := q.During(func(n int) bool {
			if looks++; looks != 1 {
				t.Errorf("%d queries are asked about at one moment, want one", looks)
			}
			order = append(order, n)
			if n == 1 {
				for range 2 {
					all.Go(func() { do() })
				}
			}
			time.Sleep(time.Second)
			looks--
			return n == 2
		}, func() { do(); all.Wait() })
		if want := []int{1, 2, 3, 4, 5, 6, 7, 8, 9}; n != 9 || !slices.Equal(order, want) {
			t.Errorf("%d queries are counted, and asked about in the order %v, want %v", n, order, want)
		}
		if took := time.Since(began); took != 9*time.Second {
			t.Errorf("nine queries, each looked at for a second, take %v", took)
		}
	})
}

// TestNoQueryIsAskedAboutOnceItIsOver: During ends only when the last one was looked at.
func TestNoQueryIsAskedAboutOnceItIsOver(t *testing.T) { // T56
	t.Parallel()
	onAClockThatGoesOn(t, func(t *testing.T) {
		db, do := asks(t)
		q := Watch(t, db)
		looked := make(chan struct{})
		over := false
		var all sync.WaitGroup
		q.During(func(n int) bool {
			if n == 1 {
				close(looked)
			}
			time.Sleep(time.Second)
			if over {
				t.Error("a query is still looked at, and that is over")
			}
			return n == 1
		}, func() {
			all.Go(func() { _ = db.QueryRow("SELECT 1").Scan(new(int)) })
			<-looked
		})
		over = true
		all.Wait()
		do()
	})
}

func TestTheClockGoesOnWhileATestLooksAtAWrite(t *testing.T) { // T56
	t.Parallel()
	onAClockThatGoesOn(t, func(t *testing.T) {
		path := t.TempDir() + "/own.db"
		c := CommitsOf(t, path)
		db, err := sql.Open("sqlite", sqlfile.Address(path, "_pragma=busy_timeout(5000)"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { db.Close() })
		var all sync.WaitGroup
		counted := -1
		c.Refuse(func() bool {
			all.Go(func() { counted = c.During(func() {}) })
			time.Sleep(time.Second)
			return false
		})
		if _, err := db.Exec("CREATE TABLE a (n INTEGER)"); err != nil {
			t.Error(err)
		}
		if all.Wait(); counted != 0 {
			t.Errorf("while a write is looked at %d more are counted, want none", counted)
		}
	})
}

// TestATurnIsHadInTheOrderInWhichItWasAsked, by one at a time.
func TestATurnIsHadInTheOrderInWhichItWasAsked(t *testing.T) { // T56
	t.Parallel()
	onAClockThatGoesOn(t, func(t *testing.T) {
		var turn Turn
		var all sync.WaitGroup
		var order []int
		done := turn.Take()
		for n := range 20 {
			all.Go(func() {
				time.Sleep(time.Duration(n) * time.Millisecond) // so this is the order in which they ask
				defer turn.Take()()
				order = append(order, n)
				time.Sleep(time.Second)
				order = append(order, n)
			})
		}
		time.Sleep(time.Minute)
		if len(order) > 0 {
			t.Errorf("%v have the turn, and somebody else has it", order)
		}
		done()
		all.Wait()
		var want []int
		for n := range 20 {
			want = append(want, n, n)
		}
		if fmt.Sprint(order) != fmt.Sprint(want) {
			t.Errorf("they have the turn in the order %v", order)
		}
	})
}
