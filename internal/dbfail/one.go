package dbfail

import (
	"context"
	"database/sql"
	"fmt"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// standsStill is how long a connection may be kept from somebody who waits for it, with nobody
// getting it meanwhile. A write that holds it needs far less, whatever else the computer does.
const standsStill = 10 * time.Second

// OneConnection has a database with one connection alone. Whoever has it and asks for a second
// one then waits for themselves, which with more connections happens only once as many do so at
// one moment as there may be. That fails the test with the names of who waits, and the test goes on
// with as many connections as it asks for, so that it ends.
//
// A test that needs a second one, as it holds one on purpose, says so with ManyConnections.
//
// On synctest's clock nothing is looked for: there it ends by itself when all of them wait.
func OneConnection(t testing.TB, db *sql.DB) {
	t.Helper()
	oneConnection(t, db, standsStill)
}

// ManyConnections takes back what OneConnection did, for a test that holds a connection while
// others are asked for. why is for whoever reads the test.
func ManyConnections(db *sql.DB, why string) {
	if why == "" {
		panic("a test that needs more than one connection says why")
	}
	db.SetMaxOpenConns(0)
}

func oneConnection(t testing.TB, db *sql.DB, within time.Duration) {
	t.Helper()
	db.SetMaxOpenConns(1)
	if onSynctestsClock() {
		return
	}
	over := make(chan struct{})
	var looks sync.WaitGroup
	t.Cleanup(func() { close(over); looks.Wait() })
	looks.Go(func() {
		again := time.NewTicker(within / 20)
		defer again.Stop()
		var waited time.Duration    // by all who have had their turn
		var since time.Time         // when that last changed, or nobody had the connection
		var waiting map[string]bool // whoever waited soon after that
		for {
			select {
			case <-over:
				return
			case <-again.C:
			}
			now := db.Stats()
			if now.MaxOpenConnections != 1 || now.InUse == 0 || now.WaitCount == 0 || now.WaitDuration != waited || since.IsZero() {
				waited, since, waiting = now.WaitDuration, time.Now(), nil
				continue
			}
			if waiting == nil {
				if time.Since(since) > within/10 {
					waiting = map[string]bool{}
					for who := range whoWaitsFor(db) {
						waiting[who] = true
					}
					since = time.Now()
				}
				continue
			}
			if time.Since(since) < within {
				continue
			}
			var still []string
			for who, by := range whoWaitsFor(db) {
				if waiting[who] {
					still = append(still, by)
				}
			}
			if len(still) == 0 {
				waiting = nil
				continue
			}
			if db.Stats().WaitDuration != waited {
				continue // one has had it just now
			}
			slices.Sort(still)
			t.Errorf("a second connection is waited for while the one there is is held, for %v by now, and nobody has got it. "+
				"Whoever has a connection asks for what they need on that one. Who waits, the last call first:\n%s", within, strings.Join(still, "\n"))
			db.SetMaxOpenConns(0)
			_ = db.PingContext(context.Background()) // who waits already gets the connection of whoever is done with one
			return
		}
	})
}

// ourCall is a call of this module in the stack of a goroutine, without what it was called with.
var ourCall = regexp.MustCompile(`(?m)^github\.com/barancezayirli/formward/(?:internal/)?(\S+)\(.*\)$`)

// whoWaitsFor is each goroutine that waits for a connection of this pool, by its number, with
// the calls that led it there.
func whoWaitsFor(db *sql.DB) map[string]string {
	all := make([]byte, 1<<20)
	for {
		n := runtime.Stack(all, true)
		if n < len(all) {
			all = all[:n]
			break
		}
		all = make([]byte, 2*len(all))
	}
	waits := map[string]string{}
	for one := range strings.SplitSeq(string(all), "\n\n") {
		// The pool is what the call was made of, which a stack shows as its address.
		if !strings.Contains(one, fmt.Sprintf("database/sql.(*DB).conn(%p", db)) {
			continue
		}
		who, _, _ := strings.Cut(one, " [")
		var calls []string
		for _, call := range ourCall.FindAllStringSubmatch(one, -1) {
			calls = append(calls, call[1])
		}
		waits[who] = strings.Join(calls, " < ")
	}
	return waits
}
