package store

import (
	"errors"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/dbfail"
)

// What came in is news for a month (T12 of phase 2): whoever joins much later is not told of
// it, and what comes in after that is counted anew.
func TestWhatCameInIsNewsForAMonth(t *testing.T) { // ORG-AC20
	t.Parallel()
	w := aWorld(t)
	then := time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC)
	note := func(many int, at time.Time) {
		t.Helper()
		tx, err := w.DB().Begin()
		if err != nil {
			t.Fatal(err)
		}
		if err := noteCameIn(tx, "f2", "", many, at); err != nil {
			t.Fatal(err)
		}
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
	}
	told := func(who string, at time.Time, want int) {
		t.Helper()
		if is, err := w.TellCameIn("f2", "", who, at); err != nil || is != want {
			t.Errorf("%s is told of %d at %s, %v; want %d", who, is, at.Format(time.DateOnly), err, want)
		}
	}
	note(5, then)
	told("ada", then.AddDate(0, 0, 27), 5)
	told("late", then.AddDate(0, 2, 0), 0)
	note(2, then.AddDate(0, 3, 0))
	told("ada", then.AddDate(0, 3, 0), 2)
	told("late", then.AddDate(0, 3, 0), 2)
}

// TestTwoTabsAreToldOnce: both ask before either is noted down, and one of them has the news.
func TestTwoTabsAreToldOnce(t *testing.T) { // ORG-AC20
	t.Parallel()
	w := aWorld(t) // where two came in to f1
	var path string
	if err := w.DB().QueryRow("SELECT file FROM pragma_database_list WHERE name = 'main'").Scan(&path); err != nil {
		t.Fatal(err)
	}
	again := func() *Store {
		s, err := New(path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { s.Close() })
		return s
	}
	var told [2]int
	tab := func(n int) func(*Store) error {
		return func(s *Store) (err error) {
			told[n], err = s.TellCameIn("f1", "", "ada", time.Now())
			return err
		}
	}
	if err := errors.Join(dbfail.Together(t, w.Store, again, tab(0), tab(1))...); err != nil {
		t.Fatal(err)
	}
	if told != [2]int{2, 0} && told != [2]int{0, 2} {
		t.Errorf("ORG-AC20 two tabs of one person are told of %d, want 2 in one of them", told)
	}
}
