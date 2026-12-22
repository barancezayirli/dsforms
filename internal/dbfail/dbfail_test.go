package dbfail

import (
	"database/sql"
	"slices"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/sqlfile"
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
