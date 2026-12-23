package store

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/sqlfile"
	"modernc.org/sqlite"
)

// SQLite lets one connection write at a time, and the others try again and again:
// who gets the turn is luck, and in a rush some have none until they give up. So
// the writers of one program stand in a queue, and only the first asks SQLite (F3).

// limits are how many milliseconds a write waits for its turn, by data file, where a
// test cannot wait for the half minute of the program. A connection is told when it
// is opened, and holds itself to it.
var limits sync.Map

func init() {
	sqlite.RegisterConnectionHook(func(conn sqlite.ExecQuerierContext, dsn string) error {
		name, _, _ := sqlfile.Parse(dsn)
		limit, ok := limits.Load(filepath.Base(name))
		if !ok {
			return nil
		}
		_, err := conn.ExecContext(context.Background(), fmt.Sprint("PRAGMA busy_timeout = ", limit), nil)
		return err
	})
}

// queue is a store, and another writer beside the program which has the turn until
// it lets go.
type queue struct {
	t     *testing.T
	s     *Store
	letGo func()
}

// newQueue makes them. With a limit other than 0 a write waits only so long. What
// before does is done when nobody has the turn yet.
func newQueue(t *testing.T, limit time.Duration, before ...func(s *Store)) *queue {
	t.Helper()
	path := filepath.Join(t.TempDir(), strings.NewReplacer("/", "-", " ", "-").Replace(t.Name())+".db")
	other, err := New(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { other.Close() })
	if err := other.CreateForm(Form{ID: "f", Name: "F"}); err != nil {
		t.Fatal(err)
	}
	if err := other.CreateHeldSubmission(Submission{ID: "held", FormID: "f", RawData: `{}`}, 8, 6, nil); err != nil {
		t.Fatal(err)
	}
	// Whatever is written notes itself, in the order of the turns.
	for _, do := range []string{
		"CREATE TABLE turns (n INTEGER PRIMARY KEY, id TEXT)",
		"CREATE TRIGGER t1 AFTER INSERT ON forms BEGIN INSERT INTO turns (id) VALUES (NEW.id); END",
		"CREATE TRIGGER t2 AFTER INSERT ON submissions BEGIN INSERT INTO turns (id) VALUES (NEW.id); END",
	} {
		if _, err := other.DB().Exec(do); err != nil {
			t.Fatal(err)
		}
	}
	for _, do := range before {
		do(other)
	}
	if limit != 0 {
		limits.Store(filepath.Base(path), limit.Milliseconds())
		t.Cleanup(func() { limits.Delete(filepath.Base(path)) })
	}
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { // the folder goes when nobody writes any more
		db := s.DB()
		s.Close()
		for deadline := time.Now().Add(20 * time.Second); db.Stats().OpenConnections > 0 && time.Now().Before(deadline); {
			time.Sleep(time.Millisecond)
		}
	})
	turn, err := other.DB().Begin()
	if err != nil {
		t.Fatal(err)
	}
	q := &queue{t: t, s: s, letGo: sync.OnceFunc(func() {
		if err := turn.Rollback(); err != nil {
			t.Error(err)
		}
	})}
	t.Cleanup(q.letGo)
	return q
}

// inLine is how many writes have a place in the queue, the first included. While
// another writer has the turn, all of them wait.
func (q *queue) inLine() int {
	turns := &q.s.pool.turns
	turns.mu.Lock()
	defer turns.mu.Unlock()
	if turns.taken {
		return len(turns.line) + 1
	}
	return len(turns.line)
}

// waits returns when so many writes are in the queue.
func (q *queue) waits(n int) {
	q.t.Helper()
	for deadline := time.Now().Add(20 * time.Second); q.inLine() != n; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			q.t.Fatalf("F3 after 20 seconds %d writes are in the queue, want %d", q.inLine(), n)
		}
	}
}

// joins begins a write, and returns when it waits behind the others.
func (q *queue) joins(write func() error) <-chan error {
	q.t.Helper()
	behind := q.inLine()
	ended := make(chan error, 1)
	go func() { ended <- write() }()
	q.waits(behind + 1)
	return ended
}

// ends is what a write was told, within a time that is less than it may wait.
func (q *queue) ends(what string, ended <-chan error) error {
	q.t.Helper()
	select {
	case err := <-ended:
		return err
	case <-time.After(20 * time.Second):
		q.t.Fatalf("F3 after 20 seconds %s has not ended", what)
		return nil
	}
}

// turns are the ids of what was written, in the order it was.
func (q *queue) turns() (ids []string) {
	q.t.Helper()
	rows, err := q.s.DB().Query("SELECT id FROM turns ORDER BY n")
	if err != nil {
		q.t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			q.t.Fatal(err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		q.t.Fatal(err)
	}
	return ids
}

func (q *queue) form(id string) func() error {
	return func() error { return q.s.CreateForm(Form{ID: id, Name: id}) }
}

// inserted writes a form in a transaction, by a statement that gives its row back.
func (q *queue) inserted(ctx context.Context, id string) error {
	tx, err := q.s.DB().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck // after Commit it does nothing
	if err := tx.QueryRow("INSERT INTO forms (id, name) VALUES (?, 'F') RETURNING id", id).Scan(&id); err != nil {
		return err
	}
	return tx.Commit()
}

// theWays are how a write is made: by a statement alone, and in a transaction, with
// a row it gives back or without. One that gives its row back stands in none without
// a transaction, and the store has none: see TestNoWriteAsksForItsRowOutsideATransaction.
func (q *queue) theWays() []func(id string) error {
	return []func(id string) error{
		func(id string) error { return q.form(id)() },
		func(id string) error { return q.inserted(q.t.Context(), id) },
		func(id string) error {
			return q.s.CreateHeldSubmission(Submission{ID: id, FormID: "f", RawData: `{}`}, 8, 6, nil)
		},
	}
}

// TestWritersHaveTheirTurnInTheOrderTheyCame is F3.
func TestWritersHaveTheirTurnInTheOrderTheyCame(t *testing.T) {
	t.Parallel()
	q := newQueue(t, 0)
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

// TestPeopleAndMessagesStandInOneQueue: a file has one queue of writers, whoever writes.
// With one for people beside it, a sign-in in a rush of messages would ask SQLite at the
// same moment as a message, and luck would say who is refused.
func TestPeopleAndMessagesStandInOneQueue(t *testing.T) { // ORG-AC29
	t.Parallel()
	var laptop string
	q := newQueue(t, 0, func(s *Store) {
		u, err := s.GetUserByUsername("admin")
		if err != nil {
			t.Fatal(err)
		}
		_, token, err := s.CreateAPIToken(u.ID, "laptop", []string{"read"}, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		laptop = token.ID
		for _, do := range []string{
			"CREATE TRIGGER p1 AFTER INSERT ON sessions BEGIN INSERT INTO turns (id) VALUES ('a sign-in'); END",
			"CREATE TRIGGER p2 AFTER UPDATE OF last_used_at ON api_tokens BEGIN INSERT INTO turns (id) VALUES ('a use of ' || NEW.name); END",
			"CREATE TRIGGER p3 AFTER INSERT ON api_tokens BEGIN INSERT INTO turns (id) VALUES ('a token for ' || NEW.name); END",
			"CREATE TRIGGER p4 AFTER INSERT ON oauth_clients BEGIN INSERT INTO turns (id) VALUES ('the app ' || NEW.name); END",
			"CREATE TRIGGER p5 AFTER INSERT ON users BEGIN INSERT INTO turns (id) VALUES ('the person ' || NEW.username); END",
			"CREATE TRIGGER p6 AFTER UPDATE OF password ON users BEGIN INSERT INTO turns (id) VALUES ('a new password'); END",
		} {
			if _, err := s.DB().Exec(do); err != nil {
				t.Fatal(err)
			}
		}
	})
	u, err := q.s.CheckPassword("admin", "admin") // it only reads, so it doesn't wait
	if err != nil {
		t.Fatal(err)
	}
	var want []string
	var ended []<-chan error
	for _, w := range []struct {
		note  string
		write func() error
	}{
		{"a sign-in", func() error { return second(q.s.CreateSession(u, time.Hour)) }},
		{"a use of laptop", func() error { q.s.TouchAPITokenLater(laptop); return nil }},
		{"a token for phone", func() error { return third(q.s.CreateAPIToken(u.ID, "phone", []string{"read"}, nil, 0)) }},
		{"the app Assistant", func() error {
			return second(q.s.CreateOAuthClient("Assistant", []string{"https://app.example/back"}, []string{"authorization_code"}))
		}},
		{"the person ada", func() error { return q.s.CreateUser("ada", "a long password") }},
		{"a new password", func() error { return q.s.UpdatePassword(u.ID, "a long password") }},
	} {
		message := fmt.Sprint("message ", len(want))
		for _, one := range []struct {
			note  string
			write func() error
		}{{w.note, w.write}, {message, func() error {
			return q.s.CreateSubmission(Submission{ID: message, FormID: "f", RawData: `{}`})
		}}} {
			want = append(want, one.note)
			ended = append(ended, q.joins(one.write))
		}
	}
	q.letGo()
	for i, e := range ended {
		if err := q.ends(want[i], e); err != nil {
			t.Errorf("ORG-AC29 %s was refused: %v", want[i], err)
		}
	}
	// The last is a message, so whatever came before it is over too.
	if got := q.turns(); !slices.Equal(got, want) {
		t.Errorf("ORG-AC29 the turns were\n%q, want\n%q", got, want)
	}
}

// TestAWriteWaitsOnlyOnceForItsTurn is F3: what it waited behind others counts, so
// SQLite is given what is left of its limit and no more. Each write notes what it was
// given. The test knows from its own clock how long each waited at least and at most,
// so it holds on a computer of any speed.
func TestAWriteWaitsOnlyOnceForItsTurn(t *testing.T) {
	t.Parallel()
	const limit = 30 * time.Second // the program's own
	const note = "INSERT INTO forms (id, name) SELECT ?, timeout FROM pragma_busy_timeout"
	q := newQueue(t, 0)
	ways := []func(id string) error{
		func(id string) error { _, err := q.s.DB().Exec(note, id); return err },
		func(id string) error {
			tx, err := q.s.DB().Begin()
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
		f, err := q.s.GetForm(id)
		if err != nil {
			t.Fatal(err)
		}
		n, err := time.ParseDuration(f.Name + "ms")
		if err != nil {
			t.Fatal(err)
		}
		return n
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
	q := newQueue(t, limit)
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
	if err := q.ends("a write after that", q.now(q.form("next"))); err != nil {
		t.Errorf("F3 a write after the others gave up was refused: %v", err)
	}
	if got := q.turns(); !slices.Equal(got, []string{"next"}) {
		t.Errorf("F3 these were written: %q, want only the last", got)
	}
}

// TestAMessageIsRestoredInItsTurn is F3: it is a write that gives its row back, and
// stands in the queue like any other.
func TestAMessageIsRestoredInItsTurn(t *testing.T) {
	t.Parallel()
	q := newQueue(t, 0)
	first := q.joins(q.form("first"))
	var got Submission
	restored := q.joins(func() (err error) { got, err = q.s.RestoreSubmission("held"); return err })
	q.letGo()
	for what, ended := range map[string]<-chan error{"the write before it": first, "the restoring": restored} {
		if err := q.ends(what, ended); err != nil {
			t.Fatalf("F3 %s: %v", what, err)
		}
	}
	if got.ID != "held" || got.FormID != "f" || got.IsHeld {
		t.Errorf("F3 it gives back %+v", got)
	}
	if _, err := q.s.RestoreSubmission("held"); !errors.Is(err, ErrNotFound) || errors.Is(err, ErrSubmissionGone) {
		t.Errorf("F3 restored a second time it says %v", err)
	}
	q.waits(0)
}

// now begins a write that need not wait.
func (q *queue) now(write func() error) <-chan error {
	ended := make(chan error, 1)
	go func() { ended <- write() }()
	return ended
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
	for why, fails := range map[string]func(s *Store) error{
		"it is refused by the database": func(s *Store) error { return s.CreateForm(Form{ID: "f", Name: "a second one"}) },
		"it is refused, and would give a row back": func(s *Store) error {
			return (&queue{s: s}).inserted(context.Background(), "f")
		},
		"it is refused in a transaction": func(s *Store) error {
			return s.CreateHeldSubmission(Submission{ID: "x", FormID: "nowhere", RawData: `{}`}, 8, 6, nil)
		},
		"it is refused when it is committed": func(s *Store) error {
			tx, err := s.DB().Begin()
			if err != nil {
				return err
			}
			if _, err := tx.Exec("PRAGMA defer_foreign_keys = 1"); err != nil {
				return err
			}
			if _, err := tx.Exec("INSERT INTO submissions (id, form_id, data) VALUES ('x', 'nowhere', '{}')"); err != nil {
				return err
			}
			return tx.Commit()
		},
		"it changes its mind": func(s *Store) error {
			tx, err := s.DB().Begin()
			if err != nil {
				return err
			}
			return errors.Join(errors.New("no"), tx.Rollback())
		},
		"it panics in a transaction": func(s *Store) error {
			tx, err := s.DB().Begin()
			if err != nil {
				return err
			}
			defer tx.Rollback() //nolint:errcheck // it panics
			panic("in the middle")
		},
		"it panics over the row it gets back": func(s *Store) error {
			tx, err := s.DB().Begin()
			if err != nil {
				return err
			}
			defer tx.Rollback() //nolint:errcheck // it panics
			rows, err := tx.Query("UPDATE forms SET name = 'G' RETURNING id")
			if err != nil {
				return err
			}
			defer rows.Close()
			panic(fmt.Sprint("at the first row: ", rows.Next()))
		},
	} {
		t.Run(why, func(t *testing.T) {
			t.Parallel()
			q := newQueue(t, 0)
			first := q.joins(func() error { return recovered(func() error { return fails(q.s) }) })
			second := q.joins(q.form("second"))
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
				q := newQueue(t, 0)
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				cancelled := func() error {
					const insert = "INSERT INTO forms (id, name) VALUES ('cancelled', 'F')"
					switch i {
					case 0:
						_, err := q.s.DB().ExecContext(ctx, insert)
						return err
					case 1:
						return q.inserted(ctx, "cancelled")
					}
					tx, err := q.s.DB().BeginTx(ctx, nil)
					if err != nil {
						return err
					}
					defer tx.Rollback() //nolint:errcheck // after Commit it does nothing
					if _, err := tx.Exec(insert); err != nil {
						return err
					}
					return tx.Commit()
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
					stay = append(stay, q.joins(q.form(id)))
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
				if place == 0 {
					if err := q.ends("a cancelled write", leaves); err == nil {
						want = append([]string{"cancelled"}, want...) // it was done before it was heard
					}
				}
				if got := q.turns(); !slices.Equal(got, want) {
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
	q := newQueue(t, 0)
	var ended []<-chan error
	for i := range 5 {
		ended = append(ended, q.joins(q.form(fmt.Sprint("write-", i))))
	}
	for what, read := range map[string]func() error{
		"a list": func() error { _, err := q.s.ListForms(AllForms()); return err },
		"a page of held messages": func() error {
			_, err := q.s.HeldSubmissions(AllForms(), 10, 0)
			return err
		},
		"a search":   func() error { _, err := q.s.SearchSubmissions("word", AllForms(), 10); return err },
		"one person": func() error { _, err := q.s.GetUserByUsername("admin"); return err },
		"a WITH": func() error {
			var n int
			return q.s.DB().QueryRow("WITH all_forms AS (SELECT id FROM forms) SELECT count(*) FROM all_forms").Scan(&n)
		},
		"a question on several lines": func() error {
			var n int
			return q.s.DB().QueryRow("\n\t\t-- how many\n\t\tSELECT\n\t\t\tcount(*)\n\t\tFROM forms").Scan(&n)
		},
		"a health check": func() error { var n int; return q.s.DB().QueryRow("SELECT 1").Scan(&n) },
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
	path := filepath.Join(t.TempDir(), "rush.db")
	message := func(s *Store, id string) error {
		return s.CreateSubmission(Submission{ID: id, FormID: "f", RawData: `{"message":"text"}`})
	}
	one, err := New(path)
	if err != nil {
		t.Fatal(err)
	}
	defer one.Close()
	if err := one.CreateForm(Form{ID: "f", Name: "F"}); err != nil {
		t.Fatal(err)
	}
	began := time.Now()
	for i := range many {
		if err := message(one, fmt.Sprint("one-", i)); err != nil {
			t.Fatal(err)
		}
	}
	limit := max(15*time.Since(began), time.Second)

	limits.Store("rush.db", limit.Milliseconds())
	defer limits.Delete("rush.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	start, all := make(chan struct{}), make(chan error, many)
	for i := range many {
		go func() {
			<-start
			all <- message(s, fmt.Sprint("rush-", i))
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
	if err := s.DB().QueryRow("SELECT count(*) FROM submissions WHERE id LIKE 'rush-%'").Scan(&stored); err != nil || stored != many-refused {
		t.Fatalf("F3 %d are stored, want %d, %v", stored, many-refused, err)
	}
	return refused
}
