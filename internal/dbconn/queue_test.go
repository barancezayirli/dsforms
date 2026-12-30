package dbconn

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// SQLite lets one connection write at a time, and the others try again and again:
// who gets the turn is luck, and in a rush some have none until they give up. So
// the writers of one program stand in a queue, and only the first asks SQLite (F3).

// patience is how long a test waits for something that has to happen: longer than it
// takes anywhere, and shorter than a write may wait for its turn.
const patience = 20 * time.Second

// writers are a pool on a data file, and another writer beside the program which has the
// turn until it lets go.
type writers struct {
	t     *testing.T
	db    *DB // as the program writes
	pool  *Connector
	letGo func()
}

// newWriters makes them. With a limit other than 0 a write waits only so long, where a
// test can't wait for the half minute of the program.
func newWriters(t *testing.T, limit time.Duration) *writers {
	t.Helper()
	path := aFile(t)
	other, _ := opened(t, path)
	// Whatever is written notes itself, in the order of the turns.
	if _, err := other.Exec(`CREATE TABLE turns (n INTEGER PRIMARY KEY, id TEXT);
		CREATE TRIGGER t AFTER INSERT ON notes BEGIN INSERT INTO turns (id) VALUES (NEW.id); END`); err != nil {
		t.Fatal(err)
	}
	if limit != 0 {
		dbfail.WatchFile(t, path).Wait(int(limit.Milliseconds()))
	}
	db, pool, err := OpenFile(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { // the folder goes when nobody writes any more
		db.Close()
		support.Comes(t, "the connections of a closed pool to end", func() (any, bool) { n := db.Stats().OpenConnections; return n, n == 0 })
	})
	turn, err := other.Begin()
	if err != nil {
		t.Fatal(err)
	}
	w := &writers{t: t, db: Queued(db), pool: pool, letGo: sync.OnceFunc(func() {
		if err := turn.Rollback(); err != nil {
			t.Error(err)
		}
	})}
	t.Cleanup(w.letGo)
	return w
}

// inLine is how many writes have a place in the queue, the first included. While another
// writer has the turn, all of them wait.
func (c *Connector) inLine() int {
	c.turns.mu.Lock()
	defer c.turns.mu.Unlock()
	if c.turns.taken {
		return len(c.turns.line) + 1
	}
	return len(c.turns.line)
}

// waits returns when so many writes are in the queue.
func (w *writers) waits(n int) {
	w.t.Helper()
	support.Comes(w.t, fmt.Sprintf("%d writes to be in the queue (F3)", n), func() (any, bool) { now := w.pool.inLine(); return now, now == n })
}

// now begins a write that need not wait.
func (w *writers) now(write func() error) <-chan error {
	ended := make(chan error, 1)
	go func() { ended <- write() }()
	return ended
}

// joins begins a write, and returns when it waits behind the others.
func (w *writers) joins(write func() error) <-chan error {
	w.t.Helper()
	behind := w.pool.inLine()
	ended := w.now(write)
	w.waits(behind + 1)
	return ended
}

// ends is what a write was told, within a time that is less than it may wait.
func (w *writers) ends(what string, ended <-chan error) error {
	w.t.Helper()
	select {
	case err := <-ended:
		return err
	case <-time.After(patience):
		w.t.Fatalf("F3 after %s %s has not ended", patience, what)
		return nil
	}
}

// turns are the ids of what was written, in the order it was.
func (w *writers) turns() []string {
	w.t.Helper()
	var all sql.NullString
	if err := w.db.QueryRow("SELECT group_concat(id, ' ') FROM (SELECT id FROM turns ORDER BY n)").Scan(&all); err != nil {
		w.t.Fatal(err)
	}
	return strings.Fields(all.String)
}

const insert = "INSERT INTO notes (id, text) VALUES (?, 'N')"

// note writes one by a statement alone.
func (w *writers) note(id string) func() error {
	return func() error { _, err := w.db.Exec(insert, id); return err }
}

// noted writes one in a transaction.
func (w *writers) noted(ctx context.Context, id string) error {
	tx, err := w.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck // after Commit it does nothing
	if _, err := tx.Exec(insert, id); err != nil {
		return err
	}
	return tx.Commit()
}

// inserted writes one in a transaction, by a statement that gives its row back.
func (w *writers) inserted(ctx context.Context, id string) error {
	tx, err := w.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck // after Commit it does nothing
	if err := tx.QueryRow(insert+" RETURNING id", id).Scan(&id); err != nil {
		return err
	}
	return tx.Commit()
}

// theWays are how a write is made: by a statement alone, and in a transaction, with a
// row it gives back or without. One that gives its row back stands in none without a
// transaction, and the program has none: see TestNoWriteAsksForItsRowOutsideATransaction.
func (w *writers) theWays() []func(id string) error {
	return []func(id string) error{
		func(id string) error { return w.note(id)() },
		func(id string) error { return w.inserted(context.Background(), id) },
		func(id string) error { return w.noted(context.Background(), id) },
	}
}

// TestAWriteIsKnownByItsFirstWord: comments stand before many of the store's statements,
// and a write that isn't known as one would not wait for its turn.
func TestAWriteIsKnownByItsFirstWord(t *testing.T) { // T15-AC2
	t.Parallel()
	for query, want := range map[string]bool{
		"INSERT INTO a": true, "\n\t update a": true, "Delete\nFROM a": true, "REPLACE INTO a": true,
		"CREATE TABLE a": true, "DROP TABLE a": true, "ALTER TABLE a": true,
		"-- first\n-- second\nDELETE FROM a": true, "/* why */ /* and */ UPDATE a": true,
		"SELECT 1": false, "/* INSERT */ SELECT 1": false, "-- INSERT\nSELECT 1": false,
		"WITH a AS (SELECT 1) SELECT 1": false, "PRAGMA x": false, "BEGIN": false,
		"": false, "-- DELETE": false, "/* DELETE": false, "INSERTED": false,
	} {
		if got := writes(query); got != want {
			t.Errorf("T15-AC2 %q is a write: %v, want %v", query, got, want)
		}
	}
}

// TestWritersHaveTheirTurnInTheOrderTheyCame is F3.
func TestWritersHaveTheirTurnInTheOrderTheyCame(t *testing.T) {
	t.Parallel()
	q := newWriters(t, 0)
	ways := q.theWays()
	var want []string
	var ended []<-chan error
	for i := range 24 {
		id := fmt.Sprintf("write-%02d", i)
		want = append(want, id)
		ended = append(ended, q.joins(func() error { return ways[i%len(ways)](id) }))
	}
	q.letGo()
	for i, e := range ended {
		if err := q.ends(want[i], e); err != nil {
			t.Errorf("F3 %s was refused: %v", want[i], err)
		}
	}
	if got := q.turns(); !slices.Equal(got, want) {
		t.Errorf("F3 the turns were\n%q, want\n%q", got, want)
	}
}

// TestAWriteWaitsOnlyOnceForItsTurn is F3: what it waited behind others counts, so
// SQLite is given what is left of its limit and no more. Each write notes what it was
// given. The test knows from its own clock how long each waited at least and at most,
// so it holds on a computer of any speed.
func TestAWriteWaitsOnlyOnceForItsTurn(t *testing.T) {
	t.Parallel()
	const limit = 30 * time.Second // the program's own
	const note = "INSERT INTO notes (id, text) SELECT ?, timeout FROM pragma_busy_timeout"
	q := newWriters(t, 0)
	ways := []func(id string) error{
		func(id string) error { _, err := q.db.Exec(note, id); return err },
		func(id string) error {
			tx, err := q.db.Begin()
			if err != nil {
				return err
			}
			defer tx.Rollback() //nolint:errcheck // after Commit it does nothing
			if _, err := tx.Exec(note, id); err != nil {
				return err
			}
			return tx.Commit()
		},
	}
	given := func(id string) time.Duration {
		t.Helper()
		var ms int64
		if err := q.db.QueryRow("SELECT text FROM notes WHERE id = ?", id).Scan(&ms); err != nil {
			t.Fatal(err)
		}
		return time.Duration(ms) * time.Millisecond
	}

	type waited struct {
		id             string
		before, inLine time.Time
		ended          <-chan error
	}
	var all []waited
	for i := range 6 {
		w := waited{id: fmt.Sprint("write-", i), before: time.Now()}
		w.ended = q.joins(func() error { return ways[i%len(ways)](w.id) })
		w.inLine = time.Now()
		all = append(all, w)
	}
	time.Sleep(time.Until(all[len(all)-1].inLine.Add(100 * time.Millisecond))) // so that all have waited
	let := time.Now()
	q.letGo()
	for _, w := range all {
		if err := q.ends(w.id, w.ended); err != nil {
			t.Fatalf("F3 %s was refused: %v", w.id, err)
		}
	}
	over := time.Now()
	for i, w := range all {
		got := given(w.id)
		if most := limit - let.Sub(w.inLine); i > 0 && got > most {
			t.Errorf("F3 %s had waited %s in the queue, and SQLite was given %s more, want at most %s", w.id, let.Sub(w.inLine), got, most)
		}
		if least := limit - over.Sub(w.before) - time.Millisecond; got < least {
			t.Errorf("F3 SQLite was given %s for %s, want at least %s", got, w.id, least)
		}
	}
	// The next write on the same connections may wait as long as any.
	for i := range 4 {
		id, before := fmt.Sprint("after-", i), time.Now()
		if err := ways[i%len(ways)](id); err != nil {
			t.Fatal(err)
		}
		if got, least := given(id), limit-time.Since(before)-time.Millisecond; got < least {
			t.Errorf("F3 a later write on a connection that had waited was given %s, want at least %s", got, least)
		}
	}
}

// TestAWriteThatGivesUpLeavesTheQueue is F3: none is refused before its limit is
// over, all of them are told so in a sentence, and the next has its turn.
func TestAWriteThatGivesUpLeavesTheQueue(t *testing.T) {
	t.Parallel()
	const limit = 300 * time.Millisecond
	q := newWriters(t, limit)
	var all []<-chan error
	for i, way := range q.theWays() {
		all = append(all, q.now(func() error {
			from := time.Now()
			err := way(fmt.Sprint("late-", i))
			if after := time.Since(from); after < limit*9/10 {
				t.Errorf("F3 a write was refused after %s, and may wait %s", after, limit)
			}
			return err
		}))
	}
	for _, ended := range all {
		if err := q.ends("a write that may wait less than a second", ended); err == nil {
			t.Error("F3 a write was done while another had the turn")
		} else if !strings.Contains(err.Error(), "Wait and try again.") {
			t.Errorf("F3 a write that waited too long was told %q", err)
		}
	}
	q.waits(0)
	q.letGo()
	if err := q.ends("a write after that", q.now(q.note("next"))); err != nil {
		t.Errorf("F3 a write after the others gave up was refused: %v", err)
	}
	if got := q.turns(); !slices.Equal(got, []string{"next"}) {
		t.Errorf("F3 these were written: %q, want only the last", got)
	}
}

// TestAWriteIsRefusedWhereverItWaits: the first of the queue by SQLite, while another program has
// the turn, and one behind it by the queue, also on a connection that is asked for no turn before.
func TestAWriteIsRefusedWhereverItWaits(t *testing.T) { // F3
	t.Parallel()
	for i, way := range []string{"a statement", "a transaction with a row", "a transaction", "a copy"} {
		t.Run(way, func(t *testing.T) {
			t.Parallel()
			q, other := newWriters(t, 100*time.Millisecond), aFile(t)
			writes := func(id string) func() error {
				return func() error {
					ways := append(q.theWays(), func(string) error { return q.db.CopyOver(other) })
					return ways[i](id)
				}
			}
			refused := func(which string, err error) {
				t.Helper()
				if !Busy(err) || !strings.Contains(fmt.Sprint(err), "Wait and try again.") {
					t.Errorf("F3 %s was told %v", which, err)
				}
			}
			queued, bare := q.db, &DB{q.db.DB, nil} // with the bare one the connection itself has to ask
			for _, q.db = range []*DB{queued, bare} {
				refused("the first", q.ends("the first", q.now(writes("first"))))
				q.waits(0)
			}
			// One has the queue, and gives it on only when all is over.
			if err := q.pool.turns.join(t.Context(), patience); err != nil {
				t.Fatal(err)
			}
			for _, q.db = range []*DB{bare, queued} {
				refused("one behind another", q.ends("one behind another", q.now(writes("second"))))
				q.waits(1)
			}
			q.pool.turns.leave()
			q.letGo()
			if err := q.ends("a write after that", q.now(q.note("next"))); err != nil {
				t.Errorf("F3 a write after the others gave up was refused: %v", err)
			}
			if got := q.turns(); !slices.Equal(got, []string{"next"}) {
				t.Errorf("F3 these were written: %q, want only the last", got)
			}
		})
	}
}

// asked is a context that is over, and does something when it is asked why.
type asked struct {
	context.Context
	why func()
}

func (a asked) Err() error { a.why(); return a.Context.Err() }

// TestOneThatIsFirstAsItGivesUpGivesTheTurnOn: the one before it leaves at the very moment when
// it has heard that it is cancelled, and is still in the line.
func TestOneThatIsFirstAsItGivesUpGivesTheTurnOn(t *testing.T) { // F3
	t.Parallel()
	var q turns
	if err := q.join(t.Context(), patience); err != nil {
		t.Fatal(err)
	}
	over, cancel := context.WithCancel(t.Context())
	cancel()
	if err := q.join(asked{over, q.leave}, patience); !errors.Is(err, context.Canceled) {
		t.Errorf("F3 a write that was cancelled was told %v", err)
	}
	if q.taken || len(q.line) != 0 {
		t.Errorf("F3 nobody is there any more, and the turn is taken: %v, with %d in the line", q.taken, len(q.line))
	}
}

// TestAWriteThatFailsGivesItsPlaceOn is F3: whatever ends a write, the one behind it
// has the next turn.
func TestAWriteThatFailsGivesItsPlaceOn(t *testing.T) {
	t.Parallel()
	recovered := func(do func() error) (err error) {
		defer func() {
			if r := recover(); r != nil {
				err = fmt.Errorf("panicked: %v", r)
			}
		}()
		return do()
	}
	for why, fails := range map[string]func(w *writers) error{
		"it is refused by the database": func(w *writers) error { return w.note("first")() },
		"it is refused, and would give a row back": func(w *writers) error {
			return w.inserted(context.Background(), "first")
		},
		"it is refused in a transaction": func(w *writers) error {
			return w.noted(context.Background(), "first")
		},
		"it is refused when it is committed": func(w *writers) error {
			tx, err := w.db.Begin()
			if err != nil {
				return err
			}
			if _, err := tx.Exec("PRAGMA defer_foreign_keys = 1"); err != nil {
				return err
			}
			if _, err := tx.Exec("INSERT INTO replies (id, note) VALUES ('x', 'nowhere')"); err != nil {
				return err
			}
			return tx.Commit()
		},
		"it changes its mind": func(w *writers) error {
			tx, err := w.db.Begin()
			if err != nil {
				return err
			}
			return errors.Join(errors.New("no"), tx.Rollback())
		},
		"it panics in a transaction": func(w *writers) error {
			tx, err := w.db.Begin()
			if err != nil {
				return err
			}
			defer tx.Rollback() //nolint:errcheck // it panics
			panic("in the middle")
		},
		"it panics over the row it gets back": func(w *writers) error {
			tx, err := w.db.Begin()
			if err != nil {
				return err
			}
			defer tx.Rollback() //nolint:errcheck // it panics
			rows, err := tx.Query("UPDATE notes SET text = 'G' RETURNING id")
			if err != nil {
				return err
			}
			defer rows.Close()
			panic(fmt.Sprint("at the first row: ", rows.Next()))
		},
	} {
		t.Run(why, func(t *testing.T) {
			t.Parallel()
			q := newWriters(t, 0)
			first := q.joins(func() error { return recovered(func() error { return fails(q) }) })
			second := q.joins(q.note("second"))
			q.letGo()
			if err := q.ends("the first", first); err == nil {
				t.Error("the first write did not fail, so this tests nothing")
			}
			if err := q.ends("the one behind it", second); err != nil {
				t.Errorf("F3 the one behind it was refused: %v", err)
			}
			q.waits(0)
		})
	}
}

// TestAWriteThatIsCancelledGivesItsPlaceOn is F3: one that waits behind another
// leaves at once, and one that is the first does not keep the others.
func TestAWriteThatIsCancelledGivesItsPlaceOn(t *testing.T) {
	t.Parallel()
	for i, way := range []string{"a statement", "a transaction with a row", "a transaction"} {
		for place := range 3 {
			t.Run(fmt.Sprint(way, ", at place ", place+1), func(t *testing.T) {
				t.Parallel()
				q := newWriters(t, 0)
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				cancelled := func() error {
					switch i {
					case 0:
						_, err := q.db.ExecContext(ctx, insert, "cancelled")
						return err
					case 1:
						return q.inserted(ctx, "cancelled")
					}
					return q.noted(ctx, "cancelled")
				}
				var want []string
				var stay []<-chan error
				var leaves <-chan error
				for at := range 3 {
					if at == place {
						leaves = q.joins(cancelled)
						continue
					}
					id := fmt.Sprint("write-", at)
					want = append(want, id)
					stay = append(stay, q.joins(q.note(id)))
				}
				cancel()
				if place > 0 { // the first is with SQLite, which looks up only now and then
					if err := q.ends("a cancelled write, while another has the turn,", leaves); err == nil {
						t.Error("F3 a cancelled write was said to be done")
					}
					q.waits(2)
				}
				q.letGo()
				for i, e := range stay {
					if err := q.ends(want[i], e); err != nil {
						t.Errorf("F3 %s was refused: %v", want[i], err)
					}
				}
				var err error
				if place == 0 {
					err = q.ends("a cancelled write", leaves)
				}
				got := q.turns()
				if place == 0 {
					stored := slices.Contains(got, "cancelled") // it was done before it was heard
					// The driver may say "cancelled" of a statement alone that has just ended, and is stored. What it says of a
					// transaction is so. No write of the program can be cancelled: TestNoWriteOfTheProgramCanBeCancelled.
					if stored != (err == nil) && (i > 0 || !stored) {
						t.Errorf("F3 a cancelled write is stored: %v, and is said to have ended with: %v", stored, err)
					}
					if stored {
						want = append([]string{"cancelled"}, want...)
					}
				}
				if !slices.Equal(got, want) {
					t.Errorf("F3 the turns were %q, want %q", got, want)
				}
				q.waits(0)
			})
		}
	}
}

// TestReadersDoNotStandInTheQueue is F3.
func TestReadersDoNotStandInTheQueue(t *testing.T) {
	t.Parallel()
	q := newWriters(t, 0)
	var ended []<-chan error
	for i := range 5 {
		ended = append(ended, q.joins(q.note(fmt.Sprint("write-", i))))
	}
	for what, read := range map[string]func() error{
		"a WITH": func() error {
			var n int
			return q.db.QueryRow("WITH all_notes AS (SELECT id FROM notes) SELECT count(*) FROM all_notes").Scan(&n)
		},
		"a question on several lines": func() error {
			var n int
			return q.db.QueryRow("\n\t\t-- how many\n\t\tSELECT\n\t\t\tcount(*)\n\t\tFROM notes").Scan(&n)
		},
		"a health check": func() error { var n int; return q.db.QueryRow("SELECT 1").Scan(&n) },
	} {
		if err := q.ends(what, q.now(read)); err != nil {
			t.Errorf("F3 %s, while five writes wait: %v", what, err)
		}
	}
	q.waits(5)
	q.letGo()
	for _, e := range ended {
		if err := q.ends("a write", e); err != nil {
			t.Error(err)
		}
	}
}

// TestInARushNobodyIsRefused is F3: many write at the same moment, and each may wait
// for no longer than 15 times what it takes to write them all one after another on
// this computer, now, or a second if that is less. In a queue the last waits three or
// four times that. Without one, those who had no luck are refused.
//
// A computer that stands still in the middle of it can refuse some all the same, so
// it is a failure only when it happens three times, each time measured anew.
func TestInARushNobodyIsRefused(t *testing.T) {
	t.Parallel()
	const many = 300
	for try := 1; ; try++ {
		refused := rush(t, many)
		if refused == 0 {
			return
		}
		if try == 3 {
			t.Fatalf("F3 %d of %d were refused, and some each time before", refused, many)
		}
	}
}

// rush has so many write at once, and is how many of them were refused.
func rush(t *testing.T, many int) (refused int) {
	t.Helper()
	path := aFile(t)
	message := func(db *sql.DB, id string) error {
		_, err := Queued(db).Exec(insert, id)
		return err
	}
	one, _ := opened(t, path)
	began := time.Now()
	for i := range many {
		if err := message(one, fmt.Sprint("one-", i)); err != nil {
			t.Fatal(err)
		}
	}
	limit := max(15*time.Since(began), time.Second)

	dbfail.WatchFile(t, path).Wait(int(limit.Milliseconds()))
	db, _ := opened(t, path)
	start, all := make(chan struct{}), make(chan error, many)
	for i := range many {
		go func() {
			<-start
			all <- message(db, fmt.Sprint("rush-", i))
		}()
	}
	began = time.Now()
	close(start)
	for range many {
		if err := <-all; err != nil {
			refused++
		}
	}
	t.Logf("%d at once took %s, of the %s each may wait, and %d were refused", many, time.Since(began), limit, refused)
	var stored int
	if err := db.QueryRow("SELECT count(*) FROM notes WHERE id LIKE 'rush-%'").Scan(&stored); err != nil || stored != many-refused {
		t.Fatalf("F3 %d are stored, want %d, %v", stored, many-refused, err)
	}
	return refused
}
