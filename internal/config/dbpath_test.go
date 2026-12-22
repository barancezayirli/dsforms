package config

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/dirstate"
	"github.com/barancezayirli/formward/internal/oldname"
)

// These tests are the decision of which data file is used. The ones that run
// the program and look at what an owner sees are in datafile_test.go at the root.
// None is parallel: they set DB_PATH, and dataDir.

// shippedDataDir is read before any test puts another folder in its place.
var shippedDataDir = dataDir

// TestMain gives every test of this package an empty data folder, so that none
// depends on what this computer has at /data.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "config-data-")
	if err != nil {
		panic(err)
	}
	dataDir = dir
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

// The four files that can lie in the data folder. A parked copy is what an
// interrupted restore set aside.
const (
	oldFile   = "dsforms.db"
	oldParked = "dsforms.db.rollback"
	newFile   = "formward.db"
	newParked = "formward.db.rollback"
	thirdFile = "elsewhere.db"
)

// dataFolder is a data folder of the test's own with these files in it, each
// with contents of its own.
func dataFolder(t *testing.T, files ...string) string {
	t.Helper()
	dir := t.TempDir()
	for _, name := range files {
		put(t, dir, name, "what "+name+" holds")
	}
	useDataFolder(t, dir)
	return dir
}

func useDataFolder(t *testing.T, dir string) {
	t.Helper()
	before := dataDir
	dataDir = dir
	t.Cleanup(func() { dataDir = before })
}

func put(t *testing.T, dir, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

const ifRestoring = "If a restore is running, wait and try again."

// outcome is what must happen: a file is used, or it is refused and the message
// names each of these.
type outcome struct {
	use   string
	names []string
}

func use(name string) outcome        { return outcome{use: name} }
func refuse(names ...string) outcome { return outcome{names: names} }

// check resolves the path, holds it to the outcome, and holds the folder to
// what it was. It returns the message of a refusal.
func (want outcome) check(t *testing.T, dir string) string {
	t.Helper()
	before := dirstate.Of(t, dir)
	_, notThere := os.Stat(filepath.Join(dir, want.use))
	got, err := ResolveDBPath()
	if after := dirstate.Of(t, dir); after != before {
		t.Errorf("looking for the data file changed the folder.\nbefore:\n%s\nafter:\n%s", before, after)
	}
	if want.use != "" {
		if link, lerr := os.Lstat(filepath.Join(dir, want.use)); lerr == nil && link.Mode()&os.ModeSymlink != 0 && got.Path == filepath.Join(dir, want.use) {
			t.Errorf("GRD-R5 uses the link %s, want the file it leads to", got.Path)
			return ""
		}
		if err != nil {
			t.Errorf("refused: %v\nwant %s used", err, want.use)
		} else if use := (DataFile{Path: filepath.Join(dir, want.use), New: notThere != nil}); got != use && !sameThroughALink(got, use) {
			t.Errorf("uses %+v, want %+v, or what it leads to when it is a link", got, use)
		}
		return ""
	}
	if err == nil {
		t.Errorf("uses %+v, want a refusal that names %q", got, want.names)
		return ""
	}
	if got != (DataFile{}) {
		t.Errorf("a refusal comes with %+v, which a caller could go on to open", got)
	}
	// Everything a person finds during a restore looks like one that was cut off.
	if strings.Contains(strings.ReplaceAll(err.Error(), dir, ""), ".rollback") && !strings.Contains(err.Error(), ifRestoring) {
		t.Errorf("the refusal names a parked copy without %q: %v", ifRestoring, err)
	}
	for _, name := range want.names {
		// The whole name: the data file's is also the start of its parked copy's.
		path := filepath.Join(dir, name)
		if !regexp.MustCompile(regexp.QuoteMeta(path) + `(?:[^\w.-]|\.?(?:\s|$))`).MatchString(err.Error()) {
			t.Errorf("the refusal does not name %s: %v", path, err)
		}
	}
	return err.Error()
}

// sameThroughALink: want is a link, and got is the file it leads to and no link
// itself. A restore puts a file in the place of the one it is given, and the link
// must stay one.
func sameThroughALink(got, want DataFile) bool {
	link, err := os.Lstat(want.Path)
	if err != nil || link.Mode()&os.ModeSymlink == 0 || got.New {
		return false
	}
	file, err := os.Lstat(got.Path)
	if err != nil || !file.Mode().IsRegular() {
		return false
	}
	target, err := os.Stat(want.Path)
	return err == nil && os.SameFile(file, target)
}

// TestEveryMixOfDataFiles is GRD-R5 (design E1 to E4, E6): every mix of the four
// files, with no path set and with the path set to each name and to a third.
func TestEveryMixOfDataFiles(t *testing.T) {
	const (
		o, op = oldFile, oldParked
		n, np = newFile, newParked
	)
	both := refuse(o, n)
	for _, tc := range []struct {
		files                 []string
		unset, setOld, setNew outcome
	}{
		{nil, use(n), use(o), use(n)},
		{[]string{o}, use(o), use(o), use(n)},
		{[]string{op}, refuse(op), refuse(op), use(n)},
		{[]string{n}, use(n), use(o), use(n)},
		{[]string{np}, refuse(np), use(o), refuse(np)},

		{[]string{o, op}, use(o), use(o), use(n)},
		{[]string{n, np}, use(n), use(o), use(n)},
		{[]string{o, n}, both, use(o), use(n)},
		{[]string{op, n}, refuse(op, n), refuse(op), use(n)},
		{[]string{o, np}, refuse(o, np), use(o), refuse(np)},
		{[]string{op, np}, refuse(op, np), refuse(op), refuse(np)},

		{[]string{o, op, n}, both, use(o), use(n)},
		{[]string{o, n, np}, both, use(o), use(n)},
		{[]string{o, op, np}, refuse(o, np), use(o), refuse(np)},
		{[]string{op, n, np}, refuse(op, n), refuse(op), use(n)},
		{[]string{o, op, n, np}, both, use(o), use(n)},
	} {
		name := strings.Join(tc.files, " and ")
		if name == "" {
			name = "nothing"
		}
		t.Run(name, func(t *testing.T) {
			dir := dataFolder(t, tc.files...)

			for _, unset := range []string{"unset", "empty"} { // GRD-R5: present but empty counts as not set
				t.Run("GRD-R5 GRD-AC7 GRD-AC8 GRD-AC9 GRD-AC10 the path is "+unset, func(t *testing.T) {
					t.Setenv("DB_PATH", "")
					if unset == "unset" {
						if err := os.Unsetenv("DB_PATH"); err != nil { // Setenv puts it back
							t.Fatal(err)
						}
					}
					message := tc.unset.check(t, dir)
					if len(tc.unset.names) == 0 {
						return
					}
					bothThere := fmt.Sprintf("Found both %s and %s. Set DB_PATH to the one to use.", filepath.Join(dir, o), filepath.Join(dir, n))
					if tc.unset.names[0] == o && tc.unset.names[1] == n && !strings.Contains(message, bothThere) {
						t.Errorf("GRD-AC9 the refusal says %q, want %q", message, bothThere)
					}
					if len(tc.unset.names) == 2 && tc.unset.names[1] != np && !strings.Contains(message, "DB_PATH") {
						t.Errorf("GRD-AC9 the refusal does not say which setting chooses: %q", message)
					}
				})
			}
			for set, want := range map[string]outcome{o: tc.setOld, n: tc.setNew, thirdFile: use(thirdFile)} {
				t.Run("GRD-R5 GRD-AC9 GRD-AC10 the path is set to "+set, func(t *testing.T) {
					t.Setenv("DB_PATH", filepath.Join(dir, set))
					want.check(t, dir)
				})
			}
		})
	}
}

// TestAPathOutsideTheDataFolder is GRD-AC10 (design E1, E6) for a path that is
// neither name, in a folder of its own, with an old install in the data folder.
func TestAPathOutsideTheDataFolder(t *testing.T) {
	dataFolder(t, oldFile, newFile)
	for _, tc := range []struct {
		name  string
		files []string
		want  outcome
	}{
		{"GRD-R5 nothing is there yet", nil, use(thirdFile)},
		{"GRD-R5 the file is there", []string{thirdFile}, use(thirdFile)},
		{"GRD-AC10 only its parked copy is there", []string{thirdFile + ".rollback"}, refuse(thirdFile + ".rollback")},
		{"GRD-AC10 both are there", []string{thirdFile, thirdFile + ".rollback"}, use(thirdFile)},
		{"GRD-AC10 the parked copy of another file is there", []string{"other.db.rollback"}, use(thirdFile)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			for _, name := range tc.files {
				put(t, dir, name, "what "+name+" holds")
			}
			t.Setenv("DB_PATH", filepath.Join(dir, thirdFile))
			tc.want.check(t, dir)
		})
	}
	t.Run("GRD-R5 a database in memory", func(t *testing.T) {
		t.Setenv("DB_PATH", ":memory:")
		if got, err := ResolveDBPath(); err != nil || got != (DataFile{Path: ":memory:", New: true}) {
			t.Errorf("got %+v, %v", got, err)
		}
	})
}

// TestALogWithoutItsDataFile is GRD-R5: the log SQLite keeps beside a data file
// can hold messages that are nowhere else, and its owner may have moved the file
// and left the log. One with something in it is refused, named together with the
// file it belongs to; opening a new file under that name would lose it. So is a
// journal, which is what makes a file whole again that was being written.
func TestALogWithoutItsDataFile(t *testing.T) {
	const (
		oldLog, newLog, thirdLog = oldFile + "-wal", newFile + "-wal", thirdFile + "-wal"
		oldShm, newShm           = oldFile + "-shm", newFile + "-shm"
		oldJournal, newJournal   = oldFile + "-journal", newFile + "-journal"
		thirdJournal             = thirdFile + "-journal"
	)
	for _, tc := range []struct {
		name  string
		files []string // with something in them
		empty []string // with nothing in them
		set   string   // the path is set to this one
		want  outcome
	}{
		{"the old log alone", []string{oldLog}, nil, "", refuse(oldLog, oldFile)},
		{"the new log alone", []string{newLog}, nil, "", refuse(newLog, newFile)},
		{"the old log and its shared memory", []string{oldLog, oldShm}, nil, "", refuse(oldLog, oldFile)},
		{"both logs", []string{oldLog, newLog}, nil, "", refuse(oldLog, oldFile, newLog, newFile)},
		{"the old log beside a new file", []string{oldLog, newFile}, nil, "", refuse(oldLog, oldFile)},
		{"the new log beside an old file", []string{newLog, oldFile}, nil, "", refuse(newLog, newFile)},
		{"the old log beside a new file with its own log", []string{oldLog, newFile, newLog}, nil, "", refuse(oldLog, oldFile)},
		{"the new log beside an old file with its own log", []string{newLog, oldFile, oldLog}, nil, "", refuse(newLog, newFile)},
		{"the old log and the parked old copy", []string{oldLog, oldParked}, nil, "", refuse(oldLog, oldParked)},
		{"the new log and the parked new copy", []string{newLog, newParked}, nil, "", refuse(newLog, newParked)},
		// SQLite drops the log of a file with nothing in it, so that file counts
		// as missing here as it does beside a parked copy.
		{"the old log beside an old file with nothing in it", []string{oldLog}, []string{oldFile}, "", refuse(oldLog, oldFile)},
		{"the new log beside a new file with nothing in it", []string{newLog}, []string{newFile}, "", refuse(newLog, newFile)},

		{"the old journal alone", []string{oldJournal}, nil, "", refuse(oldJournal, oldFile)},
		{"the new journal alone", []string{newJournal}, nil, "", refuse(newJournal, newFile)},
		{"the old journal beside a new file", []string{oldJournal, newFile}, nil, "", refuse(oldJournal, oldFile)},
		{"the new journal beside an old file", []string{newJournal, oldFile}, nil, "", refuse(newJournal, newFile)},
		{"the old journal and the new log", []string{oldJournal, newLog}, nil, "", refuse(oldJournal, oldFile, newLog, newFile)},
		{"the old journal and the parked old copy", []string{oldJournal, oldParked}, nil, "", refuse(oldJournal, oldParked)},
		{"the new journal and the parked new copy", []string{newJournal, newParked}, nil, "", refuse(newJournal, newParked)},
		{"the old file with its journal is used", []string{oldFile, oldJournal}, nil, "", use(oldFile)},
		{"the new file with its journal is used", []string{newFile, newJournal}, nil, "", use(newFile)},
		{"an empty old journal does not count", nil, []string{oldJournal}, "", use(newFile)},
		{"an empty new journal beside an old file does not count", []string{oldFile}, []string{newJournal}, "", use(oldFile)},
		{"set to a third file, its own journal", []string{thirdJournal}, nil, thirdFile, refuse(thirdJournal, thirdFile)},
		{"set to a third file, the journals of both names", []string{oldJournal, newJournal}, nil, thirdFile, use(thirdFile)},

		{"the old file with its log is used", []string{oldFile, oldLog, oldShm}, nil, "", use(oldFile)},
		{"the new file with its log is used", []string{newFile, newLog, newShm}, nil, "", use(newFile)},
		{"an empty old log does not count", nil, []string{oldLog}, "", use(newFile)},
		{"an empty new log does not count", nil, []string{newLog}, "", use(newFile)},
		{"an empty old log beside a new file does not count", []string{newFile}, []string{oldLog}, "", use(newFile)},
		{"an empty new log beside an old file does not count", []string{oldFile}, []string{newLog}, "", use(oldFile)},
		{"shared memory alone does not count", []string{oldShm, newShm}, nil, "", use(newFile)},
		{"new shared memory beside an old file does not count", []string{oldFile, newShm}, nil, "", use(oldFile)},

		{"set to the old file, its own log", []string{oldLog}, nil, oldFile, refuse(oldLog, oldFile)},
		{"set to the new file, its own log", []string{newLog}, nil, newFile, refuse(newLog, newFile)},
		{"set to a third file, its own log", []string{thirdLog}, nil, thirdFile, refuse(thirdLog, thirdFile)},
		{"set to a third file with nothing in it, its own log", []string{thirdLog}, []string{thirdFile}, thirdFile, refuse(thirdLog, thirdFile)},
		{"set to a third file, its own log beside an old file", []string{thirdLog, oldFile}, nil, thirdFile, refuse(thirdLog, thirdFile)},
		{"set to the old file that is there, the new log", []string{oldFile, newLog}, nil, oldFile, use(oldFile)},
		{"set to the new file that is there, the old log", []string{newFile, oldLog}, nil, newFile, use(newFile)},
		{"set to the new file that is not there, the old log", []string{oldLog}, nil, newFile, use(newFile)},
		{"set to a third file, the logs of both names", []string{oldLog, newLog}, nil, thirdFile, use(thirdFile)},
		{"set to a third file with its log", []string{thirdFile, thirdLog}, nil, thirdFile, use(thirdFile)},
		{"set to a third file, its own log empty", nil, []string{thirdLog}, thirdFile, use(thirdFile)},
	} {
		t.Run("GRD-R5 "+tc.name, func(t *testing.T) {
			dir := dataFolder(t, tc.files...)
			for _, name := range tc.empty {
				put(t, dir, name, "")
			}
			t.Setenv("DB_PATH", "")
			if tc.set != "" {
				t.Setenv("DB_PATH", filepath.Join(dir, tc.set))
			}
			message := tc.want.check(t, dir)
			// With the parked copy there, whoever leaves out the log loses messages.
			parked := slices.ContainsFunc(tc.want.names, func(name string) bool { return strings.HasSuffix(name, ".rollback") })
			if len(tc.want.names) > 0 && parked == strings.Contains(message, " to another folder") {
				t.Errorf("only a person who does not need it, and has no parked copy, is to move it to another folder: %q", message)
			}
		})
	}
}

// TestSomethingElseInTheDataFilesPlace is GRD-R5 and GRD-AC10: a file with
// nothing in it, a folder (which Docker makes when it is told to mount a file
// that is not there) and a link that leads nowhere. Never a guess, and never a
// new file beside or behind it.
func TestSomethingElseInTheDataFilesPlace(t *testing.T) {
	empty := func(t *testing.T, path string) { put(t, filepath.Dir(path), filepath.Base(path), "") }
	folder := func(t *testing.T, path string) {
		if err := os.Mkdir(path, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	// The link's folder is there, so opening it would make a file at its end.
	nowhere := func(t *testing.T, path string) {
		if err := os.Symlink(filepath.Join(t.TempDir(), "gone.db"), path); err != nil {
			t.Fatal(err)
		}
	}
	linked := func(t *testing.T, path string) {
		away := t.TempDir()
		put(t, away, "real.db", "what the real file holds")
		if err := os.Symlink(filepath.Join(away, "real.db"), path); err != nil {
			t.Fatal(err)
		}
	}

	// Once for each way a file is chosen; the rule is the same for all of them.
	for _, chosen := range []struct {
		how, file string
		set       bool
	}{
		{"the old file, no path set", oldFile, false},
		{"the new file, no path set", newFile, false},
		{"a path that is set", thirdFile, true},
	} {
		file, parked := chosen.file, chosen.file+".rollback"
		for _, tc := range []struct {
			name   string
			make   func(*testing.T, string)
			parked func(*testing.T, string)
			want   outcome
		}{
			// Nothing is hidden by it, and 1.3.0 filled it: a file has to be made
			// first to mount it alone.
			{"GRD-R5 a file with nothing in it is used", empty, nil, use(file)},
			// It holds nothing, so what the install has is in the parked copy.
			{"GRD-AC10 a file with nothing in it beside a parked copy", empty, linked, refuse(parked)},
			{"GRD-R5 a folder", folder, nil, refuse(file)},
			{"GRD-R5 a link that leads nowhere", nowhere, nil, refuse(file)},
			{"GRD-R5 a link to a file is used", linked, nil, use(file)},
			{"GRD-AC10 no file, and a parked copy that is a folder", nil, folder, refuse(parked)},
			{"GRD-AC10 no file, and a parked copy that is a link to nowhere", nil, nowhere, refuse(parked)},
		} {
			t.Run(tc.name+": "+chosen.how, func(t *testing.T) {
				dir := dataFolder(t)
				t.Setenv("DB_PATH", "")
				if chosen.set {
					t.Setenv("DB_PATH", filepath.Join(dir, file))
				}
				if tc.make != nil {
					tc.make(t, filepath.Join(dir, file))
				}
				if tc.parked != nil {
					tc.parked(t, filepath.Join(dir, parked))
				}
				tc.want.check(t, dir)
			})
		}
	}

	// Beside a file of the other name, whatever is there counts as there.
	for _, tc := range []struct {
		name          string
		odd, withData string
		make          func(*testing.T, string)
	}{
		{"GRD-AC9 an old file with nothing in it beside a new one", oldFile, newFile, empty},
		{"GRD-AC9 a new file with nothing in it beside an old one", newFile, oldFile, empty},
		{"GRD-AC9 a folder in the old file's place beside a new one", oldFile, newFile, folder},
		{"GRD-AC9 a folder in the new file's place beside an old one", newFile, oldFile, folder},
		{"GRD-AC9 a link to nowhere in the old file's place beside a new one", oldFile, newFile, nowhere},
		{"GRD-AC9 a link to nowhere in the new file's place beside an old one", newFile, oldFile, nowhere},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := dataFolder(t, tc.withData)
			t.Setenv("DB_PATH", "")
			tc.make(t, filepath.Join(dir, tc.odd))
			refuse(oldFile, newFile).check(t, dir)
		})
	}
}

// TestADataFolderThatCannotBeRead is GRD-R5 (design E5): the reason is given,
// and no path that somebody could open.
func TestADataFolderThatCannotBeRead(t *testing.T) {
	refused := func(t *testing.T, folder, reason string) {
		t.Helper()
		got, err := ResolveDBPath()
		if err == nil {
			t.Fatalf("uses %+v, want a refusal", got)
		}
		if got != (DataFile{}) {
			t.Errorf("a refusal comes with %+v", got)
		}
		if !strings.Contains(err.Error(), folder) || !strings.Contains(err.Error(), reason) {
			t.Errorf("the refusal is %q, want the folder %s and the reason %q", err, folder, reason)
		}
	}

	t.Run("GRD-R5 it is not there", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "data")
		useDataFolder(t, dir)
		t.Setenv("DB_PATH", "")
		refused(t, dir, "no such file or directory")
		if _, err := os.Lstat(dir); !os.IsNotExist(err) {
			t.Errorf("the folder was made: %v", err)
		}
	})
	for _, set := range []string{"", oldFile} {
		t.Run("GRD-R5 it is a file, path "+set, func(t *testing.T) {
			parent := t.TempDir()
			put(t, parent, "data", "a file")
			dir := filepath.Join(parent, "data")
			useDataFolder(t, dir)
			t.Setenv("DB_PATH", "")
			if set != "" {
				t.Setenv("DB_PATH", filepath.Join(dir, set))
			}
			refused(t, dir, "not a directory")
		})
		t.Run("GRD-R5 this user may not look into it, path "+set, func(t *testing.T) {
			if os.Geteuid() == 0 {
				t.Skip("root may look into every folder")
			}
			dir := dataFolder(t, oldFile)
			t.Setenv("DB_PATH", "")
			if set != "" {
				t.Setenv("DB_PATH", filepath.Join(dir, set))
			}
			before := dirstate.Of(t, dir)
			rights := func(mode os.FileMode) {
				if err := os.Chmod(dir, mode); err != nil {
					t.Fatal(err)
				}
			}
			rights(0)
			defer rights(0o700)
			refused(t, dir, "permission denied")
			rights(0o700)
			if after := dirstate.Of(t, dir); after != before {
				t.Errorf("the folder changed.\nbefore:\n%s\nafter:\n%s", before, after)
			}
		})
	}
}

// TestTheServersSettingsUseTheSameDataFile is GRD-AC12 for the server: Load has
// the path ResolveDBPath gives, and does not start with none.
func TestTheServersSettingsUseTheSameDataFile(t *testing.T) {
	t.Run("GRD-AC7 the old file", func(t *testing.T) {
		dir := dataFolder(t, oldFile)
		setAllRequired(t)
		t.Setenv("DB_PATH", "")
		if got := Load().DBPath; got != filepath.Join(dir, oldFile) {
			t.Errorf("the server uses %s, want the old file", got)
		}
	})
	t.Run("GRD-AC9 a refusal", func(t *testing.T) {
		dir := dataFolder(t, oldFile, newFile)
		setAllRequired(t)
		t.Setenv("DB_PATH", "")
		defer func() {
			want := "Found both " + filepath.Join(dir, oldFile) + " and " + filepath.Join(dir, newFile)
			if said := fmt.Sprint(recover()); !strings.Contains(said, want) {
				t.Errorf("Load ended with %q, want a panic that says %q", said, want)
			}
		}()
		t.Errorf("Load went on with %s", Load().DBPath)
	})
}

// TestTheDataFolderOfTheImage is GRD-R5: what the tests replace is, in the
// program that ships, the folder the image keeps its data in, and an install made
// before the new name has its file there.
func TestTheDataFolderOfTheImage(t *testing.T) {
	dockerfile, err := os.ReadFile("../../Dockerfile")
	if err != nil {
		t.Fatal(err)
	}
	if shippedDataDir != "/data" || !strings.Contains(string(dockerfile), "\nVOLUME [\"/data\"]\n") {
		t.Errorf("GRD-R5 the program looks in %q, and the image must keep its data in /data", shippedDataDir)
	}
	if got := filepath.Join(shippedDataDir, oldFile); got != oldname.DataFile {
		t.Errorf("GRD-D4 these tests take %s for the old file, and it is %s", got, oldname.DataFile)
	}
}
