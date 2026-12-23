package dirstate

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestAdviceIsFollowedToTheWord holds the reader of messages to what the tests
// that use it rely on: each way is read, in order, and nothing is guessed.
func TestAdviceIsFollowedToTheWord(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		said      string
		movedBack bool
		want      string
	}{
		{"/d/x is missing.\nMove /d/x.rollback back to /d/x. Leave /d/x-wal where it is.", false,
			"[move /d/x.rollback /d/x|leave /d/x-wal ]"},
		{"If none is, move /d/x.rollback back to /d/x and /d/x.rollback-wal back to /d/x-wal, and start again.", false,
			"[move /d/x.rollback /d/x|move /d/x.rollback-wal /d/x-wal]"},
		{"Move /d/a-wal to /d/b-wal, or to another folder if you do not need it.", false,
			"[move /d/a-wal /d/b-wal] or [move /d/a-wal ]"},
		{"Move /d/a.rollback back to /d/a, /d/b.rollback back to /d/b and /d/c.rollback back to /d/c.", false,
			"[move /d/a.rollback /d/a|move /d/b.rollback /d/b|move /d/c.rollback /d/c]"},
		{"Move /d/a, /d/b and /d/c to another folder.", false, "[move /d/a |move /d/b |move /d/c ]"},
		{"Put /d/x back and start again,\nor move /d/x-wal to another folder if you do not need it.", false,
			"[put /d/x ] or [move /d/x-wal ]"},
		{"If you moved /d/r back to /d/x, move /d/r-wal to /d/x-wal. If not, move /d/r-wal to another folder.", true, "[move /d/r-wal /d/x-wal]"},
		{"If you moved /d/r back to /d/x, move /d/r-wal to /d/x-wal. If not, move /d/r-wal to another folder.", false, "[move /d/r-wal ]"},
		{"To use /d/a, set DB_PATH to it.\nTo use /d/b, move /d/b.rollback back to /d/b and set DB_PATH to /d/b.", false,
			"/d/a[set /d/a ] or /d/b[move /d/b.rollback /d/b|set /d/b ]"},
		{"To use /d/a, move /d/a.rollback back to /d/a and set DB_PATH to it. Leave /d/a-wal where it is.", false,
			"/d/a[move /d/a.rollback /d/a|set /d/a |leave /d/a-wal ]"},
		{"Found both /d/a and /d/b. Set DB_PATH to the one to use.\n/d/a: 3 bytes.", false, "/d/a[set /d/a ] or /d/b[set /d/b ]"},
	} {
		var got []string
		for _, a := range Advised(t, tc.said, tc.movedBack) {
			var steps []string
			for _, s := range a.steps {
				steps = append(steps, s.does+" "+s.file+" "+s.to)
			}
			got = append(got, fmt.Sprintf("%s[%s]", a.Uses, strings.Join(steps, "|")))
		}
		if all := strings.Join(got, " or "); all != tc.want {
			t.Errorf("%q\nis read as %s\nwant       %s", tc.said, all, tc.want)
		}
	}
}

// failures counts the faults a check finds, and lets the test go on.
type failures struct {
	testing.TB
	dir string
	n   int
}

func (f *failures) Helper()               {}
func (f *failures) TempDir() string       { return f.dir }
func (f *failures) Errorf(string, ...any) { f.n++ }
func (f *failures) Fatalf(string, ...any) { f.n++; panic(f) }

func faults(t *testing.T, check func(testing.TB)) int {
	t.Helper()
	f := &failures{TB: t, dir: t.TempDir()}
	func() {
		defer func() {
			if r := recover(); r != nil && r != any(f) {
				panic(r)
			}
		}()
		check(f)
	}()
	return f.n
}

func TestAdviceThatCannotBeFollowedIsAFault(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	at := func(s string) string { return strings.ReplaceAll(s, "DIR", dir) }
	for name, content := range map[string]string{"x": "data", "x.rollback": "earlier data", "empty": ""} {
		write(t, filepath.Join(dir, name), []byte(content))
	}
	for _, said := range []string{
		"Something is wrong.",
		"Move it back.",
		"Move both back, to DIR/x and DIR/y, and start again.",
		"Move DIR/x.",
		"Put that data file back and start again.",
		"If you moved DIR/x.rollback back to DIR/x, move DIR/x to another folder.",
		"Move DIR/x.rollback back to DIR/x.",  // over what is there
		"Move DIR/gone.rollback to DIR/gone.", // not there
		"Leave DIR/x-wal where it is.",        // not there
	} {
		if faults(t, func(tb testing.TB) { Advised(tb, at(said), false)[0].Do(tb, nil) }) == 0 {
			t.Errorf("%q passes", said)
		}
	}
	for said, want := range map[string]int{
		"DIR/x.rollback is there.":                                 0,
		"If you moved DIR/y.rollback back to DIR/y.":               0,
		"DIR/x-wal is there.":                                      1,
		"Move DIR/x.rollback back to DIR/x-wal.":                   0,
		"DIR/x.rollback and DIR/x, set aside before, is there.":    1,
		"DIR/x.rollback and DIR/x, set aside before, are there.":   0,
		"DIR/x is missing. DIR/x.rollback, set aside, is there.":   0,
		"DIR/x.rollback-journal and DIR/x.rollback-wal are there.": 2,
	} {
		if got := faults(t, func(tb testing.TB) { NamesWhatIsThere(tb, at(said)) }); got != want {
			t.Errorf("%q has %d faults, want %d", said, got, want)
		}
	}
	// A file with nothing in it is no loss.
	Advised(t, at("Move DIR/x.rollback back to DIR/empty."), false)[0].Do(t, nil)
	if got := string(read(t, filepath.Join(dir, "empty"))); got != "earlier data" {
		t.Errorf("after moving it holds %q", got)
	}
}

// TestAHalfWrittenFileIsWholeAgainWithItsJournal: SQLite is the judge of both.
func TestAHalfWrittenFileIsWholeAgainWithItsJournal(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "x.db")
	open := func() *sql.DB {
		t.Helper()
		db, err := sql.Open("sqlite", path)
		if err != nil {
			t.Fatal(err)
		}
		return db
	}
	db := open()
	for _, do := range []string{"CREATE TABLE forms (id)", "CREATE TABLE submissions (id)", "INSERT INTO forms VALUES ('f1')", "INSERT INTO submissions VALUES ('m1')"} {
		if _, err := db.Exec(do); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	HalfWritten(t, path)
	if !whole(t, path) {
		t.Error("with its journal it is not whole again")
	}
	if _, err := os.Lstat(path + "-journal"); !os.IsNotExist(err) {
		t.Errorf("SQLite did not use the journal: %v", err)
	}

	// With a log too, it needs both: each has something that is nowhere else.
	before := read(t, path)
	for without, want := range map[string]string{"": "2 forms, 1 messages", "-wal": "1 forms, 1 messages", "-journal": ""} {
		two := filepath.Join(t.TempDir(), "two.db")
		write(t, two, before)
		HalfWritten(t, two)
		AddLog(t, two, "INSERT INTO forms VALUES ('late')")
		if without != "" {
			if err := os.Remove(two + without); err != nil {
				t.Fatal(err)
			}
		}
		db, err := sql.Open("sqlite", two)
		if err != nil {
			t.Fatal(err)
		}
		var got string
		err = db.QueryRow("SELECT (SELECT count(*) FROM forms) || ' forms, ' || (SELECT count(*) FROM submissions) || ' messages'").Scan(&got)
		if want != "" && (err != nil || got != want) {
			t.Errorf("without %q it has %q, %v; want %q", without, got, err, want)
		}
		if want == "" && err == nil && got == "2 forms, 1 messages" {
			t.Error("without its journal it has everything")
		}
		db.Close()
	}

	// The journal of a new database, on the other hand, empties a file.
	journal := filepath.Join(t.TempDir(), "new.db")
	HalfMade(t, journal)
	if info, err := os.Stat(journal); err != nil || info.Size() != 0 {
		t.Errorf("the new one has something in it: %v", err)
	}
	write(t, path+"-journal", read(t, journal+"-journal"))
	if whole(t, path) {
		t.Error("the journal of another, new database did nothing")
	}
}
