package dbfail

import (
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/barancezayirli/formward/internal/dbconn"
	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/sqlfile"
	"github.com/barancezayirli/formward/internal/steps"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/underway"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// asks opens a data file and returns something that asks it three queries, one
// after another whatever comes of them, and says which were answered.
func asks(t *testing.T) (db *sql.DB, do func() []bool) {
	t.Helper()
	db, err := sql.Open("sqlite", NewFile(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if _, err := db.Exec("CREATE TABLE a (n INTEGER)"); err != nil {
		t.Fatal(err)
	}
	return db, func() (answered []bool) {
		for range 3 {
			var n int
			err := db.QueryRow("SELECT COUNT(*) FROM a").Scan(&n)
			if err != nil && !strings.Contains(err.Error(), Word) {
				t.Errorf("a query fails for another reason: %v", err)
			}
			answered = append(answered, err == nil)
		}
		return answered
	}
}

// TestTheReadingsOfOneMomentAreCounted, for a test that says how many there may be: neither what is asked
// one after another, nor a write, nor what is read within a transaction, nor the test's own.
func TestTheReadingsOfOneMomentAreCounted(t *testing.T) { // E12
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		db, do := asks(t)
		q := Watch(t, db)
		atOnce := func(times int, one func()) {
			var all sync.WaitGroup
			for range times {
				all.Go(one)
			}
			all.Wait()
		}
		within := func() {
			tx, err := db.Begin()
			if err != nil {
				t.Error(err)
				return
			}
			var n int
			if err := errors.Join(tx.QueryRow("SELECT COUNT(*) FROM a").Scan(&n), tx.Rollback()); err != nil {
				t.Error(err)
			}
		}
		writes := func() {
			if _, err := db.Exec("INSERT INTO a VALUES (1)"); err != nil {
				t.Error(err)
			}
		}
		for _, tt := range []struct {
			what  string
			do    func()
			most  int
			takes time.Duration
		}{
			{"three after another", func() { do() }, 1, 3 * time.Second},
			{"four times three beside each other", func() { atOnce(4, func() { do() }) }, 4, 3 * time.Second},
			{"four beside each other, and then one alone", func() { atOnce(4, func() { do() }); do() }, 4, 6 * time.Second}, // the most there were, not the last
			{"one after those", func() { do() }, 1, 3 * time.Second},
			{"a write", writes, 0, 0},
			{"two within transactions", func() { atOnce(2, within) }, 0, 0},
			{"the test's own", func() { q.Unwatched(func() { do() }) }, 0, 0},
		} {
			most, from := q.Slowly(time.Second), time.Now()
			tt.do()
			if got, took := most(), time.Since(from); got != tt.most || took != tt.takes {
				t.Errorf("E12 of %s it counts %d at one moment, in %v; want %d in %v", tt.what, got, took, tt.most, tt.takes)
			}
		}
	})
}

// However many parts there are, together they refuse what Each does, and nothing twice.
func TestThePartsOfASweepAreAllOfIt(t *testing.T) {
	t.Parallel()
	db, do := asks(t)
	q := Watch(t, db)
	sweep := func(part, of int) (said []string) {
		if n := q.EachOf(t, part, of, func() { do() }, func(refused string) { said = append(said, refused) }); n != 3 {
			t.Errorf("part %d of %d says it asks %d queries, want 3", part, of, n)
		}
		return said
	}
	whole := slices.Sorted(slices.Values(sweep(0, 1)))
	for _, of := range []int{2, 3, 5, most} { // the last refuses one each at most
		var all []string
		for part := range of {
			all = append(all, sweep(part, of)...)
		}
		if slices.Sort(all); len(whole) != 6 || !slices.Equal(all, whole) {
			t.Errorf("%d parts refuse %q, want %q", of, all, whole)
		}
	}
}

// TestWhatIsTheTestsOwnKeepsItsConnections, as the program does: to open one is most of what a
// small query takes. After that each query opens one again, or it couldn't be refused.
func TestWhatIsTheTestsOwnKeepsItsConnections(t *testing.T) {
	t.Parallel()
	db, do := asks(t)
	q := Watch(t, db)
	closed := func() int64 { return db.Stats().MaxIdleClosed }
	for range 2 {
		before := closed()
		q.Unwatched(func() {
			do()
			if n := closed() - before; n != 0 {
				t.Errorf("three queries of the test's own closed %d connections, want them kept", n)
			}
		})
		if n := db.Stats().Idle; n != 0 {
			t.Errorf("after it %d connections are kept, so a query on one of them can't be refused", n)
		}
		if n := q.During(func(int) bool { return true }, func() {
			if answered := do(); slices.Contains(answered, true) {
				t.Errorf("after it of three queries that are refused these were answered: %v", answered)
			}
		}); n != 3 {
			t.Errorf("after it %d queries are counted, want 3", n)
		}
	}
}

// TestWhatIsWatchedWithinTheTestsOwnIsRefused: there each query opens a connection again, and around it they
// are kept as before.
func TestWhatIsWatchedWithinTheTestsOwnIsRefused(t *testing.T) {
	t.Parallel()
	db, do := asks(t)
	q := Watch(t, db)
	refusesAll := func(when string) {
		t.Helper()
		if n := q.During(func(int) bool { return true }, func() {
			if answered := do(); slices.Contains(answered, true) {
				t.Errorf("%s of three queries that are refused these were answered: %v", when, answered)
			}
		}); n != 3 {
			t.Errorf("%s %d queries are counted, want 3", when, n)
		}
	}
	q.Unwatched(func() {
		for range 2 {
			do()
			q.Watched(func() { refusesAll("within it") })
			do()
			before := db.Stats().MaxIdleClosed
			if n := q.During(func(int) bool { return true }, func() {
				if answered := do(); slices.Contains(answered, false) {
					t.Errorf("around it these were answered: %v, want all", answered)
				}
			}); n != 0 || db.Stats().MaxIdleClosed != before {
				t.Errorf("around it %d queries are counted and %d connections closed, want none", n, db.Stats().MaxIdleClosed-before)
			}
		}
	})
	refusesAll("after all")
}

// TestEachQueryIsRefusedOnceWhateverComesBeside: a note of the background comes first one time and last another, so to refuse
// the first, the second and so on would leave one out and refuse another twice.
func TestEachQueryIsRefusedOnceWhateverComesBeside(t *testing.T) {
	t.Parallel()
	db, do := asks(t)
	q := Watch(t, db)
	work := new(underway.Work)
	times, was := 0, map[string]int{}
	request := func() {
		note := func() {
			var one bool
			work.Go("a note", func() { one = db.QueryRow("SELECT 1").Scan(new(int)) == nil })
			if left := work.Wait(t.Context()); len(left) > 0 {
				t.Fatal(left)
			}
			if !one {
				was["the note"]++
			}
		}
		times++
		if times%2 == 0 {
			note()
		}
		for i, answered := range append(do(), do()...) { // each line asks twice
			if !answered {
				was[fmt.Sprint("its own ", i)]++
			}
		}
		if times%2 == 1 {
			note()
		}
	}
	refused := map[string]bool{}
	for q.WithoutAnother(refused, request) {
		if times > 7 {
			t.Fatalf("it goes on after %v", slices.Sorted(maps.Keys(refused)))
		}
	}
	if want := map[string]int{"the note": 1, "its own 0": 1, "its own 1": 1, "its own 2": 1, "its own 3": 1, "its own 4": 1, "its own 5": 1}; !maps.Equal(was, want) || times != 8 || len(refused) != 7 {
		t.Errorf("in %d times it refuses %v, known as %d; want each of 7 once, and a last time none", times, was, len(refused))
	}
}

// TestAProcessCanHaveOneCache, and what was kept still tells that something was written, and goes back.
func TestAProcessCanHaveOneCache(t *testing.T) {
	t.Parallel()
	if !ownprocess.Is(t) { // it is for a whole process
		return
	}
	// The reader looks at what another connection wrote and may still take back, which only one in the same cache can.
	sees := func(path string) bool {
		t.Helper()
		db, err := sql.Open("sqlite", path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { db.Close() })
		if _, err := db.Exec("PRAGMA journal_mode = WAL; CREATE TABLE a (n INTEGER)"); err != nil {
			t.Fatal(err)
		}
		reader, err := db.Conn(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		defer reader.Close()
		if _, err := reader.ExecContext(t.Context(), "PRAGMA read_uncommitted = 1"); err != nil {
			t.Fatal(err)
		}
		tx, err := db.Begin()
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback()
		if _, err := tx.Exec("INSERT INTO a VALUES (1)"); err != nil {
			t.Fatal(err)
		}
		n := 0
		if err := reader.QueryRowContext(t.Context(), "SELECT COUNT(*) FROM a").Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n == 1
	}
	if sees(filepath.Join(t.TempDir(), "before.db")) {
		t.Fatal("connections share a cache before it is asked for, so this tests nothing")
	}
	OneCache()
	if !sees(filepath.Join(t.TempDir(), "after.db")) {
		t.Error("two connections have a cache each")
	}
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "kept.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	exec := func(query string) {
		t.Helper()
		if _, err := db.Exec(query); err != nil {
			t.Fatalf("%s: %v", query, err)
		}
	}
	exec("PRAGMA journal_mode = WAL; CREATE TABLE a (n INTEGER); INSERT INTO a VALUES (1)")
	k := Keep(t, db)
	for range 2 {
		exec("INSERT INTO a VALUES (2)")
		if now := k.Changed(); now != "+ a 2\n" {
			t.Errorf("a row was written, and it says %q changed", now)
		}
		k.Back()
		if now := k.Changed(); now != "" {
			t.Errorf("gone back, it still says %q", now)
		}
	}
}

// TestADatabaseIsWatchedWhileTheProgramAsksIt: the round of a sender, say, goes on beside the test
// and looks at the pool as it likes. Whatever is set in the pool without its knowing is a data
// race, which the race detector tells of here.
func TestADatabaseIsWatchedWhileTheProgramAsksIt(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "own.db")
	if err := dbconn.Create(path); err != nil {
		t.Fatal(err)
	}
	db, _, err := dbconn.OpenFile(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if _, err := db.Exec("CREATE TABLE a (n INTEGER)"); err != nil {
		t.Fatal(err)
	}
	began, over, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		close(began)
		for {
			select {
			case <-over:
				return
			default:
				dbconn.Queued(db) // which each thing that is asked of a store begins with
			}
		}
	}()
	<-began
	for range 3 {
		Watch(t, db).During(func(int) bool { return true }, func() {
			var n int
			if err := db.QueryRow("SELECT COUNT(*) FROM a").Scan(&n); err == nil || !strings.Contains(err.Error(), Word) {
				t.Errorf("while the program asks too, a query of the test is answered %d, %v, want it refused", n, err)
			}
		})
	}
	close(over)
	<-done
}

func TestEachRefusesEveryQueryInTurn(t *testing.T) {
	t.Parallel()
	db, do := asks(t)
	q := Watch(t, db)

	var last []bool
	var got [][]bool
	var said []string
	n := q.Each(t, func() { last = do() }, func(refused string) {
		got, said = append(got, last), append(said, refused)
	})
	want := [][]bool{
		{false, false, false}, {false, true, true},
		{true, false, false}, {true, false, true},
		{true, true, false}, {true, true, false},
	}
	if n != 3 || !slices.EqualFunc(got, want, slices.Equal) {
		t.Errorf("%d queries, answered %v, want 3, and %v", n, got, want)
	}
	if len(said) != 6 || said[2] != "with query 2 refused and all after it" || said[3] != "with query 2 refused" {
		t.Errorf("the times are told as %q", said)
	}
	if !slices.Equal(last, []bool{true, true, true}) {
		t.Errorf("the last time answered %v, want all: nothing was left to refuse", last)
	}
}

func TestOnlyTheWatchedDatabaseIsRefused(t *testing.T) {
	t.Parallel()
	db, do := asks(t)
	_, others := asks(t)
	q := Watch(t, db)
	all := func(int) bool { return true }
	var here, there []bool
	if n := q.During(all, func() { here, there = do(), others() }); n != 3 {
		t.Errorf("%d queries are counted, want the 3 of its own database", n)
	}
	if slices.Contains(here, true) || slices.Contains(there, false) {
		t.Errorf("answered here %v and in another data file %v, want none and all", here, there)
	}
	var own []bool
	if n := q.During(all, func() { q.Unwatched(func() { own = do() }); here = do() }); n != 3 || slices.Contains(own, false) || slices.Contains(here, true) {
		t.Errorf("%d queries are counted, the test's own answered %v, those after it %v, want 3, all and none", n, own, here)
	}
	if after := do(); slices.Contains(after, false) {
		t.Errorf("a query is still refused afterwards: %v", after)
	}
	if path, _, _ := sqlfile.Parse(NewFile(t)); path == "" {
		t.Error("the address of a new data file has no path in it")
	}
}

// TestWhatGoesOnBesideARequestIsLeftOut, once a test says so: it comes before one query of the
// request or after another, as it happens.
func TestWhatGoesOnBesideARequestIsLeftOut(t *testing.T) {
	t.Parallel()
	db, do := asks(t)
	q := Watch(t, db)
	work := new(underway.Work)
	var beside []bool
	request := func() {
		work.Go("a note", func() { beside = do() })
		if left := work.Wait(t.Context()); len(left) > 0 {
			t.Fatal(left)
		}
	}
	all := func(int) bool { return true }
	if n := q.During(all, request); n != 3 || slices.Contains(beside, true) {
		t.Errorf("%d queries beside a request are counted, answered %v; want 3 and none", n, beside)
	}
	q.OfTheRequestAlone()
	var own []bool
	if n := q.During(all, func() { request(); own = do() }); n != 3 || slices.Contains(beside, false) || slices.Contains(own, true) {
		t.Errorf("%d queries are counted, beside it they are answered %v and its own %v; want 3, all and none", n, beside, own)
	}
}

// TestARoundIsNoneOfWhatIsAsked: a round goes by the clock, so that whatever is measured meets one
// now and then. What a request leaves to the background is still counted.
func TestARoundIsNoneOfWhatIsAsked(t *testing.T) {
	t.Parallel()
	db, do := asks(t)
	work := new(underway.Work)
	var refused atomic.Int32
	rounds := make(chan struct{}, 1000)
	work.Whenever("", time.Millisecond, nil, func() {
		if slices.Contains(do(), false) {
			refused.Add(1)
		}
		select {
		case rounds <- struct{}{}:
		default:
		}
	})
	defer func() { // before the database is closed
		work.Stop()
		if left := work.Wait(t.Context()); len(left) > 0 {
			t.Errorf("under way are %v", left)
		}
	}()
	meets := func() { // two that end: one of them began since
		for len(rounds) > 0 {
			<-rounds
		}
		for range 2 {
			<-rounds
		}
	}
	q := Watch(t, db)
	all := func(int) bool { return true }
	left := make(chan struct{})
	n := q.During(all, func() {
		meets()
		do()
		work.Go("", func() { defer close(left); do() })
		<-left
		meets()
	})
	if n != 6 || refused.Load() != 0 {
		t.Errorf("%d queries are counted, and %d rounds refused; want the 6 of the request and what it left, and none", n, refused.Load())
	}
	if n := q.Each(t, func() { do(); meets() }, func(string) {}); n != 3 || refused.Load() != 0 {
		t.Errorf("a sweep counts %d queries, and refuses %d rounds; want 3 and none", n, refused.Load())
	}
	q.WithWhatIsLeft()
	if n := q.During(all, meets); n < 3 || refused.Load() == 0 {
		t.Errorf("asked for, %d queries of rounds are counted, and %d rounds refused", n, refused.Load())
	}
}

// aStep is the data of a message with one step, which asks as the step begins.
type aStep struct {
	steps.Data
	claims func()
}

func (aStep) Runs(string) ([]store.Run, error) {
	return []store.Run{{ID: "r", State: store.RunWaits, Kind: store.StepEmail}}, nil
}

func (a aStep) ClaimRun(string, time.Time) (run store.Run, sub store.Submission, mine bool, err error) {
	a.claims()
	return run, sub, false, nil
}

// TestTheStepsOfAMessageAreBesideTheRequest that let it in: a sweep of that refuses none of theirs.
func TestTheStepsOfAMessageAreBesideTheRequest(t *testing.T) {
	t.Parallel()
	db, do := asks(t)
	q := Watch(t, db)
	var claimed, refused atomic.Int32
	r := &steps.Runner{Work: new(underway.Work), Data: aStep{claims: func() {
		claimed.Add(1)
		if slices.Contains(do(), false) {
			refused.Add(1)
		}
	}}}
	n := q.Each(t, func() {
		do()
		r.Message("m")
		if left := r.Work.Wait(t.Context()); len(left) > 0 {
			t.Errorf("under way are %v", left)
		}
	}, func(string) {})
	if n != 3 || claimed.Load() != 7 || refused.Load() != 0 {
		t.Errorf("a sweep counts %d queries, and refuses those of %d of %d steps; want 3, and none of 7", n, refused.Load(), claimed.Load())
	}
}

// TestItSaysWhoAsked: each query that was counted has its asker, and one that was not has none.
func TestItSaysWhoAsked(t *testing.T) {
	t.Parallel()
	db, do := asks(t)
	q := Watch(t, db)
	work := new(underway.Work)
	request := func() {
		work.Go("a note", func() { do() })
		if left := work.Wait(t.Context()); len(left) > 0 {
			t.Fatal(left)
		}
		do()
	}
	n := q.During(nil, request)
	who := q.Who()
	if len(who) != n || n != 6 {
		t.Fatalf("%d queries were counted, and these asked: %q; want 6 of both", n, who)
	}
	for i, one := range who {
		if beside := strings.HasSuffix(one, ", beside the request"); !strings.HasPrefix(one, "internal/dbfail.asks") || !strings.Contains(one, "dbfail_test.go:") || beside != (i < 3) {
			t.Errorf("query %d was asked by %q, want what asks() gives with its line, and the first three beside the request", i+1, one)
		}
	}
	q.OfTheRequestAlone()
	if n := q.During(nil, request); n != 3 || len(q.Who()) != 3 || strings.Contains(strings.Join(q.Who(), " "), "beside") {
		t.Errorf("of the request alone %d are counted, asked by %q; want its own 3", n, q.Who())
	}
	if q.During(nil, func() {}); len(q.Who()) != 0 {
		t.Errorf("nothing was asked, and it is said to be by %q", q.Who())
	}
}

// TestTheFirstQueryOfOneWhoAsksIsRefused, whatever others ask beside it, and no other query.
func TestTheFirstQueryOfOneWhoAsksIsRefused(t *testing.T) {
	t.Parallel()
	db, do := asks(t)
	q := Watch(t, db)
	work := new(underway.Work)
	var beside, own []bool
	request := func() {
		work.Go("a note", func() { beside = do() })
		if left := work.Wait(t.Context()); len(left) > 0 {
			t.Fatal(left)
		}
		own = append(do(), do()...)
	}
	q.During(nil, request)
	who := q.Who()[3] // of all its own, after the three beside it
	if !q.Without(who, request) || slices.Contains(beside, false) || !slices.Equal(own, []bool{false, true, true, true, true, true}) {
		t.Errorf("without the query of %s those beside are answered %v and its own %v; want all, and its own but for the first", who, beside, own)
	}
	if q.Without("nobody", request) || slices.Contains(own, false) {
		t.Errorf("without a query that nobody asks one is refused: %v", own)
	}
}

// TestASweepIsOfTheRequestAlone: what goes on beside a request comes at another place each time.
// Were it counted, a query of the request would now and then never be the one that is refused.
func TestASweepIsOfTheRequestAlone(t *testing.T) {
	t.Parallel()
	for what, sweep := range map[string]struct {
		each func(q *Queries, do func(), check func(string)) int
		want [][]bool // how the request is answered each time
	}{
		"with all after it, and alone": {func(q *Queries, do func(), check func(string)) int { return q.Each(t, do, check) }, [][]bool{
			{false, false, false}, {false, true, true},
			{true, false, false}, {true, false, true},
			{true, true, false}, {true, true, false},
		}},
		"alone": {func(q *Queries, do func(), check func(string)) int { return q.EachAloneOf(t, 0, 1, do, check) }, [][]bool{
			{false, true, true}, {true, false, true}, {true, true, false},
		}},
	} {
		db, do := asks(t)
		q := Watch(t, db)
		work := new(underway.Work)
		var own, beside []bool
		var got [][]bool
		times := 0
		n := sweep.each(q, func() {
			own = nil
			before := times%2 == 0 // the note comes first, or last
			if times++; !before {
				own = do()
			}
			work.Go("a note", func() { beside = do() })
			if left := work.Wait(t.Context()); len(left) > 0 {
				t.Fatal(left)
			}
			if before {
				own = do()
			}
			if slices.Contains(beside, false) {
				t.Errorf("%s: what goes on beside the request is refused: %v", what, beside)
			}
		}, func(string) { got = append(got, own) })
		if n != 3 || !slices.EqualFunc(got, sweep.want, slices.Equal) {
			t.Errorf("%s: %d queries, answered %v; want the 3 of the request, and %v", what, n, got, sweep.want)
		}
		// A sweep changes nothing for what comes after it.
		if n := q.During(nil, func() { work.Go("a note", func() { do() }); work.Wait(t.Context()) }); n != 3 {
			t.Errorf("%s: after it %d queries of a note are counted, want 3", what, n)
		}
	}
}

// TestAQueryThatHadToWaitIsCounted: an organization's database has at most two connections.
// While a round in the background has the one that is free, a request waits for it, and would be
// given that very connection: none is opened for its query, so none could be refused.
func TestAQueryThatHadToWaitIsCounted(t *testing.T) {
	t.Parallel()
	db, do := asks(t)
	db.SetMaxOpenConns(2)
	q := Watch(t, db)
	work := new(underway.Work)
	var got [][]bool
	var own []bool
	n := q.EachAloneOf(t, 0, 1, func() {
		before, has, done := db.Stats().WaitCount, make(chan struct{}), make(chan struct{})
		work.Go("a round", func() {
			conn, err := db.Conn(t.Context())
			close(has)
			if err != nil {
				t.Error(err)
				return
			}
			defer conn.Close()
			if err := support.Until("the request to wait, or to be done", func() (bool, string, error) {
				select {
				case <-done:
					return true, "", nil
				default:
				}
				waits := db.Stats().WaitCount - before
				return waits > 0, fmt.Sprint(waits, " wait"), nil
			}); err != nil {
				t.Error(err)
			}
		})
		<-has
		own = do()
		close(done)
		if left := work.Wait(t.Context()); len(left) > 0 {
			t.Fatal(left)
		}
	}, func(string) { got = append(got, own) })
	want := [][]bool{{false, true, true}, {true, false, true}, {true, true, false}}
	if n != 3 || !slices.EqualFunc(got, want, slices.Equal) {
		t.Errorf("%d queries, answered %v; want the 3 of the request, and %v", n, got, want)
	}
}

// TestASweepWithWhatIsLeftRefusesThatToo, for a test that says so.
func TestASweepWithWhatIsLeftRefusesThatToo(t *testing.T) {
	t.Parallel()
	db, do := asks(t)
	q := Watch(t, db)
	q.OfTheRequestAlone() // as a helper that many use has it, and what a test says for itself holds
	q.WithWhatIsLeft()
	work := new(underway.Work)
	var beside []bool
	var got [][]bool
	if n := q.EachAloneOf(t, 0, 1, func() {
		do()
		work.Go("a note", func() { beside = do() })
		if left := work.Wait(t.Context()); len(left) > 0 {
			t.Fatal(left)
		}
	}, func(string) { got = append(got, beside) }); n != 6 {
		t.Errorf("%d queries are counted, want the 3 of the request and the 3 beside it", n)
	}
	all := []bool{true, true, true}
	if want := [][]bool{all, all, all, {false, true, true}, {true, false, true}, {true, true, false}}; !slices.EqualFunc(got, want, slices.Equal) {
		t.Errorf("beside the request it is answered %v, want %v", got, want)
	}
}

func TestADatabaseGoesBackToWhatItWas(t *testing.T) {
	t.Parallel()
	db, err := sql.Open("sqlite", NewFile(t)+"&_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	exec := func(query string) {
		t.Helper()
		if _, err := db.Exec(query); err != nil {
			t.Fatalf("%s: %v", query, err)
		}
	}
	// The one that hangs on the other comes first by its name.
	exec("CREATE TABLE people (id TEXT PRIMARY KEY, list TEXT REFERENCES the_lists(id) ON DELETE CASCADE, age INTEGER)")
	exec("CREATE TABLE the_lists (id TEXT PRIMARY KEY)")
	exec("CREATE VIRTUAL TABLE people_fts USING fts5(id)")
	exec("INSERT INTO the_lists VALUES ('a'), ('b')")
	exec("INSERT INTO people VALUES ('ada', 'a', 36), ('eve', 'b', NULL)")
	// The rows themselves, read without the help of what is tested.
	rows := func() (out string) {
		t.Helper()
		err := db.QueryRow(`SELECT (SELECT group_concat(id || list || ifnull(age, '-')) FROM (SELECT * FROM people ORDER BY id))
			|| ' ' || (SELECT group_concat(id) FROM (SELECT * FROM the_lists ORDER BY id))`).Scan(&out)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	const kept = "adaa36,eveb- a,b"
	k := Keep(t, db)
	if now := k.Changed(); now != "" {
		t.Fatalf("nothing was done and it changed:\n%s", now)
	}
	for _, tt := range []struct {
		do    string
		lines []string
	}{
		{"DELETE FROM the_lists WHERE id = 'a'", []string{"- people ada", "- the_lists a"}},
		{"UPDATE people SET age = 37 WHERE id = 'ada'", []string{"+ people ada", "- people ada"}},
		{"INSERT INTO the_lists VALUES ('c')", []string{"+ the_lists c"}},
		{"INSERT INTO the_lists VALUES ('c')", []string{"+ the_lists c"}}, // the same once more
	} {
		exec(tt.do)
		now := k.Changed()
		if n := strings.Count(now, "\n"); n != len(tt.lines) {
			t.Errorf("after %s %d rows differ, want %d:\n%s", tt.do, n, len(tt.lines), now)
		}
		for _, line := range tt.lines {
			if !strings.Contains(now, line) {
				t.Errorf("after %s it does not say %q:\n%s", tt.do, line, now)
			}
		}
		if rows() == kept {
			t.Fatalf("%s does nothing", tt.do)
		}
		for range 2 { // the second time there is nothing to do
			k.Back()
			if now, still := rows(), k.Changed(); now != kept || still != "" {
				t.Errorf("after %s it goes back to %s, want %s; still changed:\n%s", tt.do, now, kept, still)
			}
		}
	}
}

// TestOneTableIsLeftOutAndNoOther: what is written there is not told, also where a line of it reads as one of another.
func TestOneTableIsLeftOutAndNoOther(t *testing.T) {
	t.Parallel()
	db, err := sql.Open("sqlite", NewFile(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	exec := func(query string) {
		t.Helper()
		if _, err := db.Exec(query); err != nil {
			t.Fatalf("%s: %v", query, err)
		}
	}
	exec("CREATE TABLE looks (n TEXT); CREATE TABLE looks_more (n TEXT); INSERT INTO looks VALUES ('1')")
	k := Keep(t, db)
	exec("UPDATE looks SET n = '2' || char(10) || '+ looks_more 9'")
	if now, all := k.ChangedBut("looks"), k.Changed(); now != "" || all == "" {
		t.Errorf("one table was written, and without it %q changed, in all %q", now, all)
	}
	exec("INSERT INTO looks_more VALUES ('3')")
	if now := k.ChangedBut("looks"); now != "+ looks_more 3\n" {
		t.Errorf("another table was written too, and it says %q changed", now)
	}
}

// TestADatabaseThatIsAsItWasIsNotWrittenAgain: a sweep that puts a trigger on and takes it
// off has written, and changed no row. To write every row again would be most of its time.
func TestADatabaseThatIsAsItWasIsNotWrittenAgain(t *testing.T) {
	t.Parallel()
	db, err := sql.Open("sqlite", NewFile(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	exec := func(query string) {
		t.Helper()
		if _, err := db.Exec(query); err != nil {
			t.Fatalf("%s: %v", query, err)
		}
	}
	// A row that is written again gets another number, as SQLite counts them.
	exec("CREATE TABLE a (n INTEGER); INSERT INTO a (rowid, n) VALUES (7, 1), (8, 1)")
	numbers := func() (out string) {
		t.Helper()
		if err := db.QueryRow("SELECT ifnull(group_concat(rowid || '=' || n), '') FROM (SELECT rowid, n FROM a ORDER BY rowid)").Scan(&out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	k := Keep(t, db)
	exec("CREATE TRIGGER zz BEFORE INSERT ON a BEGIN SELECT RAISE(ABORT, 'no'); END; DROP TRIGGER zz")
	k.Back()
	if now := numbers(); now != "7=1,8=1" {
		t.Errorf("no row was changed, and gone back they are %s, want them left alone", now)
	}
	// One of two rows that are alike is a change too.
	exec("DELETE FROM a WHERE rowid = 8")
	k.Back()
	if now := numbers(); now != "1=1,2=1" {
		t.Errorf("one of two rows that are alike was deleted, and gone back they are %s, want both", now)
	}
}

// TestAWriteOfASweepWaitsForNoDisk, on a connection that was open before, and on a new one.
func TestAWriteOfASweepWaitsForNoDisk(t *testing.T) {
	t.Parallel()
	for what, begins := range map[string]func(db *sql.DB){
		"kept":    func(db *sql.DB) { Keep(t, db) },
		"watched": func(db *sql.DB) { Watch(t, db) },
	} {
		db, _ := asks(t)
		other, _ := asks(t)
		begins(db)
		ask := func(db *sql.DB, when string, want int) {
			t.Helper()
			conn, err := db.Conn(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { conn.Close() }) // held until the end, so the next is another
			var synced int
			if err := conn.QueryRowContext(t.Context(), "PRAGMA synchronous").Scan(&synced); err != nil || synced != want {
				t.Errorf("%s, %s: PRAGMA synchronous is %d, %v; want %d", what, when, synced, err, want)
			}
		}
		ask(db, "the first connection", 0)
		ask(db, "one more", 0)
		ask(other, "of another database", 2)
		ask(other, "one more of another database", 2)
	}
}

// TestADatabaseGoesBackPastItsOwnRules: a trigger that refuses an empty table, or writes to
// another one, neither stops it nor changes what is put back, and is there after it.
func TestADatabaseGoesBackPastItsOwnRules(t *testing.T) { // ORG-AC13
	t.Parallel()
	db, err := sql.Open("sqlite", NewFile(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	for _, query := range []string{
		"CREATE TABLE owners (id TEXT PRIMARY KEY)", "CREATE TABLE seen (id TEXT)",
		"INSERT INTO owners VALUES ('ada'), ('omar')",
		"CREATE TRIGGER one_stays BEFORE DELETE ON owners WHEN (SELECT COUNT(*) FROM owners) = 1 BEGIN SELECT RAISE(ABORT, 'the last one'); END",
		"CREATE TRIGGER noted AFTER INSERT ON owners BEGIN INSERT INTO seen VALUES (new.id); END",
	} {
		if _, err := db.Exec(query); err != nil {
			t.Fatalf("%s: %v", query, err)
		}
	}
	k := Keep(t, db)
	if _, err := db.Exec("DELETE FROM owners WHERE id = 'ada'"); err != nil {
		t.Fatal(err)
	}
	k.Back()
	if still := k.Changed(); still != "" {
		t.Errorf("gone back, it is still changed:\n%s", still)
	}
	if _, err := db.Exec("DELETE FROM owners"); err == nil || !strings.Contains(err.Error(), "the last one") {
		t.Errorf("the rule is gone: %v", err)
	}
	if _, err := db.Exec("INSERT INTO owners VALUES ('mia')"); err != nil {
		t.Fatal(err)
	}
	if now := k.Changed(); !strings.Contains(now, "+ seen mia") {
		t.Errorf("the other rule is gone, it changed only:\n%s", now)
	}
}

// noted is a test that only notes what is wrong.
type noted struct {
	testing.TB
	mu   sync.Mutex
	said []string
}

func (n *noted) Errorf(format string, args ...any) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.said = append(n.said, fmt.Sprintf(format, args...))
}

// all is for a test beside which something else is looked at.
func (n *noted) all() []string {
	n.mu.Lock()
	defer n.mu.Unlock()
	return slices.Clone(n.said)
}

// asker has methods that do well, and some that hide trouble.
type asker struct{ db *sql.DB }

func (a *asker) Count() error {
	var n int
	return a.db.QueryRow("SELECT count(*) FROM a").Scan(&n)
}

func (a *asker) Swallows() error { _ = a.Count(); return nil }

func (a *asker) FindsNothing() error {
	if err := a.Count(); err != nil {
		return errors.Join(err, sql.ErrNoRows)
	}
	return nil
}

func (a *asker) Add() error {
	tx, err := a.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	_, one := tx.Exec("INSERT INTO a VALUES (2)")
	_, two := tx.Exec("INSERT INTO b VALUES (2)")
	if err := errors.Join(one, two); err != nil {
		return err
	}
	return tx.Commit()
}

func (a *asker) AddInTwo() error {
	if _, err := a.db.Exec("INSERT INTO a VALUES (2)"); err != nil {
		return err
	}
	_, err := a.db.Exec("INSERT INTO b VALUES (2)")
	return err
}

func (a *asker) Read() error {
	var n int
	return a.db.QueryRow("SELECT n FROM a").Scan(&n)
}

func (a *asker) LeavesOut() error { _ = a.Read(); return nil }

// Of a write that is tried once more: how it ends where it was refused twice, or the first time alone.
func addsAgain(a *asker) error {
	if a.Add() == nil {
		return nil
	}
	return a.Add()
}

func addsAgainAndHidesIt(a *asker) error { _ = addsAgain(a); return nil }

func addsAgainAndSaysTheFirst(a *asker) error {
	first := a.Add()
	if first != nil {
		_ = a.Add()
	}
	return first
}

func isAdded(a *asker) error {
	var n int
	if err := a.db.QueryRow("SELECT count(*) FROM a, b WHERE a.n = 2 AND b.n = 2").Scan(&n); err != nil {
		return err
	}
	if n != 1 {
		return fmt.Errorf("it was added %d times", n)
	}
	return nil
}

// TestASweepNamesEachMethodThatHidesTrouble, and none of the others.
func TestASweepNamesEachMethodThatHidesTrouble(t *testing.T) { // T15-AC2
	t.Parallel()
	refused, half, unreadable := "refused", "half", "unreadable"
	for what, tc := range map[string]struct {
		sweep string
		it    Method[*asker]
		says  string // in what is wrong, "" when nothing is
	}{
		"a read":                            {refused, Method[*asker]{Ask: (*asker).Count}, ""},
		"a write":                           {refused, Method[*asker]{Ask: (*asker).Add, Writes: true}, ""},
		"an error that is swallowed":        {refused, Method[*asker]{Ask: (*asker).Swallows}, "want an error with the reason"},
		"an error that says it isn't there": {refused, Method[*asker]{Ask: (*asker).FindsNothing}, "want an error with the reason"},
		"a write in two steps":              {refused, Method[*asker]{Ask: (*asker).AddInTwo, Writes: true}, "changes this"},
		"a write on the list of reads":      {refused, Method[*asker]{Ask: (*asker).Add}, "on the wrong list"},
		"a read on the list of writes":      {refused, Method[*asker]{Ask: (*asker).Count, Writes: true}, "on the wrong list"},
		"an answer that is another":         {refused, Method[*asker]{Ask: (*asker).Count, Says: errors.New("no")}, "tests something else"},
		"a write that is tried again":       {refused, Method[*asker]{Ask: addsAgain, Writes: true, Again: isAdded}, ""},
		"one that nobody said is":           {refused, Method[*asker]{Ask: addsAgain, Writes: true}, "want an error with the reason"},
		"one that hides that it failed":     {refused, Method[*asker]{Ask: addsAgainAndHidesIt, Writes: true, Again: isAdded}, "answers nil, and it isn't there"},
		"one that is there, and says no":    {refused, Method[*asker]{Ask: addsAgainAndSaysTheFirst, Writes: true, Again: isAdded}, "changes this"},
		"one that is tried once":            {refused, Method[*asker]{Ask: (*asker).Add, Writes: true, Again: isAdded}, "is not tried again"},
		"one that is there before":          {refused, Method[*asker]{Ask: addsAgain, Writes: true, Again: func(*asker) error { return nil }}, "is there before"},
		"a write, half done":                {half, Method[*asker]{Ask: (*asker).Add, Writes: true}, ""},
		"a write in two steps, half done":   {half, Method[*asker]{Ask: (*asker).AddInTwo, Writes: true}, "keeps this"},
		"a value it can't read":             {unreadable, Method[*asker]{Ask: (*asker).Read}, ""},
		"a value that is left out":          {unreadable, Method[*asker]{Ask: (*asker).LeavesOut}, "want an error that is no"},
	} {
		db, err := sql.Open("sqlite", NewFile(t))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { db.Close() })
		if _, err := db.Exec("CREATE TABLE a (n INTEGER); CREATE TABLE b (n INTEGER); INSERT INTO a VALUES (1)"); err != nil {
			t.Fatal(err)
		}
		n, a, all := &noted{TB: t}, &asker{db}, map[string]Method[*asker]{"it": tc.it}
		switch tc.sweep {
		case refused:
			Refused(n, db, a, all)
		case half:
			if tables := Half(n, db, a, all); tables != 1 {
				t.Errorf("%s has %d second tables, want 1", what, tables)
			}
		case unreadable:
			Unreadable(n, db, a, all, map[string][]string{"UPDATE a SET n = 'zz'": {"it"}})
		}
		if said := strings.Join(n.said, "\n"); (tc.says == "") != (said == "") || !strings.Contains(said, tc.says) {
			t.Errorf("T15-AC2 of %s it says %q, want %q", what, said, tc.says)
		}
	}
}

func TestAListOfMethodsIsWhole(t *testing.T) { // T15-AC2
	t.Parallel()
	all := map[string]Method[*asker]{"Count": {}, "Count, again": {}, "Read": {}, "Gone": {}}
	got := Whole(reflect.TypeFor[*asker](), all, map[string]string{
		"Add": "elsewhere", "AddInTwo": "elsewhere", "FindsNothing": "elsewhere", "LeavesOut": "elsewhere", "Read": "twice",
	})
	want := []string{"Read is asked, and elsewhere: twice", "Swallows is not asked", "Gone is asked, and there is none"}
	if !slices.Equal(got, want) {
		t.Errorf("T15-AC2 it says %q, want %q", got, want)
	}
}

// TestThePartsOfAListAreAllOfIt, each entry in one of them, and none much longer than another.
func TestThePartsOfAListAreAllOfIt(t *testing.T) {
	t.Parallel()
	all := map[string]Method[*asker]{}
	for entries := range 11 { // one more each time, from none
		var in []string
		for part := range 3 {
			names := slices.Collect(maps.Keys(Part(all, part, 3)))
			if len(names) < entries/3 || len(names) > entries/3+1 {
				t.Errorf("part %d of a list of %d has %d", part, entries, len(names))
			}
			in = append(in, names...)
		}
		slices.Sort(in)
		if want := slices.Sorted(maps.Keys(all)); !slices.Equal(in, want) {
			t.Errorf("the parts have %q, and the list %q", in, want)
		}
		all[fmt.Sprint("method ", entries)] = Method[*asker]{}
	}
}

// TestWhatDidNotChangeIsNotWrittenAgain, beside what did: only that is put back, with whatever
// hangs on it, and so on, and a trigger stays where nothing is written. To write all of a large
// database for one row of it is most of what a test like these takes.
func TestWhatDidNotChangeIsNotWrittenAgain(t *testing.T) {
	t.Parallel()
	db, err := sql.Open("sqlite", NewFile(t)+"&_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	exec := func(query string) {
		t.Helper()
		if _, err := db.Exec(query); err != nil {
			t.Fatalf("%s: %v", query, err)
		}
	}
	// A row that is written again gets another number, as SQLite counts them.
	exec("CREATE TABLE lists (id TEXT PRIMARY KEY, name TEXT); INSERT INTO lists (rowid, id, name) VALUES (7, 'a', 'A')")
	exec("CREATE TABLE people (id TEXT PRIMARY KEY, list TEXT REFERENCES Lists(id) ON DELETE CASCADE); INSERT INTO people (rowid, id, list) VALUES (7, 'ada', 'a')")
	exec("CREATE TABLE mails (id TEXT PRIMARY KEY, person TEXT REFERENCES people(id) ON DELETE SET NULL); INSERT INTO mails (rowid, id, person) VALUES (7, 'm', 'ada')")
	exec("CREATE TABLE alone (n INTEGER); INSERT INTO alone (rowid, n) VALUES (7, 1)")
	for _, table := range []string{"alone", "mails"} { // rules that no row goes, as the program has some
		exec("CREATE TRIGGER stays_" + table + " BEFORE DELETE ON " + table + " BEGIN SELECT RAISE(ABORT, 'no'); END")
	}
	is := func() (out string) {
		t.Helper()
		if err := db.QueryRow(`SELECT (SELECT rowid || id || name FROM lists) || ' ' || (SELECT rowid || id || list FROM people) || ' ' ||
			(SELECT rowid || id || ifnull(person, '-') FROM mails) || ' ' || (SELECT rowid || '=' || n FROM alone) || ' ' ||
			(SELECT group_concat(name) FROM (SELECT name FROM sqlite_master WHERE type = 'trigger' ORDER BY name))`).Scan(&out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	schema := func() (n int) {
		t.Helper()
		if err := db.QueryRow("PRAGMA schema_version").Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	const rules = " stays_alone,stays_mails"
	k := Keep(t, db)
	for _, tt := range []struct{ do, want string }{
		{"UPDATE alone SET n = 2", "7aA 7adaa 7mada 1=1"},
		{"UPDATE mails SET person = NULL", "7aA 7adaa 1mada 1=1"},
		{"UPDATE lists SET name = 'B'", "1aA 1adaa 1mada 1=1"}, // on which the people hang, and on them the mails
	} {
		exec(tt.do)
		k.Back()
		if now := is(); now != tt.want+rules {
			t.Errorf("after %s it goes back to %q, want %q: what hangs on it written again, and nothing else", tt.do, now, tt.want+rules)
		}
	}
	exec("DROP TRIGGER stays_alone; DROP TRIGGER stays_mails")
	before := schema()
	exec("UPDATE lists SET name = 'B'")
	k.Back()
	if n := schema(); n != before {
		t.Errorf("with no trigger in its way it changes the schema, which everybody reads again then: %d, and it was %d", n, before)
	}
}
