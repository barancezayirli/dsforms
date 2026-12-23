package config

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/dirstate"
	"github.com/barancezayirli/formward/internal/store"
)

// The other ways a data file can be named and found: other spellings of its path,
// file: addresses, links, and a restore that is running meanwhile. Every rule
// dbpath_test.go holds for a plain name holds for each of them.

// realData makes a data file SQLite can open, with one form in it.
func realData(t *testing.T, path string) {
	t.Helper()
	s, err := store.New(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.CreateForm(store.Form{ID: "mark", Name: "Mark"}); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
}

// filesIn lists every file below dir.
func filesIn(t *testing.T, dir string) []string {
	t.Helper()
	var names []string
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || d.Type()&fs.ModeSymlink != 0 {
			return err
		}
		name, err := filepath.Rel(dir, path)
		names = append(names, name)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return names
}

// TestEverySpellingOfAPath is GRD-R5 and GRD-R6: a path that 1.3.0 opened is
// opened here, and it is the same file. Which file each of these is was taken from
// the program built from the tag v1.3.0. It did not start with options on a file:
// address; those are here because the setting now takes them.
func TestEverySpellingOfAPath(t *testing.T) {
	// The folders are named here: a test's own takes the characters of its name.
	folders := t.TempDir()
	for _, tc := range []struct {
		set  string // DIR is the test's folder
		file string // the file it is, x.db when not given
	}{
		{set: "DIR/x.db/"},
		{set: "DIR/x.db//"},
		{set: "DIR/x.db/."},
		{set: "DIR//x.db"},
		{set: "DIR/./x.db"},
		{set: "DIR/sub/../x.db"},
		// The link is followed first: what is above its target, not above it.
		{set: "DIR/link/../x.db", file: "other/x.db"},
		// What is above a folder that is not there is found all the same.
		{set: "DIR/gone/../x.db"},
		{set: "DIR/gone/deeper/../../x.db"},
		{set: "gone/../x.db"},
		{set: "file:DIR/gone/../x.db"},
		{set: "x.db"},
		{set: "./x.db"},
		{set: ".//x.db/"},
		{set: "DIR/x.db?"},
		{set: "DIR/x.db?cache=private"},
		// Without file: SQLite never sees the options, so this is a real file.
		{set: "DIR/x.db?mode=memory"},
		{set: "file:DIR/x.db"},
		{set: "file:DIR/x.db/"},
		{set: "file:DIR//x.db"},
		{set: "file://DIR/x.db"},
		{set: "file://localhostDIR/x.db"},
		{set: "file:DIR/x%2Edb"},
		{set: "file:DIR/x.db#part"},
		{set: "file:DIR/link/../x.db", file: "other/x.db"},
		{set: "file:x.db"},
		{set: "file:DIR/x.db?note=:memory:"},
		{set: "file:DIR/x.db?cache=private"},
		{set: "file:DIR/x.db?mode=rwc"},
		{set: "file:./x.db?cache=private"},
		// Characters that mean something in an address, and nothing in a name.
		{set: "DIR/my shop.db", file: "my shop.db"},
		{set: "DIR/a%20b.db", file: "a%20b.db"},
		{set: "DIR/a%20b.db?cache=private", file: "a%20b.db"},
		{set: "DIR/a#b.db", file: "a#b.db"},
		{set: "DIR/100%.db", file: "100%.db"},
		{set: "DIR/a&b=c+d;e.db", file: "a&b=c+d;e.db"},
		{set: "DIR/a:b.db", file: "a:b.db"},
		{set: "DIR/\u00e9t\u00e9.db", file: "\u00e9t\u00e9.db"},
		{set: "file:DIR/my%20shop.db", file: "my shop.db"},
		{set: "file:DIR/what%3F%23%25.db?cache=private", file: "what?#%.db"},
	} {
		file := tc.file
		if file == "" {
			file = "x.db"
		}
		// prepare gives the folder, with the path set.
		prepare := func(t *testing.T) string {
			t.Helper()
			dir, err := os.MkdirTemp(folders, "in-")
			if err != nil {
				t.Fatal(err)
			}
			for _, sub := range []string{"sub", "other/deep"} {
				if err := os.MkdirAll(filepath.Join(dir, sub), 0o700); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.Symlink(filepath.Join(dir, "other", "deep"), filepath.Join(dir, "link")); err != nil {
				t.Fatal(err)
			}
			t.Chdir(dir)
			t.Setenv("DB_PATH", strings.Replace(tc.set, "DIR", dir, 1))
			return dir
		}
		look := func(t *testing.T, dir string) (DataFile, error) {
			t.Helper()
			before := dirstate.Of(t, dir)
			got, err := ResolveDBPath()
			if after := dirstate.Of(t, dir); after != before {
				t.Errorf("looking changed the folder.\nbefore:\n%s\nafter:\n%s", before, after)
			}
			return got, err
		}
		refused := func(t *testing.T, got DataFile, err error, name string) {
			t.Helper()
			if err == nil {
				t.Fatalf("uses %+v, want a refusal that names %s", got, name)
			}
			if !regexp.MustCompile(`(?:^|[/\s])` + regexp.QuoteMeta(filepath.Base(name)) + `(?:[^\w.-]|\.?(?:\s|$))`).MatchString(err.Error()) {
				t.Errorf("the refusal does not name %s: %v", name, err)
			}
		}

		t.Run("GRD-R5 "+tc.set, func(t *testing.T) {
			t.Run("the file is there", func(t *testing.T) {
				dir := prepare(t)
				realData(t, filepath.Join(dir, file))
				got, err := look(t, dir)
				if err != nil || got.New {
					t.Fatalf("got %+v, %v; want the file that is there", got, err)
				}
				s, err := store.Open(got.Path)
				if err != nil {
					t.Fatal(err)
				}
				defer s.Close()
				if _, err := s.GetForm("mark"); err != nil {
					t.Errorf("another file was opened: %v", err)
				}
			})
			t.Run("nothing is there", func(t *testing.T) {
				dir := prepare(t)
				got, err := look(t, dir)
				if err != nil || !got.New {
					t.Fatalf("got %+v, %v; want a new file", got, err)
				}
				s, err := store.New(got.Path)
				if err != nil {
					t.Fatal(err)
				}
				if err := s.Close(); err != nil {
					t.Fatal(err)
				}
				if made := filesIn(t, dir); !slices.Equal(made, []string{file}) {
					t.Errorf("made %q, want %s", made, file)
				}
			})
			t.Run("GRD-AC10 only its parked copy is there", func(t *testing.T) {
				dir := prepare(t)
				put(t, dir, file+".rollback", "everything the install has")
				got, err := look(t, dir)
				refused(t, got, err, file+".rollback")
			})
			for _, part := range []string{"-wal", "-journal", ".rollback-wal", ".rollback-journal"} {
				t.Run("only this is there: "+part, func(t *testing.T) {
					dir := prepare(t)
					put(t, dir, file+part, "messages that are nowhere else")
					got, err := look(t, dir)
					refused(t, got, err, file+part)
				})
			}
		})
	}
}

// TestAnAddressInMemory is GRD-R5: there is no file, so there is nothing to look
// for, whatever lies in the folder.
func TestAnAddressInMemory(t *testing.T) {
	for _, set := range []string{
		":memory:", "file::memory:", "file::memory:?cache=shared", "file:x.db?mode=memory", "file:x.db?cache=private&mode=memory",
	} {
		t.Run("GRD-R5 "+set, func(t *testing.T) {
			dir := t.TempDir()
			put(t, dir, "x.db.rollback", "a parked copy")
			t.Chdir(dir)
			t.Setenv("DB_PATH", set)
			if got, err := ResolveDBPath(); err != nil || got != (DataFile{Path: set, New: true}) {
				t.Errorf("got %+v, %v; want it passed on as it is", got, err)
			}
		})
	}
}

// TestALinkInTheDataFilesPlace is GRD-R5 and GRD-AC10: SQLite keeps the log beside
// what a link leads to, so what must not be lost is there, and can be beside the
// link too.
func TestALinkInTheDataFilesPlace(t *testing.T) {
	const real, realLog, realParked = "away/real.db", "away/real.db-wal", "away/real.db.rollback"
	for _, chosen := range []struct {
		how, file string
		set       bool
	}{
		{"the old name, no path set", oldFile, false},
		{"the new name, no path set", newFile, false},
		{"a path that is set", thirdFile, true},
	} {
		link := chosen.file
		for _, tc := range []struct {
			name  string
			files []string // with something in them
			empty []string // with nothing in them
			want  outcome
		}{
			{"GRD-R5 its target is there", []string{real}, nil, use(link)},
			{"GRD-R5 its target is there with its log", []string{real, realLog}, nil, use(link)},
			{"GRD-AC10 its target is there with a parked copy", []string{real, realParked}, nil, use(link)},
			{"GRD-R5 its target has nothing in it", nil, []string{real}, use(link)},
			{"GRD-R5 its target has nothing in it, and an empty log", nil, []string{real, realLog}, use(link)},
			{"GRD-R5 its target is gone and left its log", []string{realLog}, nil, refuse(realLog, real)},
			{"GRD-R5 its target is gone and left its journal", []string{real + "-journal"}, nil, refuse(real+"-journal", real)},
			{"GRD-R5 its target is there with its journal", []string{real, real + "-journal"}, nil, use(link)},
			{"GRD-AC10 its target is there, and only a journal is parked", []string{real, realParked + "-journal"}, nil, refuse(realParked + "-journal")},
			{"GRD-AC10 its target is there, and only a log is parked", []string{real, realParked + "-wal"}, nil, refuse(realParked + "-wal")},
			{"GRD-R5 its target has nothing in it, and a log", []string{realLog}, []string{real}, refuse(realLog, real)},
			{"GRD-R5 its target has nothing in it, and a log is beside the link", []string{link + "-wal"}, []string{real}, refuse(link + "-wal")},
			{"GRD-AC10 its target is there, and a log is beside the link", []string{real, link + "-wal"}, nil, refuse(link+"-wal", real)},
			{"GRD-AC10 its target is there with an empty log, and a log is beside the link", []string{real, link + "-wal"}, []string{realLog}, refuse(link+"-wal", real)},
			{"GRD-AC10 its target is there with its log, and a log is beside the link", []string{real, realLog, link + "-wal"}, nil, use(link)},
			{"GRD-R5 its target is there, and an empty log is beside the link", []string{real}, []string{link + "-wal"}, use(link)},
			{"GRD-R5 its target is there, and only shared memory is beside the link", []string{real, link + "-shm"}, nil, use(link)},
			{"GRD-AC10 its target is gone and left a parked copy", []string{realParked}, nil, refuse(realParked)},
			{"GRD-AC10 its target has nothing in it, and a parked copy", []string{realParked}, []string{real}, refuse(realParked)},
			{"GRD-AC10 its target has nothing in it, and a parked copy is beside the link", []string{link + ".rollback"}, []string{real}, refuse(link + ".rollback")},
		} {
			for _, through := range []string{"a full path", "a path from its own folder", "a second link"} {
				t.Run(tc.name+": "+chosen.how+", "+through, func(t *testing.T) {
					dir := dataFolder(t)
					if err := os.Mkdir(filepath.Join(dir, "away"), 0o700); err != nil {
						t.Fatal(err)
					}
					for _, name := range tc.files {
						put(t, dir, name, "what "+name+" holds")
					}
					for _, name := range tc.empty {
						put(t, dir, name, "")
					}
					target := map[string]string{
						"a full path": filepath.Join(dir, real), "a path from its own folder": real, "a second link": "second",
					}[through]
					if target == "second" {
						if err := os.Symlink(real, filepath.Join(dir, target)); err != nil {
							t.Fatal(err)
						}
					}
					if err := os.Symlink(target, filepath.Join(dir, link)); err != nil {
						t.Fatal(err)
					}
					t.Setenv("DB_PATH", "")
					if chosen.set {
						t.Setenv("DB_PATH", filepath.Join(dir, link))
					}
					tc.want.check(t, dir)
				})
			}
		}
		t.Run("GRD-R5 it leads back to itself: "+chosen.how, func(t *testing.T) {
			dir := dataFolder(t)
			if err := os.Symlink(link, filepath.Join(dir, link)); err != nil {
				t.Fatal(err)
			}
			t.Setenv("DB_PATH", "")
			if chosen.set {
				t.Setenv("DB_PATH", filepath.Join(dir, link))
			}
			said := refuse(link).check(t, dir)
			if !strings.Contains(said, "loop") || strings.Contains(said, "Cannot read the data folder") {
				t.Errorf("it says %q, want that the link is a loop, and nothing wrong with the folder", said)
			}
		})
	}
}

// TestHowManyLinksAreFollowed is GRD-R5: as many on the way to the data file's folder
// as on the way to the file, and one more is a loop for both. Links that lead back to
// themselves are in TestALoopOfLinksIsRefused, on the program.
func TestHowManyLinksAreFollowed(t *testing.T) {
	loop := func(set string) bool {
		t.Helper()
		t.Setenv("DB_PATH", set)
		_, err := ResolveDBPath()
		if err != nil && (!strings.Contains(err.Error(), "in a loop") || strings.Contains(err.Error(), "Cannot read the data folder")) {
			t.Fatalf("GRD-R5 %s: it says %q, want that the links are a loop", filepath.Base(set), err)
		}
		return err != nil
	}
	// The temporary folder can be behind a link of its own, which counts too.
	dir, err := filepath.EvalSymlinks(dataFolder(t, "x.db"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "sub"), 0o700); err != nil {
		t.Fatal(err)
	}
	const most = 60
	limits := map[string]int{}
	for _, tc := range []struct{ kind, end, through, after string }{
		{"file", "x.db", "", ""},
		{"folder", "sub", "", "/../x.db"},
		{"folder over one that is not there", "sub", "gone/../", "/../x.db"},
		{"folder that is not there", "nowhere", "", "/../x.db"},
	} {
		to := tc.end
		for n := 1; n <= most; n++ {
			name := fmt.Sprintf("%s %d", tc.kind, n)
			if err := os.Symlink(tc.through+to, filepath.Join(dir, name)); err != nil {
				t.Fatal(err)
			}
			if to = name; loop(filepath.Join(dir, name) + tc.after) {
				break
			}
			limits[tc.kind] = n
		}
	}
	for kind, n := range limits {
		if n != limits["file"] || n < 10 || n == most {
			t.Errorf("GRD-R5 %d links to a %s are followed, and %d to a file", n, kind, limits["file"])
		}
	}
	if len(limits) != 4 {
		t.Fatalf("GRD-R5 of some kind not one link is followed: %v", limits)
	}
	// One link to the file, and the others on the way to that file's folder.
	for others, want := range map[int]bool{limits["file"] - 1: false, limits["file"]: true} {
		mixed := filepath.Join(dir, fmt.Sprint("mixed ", others))
		if err := os.Symlink(fmt.Sprintf("folder %d/../x.db", others), mixed); err != nil {
			t.Fatal(err)
		}
		if got := loop(mixed); got != want {
			t.Errorf("GRD-R5 1 link to the file over %d to a folder: a loop is %v, want %v; %d are followed", others, got, want, limits["file"])
		}
	}
}

// TestFoundBothSaysWhichIsWhich is GRD-AC9: after design E4's sentence, each
// file's size and last change, so a person can tell them apart without a tool.
// What came last can be only in the log beside the file, so its change counts.
func TestFoundBothSaysWhichIsWhich(t *testing.T) {
	dir := t.TempDir()
	useDataFolder(t, dir)
	t.Setenv("DB_PATH", "")
	// Noon, so that it is the same day wherever this runs.
	for name, file := range map[string]struct {
		size int
		day  time.Time
	}{
		oldFile:          {321, time.Date(2026, 3, 4, 12, 0, 0, 0, time.UTC)},
		newFile:          {654, time.Date(2026, 1, 2, 12, 0, 0, 0, time.UTC)},
		newFile + "-wal": {8, time.Date(2026, 5, 6, 12, 0, 0, 0, time.UTC)},
	} {
		put(t, dir, name, strings.Repeat("x", file.size))
		if err := os.Chtimes(filepath.Join(dir, name), file.day, file.day); err != nil {
			t.Fatal(err)
		}
	}
	said := refuse(oldFile, newFile).check(t, dir)
	_, after, found := strings.Cut(said, fmt.Sprintf("Found both %s and %s. Set DB_PATH to the one to use.",
		filepath.Join(dir, oldFile), filepath.Join(dir, newFile)))
	if !found {
		t.Fatalf("GRD-AC9 the sentence changed: %q", said)
	}
	o, n := strings.Index(after, oldFile), strings.Index(after, newFile)
	if o < 0 || n < o {
		t.Fatalf("GRD-AC9 want both files after the sentence, the old one first: %q", after)
	}
	for _, tc := range []struct{ name, about, size, day string }{
		{oldFile, after[o:n], "321", "2026-03-04"},
		{newFile, after[n:], "654", "2026-05-06"},
	} {
		if !regexp.MustCompile(`\b`+tc.size+` ?(?:B|bytes)\b`).MatchString(tc.about) || !strings.Contains(tc.about, tc.day) {
			t.Errorf("GRD-AC9 of %s it says %q, want %s bytes and %s", tc.name, tc.about, tc.size, tc.day)
		}
	}
}

// TestARestoreWhileItLooks is GRD-AC10 and GRD-AC12: a restore sets the file
// aside, puts another in its place and removes the first, and it can do each of
// these between any two looks. Whatever is seen, it is never taken for an install
// with no data. Every order is tried, so none is left to luck.
func TestARestoreWhileItLooks(t *testing.T) {
	const most = 24 // looks; a step after the last one is a restore that came later
	real := lstat
	defer func() { lstat = real }()

	for _, chosen := range []struct {
		how, file string
		set       bool
	}{
		{"the old name, no path set", oldFile, false},
		{"the new name, no path set", newFile, false},
		{"a path that is set", thirdFile, true},
	} {
		t.Run("GRD-AC10 "+chosen.how, func(t *testing.T) {
			dir := t.TempDir()
			useDataFolder(t, dir)
			path := filepath.Join(dir, chosen.file)
			t.Setenv("DB_PATH", "")
			if chosen.set {
				t.Setenv("DB_PATH", path)
			}
			steps := [3]func() error{
				func() error { return os.Rename(path, path+".rollback") },
				func() error { return os.WriteFile(path, []byte("restored"), 0o600) },
				func() error { return os.Remove(path + ".rollback") },
			}
			for aside := range most {
				for swapped := aside; swapped < most; swapped++ {
					for done := swapped; done < most; done++ {
						put(t, dir, chosen.file, "before")
						at, looks, next := [3]int{aside, swapped, done}, 0, 0
						lstat = func(name string) (fs.FileInfo, error) {
							for ; next < len(steps) && at[next] <= looks; next++ {
								if err := steps[next](); err != nil {
									t.Fatal(err)
								}
							}
							looks++
							return real(name)
						}
						got, err := ResolveDBPath()
						lstat = real
						if looks < 2 {
							t.Fatalf("it looked %d times through lstat, so this tests nothing", looks)
						}
						if err == nil && got != (DataFile{Path: path}) {
							t.Fatalf("set aside before look %d, swapped before %d, done before %d: uses %+v, want %s or a refusal",
								aside, swapped, done, got, path)
						}
						if err != nil && !strings.Contains(err.Error(), ifRestoring) {
							t.Fatalf("set aside before look %d, swapped before %d, done before %d: it says %q, want %q in it",
								aside, swapped, done, err, ifRestoring)
						}
						for _, name := range []string{path, path + ".rollback"} {
							if err := os.Remove(name); err != nil && !errors.Is(err, fs.ErrNotExist) {
								t.Fatal(err)
							}
						}
					}
				}
			}
		})
	}
}

// TestSharedMemoryAloneIsNothing is F3: what SQLite shares between programs holds no
// message. Without its file it is nobody's, so a start goes on, and warns of nothing.
func TestSharedMemoryAloneIsNothing(t *testing.T) {
	for _, file := range []string{oldFile, newFile, thirdFile} {
		for _, tc := range []struct {
			name  string
			files []string
		}{
			{"the data file's", []string{file + "-shm"}},
			{"one set aside, with no data file", []string{file + ".rollback-shm"}},
			{"one set aside, beside the data file", []string{file, file + "-wal", file + "-shm", file + ".rollback-shm"}},
			{"both, with no data file", []string{file + "-shm", file + ".rollback-shm"}},
			{"an upload's", []string{file, "formward-import-1.db-shm"}},
		} {
			t.Run("F3 "+tc.name+": "+file, func(t *testing.T) {
				dir := dataFolder(t, tc.files...)
				t.Setenv("DB_PATH", "")
				want := file
				switch {
				case file == thirdFile:
					t.Setenv("DB_PATH", filepath.Join(dir, file))
				case !slices.Contains(tc.files, file):
					want = newFile // nothing of an old install is there
				}
				use(want).check(t, dir)
				if d, err := ResolveDBPath(); err != nil || len(d.ParkedCopies())+len(d.UnusedLogs()) != 0 {
					t.Errorf("the start warns of %q and %q, %v", d.ParkedCopies(), d.UnusedLogs(), err)
				}
			})
		}
	}
}

// TestAParkedLog is GRD-AC10: a restore sets the log aside with its file, and it can
// hold messages that are nowhere else. So it is never passed over, and both are
// named where both go back. A journal is the same: without it the file is not
// whole. TestDoingWhatARefusalSaysBringsEverythingBack does what each says.
func TestAParkedLog(t *testing.T) {
	for _, chosen := range []struct {
		how, file, log string
		set            bool
	}{
		{"the old name, no path set", oldFile, ".rollback-wal", false},
		{"the new name, no path set", newFile, ".rollback-wal", false},
		{"a path that is set", thirdFile, ".rollback-wal", true},
		{"a journal of the old name, no path set", oldFile, ".rollback-journal", false},
		{"a journal of the new name, no path set", newFile, ".rollback-journal", false},
		{"a journal, and a path that is set", thirdFile, ".rollback-journal", true},
	} {
		file, log := chosen.file, chosen.log
		other := map[string]string{oldFile: newFile, newFile: oldFile, thirdFile: oldFile}[file]
		for _, tc := range []struct {
			name  string
			files []string // with something in them
			empty []string // with nothing in them
			want  outcome
		}{
			{"with its file", []string{file + ".rollback", file + log}, nil, refuse(file+".rollback", file+log)},
			{"with its file and an empty one in the data file's place", []string{file + ".rollback", file + log}, []string{file}, refuse(file+".rollback", file+log)},
			{"with its file and shared memory", []string{file + ".rollback", file + log, file + ".rollback-shm"}, nil, refuse(file+".rollback", file+log)},
			{"an empty one with its file", []string{file + ".rollback"}, []string{file + log}, refuse(file + ".rollback")},
			{"alone", []string{file + log}, nil, refuse(file + log)},
			{"alone, and an empty file in the data file's place", []string{file + log}, []string{file}, refuse(file + log)},
			{"alone beside a file of another name", []string{file + log, other}, nil, refuse(file + log)},
			{"an empty one alone", nil, []string{file + log}, use(file)},
			{"shared memory alone", []string{file + ".rollback-shm"}, nil, use(file)},
			// Its file was moved back, and this was not.
			{"beside the data file", []string{file, file + log}, nil, refuse(file + log)},
			{"beside the data file that has a log", []string{file, file + "-wal", file + log}, nil, refuse(file + log)},
			{"an empty one beside the data file", []string{file}, []string{file + log}, use(file)},
			{"beside the data file, with its file", []string{file, file + ".rollback", file + log}, nil, use(file)},
		} {
			if file == oldFile && tc.want.use != "" && !slices.Contains(tc.files, file) {
				tc.want = use(newFile) // nothing of an old install is there
			}
			t.Run("GRD-AC10 "+tc.name+": "+chosen.how, func(t *testing.T) {
				dir := dataFolder(t, tc.files...)
				for _, name := range tc.empty {
					put(t, dir, name, "")
				}
				t.Setenv("DB_PATH", "")
				if chosen.set {
					t.Setenv("DB_PATH", filepath.Join(dir, file))
				}
				tc.want.check(t, dir)
			})
		}
	}
	const log = ".rollback-wal"
	t.Run("GRD-AC10 beside what a link leads to", func(t *testing.T) {
		dir := dataFolder(t)
		if err := os.Mkdir(filepath.Join(dir, "away"), 0o700); err != nil {
			t.Fatal(err)
		}
		put(t, dir, "away/real.db"+log, "messages that are nowhere else")
		if err := os.Symlink("away/real.db", filepath.Join(dir, oldFile)); err != nil {
			t.Fatal(err)
		}
		t.Setenv("DB_PATH", "")
		refuse("away/real.db"+log).check(t, dir)
	})
}
