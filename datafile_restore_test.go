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
	"slices"
	"strings"
	"sync"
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
	for _, tc := range []struct{ set, file, link string }{
		{set: "data//elsewhere.db/", file: "elsewhere.db"},
		{set: "data/my shop #1 100%.db", file: "my shop #1 100%.db"},
		{set: "data/elsewhere.db?cache=private", file: "elsewhere.db"},
		{set: "file:data/my%20shop.db?_pragma=user_version(77)", file: "my shop.db"},
		{file: oldData, link: "away.db"},
	} {
		t.Run("GRD-R5 "+tc.set+tc.link, func(t *testing.T) {
			t.Parallel()
			p := newProgram(t, built)
			p.db = tc.set
			if tc.link == "" {
				dataFile(t, p.data(tc.file), "shop")
			} else {
				dataFile(t, filepath.Join(p.dir, tc.link), "shop")
				if err := os.Symlink(filepath.Join("..", tc.link), p.data(tc.file)); err != nil {
					t.Fatal(err)
				}
			}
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

// TestAStartWarnsOfAParkedCopy is GRD-AC10 (design E2): the file is used, and the
// copy an interrupted restore left beside it, which can hold more, is named once.
func TestAStartWarnsOfAParkedCopy(t *testing.T) {
	t.Parallel()
	built := forAnyFolder(t)
	for _, tc := range []struct {
		name, set   string
		files, says []string
	}{
		{"the old name", "", []string{oldData, oldParked}, []string{"data/" + oldParked}},
		{"the new name", "", []string{newData, newParked}, []string{"data/" + newParked}},
		{"a path that is set", "data/elsewhere.db", []string{"elsewhere.db", "elsewhere.db.rollback"}, []string{"data/elsewhere.db.rollback"}},
		{"an address", "file:data/elsewhere.db", []string{"elsewhere.db", "elsewhere.db.rollback"}, []string{"data/elsewhere.db.rollback"}},
		{"no parked copy", "", []string{oldData}, nil},
	} {
		t.Run("GRD-AC10 "+tc.name, func(t *testing.T) {
			t.Parallel()
			p := newProgram(t, built)
			p.db = tc.set
			for _, name := range tc.files {
				dataFile(t, p.data(name), "shop")
			}
			p.start(t)
			var warnings []string
			for _, line := range strings.Split(p.logged(), "\n") {
				if strings.Contains(line, ".rollback") {
					warnings = append(warnings, line)
				}
			}
			if len(warnings) != len(tc.says) {
				t.Fatalf("the log has the warnings %q, want %d", warnings, len(tc.says))
			}
			for i, want := range tc.says {
				if !strings.Contains(warnings[i], want) || !strings.Contains(warnings[i], "earlier data") || !strings.Contains(warnings[i], "delet") {
					t.Errorf("the log says %q, want %s named, that it may hold earlier data, and to check before deleting it", warnings[i], want)
				}
			}
			p.holds(t, tc.files...)
		})
	}
}

// TestRestoresBesideCommands is GRD-AC10 and GRD-AC12: an owner restores backups
// while scripts run commands. After each restore that worked, everything that was
// in the backup is there. The moments that matter are made certain in
// internal/store, internal/config and internal/cli; this looks for others.
func TestRestoresBesideCommands(t *testing.T) {
	t.Parallel()
	const rounds = 100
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
