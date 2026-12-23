package config

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"

	"github.com/barancezayirli/formward/internal/dirstate"
)

// What a start warns of once the data file is chosen. A warning never stops it, so
// a look that fails here says nothing. The warnings in the log of the running
// program are in datafile_beside_test.go and datafile_restore_test.go at the root.

// chosen is the data file for DB_PATH set to this.
func chosen(t *testing.T, set string) DataFile {
	t.Helper()
	t.Setenv("DB_PATH", set)
	d, err := ResolveDBPath()
	if err != nil {
		t.Fatalf("%s is refused: %v", set, err)
	}
	return d
}

// chosenNew is chosen for a path that must have no data file yet.
func chosenNew(t *testing.T, set string) DataFile {
	t.Helper()
	d := chosen(t, set)
	if !d.New {
		t.Fatalf("%s is %+v, want a new one, or this tests nothing", set, d)
	}
	return d
}

// warnsOf holds a warning to these files in dir, in this order, and dir to what it was.
func warnsOf(t *testing.T, dir string, warning func() []string, names ...string) {
	t.Helper()
	var want []string
	for _, name := range names {
		want = append(want, filepath.Join(dir, name))
	}
	before := dirstate.Of(t, dir)
	if got := warning(); !slices.Equal(got, want) {
		t.Errorf("warns of %q, want %q", got, want)
	}
	if after := dirstate.Of(t, dir); after != before {
		t.Errorf("the warning changed the folder.\nbefore:\n%s\nafter:\n%s", before, after)
	}
}

// link makes a link in dir, and the folder of what it leads to.
func link(t *testing.T, dir, name, target string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, target)), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(dir, name)); err != nil {
		t.Fatal(err)
	}
}

// cannotLookAt makes every look at this name, and at what is below it, fail for this
// reason. A folder without rights is itself still seen, and nothing in it.
func cannotLookAt(t *testing.T, path string, reason error) {
	t.Helper()
	real := lstat
	t.Cleanup(func() { lstat = real })
	lstat = func(name string) (fs.FileInfo, error) {
		if name == path || strings.HasPrefix(name, path+"/") {
			return nil, &fs.PathError{Op: "lstat", Path: name, Err: reason}
		}
		return real(name)
	}
}

// TestANewDataFileNamesTheDataBesideIt is GRD-R5 and M5: who sets a path by hand and
// gets an empty app is told where the data lies that the app had before.
func TestANewDataFileNamesTheDataBesideIt(t *testing.T) {
	for _, tc := range []struct {
		name  string
		set   string   // the file DB_PATH names
		files []string // with something in them
		empty []string // with nothing in them
		want  []string
	}{
		{"nothing is there", thirdFile, nil, nil, nil},
		{"the old name", thirdFile, []string{oldFile}, nil, []string{oldFile}},
		{"the new name", thirdFile, []string{newFile}, nil, []string{newFile}},
		{"both names", thirdFile, []string{oldFile, newFile}, nil, []string{oldFile, newFile}},
		{"the old name beside the new one, set by hand", newFile, []string{oldFile}, nil, []string{oldFile}},
		{"the new name beside the old one, set by hand", oldFile, []string{newFile}, nil, []string{newFile}},
		{"empty ones", thirdFile, nil, []string{oldFile, newFile}, nil},
		{"an empty one and a filled one", thirdFile, []string{newFile}, []string{oldFile}, []string{newFile}},
		{"a copy of the old name set aside", thirdFile, []string{oldParked}, nil, []string{oldParked}},
		{"a copy of the new name set aside", thirdFile, []string{newParked}, nil, []string{newParked}},
		{"a copy set aside beside an empty file", thirdFile, []string{oldParked}, []string{oldFile}, []string{oldParked}},
		{"a file, and a copy with its log set aside", thirdFile, []string{oldFile, oldParked, oldParked + "-wal"}, nil,
			[]string{oldFile, oldParked, oldParked + "-wal"}},
		{"files of somebody else", thirdFile, []string{"photos.db", thirdFile + ".old", oldFile + ".bak"}, nil, nil},
	} {
		for how, address := range map[string]string{"a plain name": "", "an address": "file:"} {
			t.Run("GRD-R5 M5 "+tc.name+": "+how, func(t *testing.T) {
				dir := dataFolder(t, tc.files...)
				for _, name := range tc.empty {
					put(t, dir, name, "")
				}
				warnsOf(t, dir, chosenNew(t, address+filepath.Join(dir, tc.set)).DataBeside, tc.want...)
			})
		}
	}

	t.Run("GRD-R5 M5 a folder with the name", func(t *testing.T) {
		dir := dataFolder(t)
		if err := os.Mkdir(filepath.Join(dir, oldFile), 0o700); err != nil {
			t.Fatal(err)
		}
		warnsOf(t, dir, chosenNew(t, filepath.Join(dir, thirdFile)).DataBeside)
	})
	t.Run("GRD-R5 M5 a link to a file with data", func(t *testing.T) {
		dir := dataFolder(t)
		link(t, dir, oldFile, "away/real.db")
		put(t, dir, "away/real.db", "what it holds")
		warnsOf(t, dir, chosenNew(t, filepath.Join(dir, thirdFile)).DataBeside, oldFile)
	})
}

// TestNoDataBesideIsNamedWithoutANewFile is GRD-R5 and M5: the warning is for an app
// that starts empty in a folder, not for one that has its data or has no folder.
func TestNoDataBesideIsNamedWithoutANewFile(t *testing.T) {
	t.Run("GRD-R5 M5 the data file is there already", func(t *testing.T) {
		dir := dataFolder(t, thirdFile, oldFile, newParked)
		d := chosen(t, filepath.Join(dir, thirdFile))
		if d.New {
			t.Fatalf("%+v is new, so this tests nothing", d)
		}
		warnsOf(t, dir, d.DataBeside)
	})
	for _, set := range []string{":memory:", "file::memory:?cache=shared", "file:x.db?mode=memory"} {
		t.Run("GRD-R5 M5 in memory: "+set, func(t *testing.T) {
			dir := dataFolder(t, oldFile, newParked)
			t.Chdir(dir) // where the name would be, if it were a file's
			warnsOf(t, dir, chosenNew(t, set).DataBeside)
		})
	}
}

// TestADataFileIsNeverBesideItself is GRD-R5 and M5: the file at the path that was set
// can come between the look and the warning, by a restore or another start. However the
// path is spelled, it is the app's own.
func TestADataFileIsNeverBesideItself(t *testing.T) {
	for _, own := range []string{oldFile, newFile} {
		for _, spelled := range []string{"%/" + own, "%//" + own, "%/./" + own, "file:%/" + own, "file:%/./" + own, "file:%//" + own + "?cache=private", own, "./" + own, "file:" + own} {
			t.Run("GRD-R5 M5 "+spelled, func(t *testing.T) {
				dir := dataFolder(t)
				t.Chdir(dir)
				set := strings.Replace(spelled, "%", dir, 1)
				resolved := chosenNew(t, set)
				put(t, dir, own, "came just now")
				warnsOf(t, dir, resolved.DataBeside)
				// The same for one that was not made by ResolveDBPath.
				warnsOf(t, dir, DataFile{Path: set, New: true}.DataBeside)
			})
		}
	}
}

// TestAWarningThatCannotLookSaysNothing is GRD-R5 and M5: the file was chosen already,
// so a look that fails now neither stops the start nor gives half an answer.
func TestAWarningThatCannotLookSaysNothing(t *testing.T) {
	// started is a new file beside an old install, and a link with a copy and a log
	// beside it, each with something to warn of.
	started := func(t *testing.T) (dir string, fresh, linked DataFile) {
		dir = dataFolder(t, oldFile, "linked.db.rollback", "linked.db-wal")
		link(t, dir, "linked.db", "away/real.db")
		put(t, dir, "away/real.db", "what it holds")
		put(t, dir, "away/real.db-wal", "its own log")
		fresh, linked = chosenNew(t, filepath.Join(dir, thirdFile)), chosen(t, filepath.Join(dir, "linked.db"))
		if a, b, c := fresh.DataBeside(), linked.ParkedCopies(), linked.UnusedLogs(); len(a) != 1 || len(b) != 1 || len(c) != 1 {
			t.Fatalf("before, it warns of %q, %q and %q, want one each, or this tests nothing", a, b, c)
		}
		return dir, fresh, linked
	}
	silent := func(t *testing.T, fresh, linked DataFile) {
		t.Helper()
		if a, b, c := fresh.DataBeside(), linked.ParkedCopies(), linked.UnusedLogs(); len(a)+len(b)+len(c) != 0 {
			t.Errorf("warns of %q, %q and %q, want nothing", a, b, c)
		}
	}

	t.Run("GRD-R5 M5 the folder is gone", func(t *testing.T) {
		dir, fresh, linked := started(t)
		if err := os.RemoveAll(dir); err != nil {
			t.Fatal(err)
		}
		silent(t, fresh, linked)
	})
	t.Run("GRD-R5 M5 this user may not look into the folder", func(t *testing.T) {
		dir, fresh, linked := started(t)
		cannotLookAt(t, dir, syscall.EACCES)
		silent(t, fresh, linked)
	})
	// The look gets as far as the file or the copy, and then no further.
	t.Run("GRD-R5 M5 a disk that fails halfway, beside a new file", func(t *testing.T) {
		dir, fresh, _ := started(t)
		cannotLookAt(t, filepath.Join(dir, oldFile+"-wal"), syscall.EIO)
		warnsOf(t, dir, fresh.DataBeside)
	})
	t.Run("GRD-R5 M5 a disk that fails halfway, beside a link", func(t *testing.T) {
		dir, _, linked := started(t)
		cannotLookAt(t, filepath.Join(dir, "away/real.db-wal"), syscall.EIO)
		warnsOf(t, dir, linked.ParkedCopies)
		warnsOf(t, dir, linked.UnusedLogs)
	})
	t.Run("GRD-R5 M5 one name that cannot be read does not hide the other", func(t *testing.T) {
		dir := dataFolder(t, newFile)
		link(t, dir, oldFile, oldFile) // it leads back to itself
		warnsOf(t, dir, chosenNew(t, filepath.Join(dir, thirdFile)).DataBeside, newFile)
	})
}

// TestALogBesideALinkIsSaidToBeUnused is GRD-AC10: SQLite reads the log beside what
// the link leads to. One beside the link can only be kept, and the start says how.
func TestALogBesideALinkIsSaidToBeUnused(t *testing.T) {
	const real = "away/real.db"
	for _, tc := range []struct {
		name  string
		files []string // beside the link and what it leads to
		want  []string // the logs it speaks of, each in one warning
	}{
		{"no log at all", nil, nil},
		{"a log where the link leads, and none beside it", []string{real + "-wal"}, nil},
		{"a log beside the link too", []string{real + "-wal", thirdFile + "-wal"}, []string{"-wal"}},
		{"a journal beside the link too", []string{real + "-journal", thirdFile + "-journal"}, []string{"-journal"}},
		{"both", []string{real + "-wal", real + "-journal", thirdFile + "-wal", thirdFile + "-journal"}, []string{"-journal", "-wal"}},
	} {
		t.Run("GRD-AC10 "+tc.name, func(t *testing.T) {
			dir := dataFolder(t)
			link(t, dir, thirdFile, real)
			for _, name := range append([]string{real}, tc.files...) {
				put(t, dir, name, "what "+name+" holds")
			}
			name := filepath.Join(dir, thirdFile)
			var want []string
			for _, log := range tc.want {
				want = append(want, name+log+" is not used: "+name+" leads to "+filepath.Join(dir, real)+
					". It may hold messages that are nowhere else. Move "+name+log+" to another folder.")
			}
			if got := chosen(t, name).UnusedLogs(); !slices.Equal(got, want) {
				t.Errorf("says %q, want %q", got, want)
			}
		})
	}
	t.Run("GRD-AC10 the log of a file that is no link", func(t *testing.T) {
		dir := dataFolder(t, thirdFile, thirdFile+"-wal")
		warnsOf(t, dir, chosen(t, filepath.Join(dir, thirdFile)).UnusedLogs)
	})
}
