package main

import (
	"bytes"
	"errors"
	"fmt"
	"go/ast"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"

	"github.com/barancezayirli/formward/internal/astcheck"
)

// A restore puts another file in the data file's place while the server and the
// commands go on. These tests run the built program through that, and through
// each way its data file can be named.

// TestARestoreThroughEveryWayToNameTheDataFile is GRD-R5 and GRD-D4, in one life
// of an install: whatever the setting is, the start, the commands, the Backups page
// and a restore all work on the one file it names.
func TestARestoreThroughEveryWayToNameTheDataFile(t *testing.T) {
	t.Parallel()
	built := forAnyFolder(t)
	for _, tc := range []struct{ set, file string }{
		{set: "data//elsewhere.db/", file: "elsewhere.db"},
		{set: "data/my shop #1 100%.db", file: "my shop #1 100%.db"},
		{set: "data/elsewhere.db?cache=private", file: "elsewhere.db"},
		{set: "file:data/my%20shop.db?_pragma=user_version(77)", file: "my shop.db"},
	} {
		t.Run("GRD-R5 "+tc.set, func(t *testing.T) {
			t.Parallel()
			p := newProgram(t, built)
			p.db = tc.set
			dataFile(t, p.data(tc.file), "shop")
			// A start removes what an unfinished restore left beside the file.
			if err := os.WriteFile(p.data("formward-import-1.db"), []byte("unfinished"), 0o600); err != nil {
				t.Fatal(err)
			}

			site := p.start(t)
			p.holds(t, tc.file)
			owner := signIn(t, site, "shop", passphrase)
			if page := owner.page(t, "/admin/backups"); !strings.Contains(page, tc.file) || strings.Contains(page, "file:") || strings.Contains(page, "cache=") {
				t.Errorf("the Backups page does not name %s as its file", tc.file)
			}
			if strings.Contains(tc.set, "user_version(77)") {
				var option int
				if err := openRead(t, p.data("my shop.db")).QueryRow("PRAGMA user_version").Scan(&option); err != nil || option != 77 {
					t.Errorf("the option in the setting did nothing: %d, %v", option, err)
				}
			}
			write(t, site, "shop", "before the backup")
			p.command(t, "backup", "create")
			write(t, site, "shop", "after the backup")
			owner.restore(t, p.theBackup(t))
			signIn(t, site, "shop", passphrase).shows(t, "shop", "from shop")
			p.holds(t, tc.file)
			p.stop()

			signIn(t, p.start(t), "shop", passphrase).shows(t, "shop", "from shop")
			if got := messagesIn(t, p.data(tc.file)); !slices.Equal(got, []string{"before the backup", "from shop"}) {
				t.Errorf("after the restore and a restart the file holds %q", got)
			}
			p.holds(t, tc.file)
		})
	}
}

// onAnotherDisk is a folder on a filesystem that is not the one of the tests'
// folders, or "" where this computer has none that a test may write on.
func onAnotherDisk(t *testing.T) string {
	t.Helper()
	const memory = "/dev/shm" // on Linux
	here, err := os.Stat(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	there, err := os.Stat(memory)
	if err != nil || here.Sys().(*syscall.Stat_t).Dev == there.Sys().(*syscall.Stat_t).Dev {
		return ""
	}
	dir, err := os.MkdirTemp(memory, "formward-test-")
	if err != nil {
		return ""
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	return dir
}

// TestARestoreThroughALink is GRD-R5 and GRD-D4: the owner put the data file
// somewhere else and a link in its place. A restore changes the file there, and the
// link stays: a file in its place would be on the disk the owner moved it off, and
// what they back up would keep the old data.
func TestARestoreThroughALink(t *testing.T) {
	t.Parallel()
	built := forAnyFolder(t)
	for _, tc := range []struct {
		name, set string
		disk      bool
	}{
		{"no path set", "", false},
		{"the path is set to the link", "data/" + oldData, false},
		{"an address of the link", "file:data/" + oldData, false},
		{"to another disk", "", true},
	} {
		t.Run("GRD-R5 "+tc.name, func(t *testing.T) {
			t.Parallel()
			p := newProgram(t, built)
			p.db = tc.set
			away := filepath.Join(p.dir, "away")
			if tc.disk {
				if away = onAnotherDisk(t); away == "" {
					t.Skip("this computer has no second filesystem for tests")
				}
			} else if err := os.Mkdir(away, 0o755); err != nil {
				t.Fatal(err)
			}
			real := filepath.Join(away, "real.db")
			dataFile(t, real, "shop")
			if err := os.Symlink(real, p.data(oldData)); err != nil {
				t.Fatal(err)
			}
			// An unfinished restore leaves its upload beside the file it is for.
			if err := os.WriteFile(filepath.Join(away, "formward-import-1.db"), []byte("unfinished"), 0o600); err != nil {
				t.Fatal(err)
			}
			unchanged := func(when string) {
				t.Helper()
				if to, err := os.Readlink(p.data(oldData)); err != nil || to != real {
					t.Errorf("%s the link leads to %q, %v; want %s", when, to, err, real)
				}
				p.holds(t, oldData)
				entries, err := os.ReadDir(away)
				if err != nil {
					t.Fatal(err)
				}
				for _, e := range entries {
					if name := strings.TrimSuffix(strings.TrimSuffix(e.Name(), "-wal"), "-shm"); name != "real.db" {
						t.Errorf("%s %s is beside the real file", when, e.Name())
					}
				}
			}

			site := p.start(t)
			unchanged("after the start")
			owner := signIn(t, site, "shop", passphrase)
			if !strings.Contains(owner.page(t, "/admin/backups"), "real.db") {
				t.Error("GRD-D4 the Backups page does not name the file really in use")
			}
			write(t, site, "shop", "before the backup")
			p.command(t, "backup", "create")
			write(t, site, "shop", "after the backup")
			owner.restore(t, p.theBackup(t))
			signIn(t, site, "shop", passphrase).shows(t, "shop", "from shop")
			unchanged("after the restore")
			p.stop()

			signIn(t, p.start(t), "shop", passphrase).shows(t, "shop", "from shop")
			if got := messagesIn(t, real); !slices.Equal(got, []string{"before the backup", "from shop"}) {
				t.Errorf("after the restore and a restart the real file holds %q", got)
			}
			unchanged("after a restart")
		})
	}
}

// TestAStartWarnsOfAParkedCopy is GRD-AC10 (design E2): the file is used, and the
// copy an interrupted restore left beside it, which can hold more, is named once.
func TestAStartWarnsOfAParkedCopy(t *testing.T) {
	t.Parallel()
	built := forAnyFolder(t)
	for _, tc := range []struct {
		name, set   string
		files, says []string // a log is of the file it is named after, and not read
	}{
		{"the old name", "", []string{oldData, oldParked}, []string{"data/" + oldParked}},
		{"the new name", "", []string{newData, newParked}, []string{"data/" + newParked}},
		{"a path that is set", "data/elsewhere.db", []string{"elsewhere.db", "elsewhere.db.rollback"}, []string{"data/elsewhere.db.rollback"}},
		{"an address", "file:data/elsewhere.db", []string{"elsewhere.db", "elsewhere.db.rollback"}, []string{"data/elsewhere.db.rollback"}},
		{"its log alone", "", []string{oldData, oldParked + "-wal"}, []string{"data/" + oldParked + "-wal"}},
		{"with its log", "", []string{oldData, oldParked, oldParked + "-wal"}, []string{"data/" + oldParked, "data/" + oldParked + "-wal"}},
		{"beside a link", "", []string{oldData, oldParked}, []string{"data/" + oldParked}},
		{"beside what a link leads to", "", []string{oldData, "../real.db.rollback"}, []string{"real.db.rollback"}},
		{"no parked copy", "", []string{oldData}, nil},
	} {
		t.Run("GRD-AC10 "+tc.name, func(t *testing.T) {
			t.Parallel()
			p := newProgram(t, built)
			p.db = tc.set
			for _, name := range tc.files {
				switch {
				case strings.HasSuffix(name, "-wal"):
					if err := os.WriteFile(p.data(name), []byte("a log"), 0o600); err != nil {
						t.Fatal(err)
					}
				case name == oldData && strings.Contains(tc.name, "a link"):
					dataFile(t, filepath.Join(p.dir, "real.db"), "shop")
					if err := os.Symlink(filepath.Join("..", "real.db"), p.data(name)); err != nil {
						t.Fatal(err)
					}
				default:
					dataFile(t, p.data(name), "shop")
				}
			}
			p.start(t)
			var warnings []string
			for _, line := range strings.Split(p.logged(), "\n") {
				if strings.Contains(line, ".rollback") {
					warnings = append(warnings, line)
				}
			}
			// Two that belong together can be in one warning.
			if len(warnings) > len(tc.says) || len(tc.says) > 0 && len(warnings) == 0 {
				t.Fatalf("the log has the warnings %q, want %q named, each once", warnings, tc.says)
			}
			for _, want := range tc.says {
				named := regexp.MustCompile(regexp.QuoteMeta(want) + `(?:[^\w.-]|$)`)
				if !slices.ContainsFunc(warnings, func(line string) bool {
					return named.MatchString(line) && strings.Contains(line, "earlier data") && strings.Contains(line, "delet")
				}) {
					t.Errorf("the log says %q, want %s named, that it may hold earlier data, and to check before deleting it", warnings, want)
				}
			}
			stay := slices.DeleteFunc(slices.Clone(tc.files), func(name string) bool {
				file, isLog := strings.CutSuffix(name, "-wal")
				return strings.HasPrefix(name, "../") || isLog && slices.Contains(tc.files, file) // holds takes it with its file
			})
			p.holds(t, stay...)
		})
	}
}

// TestRestoresBesideCommands is GRD-AC10 and GRD-AC12: an owner restores backups
// while scripts run commands. After each restore that worked, everything that was
// in the backup is there. The moments that matter are made certain in
// internal/store, internal/config, internal/cli and internal/backup; this looks for
// others. It is not parallel: everything in it waits for the disk, about a second a
// round on a slow one, and so would the tests beside it.
func TestRestoresBesideCommands(t *testing.T) {
	const rounds = 10
	p := newProgram(t, forAnyFolder(t))
	dataFile(t, p.data(oldData), "shop")
	backup := filepath.Join(p.dir, "backup.db")
	s := openData(t, backup, "shop")
	message(t, s, "shop", "in the backup")
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	site := p.start(t)

	done := make(chan struct{})
	var commands sync.WaitGroup
	finish := sync.OnceFunc(func() { close(done); commands.Wait() })
	defer finish()
	for _, args := range [][]string{{"user", "list"}, {"token", "create", "shop", "laptop", "read"}, {"backup", "create"}} {
		commands.Go(func() {
			for {
				select {
				case <-done:
					return
				default:
				}
				var out, errOut bytes.Buffer
				cmd := p.run(nil, args...)
				cmd.Stdout, cmd.Stderr = &out, &errOut
				err := cmd.Run()
				var ended *exec.ExitError
				switch {
				case err == nil:
					if args[0] == "user" && !strings.Contains(out.String(), "shop") {
						t.Errorf("a command read a data file without the person in it:\n%s", out.String())
					}
				case !errors.As(err, &ended) || ended.ExitCode() != 1 || !strings.HasPrefix(errOut.String(), "Error") || strings.Contains(errOut.String(), "panic"):
					t.Errorf("%q: %v\n%s", args, err, errOut.String())
				}
			}
		})
	}

	owner, restored := signIn(t, site, "shop", passphrase), 0
	for round := range rounds {
		owner.restore(t, backup)
		// A restore that worked ends every session. One that a command was in the
		// way of changes nothing and says so.
		resp, err := owner.client.Get(site + "/admin/backups")
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode == http.StatusOK {
			continue
		}
		restored++
		owner = signIn(t, site, "shop", passphrase)
		owner.shows(t, "shop", "from shop", "in the backup")
		write(t, site, "shop", fmt.Sprint("after round ", round))
	}
	finish()
	t.Logf("%d of %d restores worked", restored, rounds)
	if restored == 0 {
		t.Fatalf("none of %d restores worked, so this tested nothing", rounds)
	}
	owner.shows(t, "shop", "from shop", "in the backup")
	if got := messagesIn(t, p.data(oldData)); !slices.Contains(got, "from shop") || !slices.Contains(got, "in the backup") {
		t.Errorf("the data file holds %q", got)
	}
	p.holds(t, oldData)
	made, err := filepath.Glob(filepath.Join(p.dir, "backups", "*.db"))
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range made {
		if got := messagesIn(t, path); !slices.Contains(got, "from shop") {
			t.Errorf("the backup %s holds %q", filepath.Base(path), got)
		}
	}
}

const storePackage = "github.com/barancezayirli/formward/internal/store"

// makesWithoutAsking: a function calls store.New, which makes a file that is not
// there, and does not choose between it and store.Open by whether the file is New.
var makesWithoutAsking = astcheck.Detector{
	Name: "a data file made without asking whether it is new",
	Match: func(f *ast.File) bool {
		names, found := astcheck.ImportedAs(f, storePackage), false
		for _, decl := range f.Decls {
			var makes, opens, asks bool
			ast.Inspect(decl, func(n ast.Node) bool {
				sel, ok := n.(*ast.SelectorExpr)
				if !ok {
					return true
				}
				id, ok := sel.X.(*ast.Ident)
				ofStore := ok && names[id.Name]
				makes = makes || ofStore && sel.Sel.Name == "New"
				opens = opens || ofStore && sel.Sel.Name == "Open"
				asks = asks || !ofStore && sel.Sel.Name == "New"
				return true
			})
			found = found || makes && !(opens && asks)
		}
		return found
	},
	Positive: map[string]string{
		"a plain call":        `package p; import "` + storePackage + `"; func f() { store.New("x") }`,
		"another name":        `package p; import s "` + storePackage + `"; func f() { s.New("x") }`,
		"as a value":          `package p; import "` + storePackage + `"; var open = store.New`,
		"both, and no asking": `package p; import "` + storePackage + `"; func f() { store.Open("x"); store.New("x") }`,
	},
	Negative: map[string]string{
		"it asks":        `package p; import "` + storePackage + `"; func f(d D) { open := store.Open; if d.New { open = store.New }; open(d.Path) }`,
		"it only opens":  `package p; import "` + storePackage + `"; func f() { store.Open("x") }`,
		"something else": `package p; import "errors"; func f() { errors.New("x") }`,
	},
}

// TestOnlyANewDataFileIsMade is GRD-AC10 for the server, whose moment between
// looking and opening no test can reach from outside: nothing that ships makes a
// data file without asking whether one was found.
func TestOnlyANewDataFileIsMade(t *testing.T) {
	t.Parallel()
	makesWithoutAsking.Verify(t)
	users := 0
	err := filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || !d.IsDir() || path == filepath.Join("internal", "store") {
			return err
		}
		if name := d.Name(); path != "." && (strings.HasPrefix(name, ".") || name == "planning" || name == "testdata") {
			return fs.SkipDir
		}
		if made, err := filepath.Glob(filepath.Join(path, "*.go")); err != nil || len(made) == 0 {
			return err
		}
		_, files := astcheck.Package(t, path)
		for name, f := range files {
			if len(astcheck.ImportedAs(f, storePackage)) > 0 {
				users++
			}
			if makesWithoutAsking.Match(f) {
				t.Errorf("GRD-AC10 %s: %s", name, makesWithoutAsking.Name)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if users < 3 {
		t.Fatalf("found only %d files that use the store, so this looked in the wrong place", users)
	}
}
