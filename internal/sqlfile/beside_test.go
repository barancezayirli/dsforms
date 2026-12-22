package sqlfile

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// What a refusal does with these is tested in internal/config and internal/backup,
// on real databases. Here is what those do not decide.

// TestLookSaysWhatStandsBesideAName is GRD-AC10. A name ends in "/" for a folder
// and in "@" for a link to a file with something in it.
func TestLookSaysWhatStandsBesideAName(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name                   string
		full, empty            []string // by what they add to the data file's name
		logs, parkedLogs, left []string
		parked                 string
	}{
		{name: "nothing"},
		{name: "the file alone", full: []string{""}},
		{name: "every file, twice", full: []string{"", "-wal", "-shm", "-journal", ".rollback", ".rollback-wal", ".rollback-shm", ".rollback-journal"},
			logs: []string{"-journal", "-wal"}, parked: ".rollback", parkedLogs: []string{".rollback-journal", ".rollback-wal"},
			left: []string{".rollback", ".rollback-journal", ".rollback-wal", ".rollback-shm"}},
		// One that holds nothing is no reason to stop, and still in a restore's way.
		{name: "logs with nothing in them", empty: []string{"-wal", "-journal", ".rollback-wal", ".rollback-journal"},
			left: []string{".rollback-journal", ".rollback-wal"}},
		{name: "a parked file with nothing in it", empty: []string{".rollback"}, parked: ".rollback", left: []string{".rollback"}},
		{name: "folders", full: []string{"-wal/", ".rollback/", ".rollback-wal/"}, parked: ".rollback", left: []string{".rollback", ".rollback-wal"}},
		{name: "logs that are links", full: []string{"-wal@", ".rollback-wal@"}, logs: []string{"-wal"},
			parkedLogs: []string{".rollback-wal"}, left: []string{".rollback-wal"}},
		{name: "the files of another database", full: []string{"2", "2-wal", "2.rollback", ".rollback2", "-wal2", ".rollback-wal2"}},
	} {
		t.Run("GRD-AC10 "+tc.name, func(t *testing.T) {
			t.Parallel()
			db, elsewhere := filepath.Join(t.TempDir(), "x.db"), filepath.Join(t.TempDir(), "log")
			for _, path := range append(add(db, tc.full), elsewhere) {
				var err error
				if folder, ok := strings.CutSuffix(path, "/"); ok {
					err = os.Mkdir(folder, 0o700)
				} else if link, ok := strings.CutSuffix(path, "@"); ok {
					err = os.Symlink(elsewhere, link)
				} else {
					err = os.WriteFile(path, []byte("something"), 0o600)
				}
				if err != nil {
					t.Fatal(err)
				}
			}
			for _, path := range add(db, tc.empty) {
				if err := os.WriteFile(path, nil, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			got, err := LookOnDisk(db)
			if err != nil {
				t.Fatal(err)
			}
			parked := strings.Join(add(db, slices.DeleteFunc([]string{tc.parked}, func(s string) bool { return s == "" })), "")
			if got.Name != db || got.Parked != parked || !slices.Equal(got.Logs, add(db, tc.logs)) ||
				!slices.Equal(got.ParkedLogs, add(db, tc.parkedLogs)) || !slices.Equal(got.Left, add(db, tc.left)) {
				t.Errorf("it finds %+v", got)
			}
		})
	}
}

// add puts each of parts after name.
func add(name string, parts []string) []string {
	var names []string
	for _, part := range parts {
		names = append(names, name+part)
	}
	return names
}

// TestLookGivesTheLastChangeOfALog is GRD-AC9: whichever of the two came last.
func TestLookGivesTheLastChangeOfALog(t *testing.T) {
	t.Parallel()
	early, late := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC), time.Date(2026, 6, 7, 8, 9, 10, 0, time.UTC)
	for _, last := range []string{Journal, Log} {
		db := filepath.Join(t.TempDir(), "x.db")
		for _, part := range []string{Journal, Log, Aside + Log} {
			when := early
			if part == last {
				when = late
			} else if part == Aside+Log {
				when = late.Add(time.Hour) // not beside the file, so it does not count
			}
			if err := errors.Join(os.WriteFile(db+part, []byte("something"), 0o600), os.Chtimes(db+part, when, when)); err != nil {
				t.Fatal(err)
			}
		}
		if got, err := LookOnDisk(db); err != nil || !got.Changed.Equal(late) {
			t.Errorf("GRD-AC9 with %s changed last it says %v, %v; want %v", last, got.Changed, err, late)
		}
	}
}

// TestALookThatFailsIsNotNothing is GRD-R5: a name that cannot be looked at is an
// error, whichever it is, and never taken for one that is not there.
func TestALookThatFailsIsNotNothing(t *testing.T) {
	t.Parallel()
	const db = "/data/x.db"
	file, err := os.Stat("beside_test.go") // any that has something in it
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{Journal, Log, Aside, Aside + Journal, Aside + Log, Aside + Shared} {
		looks := func(path string) (fs.FileInfo, error) {
			if path == db+bad {
				return nil, fs.ErrPermission
			}
			return file, nil
		}
		if _, err := Look(db, looks, looks); !errors.Is(err, fs.ErrPermission) {
			t.Errorf("GRD-R5 %s cannot be looked at, and it says %v", bad, err)
		}
	}
	// There, but what a link leads to cannot be looked at.
	there := func(string) (fs.FileInfo, error) { return file, nil }
	look := func(path string) (fs.FileInfo, error) {
		if path == db+Aside+Log {
			return nil, fs.ErrPermission
		}
		return file, nil
	}
	if _, err := Look(db, there, look); !errors.Is(err, fs.ErrPermission) {
		t.Errorf("GRD-R5 a link that cannot be followed: it says %v", err)
	}
}

// TestLookSeesAParkedFileBeforeItsLogs is GRD-AC10: a restore that goes on
// meanwhile takes the logs first. Looked at in the other order, a log could be seen
// without its file, which reads as one the owner must not lose.
func TestLookSeesAParkedFileBeforeItsLogs(t *testing.T) {
	t.Parallel()
	var asked []string
	looks := func(path string) (fs.FileInfo, error) {
		asked = append(asked, path)
		return nil, nil
	}
	if _, err := Look("x.db", looks, looks); err != nil {
		t.Fatal(err)
	}
	file := slices.Index(asked, "x.db"+Aside)
	if file < 0 {
		t.Fatalf("it never looks for the parked file, only at %q", asked)
	}
	for _, part := range []string{Journal, Log} {
		if slices.Index(asked, "x.db"+Aside+part) < file {
			t.Errorf("GRD-AC10 it looks at %q in this order", asked)
		}
	}
}

// TestTheWordsForWhatToDo is GRD-AC10: whole names, and each with its own place.
func TestTheWordsForWhatToDo(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, got, want string }{
		{"no name", List(nil), ""},
		{"one name", List([]string{"/a"}), "/a"},
		{"two names", List([]string{"/a", "/b"}), "/a and /b"},
		{"four names", List([]string{"/a", "/b", "/c", "/d"}), "/a, /b, /c and /d"},

		{"a parked file", Original("/d/x.db.rollback"), "/d/x.db"},
		{"a parked log", Original("/d/x.db.rollback-wal"), "/d/x.db-wal"},
		{"in a folder with such a name", Original("/d.rollback/x.db.rollback-journal"), "/d.rollback/x.db-journal"},
		{"of a file with such a name", Original("/d/x.rollback.rollback-wal"), "/d/x.rollback-wal"},

		{"one goes back", Move([]string{"/x.rollback"}, " back to "), "move /x.rollback back to /x"},
		{"three go back", Move([]string{"/x.rollback", "/x.rollback-journal", "/x.rollback-wal"}, " to "),
			"move /x.rollback to /x, /x.rollback-journal to /x-journal and /x.rollback-wal to /x-wal"},
		{"one goes away", Away([]string{"/x-wal"}), "move /x-wal to another folder"},
		{"three go away", Away([]string{"/x", "/x-journal", "/x-wal"}), "move /x, /x-journal and /x-wal to another folder"},
	} {
		if tc.got != tc.want {
			t.Errorf("GRD-AC10 %s: %q, want %q", tc.name, tc.got, tc.want)
		}
	}
}

// TestReturnKnowsWhoseALogIs is GRD-AC10: one that is played into the wrong file
// destroys it, and the right one that is taken away loses messages. A restore moves
// the journal and the log one after the other, so each is judged by its own kind.
func TestReturnKnowsWhoseALogIs(t *testing.T) {
	t.Parallel()
	const file, itsLog, itsJournal = "/x.rollback", "/x.rollback-wal", "/x.rollback-journal"
	const back = "move /x.rollback back to /x"
	for _, tc := range []struct {
		name         string
		parked, logs []string
		empty        bool
		do, leave    string
	}{
		{"nothing is beside the place", []string{file}, nil, false, back, ""},
		{"nothing but an empty file", []string{file}, nil, true, back, ""},
		{"its log", []string{file}, []string{"/x-wal"}, false, back, " Leave /x-wal where it is."},
		{"its log, beside an empty file", []string{file}, []string{"/x-wal"}, true, back, " Leave /x-wal where it is."},
		{"its journal and log", []string{file}, []string{"/x-journal", "/x-wal"}, false, back,
			" Leave /x-journal where it is. Leave /x-wal where it is."},
		{"the journal of an empty file", []string{file}, []string{"/x-journal"}, true,
			"move /x-journal to another folder and then " + back, ""},
		{"the journal of an empty file, and its log", []string{file}, []string{"/x-journal", "/x-wal"}, true,
			"move /x-journal to another folder and then " + back, " Leave /x-wal where it is."},
		{"its log, and its journal is parked already", []string{file, itsJournal}, []string{"/x-wal"}, false,
			back + " and /x.rollback-journal back to /x-journal", " Leave /x-wal where it is."},
		{"its journal, and its log is parked still", []string{file, itsLog}, []string{"/x-journal"}, false,
			back + " and /x.rollback-wal back to /x-wal", " Leave /x-journal where it is."},
		{"another's log, since its own is parked", []string{file, itsLog}, []string{"/x-wal"}, false,
			"move /x-wal to another folder and then " + back + " and /x.rollback-wal back to /x-wal", ""},
		{"another's journal, since its own is parked, and its log", []string{file, itsJournal}, []string{"/x-journal", "/x-wal"}, false,
			"move /x-journal to another folder and then " + back + " and /x.rollback-journal back to /x-journal", " Leave /x-wal where it is."},
		{"another's journal and log, since both of its own are parked", []string{file, itsJournal, itsLog}, []string{"/x-journal", "/x-wal"}, false,
			"move /x-journal and /x-wal to another folder and then " + back + ", /x.rollback-journal back to /x-journal and /x.rollback-wal back to /x-wal", ""},
	} {
		if do, leave := Return(tc.parked, tc.logs, tc.empty); do != tc.do || leave != tc.leave {
			t.Errorf("GRD-AC10 %s: %q and %q, want %q and %q", tc.name, do, leave, tc.do, tc.leave)
		}
	}
}
