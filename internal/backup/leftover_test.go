package backup

import (
	"bytes"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// SeedBackupFile is seedBackupFile for the tests beside this package.
var SeedBackupFile = seedBackupFile

// TestSharedMemoryAloneStopsNoRestore is F3: shared memory whose data file is not
// there holds no message and nobody's turn to write. A restore that finds one goes on,
// says nothing of it, and leaves none, however it ends. What was left of an upload is
// the start's to remove, and stops a restore no more. It is not parallel, since the log
// is one for the whole program.
func TestSharedMemoryAloneStopsNoRestore(t *testing.T) {
	type found struct{ name, holds string }
	garbage := strings.Repeat("of a restore that was killed ", 1200) // longer than one that is new
	for _, left := range []found{
		{"live.db" + rollbackSuffix + "-shm", garbage},
		{"live.db" + rollbackSuffix + "-shm", ""},
		{"formward-import-1.db-shm", garbage},
		{"formward-import-1.db-wal", garbage},
		{"formward-import-1.db-journal", garbage},
		{"formward-import-1.db", garbage},
	} {
		for _, walMode := range []bool{true, false} { // without it the data file has no shared memory that takes the place
			for end, want := range map[string]string{Works: "f2", CannotBeMoved: "f1", CannotBeOpen: "f1"} {
				if (!walMode || end != Works) && !strings.Contains(left.name, rollbackSuffix) {
					continue // what an upload left has no part in how a restore ends
				}
				t.Run(fmt.Sprintf("F3 %s of %d bytes, in WAL mode %v, %s", left.name, len(left.holds), walMode, end), func(t *testing.T) {
					live, dbPath, upload := restoreFixture(t)
					if !walMode {
						outOfWALMode(t, live, dbPath)
					}
					if err := os.WriteFile(filepath.Join(filepath.Dir(dbPath), left.name), []byte(left.holds), 0o600); err != nil {
						t.Fatal(err)
					}
					s := &steppedStore{Store: live, path: dbPath}
					s.onClosed = func() {
						if end == CannotBeMoved {
							if err := os.Remove(upload); err != nil {
								t.Fatal(err)
							}
						}
					}
					s.onOpen = func(n int) error {
						if n == 1 && end == CannotBeOpen {
							return errors.New(end)
						}
						return nil
					}
					var logged bytes.Buffer
					before := log.Writer()
					log.SetOutput(&logged)
					err := Import(s, upload, dbPath)
					log.SetOutput(before)
					if (err == nil) != (end == Works) || err != nil && !errors.Is(err, ErrRolledBack) {
						t.Fatalf("the restore ended with %v", err)
					}
					if strings.Contains(logged.String(), left.name) {
						t.Errorf("the log speaks of it: %q", logged.String())
					}
					if still, err := filepath.Glob(dbPath + rollbackSuffix + "*"); err != nil || len(still) != 0 {
						t.Errorf("this is left: %q, %v", still, err)
					}
					holds(t, live, dbPath, []string{want})
				})
			}
		}
	}
}
