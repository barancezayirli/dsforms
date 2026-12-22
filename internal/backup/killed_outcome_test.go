package backup_test

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/backup"
	"github.com/barancezayirli/formward/internal/cli"
	"github.com/barancezayirli/formward/internal/config"
	"github.com/barancezayirli/formward/internal/dirstate"
	"github.com/barancezayirli/formward/internal/store"
)

// TestARestoreKilledAfterAnyStep is GRD-AC10: whatever a restore leaves that is
// killed after any one of its steps, the start and every command refuse, or open
// a data file that is whole. Whoever then does what is said has every message.
func TestARestoreKilledAfterAnyStep(t *testing.T) {
	// opened gives what the app then has.
	opened := func(t *testing.T) (ids []string, torn bool) {
		t.Helper()
		file, err := config.ResolveDBPath()
		if err != nil || file.New {
			t.Fatalf("got %+v, %v; want the data file", file, err)
		}
		return contents(t, file.Path)
	}

	log, journal, both := backup.Kept{Log: true}, backup.Kept{Journal: true}, backup.Kept{Journal: true, Log: true}
	for _, run := range []struct {
		end  string
		kept backup.Kept
	}{
		{backup.Works, log}, {backup.CannotBeMoved, log}, {backup.CannotBeOpen, log},
		{backup.Works, journal}, {backup.CannotBeMoved, journal}, {backup.CannotBeOpen, journal},
		{backup.Works, both}, {backup.CannotBeMoved, both}, {backup.CannotBeOpen, both},
	} {
		end := run.end
		switch run.kept {
		case journal:
			end += ", with journals"
		case both:
			end += ", with a journal and a log"
		}
		stops := backup.StopsOf(t, run.end, run.kept)
		back := 0 // the steps of an undoing: a file goes back to its name
		for _, stop := range stops {
			if from, _, moved := strings.Cut(stop.Step, " to "); moved && strings.Contains(from, backup.RollbackSuffix) {
				back++
			}
		}
		if (back > 0) != (run.end != backup.Works) {
			t.Fatalf("%s: %d steps of it put a file back", end, back)
		}
		if len(stops) < 2 {
			t.Fatalf("%s: found only %d steps, so this looks in the wrong place", end, len(stops))
		}
		for i, stop := range stops {
			t.Run(fmt.Sprintf("GRD-AC10 %s, step %d", end, i+1), func(t *testing.T) {
				t.Logf("killed after: %s", stop.Step)
				path := aside(t, stop)
				t.Setenv("BACKUP_LOCAL_DIR", t.TempDir())
				before := dirstate.Of(t, filepath.Dir(path))
				file, refusal := config.ResolveDBPath()
				if after := dirstate.Of(t, filepath.Dir(path)); after != before {
					t.Errorf("looking changed the folder")
				}

				if refusal != nil {
					for _, args := range [][]string{{"user", "list"}, {"token", "list", "admin"}, {"backup", "create"}} {
						var out, errOut bytes.Buffer
						if code := cli.Run(args, &out, &errOut); code != 1 || out.Len() != 0 || !strings.Contains(errOut.String(), refusal.Error()) {
							t.Errorf("%q ended with %d, %q, %q; want the refusal", args, code, out.String(), errOut.String())
						}
					}
					if after := dirstate.Of(t, filepath.Dir(path)); after != before {
						t.Errorf("a command changed the folder")
					}
					dirstate.NamesWhatIsThere(t, refusal.Error())
					if ways := dirstate.Advised(t, refusal.Error(), false); len(ways) != 1 {
						t.Errorf("it gives %d ways, want one: it knows whose each file is", len(ways))
					} else {
						ways[0].Do(t, nil)
					}
					if got, torn := opened(t); torn || !slices.Equal(got, backup.Had) {
						t.Errorf("after doing what is said it holds %q, torn %v, want %q. It said:\n%s", got, torn, backup.Had, refusal)
					}
					canWrite(t, path)
					return
				}

				// A log or a journal is never left aside without its file: whoever is
				// told to move it back would give it to the restored one.
				for _, part := range []string{"-wal", "-journal"} {
					info, err := os.Lstat(path + backup.RollbackSuffix + part)
					if _, none := os.Lstat(path + backup.RollbackSuffix); err == nil && info.Size() > 0 && none != nil {
						t.Errorf("GRD-AC10 %s%s is left without its file", backup.RollbackSuffix, part)
					}
				}
				parked := file.ParkedCopies()
				got, torn := opened(t)
				if !torn {
					canWrite(t, path) // F3: no restore is running any more
				}
				if !torn && slices.Equal(got, backup.Had) {
					return
				}
				// What the failed opening wrote may be there too. Where that was
				// stopped in the middle of a write, the undoing takes its journal
				// away before the file: from then until the file is gone the start
				// opens a file with half a write in it, and it must warn of the one
				// that is whole.
				name := "without " + filepath.Base(path)
				taken := run.kept.Journal && run.end == backup.CannotBeOpen && slices.Contains([]string{name + "-journal", name + "-wal"}, stop.Step)
				if restored := slices.DeleteFunc(slices.Clone(got), func(id string) bool { return id == "half" }); !taken && (torn || !slices.Equal(restored, backup.InBackup)) {
					t.Fatalf("it holds %q, torn %v, want all the install had or what was restored", got, torn)
				}
				if stop.Finished {
					return // what is left aside nobody needs
				}
				// What the start warns of is what brings everything back.
				path = aside(t, stop)
				for _, part := range []string{"", "-wal", "-shm", "-journal"} {
					if err := os.Remove(path + part); err != nil && !os.IsNotExist(err) {
						t.Fatal(err)
					}
				}
				for _, name := range parked {
					from := filepath.Join(filepath.Dir(path), filepath.Base(name))
					if err := os.Rename(from, strings.Replace(from, backup.RollbackSuffix, "", 1)); err != nil {
						t.Fatal(err)
					}
				}
				if got, torn := opened(t); torn || !slices.Equal(got, backup.Had) {
					t.Errorf("with the copies the start warns of moved back it holds %q, torn %v, want %q", got, torn, backup.Had)
				}
			})
		}
	}
}

// aside copies a stop's folder, so that each look starts from the same one, and
// gives the data file's place in it.
func aside(t *testing.T, s backup.Stop) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS(filepath.Dir(s.DBPath))); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, filepath.Base(s.DBPath))
	t.Setenv("DB_PATH", path)
	return path
}

// TestTheRestoreAfterOneThatWasKilled is F3: whatever was left, after what the start
// says is done, the next restore works. It stops first only for a file, a log or a
// journal that was set aside, and then works after what it says is done.
func TestTheRestoreAfterOneThatWasKilled(t *testing.T) {
	next := filepath.Join(t.TempDir(), "next.db")
	backup.SeedBackupFile(t, next, "next")
	upload, err := os.ReadFile(next)
	if err != nil {
		t.Fatal(err)
	}
	want, _ := contents(t, next)
	for _, end := range []string{backup.Works, backup.CannotBeOpen} { // every step there is
		stops := backup.StopsOf(t, end, backup.Kept{Log: true})
		alone := 0 // the stops that leave shared memory with no file
		for i, stop := range stops {
			t.Run(fmt.Sprintf("F3 %s, step %d", end, i+1), func(t *testing.T) {
				t.Logf("killed after: %s", stop.Step)
				path := aside(t, stop)
				there := func(part string) bool { _, err := os.Lstat(path + part); return err == nil }
				if there(backup.RollbackSuffix+"-shm") && !there(backup.RollbackSuffix) || there("-shm") && !there("") {
					alone++
				}
				if _, refusal := config.ResolveDBPath(); refusal != nil {
					dirstate.Advised(t, refusal.Error(), false)[0].Do(t, nil)
				}
				s, err := store.Open(path)
				if err != nil {
					t.Fatal(err)
				}
				defer s.Close()
				restore := func() error {
					t.Helper()
					again := filepath.Join(filepath.Dir(path), "next.db")
					if err := os.WriteFile(again, upload, 0o600); err != nil {
						t.Fatal(err)
					}
					return backup.Import(s, again, path)
				}
				holdsSomething := there(backup.RollbackSuffix) || there(backup.RollbackSuffix+"-wal") || there(backup.RollbackSuffix+"-journal")
				err = restore()
				if stopped := errors.Is(err, backup.ErrNotAttempted); stopped != holdsSomething {
					t.Errorf("the next restore ended with %v; is there something to keep: %v", err, holdsSomething)
				}
				if err != nil {
					dirstate.Advised(t, err.Error(), false)[0].Do(t, nil)
					if err := restore(); err != nil {
						t.Fatalf("after doing what it says the next restore ended with %v", err)
					}
				}
				if got, torn := contents(t, path); torn || !slices.Equal(got, want) {
					t.Errorf("it holds %q, torn %v, want %q", got, torn, want)
				}
				if left, err := filepath.Glob(path + backup.RollbackSuffix + "*"); err != nil || len(left) != 0 {
					t.Errorf("this is left: %q, %v", left, err)
				}
			})
		}
		if alone == 0 {
			t.Errorf("%s: no step left shared memory alone, so this looks in the wrong place", end)
		}
	}
}

// TestARestoreThatCannotBeUndoneSaysWhatToDo is GRD-AC10. There are two roads to
// every message: to do what the restore said, and to start again, which it says is
// safe, and do what that says.
func TestARestoreThatCannotBeUndoneSaysWhatToDo(t *testing.T) {
	for _, stays := range backup.Stays {
		t.Run(fmt.Sprintf("GRD-AC10 this stays: %q", stays), func(t *testing.T) {
			dbPath, said := backup.Stranded(t, stays)
			dirstate.NamesWhatIsThere(t, said)
			if !strings.Contains(said, "restart is safe") || strings.Contains(said, "not restart") || strings.Contains(said, "before restarting") {
				t.Errorf("it does not say that a restart is safe:\n%s", said)
			}
			if strings.Contains(said, "default admin") {
				t.Errorf("it still warns of an empty install, which no start makes:\n%s", said)
			}

			asItWas := t.TempDir()
			if err := os.CopyFS(asItWas, os.DirFS(filepath.Dir(dbPath))); err != nil {
				t.Fatal(err)
			}
			had := func(road string) {
				t.Helper()
				file, err := config.ResolveDBPath()
				if err != nil {
					t.Fatalf("%s: %v", road, err)
				}
				if got, torn := contents(t, file.Path); torn || !slices.Equal(got, backup.Had) {
					t.Errorf("%s: it holds %q, torn %v, want %q. It said:\n%s", road, got, torn, backup.Had, said)
				}
			}
			t.Setenv("DB_PATH", dbPath)
			dirstate.Advised(t, said, false)[0].Do(t, nil)
			had("doing what the restore says")

			again := filepath.Join(asItWas, filepath.Base(dbPath))
			t.Setenv("DB_PATH", again)
			file, refusal := config.ResolveDBPath()
			if refusal == nil { // the restored file is in use, and the other is named
				if !slices.Contains(file.ParkedCopies(), again+backup.RollbackSuffix) {
					t.Errorf("the start warns only of %q", file.ParkedCopies())
				}
				return
			}
			dirstate.Advised(t, refusal.Error(), false)[0].Do(t, nil)
			had("starting again and doing what that says")
		})
	}
}

// canWrite fails unless a write to the data file is done, by the server or a command
// that starts now.
func canWrite(t *testing.T, path string) {
	t.Helper()
	s, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.CreateForm(store.Form{ID: "after the start", Name: "after"}); err != nil {
		t.Errorf("F3 after a restore that was killed nobody can write: %v", err)
	}
}

// contents lists what is in a data file, unless that is torn: not whole.
func contents(t *testing.T, path string) (ids []string, torn bool) {
	t.Helper()
	s, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var state, all string
	if err := s.DB().QueryRow("PRAGMA integrity_check").Scan(&state); err != nil || state != "ok" {
		return nil, true
	}
	if err := s.DB().QueryRow("SELECT coalesce(group_concat(id, ' '), '') FROM (SELECT id FROM forms UNION ALL SELECT id FROM submissions ORDER BY id)").Scan(&all); err != nil {
		t.Fatal(err)
	}
	return strings.Fields(all), false
}
