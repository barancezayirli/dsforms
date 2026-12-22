package backup

import (
	"bytes"
	"database/sql"
	"errors"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/dirstate"
	"github.com/barancezayirli/formward/internal/store"
)

// A database has a fourth file. While one that is not in WAL mode is written, the
// old pages are in FILE-journal, and SQLite puts them into whatever file has that
// name when it next opens it. So a journal beside a file that is not its own
// destroys that file, and a file without its own is not whole.

// TestAnUndoneRestoreLeavesNoJournalOfTheRestoredFile is GRD-AC10: who opened the
// restored file was killed in the middle of a write.
func TestAnUndoneRestoreLeavesNoJournalOfTheRestoredFile(t *testing.T) {
	t.Parallel()
	live, dbPath, upload := restoreFixture(t)
	beside := startCommand(t, dbPath)
	s := &steppedStore{Store: live, path: dbPath}
	s.onClosed = func() {
		if !beside.does(t, "write late") {
			t.Fatal("the command could not write")
		}
	}
	s.onOpen = func(n int) error {
		if n > 1 {
			return nil
		}
		dirstate.HalfWritten(t, dbPath)
		return errors.New(CannotBeOpen)
	}
	if err := Import(s, upload, dbPath); !errors.Is(err, ErrRolledBack) {
		t.Fatalf("the restore ended with %v, want it undone", err)
	}
	holds(t, live, dbPath, []string{"f1", "late"})
}

// TestADataFileThatNeedsItsJournal is GRD-AC10: the data file itself is not in WAL
// mode, and a command was killed in the middle of a write to it. Its journal goes
// where it goes: back with it when the restore is undone, and never to the restored
// file.
func TestADataFileThatNeedsItsJournal(t *testing.T) {
	t.Parallel()
	for end, want := range map[string]string{Works: "f2", CannotBeMoved: "f1", CannotBeOpen: "f1"} {
		t.Run("GRD-AC10 "+end, func(t *testing.T) {
			t.Parallel()
			live, dbPath, upload := restoreFixture(t)
			outOfWALMode(t, live, dbPath)
			s := &steppedStore{Store: live, path: dbPath}
			s.onClosed = func() {
				dirstate.HalfWritten(t, dbPath)
				if end == CannotBeMoved {
					if err := os.Remove(upload); err != nil {
						t.Fatal(err)
					}
				}
			}
			s.onOpen = func(n int) error {
				if n == 1 && end == CannotBeOpen {
					return errors.New(CannotBeOpen)
				}
				return nil
			}
			if err := Import(s, upload, dbPath); (err == nil) != (end == Works) || err != nil && !errors.Is(err, ErrRolledBack) {
				t.Fatalf("the restore ended with %v", err)
			}
			holds(t, live, dbPath, []string{want})
		})
	}
}

// TestTheRestoredFileIsInWALModeBeforeItHasItsName is GRD-AC10: so the first who
// opens it makes no journal beside it. And the whole of it is in the one file that
// is moved.
func TestTheRestoredFileIsInWALModeBeforeItHasItsName(t *testing.T) {
	t.Parallel()
	live, dbPath, upload := restoreFixture(t)
	looked := false
	s := &steppedStore{Store: live, onOpen: func(int) error {
		looked = true
		content, err := os.ReadFile(dbPath)
		if err != nil {
			t.Fatal(err)
		}
		if content[18] != 2 || content[19] != 2 { // the format's two bytes for it
			t.Errorf("the file is in the mode %d and %d, want 2 and 2, which is WAL", content[18], content[19])
		}
		for _, name := range []string{upload, dbPath} {
			for _, part := range []string{"-wal", "-journal"} {
				if info, err := os.Lstat(name + part); err == nil && info.Size() > 0 {
					t.Errorf("%s%s is there before the file was opened", filepath.Base(name), part)
				}
			}
		}
		return nil
	}}
	if err := Import(s, upload, dbPath); err != nil {
		t.Fatal(err)
	}
	if !looked {
		t.Fatal("nothing was opened, so this tests nothing")
	}
	if left, err := filepath.Glob(upload + "*"); err != nil || len(left) != 0 {
		t.Errorf("this is left of the upload: %q, %v", left, err)
	}
	holds(t, live, dbPath, []string{"f2"})
}

// Stays are the files an undoing can fail on: one of the restored database that
// cannot be removed, or one that was set aside and cannot be moved back.
var Stays = []string{"-journal", "-wal", "", rollbackSuffix + "-wal", rollbackSuffix}

// Stranded runs a restore that can neither be finished nor undone, since the file
// stays that adds this to the data file's name. It gives the data file's place and
// what the restore said. It replaces rename and remove, so its test must not be
// parallel.
func Stranded(t *testing.T, stays string) (dbPath, said string) {
	t.Helper()
	live, dbPath, upload := restoreFixture(t)
	if err := live.CreateSubmission(store.Submission{ID: Had[1], FormID: "f1", RawData: "{}"}); err != nil {
		t.Fatal(err)
	}
	beside, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer beside.Close()
	s := &steppedStore{Store: live, path: dbPath}
	s.onClosed = func() { // so that the log holds something nothing else does
		if _, err := beside.Exec("INSERT INTO forms (id, name) VALUES (?, ?)", Had[2], Had[2]); err != nil {
			t.Fatal(err)
		}
	}
	s.onOpen = func(int) error {
		if stays == "-journal" {
			dirstate.HalfWritten(t, dbPath)
		} else {
			leaveALog(t, dbPath)
		}
		if err := os.WriteFile(dbPath+"-shm", make([]byte, 32768), 0o600); err != nil {
			t.Fatal(err)
		}
		return errors.New(CannotBeOpen)
	}
	tried := false
	var refusal error
	refuses := func(name string, err error) bool {
		if _, gone := os.Lstat(name); name != dbPath+stays || gone != nil {
			return false
		}
		tried, refusal = true, err
		return true
	}
	realRename, realRemove := rename, remove
	defer func() { rename, remove = realRename, realRemove }()
	remove = func(name string) error {
		if refuses(name, &os.PathError{Op: "remove", Path: name, Err: syscall.EPERM}) {
			return refusal
		}
		return realRemove(name)
	}
	rename = func(from, to string) error {
		if strings.HasPrefix(stays, rollbackSuffix) && refuses(from, &os.LinkError{Op: "rename", Old: from, New: to, Err: syscall.EPERM}) {
			return refusal
		}
		return realRename(from, to)
	}
	err = Import(s, upload, dbPath)
	if !tried {
		t.Fatalf("nothing tried to move or remove the file, so this tests nothing: %v", err)
	}
	if !errors.Is(err, ErrUnavailable) || errors.Is(err, ErrRolledBack) || errors.Is(err, ErrRejected) {
		t.Fatalf("the restore ended with %v, want ErrUnavailable alone", err)
	}
	if s.opens != 1 {
		t.Errorf("a file was opened %d times, want once: the previous database is not back", s.opens)
	}
	for _, want := range []error{errors.New(CannotBeOpen), refusal} {
		if !strings.Contains(err.Error(), want.Error()) {
			t.Errorf("it does not say %q:\n%v", want, err)
		}
	}
	// The reason is the system's, and is nothing to do.
	return dbPath, strings.ReplaceAll(err.Error(), refusal.Error(), "the reason")
}

// TestOldSnapshotsAreRemoved: a backup that was killed leaves its snapshot, which
// is all the messages, in the temporary folder. The next backup removes the ones
// older than a day, and nothing else.
func TestOldSnapshotsAreRemoved(t *testing.T) {
	live, _ := testStore(t)
	defer live.Close()
	temp, away := t.TempDir(), t.TempDir()
	t.Setenv("TMPDIR", temp)
	const old, young = 25 * time.Hour, 23 * time.Hour
	var stay []string
	for _, f := range []struct {
		name string
		age  time.Duration
		goes bool
	}{
		{"formward-backup-111", old, true},
		{"formward-backup-2222222222", 400 * 24 * time.Hour, true},
		{"formward-backup-333", young, false},
		{"formward-backup-444", 0, false},
		{"formward-backup-mine", old, false},
		{"my-formward-backup-555", old, false},
		{"formward-backup-666.db", old, false},
		{"other", old, false},
	} {
		folder := filepath.Join(temp, f.name)
		if err := os.Mkdir(folder, 0o700); err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"snapshot.db", "snapshot.db-journal"} {
			if err := os.WriteFile(filepath.Join(folder, name), []byte("every message"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		when := time.Now().Add(-f.age)
		if err := os.Chtimes(folder, when, when); err != nil {
			t.Fatal(err)
		}
		if !f.goes {
			stay = append(stay, f.name)
		}
	}
	// What only has such a name: a file, and a link to a folder of somebody's.
	long := time.Now().Add(-old)
	if err := os.WriteFile(filepath.Join(temp, "formward-backup-777"), []byte("a file"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(away, "theirs"), []byte("theirs"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{filepath.Join(temp, "formward-backup-777"), away} {
		if err := os.Chtimes(name, long, long); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(away, filepath.Join(temp, "formward-backup-888")); err != nil {
		t.Fatal(err)
	}
	stay = append(stay, "formward-backup-777", "formward-backup-888")

	path, err := Export(live.DB())
	if err != nil {
		t.Fatal(err)
	}
	if err := Validate(path); err != nil {
		t.Errorf("the new snapshot is not whole: %v", err)
	}
	Discard(path)
	entries, err := os.ReadDir(temp)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, e := range entries {
		got = append(got, e.Name())
	}
	if slices.Sort(stay); !slices.Equal(got, stay) {
		t.Errorf("the temporary folder holds\n%q, want\n%q", got, stay)
	}
	if _, err := os.Lstat(filepath.Join(away, "theirs")); err != nil {
		t.Errorf("what the link leads to was changed: %v", err)
	}
}

// TestAnOldSnapshotThatCannotBeRemoved: it is named in the log, and the backup is
// made all the same.
func TestAnOldSnapshotThatCannotBeRemoved(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root may remove every file")
	}
	live, _ := testStore(t)
	defer live.Close()
	temp := t.TempDir()
	t.Setenv("TMPDIR", temp)
	folder := filepath.Join(temp, "formward-backup-111")
	if err := os.Mkdir(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(folder, "snapshot.db"), []byte("every message"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(folder, 0o500); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(folder, 0o700)
	long := time.Now().Add(-25 * time.Hour)
	if err := os.Chtimes(folder, long, long); err != nil {
		t.Fatal(err)
	}
	var said bytes.Buffer
	before := log.Writer()
	defer log.SetOutput(before)
	log.SetOutput(&said)
	path, err := Export(live.DB())
	log.SetOutput(before)
	if err != nil {
		t.Fatalf("the backup was not made: %v", err)
	}
	defer Discard(path)
	if !strings.Contains(said.String(), folder) || !strings.Contains(said.String(), "permission denied") {
		t.Errorf("the log says %q, want %s and why", said.String(), folder)
	}
}
