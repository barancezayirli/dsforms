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
	"github.com/barancezayirli/formward/internal/dirstate"
)

// A restore changes everything in the data file while the server and the commands go
// on. These tests run the built program through that, and through each way its data
// file can be named.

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
		{"with its log", "", []string{oldData, oldParked, oldParked + "-wal"}, []string{"data/" + oldParked, "data/" + oldParked + "-wal"}},
		{"with its journal", "", []string{oldData, oldParked, oldParked + "-journal"}, []string{"data/" + oldParked, "data/" + oldParked + "-journal"}},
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
				case strings.HasSuffix(name, "-wal"), strings.HasSuffix(name, "-journal"):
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
				file, isLog := strings.CutSuffix(name, "-wal")                                    // a journal stays by its own name
				return strings.HasPrefix(name, "../") || isLog && slices.Contains(tc.files, file) // holds takes it with its file
			})
			p.holds(t, stay...)
		})
	}
}

// leftBeside makes what an owner leaves who moves the data file of an app that was
// stopped by force to another folder, with a link in its place, and forgets the log.
// The message "still in the log" is in that log alone.
func leftBeside(t *testing.T, p *program) (link, real string) {
	t.Helper()
	link, real = p.data(oldData), filepath.Join(p.dir, "away", "real.db")
	if err := os.Mkdir(filepath.Dir(real), 0o755); err != nil {
		t.Fatal(err)
	}
	stoppedByForce(t, link, "shop")
	for _, err := range []error{os.Remove(link + "-shm"), os.Rename(link, real), os.Symlink(real, link)} {
		if err != nil {
			t.Fatal(err)
		}
	}
	return link, real
}

// setTo are the ways to say that the data file is the one with the old name.
var setTo = map[string]string{"no path set": "", "the path is set": "data/" + oldData, "the path is an address": "file:data/" + oldData}

// TestALogLeftBesideALinkIsRefused is GRD-AC10: SQLite never reads that log, and once
// the app has started, putting it where it belongs would undo what came since. So the
// server and every command stop before that, and only the owner knows whose log it is.
func TestALogLeftBesideALinkIsRefused(t *testing.T) {
	t.Parallel()
	built := forAnyFolder(t)
	for how, set := range setTo {
		for moved, messages := range map[bool][]string{true: {"from shop", "still in the log"}, false: {"from shop"}} {
			t.Run(fmt.Sprintf("GRD-AC10 %s, the owner moved the file: %v", how, moved), func(t *testing.T) {
				t.Parallel()
				p := newProgram(t, built)
				p.db = set
				link, real := leftBeside(t, p)

				server := p.refuses(t)
				for _, args := range everyCommand {
					if said := p.refuses(t, args...); !strings.HasPrefix(said, "Error: ") || reason(t, said) != reason(t, server) {
						t.Errorf("%q says %q, want \"Error: \" and what the server says:\n%s", args, said, server)
					}
				}
				why := strings.ReplaceAll(reason(t, server), "data/"+oldData, link)
				for _, want := range []string{link + "-wal", "is not used", real, "nowhere else"} {
					if !strings.Contains(why, want) {
						t.Errorf("it does not say %q:\n%s", want, why)
					}
				}
				dirstate.NamesWhatIsThere(t, why)
				dirstate.Advised(t, why, moved)[0].Do(t, nil)
				if _, err := os.Lstat(link + "-wal"); !errors.Is(err, fs.ErrNotExist) {
					t.Errorf("after doing what it says the log is still beside the link: %v", err)
				}
				if to, err := os.Readlink(link); err != nil || to != real {
					t.Fatalf("the link leads to %q, %v", to, err)
				}
				p.start(t)
				if got := messagesIn(t, real); !slices.Equal(got, messages) {
					t.Errorf("after doing what it says the app has %q, want %q. It said:\n%s", got, messages, why)
				}
				p.holds(t, oldData)
			})
		}
	}
}

// TestAStartWarnsOfALogBesideALink is GRD-AC10: the file has a log of its own where
// the link leads, so it has been in use since, and the one beside the link can only
// be kept. The start says so, and doing what it says loses nothing.
func TestAStartWarnsOfALogBesideALink(t *testing.T) {
	t.Parallel()
	built := forAnyFolder(t)
	for how, set := range setTo {
		t.Run("GRD-AC10 "+how, func(t *testing.T) {
			t.Parallel()
			p := newProgram(t, built)
			p.db = set
			link, real := leftBeside(t, p)
			beside := link + "-wal"
			log, err := os.ReadFile(beside)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(real+"-wal", log, 0o600); err != nil {
				t.Fatal(err)
			}
			warnings := func() (lines []string) {
				for _, line := range strings.Split(strings.ReplaceAll(p.logged(), "data/"+oldData, link), "\n") {
					if strings.Contains(line, beside) {
						lines = append(lines, line)
					}
				}
				return lines
			}

			p.command(t, "user", "list")
			// The command was the last to use the file, so its log went into it.
			if err := os.WriteFile(real+"-wal", log, 0o600); err != nil {
				t.Fatal(err)
			}
			write(t, p.start(t), "shop", "since the start")
			said := warnings()
			if len(said) != 1 {
				t.Fatalf("the log names %s in %q, want one warning", filepath.Base(beside), said)
			}
			for _, want := range []string{"is not used", real, "nowhere else"} {
				if !strings.Contains(said[0], want) {
					t.Errorf("the warning %q does not say %q", said[0], want)
				}
			}
			dirstate.NamesWhatIsThere(t, said[0])
			advised := dirstate.Advised(t, said[0], true)
			if len(advised) != 1 {
				t.Fatalf("the warning %q has %d ways, want one", said[0], len(advised))
			}
			advised[0].Do(t, nil)
			if to, err := os.Readlink(link); err != nil || to != real {
				t.Fatalf("the link leads to %q, %v", to, err)
			}
			p.start(t)
			if last := warnings(); len(last) != 0 {
				t.Errorf("it is gone, and the log says %q", last)
			}
			if got := messagesIn(t, real); !slices.Equal(got, []string{"from shop", "since the start", "still in the log"}) {
				t.Errorf("after doing what the warning says the app has %q. It said: %s", got, said[0])
			}
			p.holds(t, oldData)
		})
	}
}

// TestALogThatIsStillAside is GRD-AC10: the owner moved the data file back after an
// interrupted restore, and not its log or journal. The server and every command
// refuse, rather than show an app without the newest messages or open a file that
// is not whole. Doing what they say brings everything.
func TestALogThatIsStillAside(t *testing.T) {
	t.Parallel()
	built := forAnyFolder(t)
	for part, messages := range map[string][]string{"-wal": {"from shop", "still in the log"}, "-journal": {"from shop"}} {
		t.Run("GRD-AC10 "+part, func(t *testing.T) {
			t.Parallel()
			p := newProgram(t, built)
			if part == "-wal" {
				stoppedByForce(t, p.data(oldData), "shop")
				if err := os.Remove(p.data(oldData + "-shm")); err != nil {
					t.Fatal(err)
				}
			} else {
				dataFile(t, p.data(oldData), "shop")
				dirstate.HalfWritten(t, p.data(oldData))
			}
			if err := os.Rename(p.data(oldData+part), p.data(oldParked+part)); err != nil {
				t.Fatal(err)
			}

			server := p.refuses(t)
			for _, args := range everyCommand {
				if said := p.refuses(t, args...); !strings.HasPrefix(said, "Error: ") || reason(t, said) != reason(t, server) {
					t.Errorf("%q says %q, want \"Error: \" and what the server says:\n%s", args, said, server)
				}
			}
			why := strings.ReplaceAll(reason(t, server), "data/", p.data()+"/")
			dirstate.NamesWhatIsThere(t, why)
			dirstate.Advised(t, why, true)[0].Do(t, nil)
			signIn(t, p.start(t), "shop", passphrase).shows(t, "shop", messages...)
			p.holds(t, oldData)
		})
	}
}

// TestALoopOfLinksIsRefused is GRD-R5: links on the way to the data file that lead
// back to themselves, also over a folder that is not there. It says so and ends.
func TestALoopOfLinksIsRefused(t *testing.T) {
	t.Parallel()
	built := forAnyFolder(t)
	for _, tc := range []struct {
		set   string
		links map[string]string
	}{
		{"data/loop/../x.db", map[string]string{"loop": "loop"}},
		{"data/loop/../x.db", map[string]string{"loop": "gone/../loop"}},
		{"data/loop/../x.db", map[string]string{"loop": "gone/../other", "other": "gone/../loop"}},
		{"file:data/loop/../x.db", map[string]string{"loop": "gone/../loop"}},
		{"data/loop", map[string]string{"loop": "gone/../loop"}},
		{"data/loop", map[string]string{"loop": "loop/../loop"}},
	} {
		t.Run(fmt.Sprint("GRD-R5 ", tc.set, " ", tc.links), func(t *testing.T) {
			t.Parallel()
			p := newProgram(t, built)
			p.db = tc.set
			dataFile(t, p.data("x.db"), "shop")
			for name, to := range tc.links {
				if err := os.Symlink(to, p.data(name)); err != nil {
					t.Fatal(err)
				}
			}
			for _, args := range [][]string{nil, {"user", "list"}} {
				said := p.refuses(t, args...)
				if len(said) > 1000 {
					t.Fatalf("%q says far too much: %.300s", args, said)
				}
				if !strings.Contains(said, "in a loop") || !strings.Contains(said, "data/loop") || strings.Contains(said, "Cannot read the data folder") {
					t.Errorf("%q says %q, want that data/loop is a loop, and nothing wrong with the folder", args, said)
				}
			}
		})
	}
}

// TestTheGuideSaysARestartIsSafe is GRD-AC10: one advice everywhere. A start that
// finds something missing stops, so nobody has to keep the service from starting.
func TestTheGuideSaysARestartIsSafe(t *testing.T) {
	t.Parallel()
	guide := strings.Join(strings.Fields(contentOf(t, filepath.Join("docs", "operations.md"))), " ")
	if !strings.Contains(guide, "restart is safe") || regexp.MustCompile(`(?i)\bnot (?:to )?restart`).MatchString(guide) {
		t.Error("docs/operations.md does not say that a restart is safe, or still says not to restart")
	}
	if !strings.Contains(guide, "-journal") {
		t.Error("docs/operations.md does not name the fourth file of a database, its -journal")
	}
}

// TestRestoresBesideCommands is GRD-AC10 and GRD-AC12: an owner restores backups
// while scripts run commands. After each restore that worked, everything that was
// in the backup is there. The moments that matter are made certain in internal/backup;
// this looks for others. It is not parallel: everything in it waits for the disk, about a second a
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
				case !errors.As(err, &ended) || ended.ExitCode() != 1 || !strings.Contains("\n"+errOut.String(), "\nError") || strings.Contains(errOut.String(), "panic"):
					t.Errorf("%q: %v\n%s", args, err, errOut.String())
				}
			}
		})
	}

	owner, restored := signIn(t, site, "shop", passphrase), 0
	for round := range rounds {
		owner.restore(t, backup)
		// A restore that worked ends every session. One that had no turn changes
		// nothing and says so.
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

const (
	storePackage  = "github.com/barancezayirli/formward/internal/store"
	dbconnPackage = "github.com/barancezayirli/formward/internal/dbconn"
)

// makesWithoutAsking: a function calls store.New, which makes a file that is not
// there, and does not choose between it and store.Open by whether the file is New. Or
// it calls what store.New makes one with.
var makesWithoutAsking = astcheck.Detector{
	Name: "a data file made without asking whether it is new",
	Match: func(f *ast.File) bool {
		names, below, found := astcheck.ImportedAs(f, storePackage), astcheck.ImportedAs(f, dbconnPackage), false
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
				found = found || ok && below[id.Name] && sel.Sel.Name == "Create"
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
		"past the store":      `package p; import "` + dbconnPackage + `"; func f() { dbconn.Create("x") }`,
		"both, and no asking": `package p; import "` + storePackage + `"; func f() { store.Open("x"); store.New("x") }`,
	},
	Negative: map[string]string{
		"it asks":        `package p; import "` + storePackage + `"; func f(d D) { open := store.Open; if d.New { open = store.New }; open(d.Path) }`,
		"it only opens":  `package p; import "` + storePackage + `"; func f() { store.Open("x") }`,
		"it connects":    `package p; import "` + dbconnPackage + `"; func f(err error) { dbconn.Busy(err) }`,
		"something else": `package p; import "errors"; func f() { errors.New("x") }`,
	},
}

// TestOnlyANewDataFileIsMade is GRD-AC10 for the server, whose moment between
// looking and opening no test can reach from outside: nothing that ships makes a
// data file without asking whether one was found. The store makes them, and service.Open the
// main database of the hosted service, which is made only where nothing says that one was
// there: internal/service/open_test.go.
func TestOnlyANewDataFileIsMade(t *testing.T) {
	t.Parallel()
	makers := []string{filepath.Join("internal", "store"), filepath.Join("internal", "service")}
	makesWithoutAsking.Verify(t)
	astcheck.Declared(t, ".", storePackage+".New", storePackage+".Open", dbconnPackage+".Create")
	// It makes one on purpose, in a new temporary folder of its own, and is run by hand alone: nothing of it ships.
	byHand := filepath.Join("e2e", "support", "agentruns", "run")
	users := 0
	err := filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || !d.IsDir() || slices.Contains(makers, path) {
			return err
		}
		if name := d.Name(); path != "." && (strings.HasPrefix(name, ".") || name == "planning" || name == "testdata" || name == "node_modules") {
			return fs.SkipDir
		}
		if path == byHand {
			return nil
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
