package backup

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/dirstate"
	"github.com/barancezayirli/formward/internal/store"
)

// How a restore ends, for StopsOf.
const (
	Works         = "it works"
	CannotBeMoved = "the upload cannot be moved into place"
	CannotBeOpen  = "the restored file cannot be opened"
)

// Kept is what the data file keeps beside it, for StopsOf.
type Kept struct{ Journal, Log bool }

// Stop is what a restore leaves that is killed after one of its steps.
type Stop struct {
	Step     string
	DBPath   string // of the data file, in a folder that holds what was there then
	Finished bool   // the restored file was open and in use by then
}

// What the data file had, with the form "late" only in its log or only in a file
// that needs its journal to be whole, and what is in the
// backup. The messages lie in parts of the file that the last write leaves alone,
// so one file read with the other's log shows.
var Had, InBackup = []string{"f1", "had", "late"}, []string{"backed-up", "f2"}

// StopsOf runs one restore to its end and returns a stop for each file it moved
// or removed. A command has the data file open and writes last, after the restore
// wrote the log into the file. With a journal, the data file is not in WAL mode, that
// command is killed in the middle of its write, and so is who opens the restored
// file when it cannot be opened. With both, "late" is in a log over that. It replaces
// rename and remove, so its test must not be parallel.
func StopsOf(t *testing.T, end string, kept Kept) []Stop {
	t.Helper()
	live, dbPath, upload := restoreFixture(t)
	defer live.Close()
	if err := live.CreateSubmission(store.Submission{ID: Had[1], FormID: "f1", RawData: "{}"}); err != nil {
		t.Fatal(err)
	}
	saved, err := sql.Open("sqlite", upload)
	if err != nil {
		t.Fatal(err)
	}
	_, err = saved.Exec("INSERT INTO submissions (id, form_id, data) VALUES (?, 'f2', '{}')", InBackup[0])
	if err := errors.Join(err, saved.Close()); err != nil {
		t.Fatal(err)
	}
	var beside *sql.DB
	if kept.Journal {
		if !kept.Log {
			if err := live.CreateForm(store.Form{ID: Had[2], Name: Had[2]}); err != nil {
				t.Fatal(err)
			}
		}
		outOfWALMode(t, live, dbPath)
	} else {
		beside = besideTheServer(t, dbPath)
	}
	opened := false
	s := &steppedStore{Store: live, path: dbPath}
	s.onAsk = func(n int) {
		if n == 1 && end == CannotBeMoved {
			if err := os.Remove(upload); err != nil {
				t.Fatal(err)
			}
		}
	}
	s.onClosed = func() {
		late := fmt.Sprintf("INSERT INTO forms (id, name) VALUES ('%s', 'late')", Had[2])
		if !kept.Journal {
			if _, err := beside.Exec(late); err != nil {
				t.Fatal(err)
			}
			return
		}
		dirstate.HalfWritten(t, dbPath)
		if kept.Log {
			dirstate.AddLog(t, dbPath, late)
		}
	}
	s.onOpen = func(n int) error {
		if n > 1 || end != CannotBeOpen {
			opened = end == Works
			return nil
		}
		if kept.Journal {
			dirstate.HalfWritten(t, dbPath)
		} else {
			leaveALog(t, dbPath)
		}
		return errors.New(CannotBeOpen)
	}

	var stops []Stop
	stop := func(step string) {
		dir := t.TempDir()
		if err := os.CopyFS(dir, os.DirFS(filepath.Dir(dbPath))); err != nil {
			t.Fatal(err)
		}
		stops = append(stops, Stop{Step: step, DBPath: filepath.Join(dir, filepath.Base(dbPath)), Finished: opened})
	}
	realRename, realRemove := rename, remove
	defer func() { rename, remove = realRename, realRemove }()
	rename = func(from, to string) error {
		err := realRename(from, to)
		if err == nil {
			stop(fmt.Sprintf("%s to %s", filepath.Base(from), filepath.Base(to)))
		}
		return err
	}
	remove = func(name string) error {
		err := realRemove(name)
		if err == nil {
			stop("without " + filepath.Base(name))
		}
		return err
	}
	if err := Import(s, upload, dbPath); (err == nil) != (end == Works) {
		t.Fatalf("the restore ended with %v", err)
	}
	return stops
}

// besideTheServer has the data file open as a command does, until the test ends. It
// is another connection and no other process, which takes long to start.
func besideTheServer(t *testing.T, path string) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if err := db.Ping(); err != nil {
		t.Fatal(err)
	}
	return db
}

// leaveALog opens a file, writes to it and leaves its log beside it, as an opening
// does that fails half way.
func leaveALog(t *testing.T, path string) {
	t.Helper()
	s, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.CreateForm(store.Form{ID: "half", Name: "half"}); err != nil {
		t.Fatal(err)
	}
	log, err := os.ReadFile(path + "-wal")
	if err != nil || len(log) == 0 {
		t.Fatalf("there is no log to leave: %v", err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path+"-wal", log, 0o600); err != nil {
		t.Fatal(err)
	}
}

// outOfWALMode closes the store and leaves its file as one that keeps a journal
// while it is written, and no log.
func outOfWALMode(t *testing.T, s *store.Store, path string) {
	t.Helper()
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var mode string
	if err := db.QueryRow("PRAGMA journal_mode = DELETE").Scan(&mode); err != nil || mode != "delete" {
		t.Fatalf("the file is in the mode %q, %v", mode, err)
	}
}

// TestALeftoverStopsTheNextRestore is GRD-AC10: a parked file, log or journal can
// be the only place that has a message, and a restore would put its own there. All
// that is left is named at once, since it belongs together. It is not to go back to
// the data file's name: the server is running on the file there.
func TestALeftoverStopsTheNextRestore(t *testing.T) {
	t.Parallel()
	for _, left := range [][]string{{"-wal"}, {"-journal"}, {"-shm"}, {"", "-journal", "-wal", "-shm"}} {
		t.Run("GRD-AC10 "+strings.Join(left, " and "), func(t *testing.T) {
			t.Parallel()
			live, dbPath, upload := restoreFixture(t)
			for _, part := range left {
				if err := os.WriteFile(dbPath+rollbackSuffix+part, []byte("the owner's messages"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			err := Import(live, upload, dbPath)
			if !errors.Is(err, ErrRejected) || !errors.Is(err, ErrNotAttempted) {
				t.Fatalf("the restore ended with %v, want it refused for what is left", err)
			}
			for _, part := range left {
				if content, err := os.ReadFile(dbPath + rollbackSuffix + part); err != nil || string(content) != "the owner's messages" {
					t.Errorf("what was left is now %q, %v", content, err)
				}
			}
			if got := formNames(t, live); len(got) != 1 || got[0] != "Original" {
				t.Errorf("the data file holds %q", got)
			}

			dirstate.NamesWhatIsThere(t, err.Error())
			for _, way := range dirstate.Advised(t, err.Error(), false) {
				way.Do(t, nil)
				break
			}
			if err := Import(live, upload, dbPath); err != nil {
				t.Fatalf("after doing what it says the restore ended with %v", err)
			}
			if got := formNames(t, live); len(got) != 1 || got[0] != "Restored" {
				t.Errorf("after the restore the data file holds %q", got)
			}
		})
	}
}
