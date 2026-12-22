package store

import (
	"context"
	"errors"
	"fmt"
	"os"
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

// newQueue makes them. With a limit other than 0 a write waits only so long.
func newQueue(t *testing.T, limit time.Duration) *queue {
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

// waits returns when so many writes wait for their turn.
func (q *queue) waits(n int) {
	q.t.Helper()
	for deadline := time.Now().Add(20 * time.Second); q.s.waiting() != n; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			q.t.Fatalf("F3 after 20 seconds %d writes wait for their turn, want %d", q.s.waiting(), n)
		}
	}
}

// joins begins a write, and returns when it waits behind the others.
func (q *queue) joins(write func() error) <-chan error {
	q.t.Helper()
	behind := q.s.waiting()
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

// theWays are how a write is made: by a statement alone, by one that gives its row
// back, and in a transaction.
func (q *queue) theWays() []func(id string) error {
	return []func(id string) error{
		func(id string) error { return q.form(id)() },
		func(id string) error {
			var back string
			return q.s.DB().QueryRow("INSERT INTO forms (id, name) VALUES (?, 'F') RETURNING id", id).Scan(&back)
		},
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

// TestSlow_AWriteWaitsOnlyOnceForItsTurn is F3: what it waited behind others counts. They
// begin a quarter of the limit apart, so that each is the first for a while before
// its own time is over. If it began to count anew then, it would wait 1.75 times the
// limit.
func TestSlow_AWriteWaitsOnlyOnceForItsTurn(t *testing.T) {
	t.Parallel()
	const limit = 3 * time.Second
	q := newQueue(t, limit)
	ways := q.theWays()
	type ended struct {
		err   error
		after time.Duration
	}
	all := make(chan ended, len(ways))
	next := time.NewTicker(limit / 4)
	defer next.Stop()
	for i, way := range ways {
		q.joins(func() error {
			from := time.Now()
			err := way(fmt.Sprint("late-", i))
			all <- ended{err, time.Since(from)}
			return err
		})
		<-next.C
	}
	for range ways {
		select {
		case e := <-all:
			if e.err == nil {
				t.Error("F3 a write was done while another had the turn")
			}
			if e.after < limit*9/10 || e.after > limit*3/2 {
				t.Errorf("F3 a write was refused after %s, want %s", e.after, limit)
			}
		case <-time.After(20 * time.Second):
			t.Fatal("F3 after 20 seconds a write that may wait 3 has not ended")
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
			var id string
			return s.DB().QueryRow("INSERT INTO forms (id, name) VALUES ('f', 'F') RETURNING id").Scan(&id)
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
			rows, err := s.DB().Query("UPDATE forms SET name = 'G' RETURNING id")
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
	for i, way := range []string{"a statement", "a statement with a row", "a transaction"} {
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
						var id string
						return q.s.DB().QueryRowContext(ctx, insert+" RETURNING id").Scan(&id)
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

// TestAWriteAfterTheFileIsGoneIsRefused is F3: whoever waited while the data file was
// removed, or while another took its name, is not told that it is done.
func TestAWriteAfterTheFileIsGoneIsRefused(t *testing.T) {
	t.Parallel()
	for what, happens := range map[string]func(path string) error{
		"it is removed": os.Remove,
		"another takes its name": func(path string) error {
			another, err := New(path + ".new")
			if err != nil {
				return err
			}
			return errors.Join(another.Close(), os.Rename(path+".new", path))
		},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			q := newQueue(t, 0)
			var seq int
			var name, path string
			if err := q.s.DB().QueryRow("PRAGMA database_list").Scan(&seq, &name, &path); err != nil {
				t.Fatal(err)
			}
			var ended []<-chan error
			for i, way := range q.theWays() {
				ended = append(ended, q.joins(func() error { return way(fmt.Sprint("late-", i)) }))
			}
			if err := happens(path); err != nil {
				t.Fatal(err)
			}
			q.letGo()
			for i, e := range ended {
				if q.ends("a write", e) == nil {
					t.Errorf("F3 write %d was said to be done, in a file that is gone", i+1)
				}
			}
			q.waits(0)
		})
	}
}

// TestInARushNobodyIsRefused is F3: many write at the same moment, and each may wait
// for no longer than 15 times what it takes to write them all one after another on
// this computer, now, or a second if that is less. In a queue the last waits three or
// four times that. Without one, those who had no luck are refused.
func TestInARushNobodyIsRefused(t *testing.T) {
	t.Parallel()
	const many = 300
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
	t.Cleanup(func() { limits.Delete("rush.db") })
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
	refused := 0
	for range many {
		if err := <-all; err != nil {
			refused++
			t.Logf("refused: %v", err)
		}
	}
	t.Logf("%d at once took %s, of the %s each may wait", many, time.Since(began), limit)
	if refused != 0 {
		t.Errorf("F3 %d of %d were refused", refused, many)
	}
	var stored int
	if err := s.DB().QueryRow("SELECT count(*) FROM submissions WHERE id LIKE 'rush-%'").Scan(&stored); err != nil || stored != many-refused {
		t.Errorf("F3 %d are stored, want %d, %v", stored, many-refused, err)
	}
}
