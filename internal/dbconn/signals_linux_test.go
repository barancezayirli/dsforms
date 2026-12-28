package dbconn

import (
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// SQLite waits for its turn in naps, and counts each as slept in full. On Linux a signal ends a nap
// at once, and Go sends its own threads signals all the while (SIGURG, to interrupt what runs long).
// So a limit has to go by the clock, and not by what SQLite counts (F3).

// signals sends each thread of this program a signal every millisecond, the one that Go itself sends,
// and says how many rounds there were. A test with it isn't parallel: it reaches all that runs beside it.
func signals(t *testing.T) (rounds *atomic.Int64) {
	t.Helper()
	rounds = new(atomic.Int64)
	stop, stopped := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(stopped)
		each := time.NewTicker(time.Millisecond)
		defer each.Stop()
		for {
			select {
			case <-stop:
				return
			case <-each.C:
			}
			threads, err := os.ReadDir("/proc/self/task")
			if err != nil {
				t.Errorf("the threads can't be listed: %v", err)
				return
			}
			for _, one := range threads {
				if id, err := strconv.Atoi(one.Name()); err == nil {
					_ = syscall.Tgkill(os.Getpid(), id, syscall.SIGURG) // one that has ended meanwhile
				}
			}
			rounds.Add(1)
		}
	}()
	t.Cleanup(func() { close(stop); <-stopped })
	return rounds
}

// TestNoSignalMakesAWaitShorter: whoever is first waits the whole limit for a writer from outside,
// however it writes, and is refused then.
func TestNoSignalMakesAWaitShorter(t *testing.T) { // F3
	const limit = 300 * time.Millisecond
	signals(t)
	for i, way := range []string{"a statement", "a transaction with a row", "a transaction", "a copy"} {
		t.Run(way, func(t *testing.T) {
			q, other := newWriters(t, limit), aFile(t)
			writes := append(q.theWays(), func(string) error { return q.db.CopyOver(other) })[i]
			var took time.Duration
			err := q.ends(way, q.now(func() error {
				from := time.Now()
				defer func() { took = time.Since(from) }()
				return writes("late")
			}))
			if err == nil || !strings.Contains(err.Error(), "Wait and try again.") {
				t.Fatalf("F3 while another had the turn it was told %v", err)
			}
			if took < limit-time.Millisecond { // SQLite takes whole ones
				t.Errorf("F3 it was refused after %s, and may wait %s", took, limit)
			}
		})
	}
}

// TestAWriteAmongSignalsHasItsTurn, where the other writer is done long before the limit is over. By then
// there were more signals than SQLite takes naps in all of that time.
func TestAWriteAmongSignalsHasItsTurn(t *testing.T) { // F3
	const limit, naps = 10 * time.Second, 110 // twelve in the first 0.3 s, and then one each 0.1 s
	rounds := signals(t)
	for i, way := range []string{"a statement", "a transaction with a row", "a transaction"} {
		t.Run(way, func(t *testing.T) {
			q := newWriters(t, limit)
			from, enough := time.Now(), rounds.Load()+3*naps
			ended := q.now(func() error { return q.theWays()[i]("one") })
			support.Comes(t, "more signals than naps", func() (any, bool) { n := rounds.Load(); return n, n >= enough })
			after := time.Since(from)
			q.letGo()
			if err := q.ends(way, ended); err != nil {
				t.Errorf("F3 the turn was free after %s, and a write that may wait %s was refused: %v", after, limit, err)
			}
		})
	}
}
