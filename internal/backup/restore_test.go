package backup

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/dirstate"
	"github.com/barancezayirli/formward/internal/store"
	_ "modernc.org/sqlite"
)

// flakyStore fails Reopen a set number of times, then behaves normally.
//
// Import's failure paths were unreachable from a test while it took
// *store.Store: there was no way to make a real store fail to reopen without
// breaking the filesystem underneath it. Store is two methods, so a fake is
// four lines — the narrowing paying for itself.
type flakyStore struct {
	inner       *store.Store
	failReopens int
	reopens     int
}

func (f *flakyStore) DB() *sql.DB { return f.inner.DB() }

func (f *flakyStore) Reopen(path string) error {
	f.reopens++
	if f.reopens <= f.failReopens {
		return errors.New("simulated reopen failure")
	}
	return f.inner.Reopen(path)
}

// vanishingUploadStore removes a file the first time DB() is called.
//
// The only seams into Import are DB() and Reopen(), and both DB() calls happen
// before the park — so deleting the upload there makes the *swap* rename fail
// with the original already parked. That is the one branch that actually renames
// the previous database back, and nothing else reaches it: making the rename
// fail through the filesystem breaks Validate first, because integrity_check
// needs to write.
type vanishingUploadStore struct {
	inner  *store.Store
	remove string
	calls  int
}

func (v *vanishingUploadStore) DB() *sql.DB {
	v.calls++
	if v.calls == 1 && v.remove != "" {
		if err := os.Remove(v.remove); err != nil {
			panic("vanishingUploadStore: " + err.Error())
		}
	}
	return v.inner.DB()
}

func (v *vanishingUploadStore) Reopen(path string) error { return v.inner.Reopen(path) }

// sabotagingStore fails Reopen and, on the way, removes the parked database.
//
// In the Reopen-failure path the order is swap, Reopen, then rename-back — so
// failing Reopen is the one seam that can reach in before the rename-back and
// take the parked file away. That branch is where the operator is told their
// database could not be restored to its place, and it is otherwise unreachable
// without a filesystem fault injector.
type sabotagingStore struct {
	inner    *store.Store
	parkPath string
}

func (b *sabotagingStore) DB() *sql.DB { return b.inner.DB() }

func (b *sabotagingStore) Reopen(string) error {
	_ = os.Remove(b.parkPath)
	return errors.New("simulated reopen failure")
}

// slowReopenStore holds the first Reopen open until released.
//
// Reopen is the last step of a swap and the only slow one, so pausing there
// parks a restore with the previous database already renamed to .rollback and
// the replacement already in place at dbPath. A second restore entering during
// that window is exactly the interleaving the mutex exists to prevent, and
// nothing else in Import is slow enough to produce it reliably — two plain
// concurrent calls simply finish one after the other, which is why the first
// version of this test passed with the mutex removed.
type slowReopenStore struct {
	inner   *store.Store
	entered chan struct{}
	release chan struct{}
	once    sync.Once
}

func (b *slowReopenStore) DB() *sql.DB { return b.inner.DB() }

func (b *slowReopenStore) Reopen(path string) error {
	b.once.Do(func() {
		close(b.entered)
		<-b.release
	})
	return b.inner.Reopen(path)
}

// writingStore starts a write when a restore closes the database, which is after it
// has written the log into the file: another writer has the turn then, and lets go
// once the restored database is open. So the write began before the restore and
// gets its turn after it, as one does in a rush.
type writingStore struct {
	t     *testing.T
	inner *store.Store
	path  string
	write func() error
	asked int
	let   func()
	ended chan error
}

func (w *writingStore) DB() *sql.DB {
	db := w.inner.DB()
	if w.asked++; w.asked != 2 { // the first is for the log
		return db
	}
	other, err := store.Open(w.path)
	if err != nil {
		w.t.Fatal(err)
	}
	turn, err := other.DB().Begin()
	if err != nil {
		w.t.Fatal(err)
	}
	w.let = func() {
		if err := errors.Join(turn.Rollback(), other.Close()); err != nil {
			w.t.Error(err)
		}
	}
	before := db.Stats().InUse
	w.ended = make(chan error, 1)
	go func() { w.ended <- w.write() }()
	// It has its connection, and waits. A store that lets no write begin now is
	// right too, so this goes on after a second.
	for deadline := time.Now().Add(time.Second); db.Stats().InUse == before && time.Now().Before(deadline); {
		time.Sleep(time.Millisecond)
	}
	return db
}

func (w *writingStore) Reopen(path string) error {
	err := w.inner.Reopen(path)
	if w.let != nil {
		w.let()
		w.let = nil
	}
	return err
}

// restoreFixture builds a live store holding one form, plus a valid backup file
// holding a different one, so a successful restore is visibly distinguishable
// from a rolled-back one.
func restoreFixture(t *testing.T) (live *store.Store, dbPath, uploadPath string) {
	t.Helper()
	files, err := fixtureFiles()
	if err != nil {
		t.Fatalf("making the two databases: %v", err)
	}
	// The upload lands beside the live database, which is what the handler now
	// does and what keeps the swap a same-filesystem rename.
	dir := t.TempDir()
	dbPath, uploadPath = filepath.Join(dir, "live.db"), filepath.Join(dir, "upload.db")
	for path, content := range map[string][]byte{dbPath: files[0], uploadPath: files[1]} {
		if err := os.WriteFile(path, content, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if live, err = store.Open(dbPath); err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	return live, dbPath, uploadPath
}

// fixtureFiles are the live database and the backup as closed files. Making one
// waits for the disk many times, so it is done once and every test has its copy.
var fixtureFiles = sync.OnceValues(func() (files [2][]byte, err error) {
	dir, err := os.MkdirTemp("", "fixture-")
	if err != nil {
		return files, err
	}
	defer os.RemoveAll(dir)
	for i, form := range []store.Form{
		{ID: "f1", Name: "Original", EmailTo: "a@b.com"},
		{ID: "f2", Name: "Restored", EmailTo: "b@c.com"},
	} {
		path := filepath.Join(dir, form.ID)
		s, err := store.New(path)
		if err != nil {
			return files, err
		}
		if err := errors.Join(s.CreateForm(form), s.Close()); err != nil {
			return files, err
		}
		if files[i], err = os.ReadFile(path); err != nil {
			return files, err
		}
	}
	return files, nil
})

// seedBackupFile writes a valid Formward database, holding a distinguishable
// form, to path.
func seedBackupFile(t *testing.T, path string, formName ...string) {
	t.Helper()
	dir := t.TempDir()
	src := filepath.Join(dir, "seed.db")
	s, err := store.New(src)
	if err != nil {
		t.Fatalf("store.New for backup: %v", err)
	}
	name := "Restored"
	if len(formName) > 0 {
		name = formName[0]
	}
	if err := s.CreateForm(store.Form{ID: "f2", Name: name, EmailTo: "b@c.com"}); err != nil {
		t.Fatalf("seeding backup store: %v", err)
	}
	s.Close()
	data, err := os.ReadFile(src)
	if err != nil {
		t.Fatalf("reading backup file: %v", err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatalf("writing backup file: %v", err)
	}
}

// formNames is the assertion both outcomes turn on: which database is actually
// being served after Import returns.
func formNames(t *testing.T, s *store.Store) []string {
	t.Helper()
	forms, err := s.ListForms(store.AllForms())
	if err != nil {
		t.Fatalf("the store is not serving after Import returned: %v", err)
	}
	var out []string
	for _, f := range forms {
		out = append(out, f.Name)
	}
	return out
}

func assertNoRollbackFile(t *testing.T, dbPath string) {
	t.Helper()
	if _, err := os.Stat(dbPath + rollbackSuffix); !os.IsNotExist(err) {
		t.Errorf("%s%s still exists; a half-finished restore left the previous "+
			"database lying beside the live one", dbPath, rollbackSuffix)
	}
}

// TestImportRollsBackWhenReopenFails is the headline case, and the one that was
// data loss rather than downtime.
//
// By the time Reopen is called the rename has already overwritten the live
// database, so a failure here used to leave the process holding a closed handle
// AND no original to go back to. Every route 500s until a restart, while
// /healthz reports ok and the operator is told their file was corrupt.
func TestImportRollsBackWhenReopenFails(t *testing.T) {
	t.Parallel()
	live, dbPath, uploadPath := restoreFixture(t)
	s := &flakyStore{inner: live, failReopens: 1}

	err := Import(s, uploadPath, dbPath)
	if !errors.Is(err, ErrRolledBack) {
		t.Fatalf("Import returned %v, want ErrRolledBack", err)
	}

	// The point of the whole change: the process is still serving, and serving
	// the database it had before the operator tried to replace it.
	if got := formNames(t, live); len(got) != 1 || got[0] != "Original" {
		t.Errorf("after a rolled-back restore the live store holds %v, want [Original]", got)
	}
	assertNoRollbackFile(t, dbPath)
}

// TestImportRefusesALeftoverParkedDatabase guards the worst sequence this
// mechanism can produce.
//
// The park is a rename, and rename overwrites its destination. A process killed
// between the park and the swap leaves the real database at .rollback and
// nothing at dbPath; the container restarts, store.New creates an empty database
// and re-seeds the default admin, and the operator — seeing an empty instance —
// restores a backup. Without this check that restore renames the empty database
// over the last copy of their data, silently and with no error.
//
// Verified against the code before the check existed: Import returned nil and
// the leftover file was simply gone.
func TestImportRefusesALeftoverParkedDatabase(t *testing.T) {
	t.Parallel()
	live, dbPath, uploadPath := restoreFixture(t)

	// A plain file, which is what a crashed restore actually leaves. An earlier
	// version of this test used a directory — which fails the rename for
	// unrelated reasons, and so hid that a file succeeds and is destroyed.
	if err := os.WriteFile(dbPath+rollbackSuffix, []byte("the operator's only database"), 0o644); err != nil {
		t.Fatalf("writing leftover: %v", err)
	}

	err := Import(live, uploadPath, dbPath)
	if !errors.Is(err, ErrRejected) {
		t.Fatalf("Import returned %v, want ErrRejected", err)
	}
	got, readErr := os.ReadFile(dbPath + rollbackSuffix)
	if readErr != nil {
		t.Fatalf("the leftover parked database was destroyed: %v", readErr)
	}
	if string(got) != "the operator's only database" {
		t.Errorf("the leftover parked database was overwritten: %q", got)
	}
	if got := formNames(t, live); len(got) != 1 || got[0] != "Original" {
		t.Errorf("live store holds %v, want [Original]", got)
	}
}

// TestImportRollsBackWhenTheOriginalCannotBeParked covers a failure before
// anything has moved, so nothing needs putting back.
func TestImportRollsBackWhenTheOriginalCannotBeParked(t *testing.T) {
	t.Parallel()
	live, dbPath, uploadPath := restoreFixture(t)

	// A directory at the park path: os.Stat sees it, so the preflight refuses.
	if err := os.Mkdir(dbPath+rollbackSuffix, 0o755); err != nil {
		t.Fatalf("blocking the park path: %v", err)
	}

	err := Import(live, uploadPath, dbPath)
	if !errors.Is(err, ErrRejected) {
		t.Fatalf("Import returned %v, want ErrRejected", err)
	}
	if got := formNames(t, live); len(got) != 1 || got[0] != "Original" {
		t.Errorf("live store holds %v, want [Original]", got)
	}
}

// TestImportRollsBackWhenTheSwapFails exercises the branch that actually puts the
// previous database back, which nothing covered before.
//
// The earlier test of this name did not test the swap at all: it blocked the
// park path, so the failure happened one step earlier and took the
// nothing-has-moved branch. The swap's own failure — the one where the original
// is already parked and must be renamed back — was reachable only by reverting
// the fix, which the whole suite then still passed.
//
// The upload is staged in its own directory, made read-only after validation, so
// the rename cannot unlink it. That is the same class of refusal as the EXDEV
// failure this staging location was changed to avoid.
func TestImportRollsBackWhenTheSwapFails(t *testing.T) {
	t.Parallel()
	live, dbPath, uploadPath := restoreFixture(t)
	s := &vanishingUploadStore{inner: live, remove: uploadPath}

	err := Import(s, uploadPath, dbPath)
	if !errors.Is(err, ErrRolledBack) {
		t.Fatalf("Import returned %v, want ErrRolledBack", err)
	}
	if got := formNames(t, live); len(got) != 1 || got[0] != "Original" {
		t.Errorf("after the swap failed the live store holds %v, want [Original] — "+
			"the previous database was not put back", got)
	}
	assertNoRollbackFile(t, dbPath)
}

// TestImportReportsUnavailableWhenTheDatabaseIsGone pins the case where Reopen
// would otherwise invent a replacement.
//
// SQLite creates the file if it is missing, so store.Reopen on an absent dbPath
// opens a brand-new empty database and returns nil. Import used to treat that as
// proof the previous database was back, and reported ErrRolledBack — telling the
// operator "your existing database is unchanged and still in use" while serving
// zero forms and zero users, so nobody could even log in to discover it.
func TestImportReportsUnavailableWhenTheDatabaseIsGone(t *testing.T) {
	t.Parallel()
	live, dbPath, uploadPath := restoreFixture(t)

	// Flush and remove the main file, leaving the handle open.
	if _, err := live.DB().Exec("PRAGMA wal_checkpoint(TRUNCATE)"); err != nil {
		t.Fatalf("checkpoint: %v", err)
	}
	if err := os.Remove(dbPath); err != nil {
		t.Fatalf("removing the database: %v", err)
	}

	err := Import(live, uploadPath, dbPath)
	if !errors.Is(err, ErrUnavailable) {
		t.Fatalf("Import returned %v, want ErrUnavailable.\nReopen will happily create "+
			"an empty database, so openability is not evidence that anything was "+
			"rolled back.", err)
	}
	if errors.Is(err, ErrRolledBack) {
		t.Error("this must not report as a rollback — nothing was rolled back")
	}
}

// TestImportReportsUnavailableWhenRollbackAlsoFails pins the one genuinely
// unrecoverable state, so it is reported as itself rather than inferred from a
// generic failure. It is the only outcome where the operator must restart, and is
// told that they can.
func TestImportReportsUnavailableWhenRollbackAlsoFails(t *testing.T) {
	t.Parallel()
	live, dbPath, uploadPath := restoreFixture(t)
	s := &flakyStore{inner: live, failReopens: 2}

	err := Import(s, uploadPath, dbPath)
	if !errors.Is(err, ErrUnavailable) {
		t.Fatalf("Import returned %v, want ErrUnavailable", err)
	}
	if errors.Is(err, ErrRolledBack) {
		t.Error("ErrUnavailable must not also satisfy ErrRolledBack — they call for " +
			"opposite operator responses")
	}
	if !strings.Contains(err.Error(), "restart is safe") {
		t.Errorf("GRD-AC10 it does not say that a restart is safe: %v", err)
	}
}

// TestImportRejectsWithoutTouchingTheDatabase covers everything that fails
// before the live handle is closed. Nothing has changed, so the operator should
// be told exactly that rather than that a restore failed.
func TestImportRejectsWithoutTouchingTheDatabase(t *testing.T) {
	t.Parallel()
	live, dbPath, _ := restoreFixture(t)

	bad := filepath.Join(t.TempDir(), "bad.db")
	if err := os.WriteFile(bad, []byte("not a database"), 0o644); err != nil {
		t.Fatalf("writing bad file: %v", err)
	}

	err := Import(live, bad, dbPath)
	if !errors.Is(err, ErrRejected) {
		t.Fatalf("Import returned %v, want ErrRejected", err)
	}
	if got := formNames(t, live); len(got) != 1 || got[0] != "Original" {
		t.Errorf("live store holds %v, want [Original]", got)
	}
	assertNoRollbackFile(t, dbPath)
}

// TestImportSucceedsAndCleansUp is the success path, asserted for the thing that
// is easy to leave behind: a full copy of the previous database sitting next to
// the live one, silently doubling disk use on every restore.
func TestImportSucceedsAndCleansUp(t *testing.T) {
	t.Parallel()
	live, dbPath, uploadPath := restoreFixture(t)

	if err := Import(live, uploadPath, dbPath); err != nil {
		t.Fatalf("Import: %v", err)
	}
	if got := formNames(t, live); len(got) != 1 || got[0] != "Restored" {
		t.Errorf("after a successful restore the live store holds %v, want [Restored]", got)
	}
	assertNoRollbackFile(t, dbPath)
}

// TestImportRefusesWhenTheWALCannotBeFullyFlushed is the case the first version
// of this guard missed entirely.
//
// Import removes the write-ahead log before swapping, because SQLite would
// otherwise replay the old database's frames over the restored one. That is only
// safe if every frame has first been checkpointed into the main file.
//
// `PRAGMA wal_checkpoint(TRUNCATE)` does NOT report contention as an error. It
// returns a row — (busy, log, checkpointed) — and a reader holding a snapshot
// produces `busy=1, log=53, checkpointed=52` with a nil error. Checking only the
// Exec error therefore passed in exactly the situation where frames are left
// behind, which is the situation the check exists for. A concurrent admin
// request is enough to cause it.
func TestImportRefusesWhenTheWALCannotBeFullyFlushed(t *testing.T) {
	t.Parallel()
	live, dbPath, uploadPath := restoreFixture(t)

	// A second connection holding a read snapshot pins the WAL, so the
	// checkpoint cannot copy the newest frames into the main database.
	reader, err := sql.Open("sqlite", dbPath+"?_pragma=journal_mode(WAL)")
	if err != nil {
		t.Fatalf("opening reader: %v", err)
	}
	defer reader.Close()
	tx, err := reader.Begin()
	if err != nil {
		t.Fatalf("begin read tx: %v", err)
	}
	var id string
	if err := tx.QueryRow("SELECT id FROM forms LIMIT 1").Scan(&id); err != nil {
		t.Fatalf("read in tx: %v", err)
	}
	defer tx.Rollback()

	// Write after the snapshot, so there is a frame the checkpoint cannot flush.
	for i := 0; i < 50; i++ {
		if err := live.CreateForm(store.Form{
			ID: "pending-" + string(rune('a'+i%26)) + string(rune('a'+i/26)), Name: "Pending", EmailTo: "p@q.com",
		}); err != nil {
			t.Fatalf("seeding pending writes: %v", err)
		}
	}

	// The checkpoint waits for the reader as long as the live store waits for
	// any lock, half a minute, and Import holds off every other restore in this
	// package meanwhile. The reader never lets go, so a short wait ends the same
	// way. The setting belongs to a connection, hence only one of them.
	live.DB().SetMaxOpenConns(1)
	if _, err := live.DB().Exec("PRAGMA busy_timeout=100"); err != nil {
		t.Fatalf("shortening the wait for a lock: %v", err)
	}

	err = Import(live, uploadPath, dbPath)
	if !errors.Is(err, ErrRejected) {
		t.Fatalf("Import returned %v, want ErrRejected.\nThe write-ahead log still "+
			"holds frames that are not in the main database. Removing it — which the "+
			"swap does next — discards them, and rolling back would restore a database "+
			"missing its own most recent writes.", err)
	}
	if got := formNames(t, live); len(got) == 0 {
		t.Error("the live store is not serving after a refused restore")
	}
}

// TestImportSaysSoWhenThePreviousDatabaseIsNowhere: the replacement failed, and
// what was set aside is gone by then, so there is nothing to put back. The message
// says that no database is there, and sends nobody to a file that is not there
// either. What it says when the files are there is in
// TestARestoreThatCannotBeUndoneSaysWhatToDo.
func TestImportSaysSoWhenThePreviousDatabaseIsNowhere(t *testing.T) {
	t.Parallel()
	live, dbPath, uploadPath := restoreFixture(t)
	s := &sabotagingStore{inner: live, parkPath: dbPath + rollbackSuffix}

	err := Import(s, uploadPath, dbPath)
	if !errors.Is(err, ErrUnavailable) {
		t.Fatalf("Import returned %v, want ErrUnavailable", err)
	}
	if errors.Is(err, ErrRolledBack) {
		t.Fatal("nothing was rolled back; reporting this as a rollback tells the " +
			"operator their database is still in use when it is not")
	}
	if !strings.Contains(err.Error(), "no database at "+dbPath) {
		t.Errorf("it does not say that there is no database at %s:\n%v", dbPath, err)
	}
	dirstate.NamesWhatIsThere(t, err.Error())
}

// TestImportDoesNotRaceWithReaders is the regression test for a data race this
// line of work made continuous.
//
// store.Reopen replaces Store.db while the server is serving, and every store
// method reads that field. Before the health check it was a coincidence — a race
// only when a request happened to overlap a restore. /healthz reads it every few
// seconds forever, and a restore is precisely when the write lands.
//
// Verified failing before the lock: -race reported the write in store.Reopen
// against the read in Store.DB.
func TestImportDoesNotRaceWithReaders(t *testing.T) {
	t.Parallel()
	live, dbPath, uploadPath := restoreFixture(t)

	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			select {
			case <-stop:
				return
			default:
				// Exactly what the health check does on every probe.
				_ = live.DB()
			}
		}
	}()

	err := Import(live, uploadPath, dbPath)
	close(stop)
	wg.Wait()

	if err != nil {
		t.Fatalf("Import: %v", err)
	}
}

// databaseFiles are the files a live database can consist of, under the name
// every install made before Formward keeps for good (GRD-D4) and under the new
// one: the database, its write-ahead log and shared memory, and a parked copy,
// which is the last copy of real data.
func databaseFiles() []string {
	return []string{
		"dsforms.db", "dsforms.db-wal", "dsforms.db-shm", "dsforms.db.rollback",
		"formward.db", "formward.db-wal", "formward.db-shm", "formward.db.rollback",
	}
}

// TestSweepStagedUploadsRemovesOnlyAbandonedUploads covers the cleanup for a
// file the restore path now deliberately leaves on the data volume.
//
// Staging beside the database is what makes the final rename same-filesystem, so
// it fixed EXDEV — at the cost that a process killed between staging and the
// swap leaves the upload there, up to the 100 MB limit, with nothing to remove
// it. Several interrupted restores fill the disk the database needs.
//
// The discrimination matters as much as the removal: a sweep that took the
// database, its WAL, or an operator's own backup file with it would be a far
// worse bug than the litter.
func TestSweepStagedUploadsRemovesOnlyAbandonedUploads(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()

	// Of the version before the new name and of this one (GRD-AC10).
	stale := []string{"dsforms-import-123.db", "dsforms-import-abc.db", "formward-import-123.db", "formward-import-abc.db"}
	keep := append(databaseFiles(),
		"my-backup.db",                         // an operator's own file
		"dsforms-backup-2026-12-21-030000.db",  // a backup made by command into the same folder
		"formward-backup-2026-12-21-030000.db", // one downloaded from the page and put there
		"dsforms-import-notes.txt",             // right prefix, wrong kind
		"formward-import-notes.txt",
	)
	for _, n := range append(append([]string{}, stale...), keep...) {
		if err := os.WriteFile(filepath.Join(dir, n), []byte("x"), 0o644); err != nil {
			t.Fatalf("seeding %s: %v", n, err)
		}
	}

	removed, err := SweepStagedUploads(dir)
	if err != nil {
		t.Fatalf("SweepStagedUploads: %v", err)
	}
	if removed != len(stale) {
		t.Errorf("removed %d files, want %d", removed, len(stale))
	}

	for _, n := range stale {
		if _, err := os.Stat(filepath.Join(dir, n)); !os.IsNotExist(err) {
			t.Errorf("%s survived the sweep", n)
		}
	}
	for _, n := range keep {
		if _, err := os.Stat(filepath.Join(dir, n)); err != nil {
			t.Errorf("the sweep removed %s, which it must never touch: %v", n, err)
		}
	}
}

// TestImportSerializesConcurrentRestores pins that two restores cannot interleave.
//
// Both close the live handle and then contend for one fixed park path: the
// second can rename the first's parked database away, or swap its upload into
// place between the first's swap and its reopen. Every interleaving is some
// combination of two half-finished swaps over one file, and the loser is the
// only copy of the operator's data.
func TestImportSerializesConcurrentRestores(t *testing.T) {
	t.Parallel()
	live, dbPath, uploadPath := restoreFixture(t)

	// A distinguishable payload. The first version of this test seeded both
	// uploads with the same form name, so it could not tell which restore won —
	// and removing the mutex left it passing, which is the exact shape of guard
	// this repo keeps having to fix.
	second := filepath.Join(filepath.Dir(dbPath), "upload2.db")
	seedBackupFile(t, second, "SecondRestore")

	s := &slowReopenStore{
		inner:   live,
		entered: make(chan struct{}),
		release: make(chan struct{}),
	}

	firstDone := make(chan error, 1)
	go func() { firstDone <- Import(s, uploadPath, dbPath) }()

	// Wait until the first restore is parked inside Reopen: its previous database
	// is at .rollback and its replacement is already at dbPath.
	<-s.entered

	secondDone := make(chan error, 1)
	go func() { secondDone <- Import(s, second, dbPath) }()

	// With the mutex, the second restore is still blocked at the top of Import
	// and cannot have touched anything. Without it, it has had a clear run at the
	// same three files.
	select {
	case err := <-secondDone:
		t.Fatalf("a second restore ran to completion (%v) while the first was "+
			"mid-swap.\nBoth close the live handle and contend for one park path, so "+
			"whatever is on disk now is some interleaving of two half-finished "+
			"swaps.", err)
	case <-time.After(250 * time.Millisecond):
		// Correctly blocked.
	}

	close(s.release)
	if err := <-firstDone; err != nil {
		t.Fatalf("first restore: %v", err)
	}
	if err := <-secondDone; err != nil {
		t.Fatalf("second restore: %v", err)
	}

	// Whatever order they ran in, the process must be serving exactly one of the
	// two uploads — never a mixture, never the original, never nothing.
	got := formNames(t, live)
	if len(got) != 1 || (got[0] != "Restored" && got[0] != "SecondRestore") {
		t.Errorf("after two restores the live store holds %v, want exactly one of "+
			"[Restored] or [SecondRestore]", got)
	}
	assertNoRollbackFile(t, dbPath)
}

// TestARefusalAfterValidateIsNotTheFilesFault pins the boundary the two
// sentinels draw.
//
// Once the upload has been validated and stripped, nothing Import can still
// refuse for is about the file — a leftover parked database, a write-ahead log
// another request is pinning on the live side. Reported as a plain rejection
// they all told the operator their file was bad, and the obvious next step,
// re-export and re-upload, redoes the one thing that was already fine.
//
// The two steps that touch the upload, Validate and stripCredentials, go either
// way, and are sorted by the result code SQLite puts on the failure. A refusal
// carrying no code — a failed integrity check, a missing table, a journal mode
// that did not change — is the file's, along with every code machineFault does
// not recognise. Its table is TestMachineFaultClaimsNothingItDoesNotKnow; the
// tests below cover the two steps themselves.
//
// Both sentinels, deliberately: nothing was touched is still true, and a caller
// that only wants to know whether its data survived must not have to learn a
// second name for it.
func TestARefusalAfterValidateIsNotTheFilesFault(t *testing.T) {
	t.Parallel()
	live, dbPath, uploadPath := restoreFixture(t)

	if err := os.WriteFile(dbPath+rollbackSuffix, []byte("the operator's only database"), 0o644); err != nil {
		t.Fatalf("writing leftover: %v", err)
	}

	err := Import(live, uploadPath, dbPath)
	if !errors.Is(err, ErrNotAttempted) {
		t.Errorf("Import returned %v, want it to carry ErrNotAttempted: the "+
			"uploaded file passed Validate, so it is not what stopped the restore", err)
	}
	if !errors.Is(err, ErrRejected) {
		t.Errorf("Import returned %v, want it to carry ErrRejected too: nothing "+
			"was touched, and that is what a caller asks first", err)
	}
}

// And the other side of the boundary: a file that cannot be validated is the
// file's fault, and must not claim otherwise.
func TestARefusedFileIsTheFilesFault(t *testing.T) {
	t.Parallel()
	live, dbPath, _ := restoreFixture(t)

	bad := filepath.Join(t.TempDir(), "not-a-database.db")
	if err := os.WriteFile(bad, []byte("this is not a database"), 0o644); err != nil {
		t.Fatalf("writing the bad upload: %v", err)
	}

	err := Import(live, bad, dbPath)
	if !errors.Is(err, ErrRejected) {
		t.Fatalf("Import returned %v, want ErrRejected", err)
	}
	if errors.Is(err, ErrNotAttempted) {
		t.Errorf("Import returned %v, but this one really is the uploaded file — "+
			"telling the operator otherwise sends them looking at the wrong thing", err)
	}
}

// TestStrippingFailuresStayTheFilesFault is where the boundary between the two
// sentinels actually lies, which is one step earlier than it first looks.
//
// stripCredentials runs after Validate has passed, so it seems to belong with
// the refusals that are about this instance. It does not: it is the last step
// that still operates on the uploaded file, and the file can be what stops it —
// a trigger on api_tokens, a schema that will not come out of WAL mode.
// ErrNotAttempted asserts something positive, that the operator's file is fine,
// so it may only be used where that has been established. Here it has not, and
// claiming it sends them looking for a server-side obstacle that is not there.
func TestStrippingFailuresStayTheFilesFault(t *testing.T) {
	t.Parallel()
	live, dbPath, uploadPath := restoreFixture(t)

	// A database that passes Validate and then refuses to be stripped.
	upload, err := sql.Open("sqlite", uploadPath)
	if err != nil {
		t.Fatalf("opening the upload: %v", err)
	}
	if _, err := upload.Exec(
		`CREATE TRIGGER no_delete BEFORE DELETE ON api_tokens
		 BEGIN SELECT RAISE(ABORT, 'nope'); END`,
	); err != nil {
		t.Fatalf("arming the upload: %v", err)
	}
	if _, err := upload.Exec(
		`INSERT INTO api_tokens (id, user_id, name, token_hash, scopes, created_at)
		 VALUES ('t1', 'u1', 'laptop', 'deadbeef', 'read', CURRENT_TIMESTAMP)`,
	); err != nil {
		t.Fatalf("seeding a token to strip: %v", err)
	}
	if err := upload.Close(); err != nil {
		t.Fatalf("closing the upload: %v", err)
	}

	// It really does get past Validate, or this proves nothing about the step
	// after it.
	if err := Validate(uploadPath); err != nil {
		t.Fatalf("the fixture does not reach stripCredentials: %v", err)
	}

	err = Import(live, uploadPath, dbPath)
	if !errors.Is(err, ErrRejected) {
		t.Fatalf("Import returned %v, want ErrRejected", err)
	}
	if errors.Is(err, ErrNotAttempted) {
		t.Errorf("Import returned %v, but the uploaded file is exactly what "+
			"stopped the restore — telling the operator to go looking at the "+
			"server sends them after an obstacle that is not there", err)
	}
	if got := formNames(t, live); len(got) != 1 || got[0] != "Original" {
		t.Errorf("after a refused restore the live store holds %v, want [Original]", got)
	}
}

// TestStrippingFailuresAreSortedByWhoseFaultTheyAre is the other half of
// TestStrippingFailuresStayTheFilesFault.
//
// stripCredentials is the one step that can fail either way, so it is the one
// step that asks. Its VACUUM writes a second copy of the whole database, which
// is where a full disk lands, and reporting that as "that file was rejected"
// sends the operator to re-upload a file that was never the problem — while
// reporting a trigger in their schema as a server obstacle sends them looking
// for something that does not exist.
func TestStrippingFailuresAreSortedByWhoseFaultTheyAre(t *testing.T) {
	t.Parallel()
	live, dbPath, uploadPath := restoreFixture(t)

	// Something else holding the staged file. Not the file's contents, so the
	// operator's copy is fine and re-uploading it cannot help.
	holder, err := sql.Open("sqlite", uploadPath)
	if err != nil {
		t.Fatalf("opening a second connection: %v", err)
	}
	defer holder.Close()
	tx, err := holder.Begin()
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	if _, err := tx.Exec(
		`INSERT INTO forms (id, name, email_to) VALUES ('pin', 'Pin', 'p@q.com')`,
	); err != nil {
		t.Fatalf("taking the write lock: %v", err)
	}
	defer tx.Rollback()

	err = Import(live, uploadPath, dbPath)
	if !errors.Is(err, ErrRejected) {
		t.Fatalf("Import returned %v, want ErrRejected", err)
	}
	if !errors.Is(err, ErrNotAttempted) {
		t.Errorf("Import returned %v, want it to carry ErrNotAttempted: the file "+
			"is locked, not malformed, so re-exporting and re-uploading it is the "+
			"one thing that cannot help", err)
	}
}

// machineFault decides a claim, so what it does with an answer it does not
// recognise is the whole of it.
func TestMachineFaultClaimsNothingItDoesNotKnow(t *testing.T) {
	t.Parallel()

	coded := func(code int) error {
		return fmt.Errorf("wrapped: %w", &codedError{code: code})
	}

	cases := []struct {
		name string
		err  error
		want bool
	}{
		{"busy is the machine", coded(5), true},
		{"disk full is the machine", coded(13), true},
		{"io error is the machine", coded(10), true},
		// The extended codes SQLite actually returns, not the bare primaries.
		{"an extended io error is still the machine", coded(10 | 12<<8), true},
		{"an extended full is still the machine", coded(13 | 2<<8), true},
		{"a constraint is the file", coded(19), false},
		{"corruption is the file", coded(11), false},
		{"not a database is the file", coded(26), false},
		{"a code nobody listed is the file", coded(99), false},
		{"an error with no code at all is the file", errors.New("something"), false},
		{"and nil claims nothing", nil, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := machineFault(tc.err); got != tc.want {
				t.Errorf("machineFault(%v) = %v, want %v", tc.err, got, tc.want)
			}
		})
	}
}

// codedError carries a SQLite result code the way the driver's own error does.
type codedError struct{ code int }

func (e *codedError) Error() string { return fmt.Sprintf("sqlite error (%d)", e.code) }
func (e *codedError) Code() int     { return e.code }

// TestValidationFailuresAreSortedToo closes the mechanism rather than the
// instance.
//
// Validate reads the same staged file stripCredentials does — integrity_check
// walks every page of it — so it fails for the same two kinds of reason, and
// sorting one step while leaving the other to blame the upload leaves the same
// wrong answer one line higher.
func TestValidationFailuresAreSortedToo(t *testing.T) {
	t.Parallel()
	live, dbPath, uploadPath := restoreFixture(t)

	// Out of WAL mode, so a writer blocks the reader integrity_check is. In WAL
	// mode it would read the snapshot happily and this would prove nothing.
	prep, err := sql.Open("sqlite", uploadPath)
	if err != nil {
		t.Fatalf("opening the upload: %v", err)
	}
	var mode string
	if err := prep.QueryRow("PRAGMA journal_mode=DELETE").Scan(&mode); err != nil {
		t.Fatalf("switching journal mode: %v", err)
	}
	if !strings.EqualFold(mode, "delete") {
		t.Fatalf("upload is in %q mode, want delete", mode)
	}
	if err := prep.Close(); err != nil {
		t.Fatalf("closing: %v", err)
	}

	// EXCLUSIVE, not the RESERVED a plain write takes: a reserved lock still lets
	// readers in, and integrity_check is a reader. An earlier version of this
	// test used a plain transaction and Validate sailed straight through it.
	holder, err := sql.Open("sqlite", uploadPath)
	if err != nil {
		t.Fatalf("opening a second connection: %v", err)
	}
	defer holder.Close()
	conn, err := holder.Conn(context.Background())
	if err != nil {
		t.Fatalf("taking a connection: %v", err)
	}
	defer conn.Close()
	if _, err := conn.ExecContext(context.Background(), "BEGIN EXCLUSIVE"); err != nil {
		t.Fatalf("taking the exclusive lock: %v", err)
	}
	defer conn.ExecContext(context.Background(), "ROLLBACK")

	// It really is Validate that refuses, not a later step.
	if err := Validate(uploadPath); err == nil {
		t.Fatal("the fixture does not make Validate fail, so it proves nothing")
	}

	err = Import(live, uploadPath, dbPath)
	if !errors.Is(err, ErrRejected) {
		t.Fatalf("Import returned %v, want ErrRejected", err)
	}
	if !errors.Is(err, ErrNotAttempted) {
		t.Errorf("Import returned %v, want it to carry ErrNotAttempted: the file "+
			"could not be read, which is not the same as it being a bad file, and "+
			"re-uploading the same bytes hits the same wall", err)
	}
}

// TestABackupAndARestoreInAFolderOfAnyName is GRD-R5: a folder's name can have
// characters that mean something in an address. Every file a restore opens beside
// the data file, and the snapshot in the temporary folder, is the one meant.
func TestABackupAndARestoreInAFolderOfAnyName(t *testing.T) {
	for _, folder := range []string{"my data", "what?", "a#b", "100%25", "file:data"} {
		t.Run("GRD-R5 "+folder, func(t *testing.T) {
			above := t.TempDir()
			t.Chdir(above)
			if err := os.Mkdir(folder, 0o700); err != nil {
				t.Fatal(err)
			}
			t.Setenv("TMPDIR", filepath.Join(above, folder))
			made, _, _ := restoreFixture(t)
			if err := made.Close(); err != nil {
				t.Fatal(err)
			}
			dbPath := filepath.Join(above, folder, "live.db")
			live, err := store.New(dbPath)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { live.Close() }()
			if err := live.CreateForm(store.Form{ID: "f1", Name: "Kept"}); err != nil {
				t.Fatal(err)
			}
			snapshot, err := Export(live.DB())
			if err != nil {
				t.Fatal(err)
			}
			if err := live.DeleteForm("f1"); err != nil {
				t.Fatal(err)
			}
			if err := Import(live, snapshot, dbPath); err != nil {
				t.Fatal(err)
			}
			if got := formNames(t, live); !slices.Equal(got, []string{"Kept"}) {
				t.Errorf("after the restore it holds %q", got)
			}
			beside, err := os.ReadDir(above)
			if err != nil || len(beside) != 1 {
				t.Errorf("beside the folder there is %v, %v; want nothing", beside, err)
			}
		})
	}
}

// TestCheckingAnUploadNeverMakesOne is GRD-AC10: an upload that is gone, which a
// start in the same folder can do, is an error, and no file is made under its name.
func TestCheckingAnUploadNeverMakesOne(t *testing.T) {
	live, dbPath, upload := restoreFixture(t)
	defer live.Close()
	if err := os.Remove(upload); err != nil {
		t.Fatal(err)
	}
	if err := Validate(upload); err == nil {
		t.Error("an upload that is not there was found good")
	}
	if err := Import(live, upload, dbPath); err == nil {
		t.Error("an upload that is not there was restored")
	}
	if _, err := os.Lstat(upload); !os.IsNotExist(err) {
		t.Errorf("a file was made in its place: %v", err)
	}
	if got := formNames(t, live); !slices.Equal(got, []string{"Original"}) {
		t.Errorf("the data file holds %q", got)
	}
}

// TestAWriteThatOutlivesARestoreIsNotSaidToBeStored is F3: what a visitor sent just
// before a restore, and which gets its turn to be written after it, goes to the
// database that was set aside and is removed with it. It may be in the restored one
// or be refused, but never be said to be stored and be nowhere.
func TestAWriteThatOutlivesARestoreIsNotSaidToBeStored(t *testing.T) {
	t.Parallel()
	for what, write := range map[string]func(s *store.Store) error{
		"a message": func(s *store.Store) error {
			return s.CreateSubmission(store.Submission{ID: "late", FormID: "both", RawData: `{"message":"late"}`})
		},
		"a message that is held": func(s *store.Store) error {
			return s.CreateHeldSubmission(store.Submission{ID: "late", FormID: "both", RawData: `{"message":"late"}`}, 8, 6,
				[]store.SpamSignal{{Check: "markup", Field: "message", Match: "[url=", Weight: 6}})
		},
		"a name for a waitlist": func(s *store.Store) error {
			_, _, err := s.CreateEntry(store.WaitlistEntry{ID: "late", WaitlistID: "both", Email: "late@example.com"})
			return err
		},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			live, dbPath, uploadPath := restoreFixture(t)
			t.Cleanup(func() { live.Close() })
			upload, err := store.Open(uploadPath)
			if err != nil {
				t.Fatal(err)
			}
			for _, s := range []*store.Store{live, upload} { // so nothing else can refuse it
				if err := errors.Join(s.CreateForm(store.Form{ID: "both", Name: "Both"}), s.CreateWaitlist(store.Waitlist{ID: "both", Name: "Both"})); err != nil {
					t.Fatal(err)
				}
			}
			if err := upload.Close(); err != nil {
				t.Fatal(err)
			}

			w := &writingStore{t: t, inner: live, path: dbPath, write: func() error { return write(live) }}
			if err := Import(w, uploadPath, dbPath); err != nil {
				t.Fatalf("Import: %v", err)
			}
			if w.ended == nil {
				t.Fatal("no write was under way during the restore, so this tested nothing")
			}
			var said error
			select {
			case said = <-w.ended:
			case <-time.After(time.Minute):
				t.Fatal("a minute after the restore the write has not ended")
			}
			var kept int
			if err := live.DB().QueryRow("SELECT (SELECT count(*) FROM submissions WHERE id = 'late') + " +
				"(SELECT count(*) FROM waitlist_entries WHERE id = 'late')").Scan(&kept); err != nil {
				t.Fatal(err)
			}
			if said == nil && kept != 1 {
				t.Errorf("F3 %s was said to be stored after the restore, and %d are in the database", what, kept)
			}
			if said != nil && kept != 0 {
				t.Errorf("F3 %s was refused (%v), and %d are in the database", what, said, kept)
			}
		})
	}
}
