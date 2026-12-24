package store

import (
	"testing"
	"time"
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
