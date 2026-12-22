package backup

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/ownprocess"
)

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
	var path string
	var err error
	said := ownprocess.Logged(func() { path, err = Export(live.DB()) })
	if err != nil {
		t.Fatalf("the backup was not made: %v", err)
	}
	defer Discard(path)
	if !strings.Contains(said, folder) || !strings.Contains(said, "permission denied") {
		t.Errorf("the log says %q, want %s and why", said, folder)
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
// A process killed during a restore leaves the upload there, up to the 100 MB
// limit, with nothing to remove it. Several of them fill the disk the database
// needs.
//
// The discrimination matters as much as the removal: a sweep that took the
// database, its WAL, or an operator's own backup file with it would be a far
// worse bug than the litter.
func TestSweepStagedUploadsRemovesOnlyAbandonedUploads(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()

	// Of the version before the new name and of this one (GRD-AC10).
	stale := []string{"dsforms-import-123.db", "dsforms-import-4294967295.db", "formward-import-123.db", "formward-import-4294967295.db"}
	keep := append(databaseFiles(),
		"my-backup.db",                         // an operator's own file
		"dsforms-backup-2026-12-21-030000.db",  // a backup made by command into the same folder
		"formward-backup-2026-12-21-030000.db", // one downloaded from the page and put there
		"dsforms-import-notes.txt",             // right prefix, wrong kind
		"formward-import-notes.txt",
	)
	// The program puts digits there and nothing else: any other name is a person's (T15-V5).
	for _, version := range []string{"dsforms", "formward"} {
		for _, name := range []string{"march", "abc", "2026-12-21", "12a", "a12", "1.2", "1 (1)", "", "-1", "\u0661"} {
			for _, ending := range []string{".db", ".db-wal", ".db-shm", ".db-journal"} {
				keep = append(keep, version+"-import-"+name+ending)
			}
		}
		keep = append(keep, "my-"+version+"-import-1.db", version+"-import-1.db.gz", version+"-import-1xdb")
	}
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

// TestSweepRemovesTheSidecarsToo. Stripping opens the staged upload, and a raw
// copy of a live database is in WAL mode — so the open creates sidecars beside
// it. A sweep that matches only *.db leaves a file up to the size of the
// database behind, forever, on the volume the sweep exists to protect.
func TestSweepRemovesTheSidecarsToo(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()

	leftovers := []string{
		"dsforms-import-123.db",
		"dsforms-import-123.db-wal",
		"dsforms-import-123.db-shm",
		"dsforms-import-456.db-journal",
		"formward-import-123.db", // GRD-AC10: both versions'
		"formward-import-123.db-wal",
		"formward-import-123.db-shm",
		"formward-import-456.db-journal",
	}
	keep := databaseFiles()
	for _, name := range append(append([]string{}, leftovers...), keep...) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o600); err != nil {
			t.Fatalf("seed %s: %v", name, err)
		}
	}

	removed, err := SweepStagedUploads(dir)
	if err != nil {
		t.Fatalf("SweepStagedUploads: %v", err)
	}
	if removed != len(leftovers) {
		t.Errorf("removed %d files, want %d", removed, len(leftovers))
	}
	for _, name := range leftovers {
		if _, err := os.Stat(filepath.Join(dir, name)); !os.IsNotExist(err) {
			t.Errorf("%s survived the sweep", name)
		}
	}
	// And it did not take the live database with it.
	for _, name := range keep {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Errorf("the sweep removed %s of the live database: %v", name, err)
		}
	}
}
