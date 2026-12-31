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
	"database/sql/driver"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"modernc.org/sqlite"

	"github.com/barancezayirli/formward/internal/astcheck"
	"github.com/barancezayirli/formward/internal/sqlfile"
)

// Word is in what a refused query answers, and nobody should ever be shown it.
const Word = "zz-disk"

var errRefused = errors.New(Word + ": the database can't be read")

// Queries counts what is asked of one database, and refuses the ones it is told
// to. A transaction counts as one: it is refused as a whole.
type Queries struct {
	t testing.TB

	// asks is had by the query that is counted now, while fail is asked about it, and by whoever sets
	// another fail. mu is of all below, and nothing is called with it held.
	asks Turn
	mu   sync.Mutex
	n    int
	fail func(n int) bool
	away bool // the test's own queries are neither counted nor refused
	// Nor is what a request leaves to the background, see OfTheRequestAlone.
	alone bool
	left  bool // a sweep counts it all the same, and everything a round, see WithWhatIsLeft

	who, last []string // who asked those that n counts, and those of the last During

	keeps func(idle int) // how many connections the database keeps, nil for a file alone

	with error // what a refused query answers, when not errRefused

	wait   int   // if set, how many milliseconds a new connection waits for a lock
	waited []int // how many each connection was opened with

	takes             time.Duration // how long each reading takes, see Slowly
	reading, together int           // now, and the most at one moment
}

var watched sync.Map // the path of a data file → its *Queries

// unsynced has the path of each data file whose writes don't wait for the disk.
var unsynced sync.Map

const noSync = "PRAGMA synchronous = OFF"

func init() {
	sqlite.RegisterConnectionHook(func(conn sqlite.ExecQuerierContext, dsn string) error {
		path, _, _ := sqlfile.Parse(dsn) // the store opens a file: address
		path = asSQLiteNamesIt(path)
		if _, ok := unsynced.Load(path); ok {
			if _, err := conn.ExecContext(context.Background(), noSync, nil); err != nil {
				return err
			}
		}
		found, ok := watched.Load(path)
		if !ok {
			return nil
		}
		return found.(*Queries).comes(conn)
	})
}

// comes counts a query as it is given its connection, or refuses it.
func (q *Queries) comes(conn sqlite.ExecQuerierContext) error {
	q.reads()
	who, beside, round := whoAsks()
	counts := func() bool { return !q.away && !(q.alone && beside) && (!round || q.left) }
	q.mu.Lock()
	is := counts()
	q.mu.Unlock()
	if !is { // it waits for nobody, as fail may be what asks it
		return nil
	}
	defer q.asks.Take()()
	q.mu.Lock()
	if !counts() { // any more
		q.mu.Unlock()
		return nil
	}
	q.n++
	q.who = append(q.who, who)
	n, fail := q.n, q.fail
	q.mu.Unlock()
	refused := fail != nil && fail(n)
	q.mu.Lock()
	with, turn := q.with, q.wait
	q.mu.Unlock()
	if refused {
		if with != nil {
			return with
		}
		return errRefused
	}
	wait, err := waitOf(conn)
	q.mu.Lock()
	q.waited = append(q.waited, wait)
	q.mu.Unlock()
	if err == nil && turn != 0 {
		_, err = conn.ExecContext(context.Background(), fmt.Sprint("PRAGMA busy_timeout = ", turn), nil)
	}
	return err
}

// Slowly has each reading of the database take this long from now on, by the clock of whoever reads,
// so that those that are asked for at one moment are seen to be: most is how many there were. A
// write is none, for one waits for the other anyway, and so is what is read within a transaction.
func (q *Queries) Slowly(by time.Duration) (most func() int) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.takes, q.together = by, 0
	return func() int {
		q.mu.Lock()
		defer q.mu.Unlock()
		return q.together
	}
}

// reads lets the time of a reading go by, for Slowly.
func (q *Queries) reads() {
	q.mu.Lock()
	by := q.takes
	if by == 0 || q.away || !isReading() {
		q.mu.Unlock()
		return
	}
	q.reading++
	q.together = max(q.together, q.reading)
	q.mu.Unlock()
	time.Sleep(by)
	q.mu.Lock()
	defer q.mu.Unlock()
	q.reading--
}

// isReading says whether the connection is opened for a question.
func isReading() bool {
	calls := make([]uintptr, 100)
	frames := runtime.CallersFrames(calls[:runtime.Callers(2, calls)])
	for {
		frame, more := frames.Next()
		if frame.Function == "database/sql.(*DB).QueryContext" {
			return true
		}
		if !more {
			return false
		}
	}
}

// waitOf is how many milliseconds a connection waits for a lock before it gives up.
func waitOf(conn sqlite.ExecQuerierContext) (int, error) {
	rows, err := conn.QueryContext(context.Background(), "PRAGMA busy_timeout", nil)
	if err != nil {
		return 0, err
	}
	row := make([]driver.Value, 1)
	if err := errors.Join(rows.Next(row), rows.Close()); err != nil {
		return 0, err
	}
	wait, ok := row[0].(int64)
	if !ok {
		return 0, fmt.Errorf("the wait for a lock is %v", row[0])
	}
	return int(wait), nil
}

func asSQLiteNamesIt(path string) string {
	if whole, err := filepath.EvalSymlinks(path); err == nil {
		return whole
	}
	if folder, err := filepath.EvalSymlinks(filepath.Dir(path)); err == nil { // it is not there yet
		return filepath.Join(folder, filepath.Base(path))
	}
	return path
}

// Unsynced has no write to a database in a file wait until it is on the disk, on the
// connections there are and on every new one. Only a power cut would tell the difference, and
// none of these tests has one: a write that fails, or a program that is killed, leaves the
// same. A sweep writes several times for each thing it asks, and waited for little else.
func Unsynced(t testing.TB, db *sql.DB) {
	t.Helper()
	path := asSQLiteNamesIt(fileOf(t, db))
	unsynced.Store(path, true)
	t.Cleanup(func() { unsynced.Delete(path) })
	for range db.Stats().Idle { // each is held until all are done, so it is another one each time
		conn, err := db.Conn(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		if _, err := conn.ExecContext(context.Background(), noSync); err != nil {
			t.Fatal(err)
		}
	}
}

// fileOf is the path of a database's file.
func fileOf(t testing.TB, db *sql.DB) (path string) {
	t.Helper()
	var seq int
	var name string
	if err := db.QueryRow("PRAGMA database_list").Scan(&seq, &name, &path); err != nil || path == "" {
		t.Fatalf("the path of the data file: %q, %v", path, err)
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
// then on each query opens a connection of its own, which is what can be refused. The program
// may be asking the database all the while, so nothing is set in it but by its own methods.
func Watch(t testing.TB, db *sql.DB) *Queries {
	t.Helper()
	Unsynced(t, db)
	path := fileOf(t, db)
	// One stays open, or closing the last would write the log back each time.
	open, err := db.Conn(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxIdleConns(0)
	// Nor is there a most of them: a query that waits for its turn is given the connection of
	// another one that is done with it, so none is opened that could be refused.
	db.SetMaxOpenConns(0)
	t.Cleanup(func() { _ = open.Close() })
	q := WatchFile(t, path)
	q.keeps = db.SetMaxIdleConns
	return q
}

// WatchFile notes every connection to a data file that may not be there yet, in a
// folder that is. A query on a connection that is kept is not counted.
func WatchFile(t testing.TB, path string) *Queries {
	t.Helper()
	q := &Queries{t: t}
	path = asSQLiteNamesIt(path)
	watched.Store(path, q)
	t.Cleanup(func() { watched.Delete(path) })
	return q
}

// Asked is how many queries there were since the last During began or ended, or
// since the test began to watch.
func (q *Queries) Asked() int {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.n
}

// Begun says whether one of the queries that Asked counts is one of whoever has this in their name, as Who has it.
func (q *Queries) Begun(by string) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	return slices.ContainsFunc(q.who, func(one string) bool { return strings.Contains(one, by) })
}

// Wait has every new connection wait that many milliseconds for its turn to write.
func (q *Queries) Wait(ms int) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.wait = ms
}

// Waits is how many milliseconds each connection was opened with to wait for its
// turn, of those since it was last asked.
func (q *Queries) Waits() []int {
	q.mu.Lock()
	defer q.mu.Unlock()
	defer func() { q.waited = nil }()
	return q.waited
}

// During does one thing while the queries that fail says are refused, counted
// from 1, and returns how many were asked. What the program looks for by the clock meanwhile
// (a round of underway.Work) is not of that one thing, and comes when it comes: it is neither
// counted nor refused, but see WithWhatIsLeft. A nil fail refuses none. Where another refused none
// either, the test fails, unless it looks at how many were asked: it tests less than it says.
func (q *Queries) During(fail func(n int) bool, do func()) int {
	refused := 0
	if says := fail; says != nil {
		fail = func(n int) bool { // which is asked by one query at a time
			is := says(n)
			if is {
				refused++
			}
			return is
		}
	}
	set := func(fail func(n int) bool) int {
		defer q.asks.Take()() // so none is still asked that is not to be any more
		q.mu.Lock()
		defer q.mu.Unlock()
		had := q.n
		q.n, q.fail = 0, fail
		q.last, q.who = q.who, nil
		return had
	}
	set(fail)
	do()
	asked := set(nil)
	if fail != nil && refused == 0 {
		astcheck.Seen(q.t, 0, "what was to be refused", fmt.Sprintf("is none of the %d queries that were asked", asked))
	}
	return asked
}

// Without does one thing while the first query of one who asks, as Who names them, is refused,
// and says whether there was one. Where several ask beside each other, the number of a query
// is another's the next time.
func (q *Queries) Without(who string, do func()) (met bool) {
	q.During(func(int) bool {
		if met || q.who[len(q.who)-1] != who {
			return false
		}
		met = true
		return true
	}, do)
	return met
}

// WithoutAnother does one thing while the first of its queries that isn't in refused is refused, and notes it there. It says
// whether there was one, so that called again and again it refuses each query once. A query is known by who asks, as Who
// names them, and by how many of theirs came before: what goes on beside a request comes at another place each time, and
// the n-th query is another one then.
func (q *Queries) WithoutAnother(refused map[string]bool, do func()) (met bool) {
	seen := map[string]int{}
	q.During(func(int) bool {
		who := q.who[len(q.who)-1]
		seen[who]++
		one := fmt.Sprint(who, ", ", seen[who])
		if met || refused[one] {
			return false
		}
		met, refused[one] = true, true
		return true
	}, do)
	return met
}

// Who is who asked each query that the last During counted, in turn: the function and its line,
// what that did it for, and whether it was beside the request. With it a test says why a number
// is not as wanted.
func (q *Queries) Who() []string {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.last
}

// Unwatched does something of the test's own, such as putting back what was
// changed, whose queries are neither counted nor refused. Meanwhile the database keeps its
// connections as it does in the program: to open one takes longer than most queries.
func (q *Queries) Unwatched(do func()) { q.unwatched(true, do) }

// Watched has the queries counted and refused again within an Unwatched, for a test that mostly asks for
// something in which nothing is refused.
func (q *Queries) Watched(do func()) { q.unwatched(false, do) }

func (q *Queries) unwatched(away bool, do func()) {
	set := func(away bool) (was bool) {
		q.mu.Lock()
		defer q.mu.Unlock()
		was, q.away = q.away, away
		return was
	}
	keeps := func(away bool) {
		if q.keeps == nil {
			return
		}
		if away {
			q.keeps(kept)
		} else {
			q.keeps(0)
		}
	}
	// What is kept is let go before anything is counted again.
	if !away {
		keeps(false)
	}
	was := set(away)
	if away {
		keeps(true)
	}
	defer func() {
		if !was {
			keeps(false)
		}
		set(was)
		if was {
			keeps(true)
		}
	}()
	do()
}

// kept is how many connections a database keeps while nobody watches it.
const kept = 4

// OfTheRequestAlone leaves out what a request begins in the background (underway.Work), such
// as the note of a last use: it goes on beside the request, so that one time it is the third
// query and another time the fifth, and which query is refused would be a matter of chance.
func (q *Queries) OfTheRequestAlone() {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.alone = true
}

// WithWhatIsLeft has a sweep (Each) refuse also what a request begins in the background, for a
// test of what becomes of that, or of a request that waits for some of it, such as for its
// organization's database to be opened. Which query is the n-th is a matter of chance then, so
// what the test asks has to hold for any, and it can't ask for a certain one to be refused. The
// rounds that go by the clock are counted and refused then too, also by During. It takes back
// an OfTheRequestAlone.
func (q *Queries) WithWhatIsLeft() {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.left, q.alone = true, false
}

// sweeps leaves out what goes on beside the request until done is called, unless a test
// asked for it.
func (q *Queries) sweeps() (done func()) {
	q.mu.Lock()
	defer q.mu.Unlock()
	was := q.alone
	q.alone = was || !q.left
	return func() {
		q.mu.Lock()
		defer q.mu.Unlock()
		q.alone = was
	}
}

// whoAsks is who has this connection opened, whether that is something that underway.Work
// does beside whoever began it, and whether it is a round, which no request began. database/sql
// opens one where it is asked for, as long as a database has no limit of connections, and Watch
// takes that away.
func whoAsks() (who string, beside, round bool) {
	const program = "github.com/barancezayirli/formward/"
	steps := 0
	calls := make([]uintptr, 100)
	frames := runtime.CallersFrames(calls[:runtime.Callers(2, calls)])
	for {
		frame, more := frames.Next()
		name, ours := strings.CutPrefix(frame.Function, program)
		file := filepath.Base(frame.File)
		// Neither this file nor what each query goes through says anything.
		silent := !ours || file == "dbfail.go" || strings.HasPrefix(name, "internal/dbconn.")
		// The steps of a message go on in goroutines of their own, which a Work only counts.
		if strings.HasPrefix(name, "internal/underway.(*Work).") || strings.HasPrefix(name, "internal/steps.(*Runner).chain") {
			beside = true
			round = round || name == "internal/underway.(*Work).round"
		}
		if beside { // who asks is known, and only whether it is a round is not
			if !more {
				return who + ", beside the request", true, round
			}
			continue
		}
		switch {
		case silent || steps == 2:
		case steps == 1: // many ask through one that writes or lists for all
			who += ", for "
			fallthrough
		default:
			who += fmt.Sprintf("%s (%s:%d)", name, file, frame.Line)
			steps++
		}
		if !more {
			return who, false, false
		}
	}
}

// most is more than anything in the program asks for, so that what never ends is found. It judges no
// page: a choice of a plan asks 61, and a round that sends eleven owed confirmations at once 85, eight
// for each of them (one is whether our name stands in it).
const most = 100

// Each does one thing again and again, each time with another of its queries
// refused: with all after it, and then alone. It ends when none is left to
// refuse. After every time check is told which one it was. It returns how many
// queries the thing takes when none is refused. What a request leaves to the
// background is none of them, see OfTheRequestAlone and WithWhatIsLeft.
func (q *Queries) Each(t testing.TB, do func(), check func(refused string)) int {
	t.Helper()
	return q.EachOf(t, 0, 1, do, check)
}

// EachOf is one of several parts of Each, counted from 0, which together refuse every query: a
// long one is done in parts side by side, each with a database of its own.
func (q *Queries) EachOf(t testing.TB, part, of int, do func(), check func(refused string)) int {
	t.Helper()
	return q.sweep(t, part, of, []bool{true, false}, do, check)
}

// EachAloneOf is EachOf without the times that refuse all after a query too: half of them, for
// a page that asks a lot.
func (q *Queries) EachAloneOf(t testing.TB, part, of int, do func(), check func(refused string)) int {
	t.Helper()
	return q.sweep(t, part, of, []bool{false}, do, check)
}

// sweep refuses each query in turn, with all after it or not, as onwards says.
func (q *Queries) sweep(t testing.TB, part, of int, onwards []bool, do func(), check func(refused string)) int {
	t.Helper()
	defer q.sweeps()()
	for n := 1 + part; ; n += of {
		for _, on := range onwards {
			asked := q.During(func(at int) bool { return at == n || on && at > n }, do)
			if asked < n {
				if asked == 0 {
					t.Fatal("it asks nothing of the database: this test does not reach it")
				}
				return asked
			}
			if asked > most {
				t.Fatalf("it asks more than %d queries", most)
			}
			which := fmt.Sprintf("with query %d refused", n)
			if on {
				which += " and all after it"
			}
			check(which)
		}
	}
}

// Kept is a database as it was at one moment, to compare with and to go back to.
type Kept struct {
	t      testing.TB
	db     *sql.DB
	tables []string
	hang   map[string][]string // on each table those that refer to it, by their names in small letters
	// aside is a connection that writes nothing, for SQLite to tell it whether
	// another has, and as the answer when the rows were last as they were kept.
	aside *sql.Conn
	as    int64
	last  look
}

// look is what a comparison of all rows found, and the answer SQLite gave before it.
type look struct {
	at      int64
	changed string
	tables  map[string]bool // those with a row that is new, gone, or there another number of times
	lines   []line          // changed, and the table that each line is of
}

type line struct{ table, says string }

const copied = "zz_kept_"

// Keep remembers every row there is now. Tables that SQLite keeps for a search
// are left out: they follow from the others.
func Keep(t testing.TB, db *sql.DB) *Kept {
	t.Helper()
	Unsynced(t, db)
	k := &Kept{t: t, db: db}
	rows, err := db.Query(`SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite!_%' ESCAPE '!'
		AND NOT EXISTS (SELECT 1 FROM sqlite_master v WHERE v.sql LIKE 'CREATE VIRTUAL%'
			AND (sqlite_master.name = v.name OR sqlite_master.name LIKE v.name || '!_%' ESCAPE '!'))
		ORDER BY name`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		k.tables = append(k.tables, name)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	k.hang = map[string][]string{}
	for _, name := range k.tables {
		to, err := db.Query(`SELECT DISTINCT lower("table") FROM pragma_foreign_key_list(?)`, name)
		if err != nil {
			t.Fatal(err)
		}
		for to.Next() {
			var on string
			if err := to.Scan(&on); err != nil {
				t.Fatal(err)
			}
			k.hang[on] = append(k.hang[on], name)
		}
		if err := errors.Join(to.Err(), to.Close()); err != nil {
			t.Fatal(err)
		}
	}
	k.do(func(exec func(string)) {
		for _, name := range k.tables {
			exec(fmt.Sprintf("CREATE TABLE %s%s AS SELECT * FROM %s", copied, name, name))
		}
	})
	path := fileOf(t, db)
	// It has a cache of its own: what one cache shares it does not count.
	own, err := sql.Open("sqlite", sqlfile.Address(path, "mode=ro&cache=private"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { own.Close() })
	if k.aside, err = own.Conn(context.Background()); err != nil {
		t.Fatal(err)
	}
	k.as = k.version()
	return k
}

// version is another number after anybody has written to the database.
func (k *Kept) version() (n int64) {
	k.t.Helper()
	if err := k.aside.QueryRowContext(context.Background(), "PRAGMA data_version").Scan(&n); err != nil {
		k.t.Fatal(err)
	}
	return n
}

// Back puts every row back to where it was. When they are there it does nothing, also when
// something else was written since, such as a trigger of a sweep: a sweep asks far more often
// than it changes, and to write every table again is most of what it costs. So it writes only
// the tables that changed, and those that hang on them, whose rows may go with theirs.
func (k *Kept) Back() {
	k.t.Helper()
	if k.version() == k.as {
		return
	}
	defer func() { k.as = k.version() }()
	touched := map[string]bool{}
	var touch func(name string)
	touch = func(name string) {
		if !touched[name] {
			touched[name] = true
			for _, one := range k.hang[strings.ToLower(name)] {
				touch(one)
			}
		}
	}
	for name := range k.look().tables {
		touch(name)
	}
	if len(touched) == 0 {
		return
	}
	// A rule that the database keeps by a trigger would refuse a table without its rows,
	// or change what is put back. Those that keep a search are needed for it.
	rules := k.rules(touched)
	k.do(func(exec func(string)) {
		exec("PRAGMA defer_foreign_keys = ON")
		for name := range rules {
			exec("DROP TRIGGER " + name)
		}
		written := slices.DeleteFunc(slices.Clone(k.tables), func(name string) bool { return !touched[name] })
		for _, name := range written {
			exec("DELETE FROM " + name)
		}
		for _, name := range written {
			exec(fmt.Sprintf("INSERT INTO %s SELECT * FROM %s%s", name, copied, name))
		}
		for _, name := range slices.Sorted(maps.Keys(rules)) {
			exec(rules[name])
		}
	})
}

// rules is the triggers of these tables that don't write to one SQLite keeps for a search, and
// what makes each. To take one off and put it on again changes the schema, which every
// connection reads anew then.
func (k *Kept) rules(of map[string]bool) map[string]string {
	k.t.Helper()
	var names []string
	for name := range of {
		names = append(names, "'"+strings.ToLower(name)+"'")
	}
	rows, err := k.db.Query(`SELECT name, sql FROM sqlite_master t WHERE type = 'trigger' AND lower(tbl_name) IN (` + strings.Join(names, ", ") + `)
		AND NOT EXISTS (SELECT 1 FROM sqlite_master v WHERE v.sql LIKE 'CREATE VIRTUAL%' AND instr(t.sql, v.name) > 0)`)
	if err != nil {
		k.t.Fatal(err)
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var name, makes string
		if err := rows.Scan(&name, &makes); err != nil {
			k.t.Fatal(err)
		}
		out[name] = makes
	}
	if err := rows.Err(); err != nil {
		k.t.Fatal(err)
	}
	return out
}

func (k *Kept) do(steps func(exec func(string))) {
	k.t.Helper()
	tx, err := k.db.Begin()
	if err != nil {
		k.t.Fatal(err)
	}
	defer tx.Rollback()
	steps(func(query string) {
		if _, err := tx.Exec(query); err != nil {
			k.t.Fatalf("%s: %v", query, err)
		}
	})
	if err := tx.Commit(); err != nil {
		k.t.Fatal(err)
	}
}

// Changed is what the rows are now where they are not as they were: a line for
// each that is new or gone, "" when all is as it was.
func (k *Kept) Changed() string {
	k.t.Helper()
	if k.version() == k.as {
		return ""
	}
	return k.look().changed
}

// ChangedBut is Changed without what is written into one table, which has to be there.
func (k *Kept) ChangedBut(table string) (changed string) {
	k.t.Helper()
	if !slices.Contains(k.tables, table) {
		k.t.Fatalf("there is no table %q to leave out", table)
	}
	if k.Changed() == "" {
		return ""
	}
	for _, one := range k.look().lines {
		if one.table != table {
			changed += one.says
		}
	}
	return changed
}

// look compares every row, once for all who ask until somebody writes again.
func (k *Kept) look() look {
	k.t.Helper()
	at := k.version()
	if k.last.at == at {
		return k.last
	}
	// In one go: each query by itself takes the lock of the file and gives it back.
	k.rows("BEGIN")
	defer k.rows("COMMIT")
	now, counts := look{at: at, tables: map[string]bool{}}, []string{}
	for _, name := range k.tables {
		for sign, query := range map[string]string{
			"+ ": fmt.Sprintf("SELECT * FROM %s EXCEPT SELECT * FROM %s%s", name, copied, name),
			"- ": fmt.Sprintf("SELECT * FROM %s%s EXCEPT SELECT * FROM %s", copied, name, name),
		} {
			for _, row := range k.rows(query) {
				one := line{name, sign + name + " " + row + "\n"}
				now.changed += one.says
				now.lines = append(now.lines, one)
				now.tables[name] = true
			}
		}
		counts = append(counts, fmt.Sprintf("SELECT '%s' WHERE (SELECT COUNT(*) FROM %s) <> (SELECT COUNT(*) FROM %s%s)", name, name, copied, name))
	}
	if len(counts) > 0 {
		for _, name := range k.rows(strings.Join(counts, " UNION ALL ")) {
			now.tables[name] = true
		}
	}
	k.last = now
	return now
}

// rows asks the connection aside: watched, each of these queries would open another one.
func (k *Kept) rows(query string) (out []string) {
	k.t.Helper()
	rows, err := k.aside.QueryContext(context.Background(), query)
	if err != nil {
		k.t.Fatalf("%s: %v", query, err)
	}
	defer rows.Close()
	names, err := rows.Columns()
	if err != nil {
		k.t.Fatal(err)
	}
	for rows.Next() {
		row, into := make([]any, len(names)), make([]any, len(names))
		for i := range row {
			into[i] = &row[i]
		}
		if err := rows.Scan(into...); err != nil {
			k.t.Fatal(err)
		}
		out = append(out, fmt.Sprint(row...))
	}
	if err := rows.Err(); err != nil {
		k.t.Fatal(err)
	}
	return out
}
