package store

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"

	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/sqlfile"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// A copy is somebody else's file, and what it says of a freebie is not always so (T41 of phase 4,
// ACT-AC39). The pages and the command are asked in freebie_copies_test.go of the program and in
// internal/cli.

// looksAt are the two that look at a copy before it takes the place of the data, each with an
// empty database of its own kind.
var looksAt = map[string]struct {
	open   func(path string) (*Store, error)
	usable func(path string) error
}{
	"an install":      {New, (&Store{}).Usable},
	"an organization": {OpenWork, Restoring{}.Usable},
}

// aCopyThatGives is a copy in which one form gives a file and another a link.
func aCopyThatGives(t *testing.T, open func(string) (*Store, error)) (path string) {
	t.Helper()
	s, err := open(filepath.Join(t.TempDir(), "data.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	b := &box{Store: s, t: t, now: noon}
	b.must(s.CreateForm(Form{ID: "f1", Name: "f1"}))
	b.must(s.CreateForm(Form{ID: "f2", Name: "f2"}))
	b.gives("f1", "list.pdf", aFile(1, 2*filePiece+7))
	b.must(b.SaveFreebie(Freebie{FormID: "f2", Link: "https://boxworks.example/guide", Name: "The guide", Since: noon}, nil))
	return b.copied()
}

func TestACopyThatIsWrongAboutAFreebieIsRefused(t *testing.T) { // ACT-AC39, F1
	t.Parallel()
	for whose, by := range looksAt {
		sound := aCopyThatGives(t, by.open)
		if err := by.usable(sound); err != nil {
			t.Fatalf("ACT-AC39 F1 %s: the copy as it was made: %v", whose, err)
		}
		content, err := os.ReadFile(sound)
		if err != nil {
			t.Fatal(err)
		}
		for _, one := range support.Freebies() {
			given := filepath.Join(t.TempDir(), "given.db")
			if err := errors.Join(os.WriteFile(given, content, 0o600), one.Make(given)); err != nil {
				t.Fatal(err)
			}
			switch err := by.usable(given); {
			case one.Sound && err != nil:
				t.Errorf("ACT-AC39 F1 %s, %s: %v, want it to be taken", whose, one.What, err)
			case !one.Sound && err == nil:
				t.Errorf("ACT-AC39 F1 %s, %s: it is taken", whose, one.What)
			case !one.Sound && !errors.Is(err, sqlfile.ErrWrongValue):
				t.Errorf("ACT-AC39 F1 %s, %s: %v, want %v", whose, one.What, err, sqlfile.ErrWrongValue)
			}
		}
	}
}

// mostMemory is the most that this process has ever had in memory, with that of SQLite.
func mostMemory(t *testing.T) int64 {
	t.Helper()
	var of syscall.Rusage
	if err := syscall.Getrusage(syscall.RUSAGE_SELF, &of); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "darwin" { // which counts in bytes, and Linux in KB
		return of.Maxrss
	}
	return of.Maxrss << 10
}

// TestALookAtACopyTakesNoFileIntoMemory, in a process of its own: the most that one had never
// becomes less.
func TestALookAtACopyTakesNoFileIntoMemory(t *testing.T) { // ACT-AC39, F1, design §2
	t.Parallel()
	for whose, by := range looksAt {
		for _, large := range []struct {
			what  string
			sound bool
			do    string
		}{
			{"with twenty files of 10 MB", true, `WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 20) INSERT INTO forms (id, name) SELECT 'big' || i, 'big' FROM n;
				INSERT INTO freebies (form_id, id, name, size, file) SELECT id, 'of-' || id, 'big.pdf', 10485760, 'one' FROM forms WHERE name = 'big';
				WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 40) INSERT INTO freebie_files (freebie_id, file, piece, bytes) SELECT 'of-' || id, 'one', i, zeroblob(262144) FROM forms, n WHERE name = 'big'`},
			// Said to be of 10 MB, so that a look at what it says of itself is not enough.
			{"with a piece of 200 MB", false, `DELETE FROM freebie_files; UPDATE freebies SET size = 10485760 WHERE link = '';
				INSERT INTO freebie_files (freebie_id, file, piece, bytes) VALUES ((SELECT id FROM freebies WHERE link = ''), (SELECT file FROM freebies WHERE link = ''), 1, zeroblob(209715200))`},
		} {
			t.Run(whose+" "+large.what, func(t *testing.T) {
				if !ownprocess.Is(t) {
					return
				}
				given := aCopyThatGives(t, by.open)
				if err := by.usable(given); err != nil { // all that it takes for a small one
					t.Fatal(err)
				}
				if err := (support.AFreebie{What: large.what, Do: large.do}).Make(given); err != nil {
					t.Fatal(err)
				}
				if info, err := os.Stat(given); err != nil || info.Size() < 200<<20 {
					t.Fatalf("the copy is not a large one: %v, %v", info, err)
				}
				before := mostMemory(t)
				if before > 150<<20 {
					t.Fatalf("%d MB were in memory before the look, so this tests nothing", before>>20)
				}
				err := by.usable(given)
				if more := mostMemory(t) - before; more > 8<<20 {
					t.Errorf("ACT-AC39 F1 the look at a copy takes %d MB into memory, want at most 8", more>>20)
				}
				if large.sound != (err == nil) {
					t.Errorf("ACT-AC39 F1 the copy is judged %v", err)
				}
			})
		}
	}
}

// TestAFileIsNeverGivenUnderTheNameOfAnother: whoever read what a form gives, and asks for its
// bytes only when there is another file, gets none of that.
func TestAFileIsNeverGivenUnderTheNameOfAnother(t *testing.T) { // ACT-AC33, F2, design E33
	t.Parallel()
	const long = 2*filePiece + 7
	for what, next := range map[string]struct {
		name string
		size int
	}{
		"a longer one":                  {"new.pdf", 3 << 20},
		"one as long":                   {"new.pdf", long},
		"a shorter one":                 {"new.pdf", 9},
		"one as long, of the same name": {"old.pdf", long},
	} {
		b, _ := inFile(t)
		was := b.gives("f1", "old.pdf", aFile(1, long))
		b.gives("f1", next.name, aFile(2, next.size))
		var out strings.Builder
		if err := b.FreebieFile(was, &out); err == nil || out.Len() > 0 {
			t.Errorf("ACT-AC33 F2 replaced by %s, the file read before is given with %d bytes of the new one, and %v; want none and an error", what, out.Len(), err)
		}
		if got := b.file("f1"); string(got) != string(aFile(2, next.size)) {
			t.Errorf("ACT-AC33 F2 replaced by %s, the form does not give that", what)
		}
	}
}

// TestAFileIsPutAsideBesideTheDatabase: the computer's folder for passing files can be small, or in
// memory, or not there. What a killed program leaves is for TestAStartRemovesAFileThatWasPutAside.
func TestAFileIsPutAsideBesideTheDatabase(t *testing.T) { // ACT-AC32, F6, design §2
	b, path := inFile(t)
	t.Setenv("TMPDIR", filepath.Join(t.TempDir(), "not-there"))
	content := aFile(3, 3<<20)
	if err := b.SaveFreebie(Freebie{FormID: "f1", Name: "list.pdf", Since: noon}, strings.NewReader(string(content))); err != nil {
		t.Fatalf("ACT-AC32 F6 without a folder for passing files a file is not saved: %v", err)
	}
	if string(b.file("f1")) != string(content) {
		t.Error("ACT-AC32 F6 it gives other bytes")
	}
	all, err := os.ReadDir(filepath.Dir(path))
	b.must(err)
	for _, one := range all {
		if !strings.HasPrefix(one.Name(), filepath.Base(path)) {
			t.Errorf("ACT-AC32 F6 once it is saved %s is beside the database", one.Name())
		}
	}
}
