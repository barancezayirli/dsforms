package dbfail

import (
	"database/sql"
	"errors"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// A package whose methods ask a database has every one of them asked in trouble: what the
// data can't give is an error, never an empty list or a zero, and a write that fails is
// not there at all. That takes a list of the methods, and no knowledge of their queries.

// Method is one way to ask a method of W for something.
type Method[W any] struct {
	Ask    func(w W) error
	Writes bool
	Says   error // what it answers when all is well, nil for no error
	Parts  bool  // it sweeps some tables, each by itself: one that can't be swept doesn't keep the others from it
}

// Whole says what the list lacks, and what is on it for nothing. The name of an entry
// begins with the method's, up to a comma. elsewhere is why one is not asked.
func Whole[W any](of reflect.Type, all map[string]Method[W], elsewhere map[string]string) (problems []string) {
	asked := map[string]bool{}
	for name := range all {
		name, _, _ = strings.Cut(name, ",")
		asked[name] = true
	}
	for i := range of.NumMethod() {
		name := of.Method(i).Name
		switch {
		case asked[name] && elsewhere[name] != "":
			problems = append(problems, name+" is asked, and elsewhere: "+elsewhere[name])
		case !asked[name] && elsewhere[name] == "":
			problems = append(problems, name+" is not asked")
		}
		delete(asked, name)
	}
	for _, name := range slices.Sorted(maps.Keys(asked)) {
		problems = append(problems, name+" is asked, and there is none")
	}
	return problems
}

// Refused asks each method with each of its queries refused: it says so with the reason,
// and never that something isn't there. A write leaves everything as it was. db is filled,
// and in a file.
func Refused[W any](t testing.TB, db *sql.DB, w W, all map[string]Method[W]) {
	t.Helper()
	kept := Keep(t, db)
	q := Watch(t, db)
	for _, name := range slices.Sorted(maps.Keys(all)) {
		m := all[name]
		var err error
		q.Each(t, func() { err = m.Ask(w) }, func(refused string) {
			q.Unwatched(func() {
				if err == nil || !strings.Contains(err.Error(), Word) || errors.Is(err, sql.ErrNoRows) {
					t.Errorf("T15-AC2 %s, %s, answers %v; want an error with the reason", name, refused, err)
				}
				changed := kept.Changed()
				if !m.Parts && changed != "" {
					t.Errorf("T15-AC2 %s, %s, changes this:\n%s", name, refused, changed)
				}
				if m.Parts && changed == "" && !strings.Contains(refused, "all after") {
					t.Errorf("T15-AC2 %s, %s, does none of the rest", name, refused)
				}
				kept.Back()
			})
		})
		q.Unwatched(func() {
			changed := kept.Changed()
			if !errors.Is(err, m.Says) || m.Says == nil && err != nil {
				t.Errorf("%s answers %v when all is well, want %v: this tests something else", name, err, m.Says)
			}
			if !m.Writes && changed != "" || m.Writes && m.Says == nil && changed == "" {
				t.Errorf("%s changes this when all is well, so it is on the wrong list, or asked for nothing:\n%s", name, changed)
			}
			kept.Back()
		})
	}
}

// Half has SQLite refuse to change one of the tables that a method writes to, after the
// method has written to another: that is an error with the reason, and nothing of the write
// is there. It returns how many second tables there were.
func Half[W any](t testing.TB, db *sql.DB, w W, all map[string]Method[W]) (half int) {
	t.Helper()
	kept := Keep(t, db)
	do := func(query string) {
		t.Helper()
		if _, err := db.Exec(query); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(all)) {
		m := all[name]
		if !m.Writes || m.Parts {
			continue
		}
		_ = m.Ask(w)
		whole := tablesOf(kept.Changed())
		kept.Back()
		half += max(0, len(whole)-1)
		for _, table := range whole {
			for _, op := range []string{"INSERT", "UPDATE", "DELETE"} {
				do("CREATE TRIGGER zz_" + op + " BEFORE " + op + " ON " + table + " BEGIN SELECT RAISE(ABORT, 'zz-half'); END")
			}
			err := m.Ask(w)
			do("DROP TRIGGER zz_INSERT; DROP TRIGGER zz_UPDATE; DROP TRIGGER zz_DELETE")
			if err == nil || !strings.Contains(err.Error(), "zz-half") {
				t.Errorf("T15-AC2 %s, with no change of %s, answers %v; want an error with the reason", name, table, err)
			}
			if changed := kept.Changed(); changed != "" {
				t.Errorf("T15-AC2 %s, with no change of %s, answers %v and keeps this:\n%s", name, table, err, changed)
			}
			kept.Back()
		}
	}
	return half
}

// tablesOf is where rows are new or gone.
func tablesOf(changed string) []string {
	in := map[string]bool{}
	for line := range strings.Lines(changed) {
		table, _, _ := strings.Cut(line[2:], " ")
		in[table] = true
	}
	return slices.Sorted(maps.Keys(in))
}

// Unreadable has each damage done in turn, a value that its column can't hold in one row
// of several, and asks the methods named beside it: a list that left the row out would be
// shorter without a word, so the answer is an error, and not that nothing is there.
func Unreadable[W any](t testing.TB, db *sql.DB, w W, all map[string]Method[W], damages map[string][]string) {
	t.Helper()
	kept := Keep(t, db)
	for damage, names := range damages {
		if _, err := db.Exec(damage); err != nil {
			t.Fatal(err)
		}
		for _, name := range names {
			m, ok := all[name]
			if !ok {
				t.Fatalf("there is no %s", name)
			}
			if err := m.Ask(w); err == nil || errors.Is(err, sql.ErrNoRows) {
				t.Errorf("T15-AC2 %s after %s answers %v, want an error that is no 'not found'", name, damage, err)
			}
		}
		kept.Back()
	}
}
