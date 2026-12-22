package backup_test

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/backup"
	"github.com/barancezayirli/formward/internal/cli"
	"github.com/barancezayirli/formward/internal/config"
	"github.com/barancezayirli/formward/internal/dirstate"
	"github.com/barancezayirli/formward/internal/store"
)

// parkedName is a name with what a restore adds to one it sets aside.
var parkedName = regexp.MustCompile(`\S+\.rollback(?:-wal)?\b`)

// TestARestoreKilledAfterAnyStep is GRD-AC10: whatever a restore leaves that is
// killed after any one of its steps, the start and every command refuse, or open
// a data file that is whole. Whoever then does what is said has every message.
func TestARestoreKilledAfterAnyStep(t *testing.T) {
	// aside copies a stop's folder, so that each look starts from the same one.
	aside := func(t *testing.T, s backup.Stop) string {
		t.Helper()
		dir := t.TempDir()
		if err := os.CopyFS(dir, os.DirFS(filepath.Dir(s.DBPath))); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(dir, filepath.Base(s.DBPath))
		t.Setenv("DB_PATH", path)
		return path
	}
	// moveBack gives each of these files the name it had.
	moveBack := func(t *testing.T, names []string) {
		t.Helper()
		if len(names) == 0 {
			t.Fatal("no parked file is named, so a person cannot get the messages back")
		}
		for _, name := range names {
			to := filepath.Join(filepath.Dir(name), strings.Replace(filepath.Base(name), backup.RollbackSuffix, "", 1))
			if _, err := os.Lstat(to); !os.IsNotExist(err) {
				t.Fatalf("%s is to be moved back over %s, which is there", name, to)
			}
			if err := os.Rename(name, to); err != nil {
				t.Fatal(err)
			}
		}
	}
	opened := func(t *testing.T) []string {
		t.Helper()
		file, err := config.ResolveDBPath()
		if err != nil || file.New {
			t.Fatalf("got %+v, %v; want the data file", file, err)
		}
		s, err := store.Open(file.Path)
		if err != nil {
			t.Fatal(err)
		}
		defer s.Close()
		var state string
		if err := s.DB().QueryRow("PRAGMA integrity_check").Scan(&state); err != nil || state != "ok" {
			t.Fatalf("the file is not whole: %q, %v", state, err)
		}
		rows, err := s.DB().Query("SELECT id FROM forms UNION ALL SELECT id FROM submissions ORDER BY id")
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var ids []string
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				t.Fatal(err)
			}
			ids = append(ids, id)
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		return ids
	}

	for _, end := range []string{backup.Works, backup.CannotBeMoved, backup.CannotBeOpen} {
		stops := backup.StopsOf(t, end)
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
					names := slices.Compact(slices.Sorted(slices.Values(parkedName.FindAllString(refusal.Error(), -1))))
					if len(names) > 1 && !strings.Contains(refusal.Error(), "both") {
						t.Errorf("the refusal does not say that both go back: %q", refusal)
					}
					moveBack(t, names)
					if got := opened(t); !slices.Equal(got, backup.Had) {
						t.Errorf("after doing what is said it holds %q, want %q. It said:\n%s", got, backup.Had, refusal)
					}
					return
				}

				parked := file.ParkedCopies()
				got := opened(t)
				if slices.Equal(got, backup.Had) {
					return
				}
				// What the failed opening wrote may be there too.
				if restored := slices.DeleteFunc(slices.Clone(got), func(id string) bool { return id == "half" }); !slices.Equal(restored, backup.InBackup) {
					t.Fatalf("it holds %q, want all the install had or what was restored", got)
				}
				if stop.Finished {
					// Only what nobody needs is left, and never a log without its file.
					left, err := filepath.Glob(path + backup.RollbackSuffix + "-wal")
					if err != nil {
						t.Fatal(err)
					}
					if _, err := os.Lstat(path + backup.RollbackSuffix); len(left) != 0 && err != nil {
						t.Errorf("the parked log is left without its file: %v", err)
					}
					return
				}
				// What the start warns of is what brings everything back.
				path = aside(t, stop)
				for _, part := range []string{"", "-wal", "-shm"} {
					if err := os.Remove(path + part); err != nil && !os.IsNotExist(err) {
						t.Fatal(err)
					}
				}
				for i, name := range parked {
					parked[i] = filepath.Join(filepath.Dir(path), filepath.Base(name))
				}
				moveBack(t, parked)
				if got := opened(t); !slices.Equal(got, backup.Had) {
					t.Errorf("with the copies the start warns of moved back it holds %q, want %q", got, backup.Had)
				}
			})
		}
	}
}
