package store

import (
	"database/sql"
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
		if is, err := w.TellCameIn("f2", "", who, always, at); err != nil || is.Many != want {
			t.Errorf("%s is told of %d at %s, %v; want %d", who, is.Many, at.Format(time.DateOnly), err, want)
		}
	}
	note(5, then)
	told("ada", then.AddDate(0, 0, 27), 5)
	told("late", then.AddDate(0, 2, 0), 0)
	note(2, then.AddDate(0, 3, 0))
	told("ada", then.AddDate(0, 3, 0), 2)
	told("late", then.AddDate(0, 3, 0), 2)
}

// always is when somebody joined who was there before anything came in.
func always() (time.Time, error) { return time.Time{}, nil }

// TestWhatCameInBeforeSomebodyJoinedIsNotForThem: whatever they were told of when they were there
// before. When they joined is asked only where there is something to tell, and where it can't be
// read nothing is told, and nothing is used up.
func TestWhatCameInBeforeSomebodyJoinedIsNotForThem(t *testing.T) { // ORG-AC20, ORG-R13
	t.Parallel()
	w := aWorld(t)
	day := func(n int) time.Time { return time.Date(2027, 3, n, 12, 0, 0, 0, time.UTC) }
	asked := 0
	joined := func(n int) func() (time.Time, error) {
		return func() (time.Time, error) { asked++; return day(n), nil }
	}
	in := func(many, on int) {
		t.Helper()
		if err := w.write("note", func(tx *sql.Tx) error { return noteCameIn(tx, "f2", "", many, day(on)) }); err != nil {
			t.Fatal(err)
		}
	}
	told := func(who string, since func() (time.Time, error), on, many, last int) {
		t.Helper()
		want := CameIn{Many: many}
		if many > 0 {
			want.Last = day(last)
		}
		if is, err := w.TellCameIn("f2", "", who, since, day(on)); err != nil || is.Many != want.Many || !is.Last.Equal(want.Last) {
			t.Errorf("ORG-AC20 on March %d %s is told of %v, %v; want %v", on, who, is, err, want)
		}
	}
	told("ada", joined(1), 2, 0, 0)
	if asked != 0 {
		t.Errorf("ORG-AC20 nothing came in, and it was asked %d times when somebody joined", asked)
	}
	in(5, 3)
	in(4, 5)
	told("ben", joined(6), 7, 0, 0)
	told("mia", joined(4), 7, 4, 5) // between the two
	told("jon", joined(2), 7, 9, 5)
	in(2, 9)
	told("ben", joined(6), 10, 2, 9)
	told("ben", joined(6), 10, 0, 0)
	told("jon", joined(8), 10, 2, 9) // told of nine, left, and back before the two
	in(3, 12)
	told("mia", joined(13), 14, 0, 0) // told of four, left, and back after all
	told("jon", joined(8), 14, 3, 12)
	in(1, 15)
	told("mia", joined(13), 16, 1, 15)

	unread := errors.New("unread")
	if is, err := w.TellCameIn("f2", "", "ben", func() (time.Time, error) { return time.Time{}, unread }, day(17)); !errors.Is(err, unread) || is.Many != 0 {
		t.Errorf("ORG-AC20 when ben joined can't be read, and he is told of %v, %v", is, err)
	}
	told("ben", joined(6), 17, 4, 15)
}

// TestTheOldestOfWhatCameIn is of the messages that somebody is told of: of each piece of one
// release, and not of what they were told of before.
func TestTheOldestOfWhatCameIn(t *testing.T) { // ORG-R16, ORG-AC20
	t.Parallel()
	b := inMemoryBox(t)
	told := func(who string, many int, want string) {
		t.Helper()
		is, err := b.TellCameIn("f1", "", who, always, b.now)
		b.must(err)
		if is.Many != many || is.Oldest.UTC().Format(time.DateTime) != want {
			t.Errorf("ORG-R16 %s is told of %d, the oldest from %v; want %d, from %s", who, is.Many, is.Oldest, many, want)
		}
	}
	came := func(when, id string) {
		t.Helper()
		b.now = at(t, when)
		b.must(second(b.TakeSubmission(b.typed(id, "f1"), b.limits(0, 0))))
	}
	came("2027-03-02 08:00:00", "a")
	came("2027-03-03 08:00:00", "b")
	came("2027-03-04 08:00:00", "c")
	came("2027-03-05 08:00:00", "d")
	b.now = at(t, "2027-03-06 08:00:00")
	b.letIn(1) // two pieces, at the same moment
	b.letIn(2)
	told("ada", 2, "2027-03-02 08:00:00")
	b.later()
	b.letIn(3)
	told("ada", 1, "2027-03-04 08:00:00")
	b.later()
	b.letIn(4)
	told("ada", 1, "2027-03-05 08:00:00")
	told("mia", 4, "2027-03-02 08:00:00")

	// What was noted before the oldest was kept says of none when it came.
	b.must(second(b.DB().Exec("UPDATE forms SET came_in = json_remove(came_in, '$.releases[1].oldest') WHERE id = 'f1'")))
	told("jon", 4, "0001-01-01 00:00:00")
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
			is, err := s.TellCameIn("f1", "", "ada", always, time.Now())
			told[n] = is.Many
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

// TestHowManyWereLetInSince, into all forms together, whoever let them in and whoever was told:
// none of before, and sign-ups are no messages.
func TestHowManyWereLetInSince(t *testing.T) { // PAY-AC7, PAY-AC8
	t.Parallel()
	w := inMemoryBox(t)
	at := func(day int) time.Time { return time.Date(2027, 3, day, 12, 0, 0, 0, time.UTC) }
	in := func(form, list string, many, on int) {
		t.Helper()
		if err := w.write("note", func(tx *sql.Tx) error { return noteCameIn(tx, form, list, many, at(on)) }); err != nil {
			t.Fatal(err)
		}
	}
	since := func(day, want int) {
		t.Helper()
		if n, err := w.LetInSince(at(day)); err != nil || n != want {
			t.Errorf("PAY-AC7 since March %d %d were let in, %v; want %d", day, n, err, want)
		}
	}
	since(1, 0)
	in("f1", "", 5, 2)
	in("f2", "", 2, 4)
	in("f1", "", 1, 6)
	in("", "w1", 9, 6)
	since(1, 8)
	since(2, 8) // what came in at that very moment counts
	since(3, 3)
	since(5, 1)
	since(7, 0)

	if _, err := w.DB().Exec("UPDATE forms SET came_in = 'zz' WHERE id = 'f2'"); err != nil {
		t.Fatal(err)
	}
	if _, err := w.LetInSince(at(1)); err == nil {
		t.Error("where the news of a form can't be read, want the error")
	}
	w.Close()
	if _, err := w.LetInSince(at(1)); err == nil {
		t.Error("with no database none were let in, want the error")
	}
}
