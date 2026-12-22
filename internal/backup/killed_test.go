package backup

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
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

// StopsOf runs one restore to its end and returns a stop for before the first
// step and for each file it moved or removed. A command has the data file open and wrote last, and the file is as if
// that had not come out of the log yet: see onlyInTheLog. With a journal, the data file is not in WAL mode, that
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
	var putBack func()
	if kept.Journal {
		if !kept.Log {
			if err := live.CreateForm(store.Form{ID: Had[2], Name: Had[2]}); err != nil {
				t.Fatal(err)
			}
		}
		outOfWALMode(t, live, dbPath)
	} else {
		putBack = onlyInTheLog(t, dbPath, lateForm)
	}
	opened := false
	s := &steppedStore{Store: live, path: dbPath}
	var stops []Stop
	stop := func(step string) {
		dir := t.TempDir()
		if err := os.CopyFS(dir, os.DirFS(filepath.Dir(dbPath))); err != nil {
			t.Fatal(err)
		}
		stops = append(stops, Stop{Step: step, DBPath: filepath.Join(dir, filepath.Base(dbPath)), Finished: opened})
	}
	s.onClosed = func() {
		if !kept.Journal {
			putBack()
		} else {
			dirstate.HalfWritten(t, dbPath)
			if kept.Log {
				dirstate.AddLog(t, dbPath, lateForm)
			}
		}
		stop("the server has let go of the file, and nothing has moved")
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

	realRename, realRemove := rename, remove
	defer func() { rename, remove = realRename, realRemove }()
	rename = func(from, to string) error {
		if end == CannotBeMoved && from == upload { // what belongs to it may have moved by then
			return errors.New(CannotBeMoved)
		}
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

// lateForm is the write that is only in the log, or only in a file that needs its
// journal.
var lateForm = fmt.Sprintf("INSERT INTO forms (id, name) VALUES ('%s', 'late')", Had[2])

// onlyInTheLog has a command do a write that stays in the log of the data file, and
// returns what makes it so again after a restore has written the log into the file.
// While a restore is under way nobody else can write, so nothing new gets into the
// log; but only one that holds something shows whether it is kept and goes with its
// own file. The command has the file open until the test ends. It is another
// connection and no other process, which takes long to start.
func onlyInTheLog(t *testing.T, path, do string) (putBack func()) {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	db.SetMaxOpenConns(1)
	var busy, inLog, moved int
	if err := db.QueryRow("PRAGMA wal_checkpoint(TRUNCATE)").Scan(&busy, &inLog, &moved); err != nil || busy != 0 {
		t.Fatalf("the log could not be emptied: busy %d, %v", busy, err)
	}
	content := map[string][]byte{path: nil, path + "-wal": nil}
	if content[path], err = os.ReadFile(path); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(do); err != nil {
		t.Fatal(err)
	}
	if content[path+"-wal"], err = os.ReadFile(path + "-wal"); err != nil || len(content[path+"-wal"]) == 0 {
		t.Fatalf("the write is not in the log: %v", err)
	}
	return func() {
		for name, was := range content { // in place: who has it open still does
			if err := os.WriteFile(name, was, 0o600); err != nil {
				t.Fatal(err)
			}
		}
		// What the connections share says that all of the log is in the file. With
		// its beginning gone the next one to look reads the log anew.
		shared, err := os.OpenFile(path+"-shm", os.O_WRONLY, 0)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := shared.WriteAt(make([]byte, 136), 0); err != nil {
			t.Fatal(err)
		}
		if err := shared.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

// leaveALog puts a log beside a restored file that holds something, as an opening
// would leave that fails half way. Nobody can write into the file itself before the
// restore is over, so the write is done in a copy, whose log is the same. The copy is
// made by another process: to close the file in this one would drop SQLite's locks.
func leaveALog(t *testing.T, path string) {
	t.Helper()
	other := filepath.Join(t.TempDir(), "copy.db")
	if said, err := exec.Command("cp", path, other).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, said)
	}
	db, err := sql.Open("sqlite", other)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT INTO forms (id, name) VALUES ('half', 'half')"); err != nil {
		t.Fatal(err)
	}
	log, err := os.ReadFile(other + "-wal")
	if err != nil || len(log) == 0 {
		t.Fatalf("there is no log to leave: %v", err)
	}
	if err := db.Close(); err != nil {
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
	var mixes [][]string
	parts := []string{"-shm", "", "-journal", "-wal"}
	for mix := 2; mix < 1<<len(parts); mix++ { // from 2: shared memory alone is TestSharedMemoryAloneStopsNoRestore
		var left []string
		for i, part := range parts {
			if mix&(1<<i) != 0 {
				left = append(left, part)
			}
		}
		mixes = append(mixes, left)
	}
	for _, left := range mixes {
		t.Run("GRD-AC10 "+fmt.Sprintf("%q", left), func(t *testing.T) {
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
