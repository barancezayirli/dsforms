package backup

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/barancezayirli/formward/internal/store"
)

// How a restore ends, for StopsOf.
const (
	Works         = "it works"
	CannotBeMoved = "the upload cannot be moved into place"
	CannotBeOpen  = "the restored file cannot be opened"
)

// Stop is what a restore leaves that is killed after one of its steps.
type Stop struct {
	Step     string
	DBPath   string // of the data file, in a folder that holds what was there then
	Finished bool   // the restored file was open and in use by then
}

// What the data file had, with the form "late" only in its log, and what is in the
// backup. The messages lie in parts of the file that the last write leaves alone,
// so one file read with the other's log shows.
var Had, InBackup = []string{"f1", "had", "late"}, []string{"backed-up", "f2"}

// StopsOf runs one restore to its end and returns a stop for each file it moved
// or removed. A command has the data file open and writes last, after the restore
// wrote the log into the file. It replaces rename and remove, so its test must not
// be parallel.
func StopsOf(t *testing.T, end string) []Stop {
	t.Helper()
	live, dbPath, upload := restoreFixture(t)
	defer live.Close()
	if err := live.CreateSubmission(store.Submission{ID: Had[1], FormID: "f1", RawData: "{}"}); err != nil {
		t.Fatal(err)
	}
	saved, err := store.Open(upload)
	if err != nil {
		t.Fatal(err)
	}
	if err := saved.CreateSubmission(store.Submission{ID: InBackup[0], FormID: "f2", RawData: "{}"}); err != nil {
		t.Fatal(err)
	}
	if err := saved.Close(); err != nil {
		t.Fatal(err)
	}
	beside := startCommand(t, dbPath)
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
		if !beside.does(t, "write late") {
			t.Fatal("the command could not write")
		}
	}
	s.onOpen = func(n int) error {
		if n > 1 || end != CannotBeOpen {
			opened = end == Works
			return nil
		}
		leaveALog(t, dbPath)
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

// TestALeftoverStopsTheNextRestore is GRD-AC10: a parked file, or a parked log, can
// be the only place that has a message, and a restore would put its own there.
func TestALeftoverStopsTheNextRestore(t *testing.T) {
	t.Parallel()
	for _, left := range []string{rollbackSuffix, rollbackSuffix + "-wal"} {
		t.Run("GRD-AC10 "+left, func(t *testing.T) {
			t.Parallel()
			live, dbPath, upload := restoreFixture(t)
			if err := os.WriteFile(dbPath+left, []byte("the owner's messages"), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := Import(live, upload, dbPath); !errors.Is(err, ErrRejected) {
				t.Errorf("the restore ended with %v, want it refused", err)
			}
			if content, err := os.ReadFile(dbPath + left); err != nil || string(content) != "the owner's messages" {
				t.Errorf("what was left is now %q, %v", content, err)
			}
			if got := formNames(t, live); len(got) != 1 || got[0] != "Original" {
				t.Errorf("the data file holds %q", got)
			}
		})
	}
}
