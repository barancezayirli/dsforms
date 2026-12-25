package cli

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/store"
)

// TestTheBackupCommand is GRD-AC11 and GRD-D13: the folder is made when it is
// not there, and the file has the name a script looks for and everything in it.
func TestTheBackupCommand(t *testing.T) {
	in := newInstall(t)
	in.open(t, func(s *store.Store) {
		if _, err := s.TakeSubmission(store.Submission{ID: "m1", FormID: "contact", RawData: `{"message":"hello"}`}, store.NoLimit()); err != nil {
			t.Fatal(err)
		}
	})
	folder := filepath.Join(t.TempDir(), "made", "for it")
	t.Setenv("BACKUP_LOCAL_DIR", folder)

	said := works(t, "backup", "create")
	made, err := os.ReadDir(folder)
	if err != nil || len(made) != 1 {
		t.Fatalf("GRD-AC11 the folder holds %v, %v; want one backup", made, err)
	}
	if !regexp.MustCompile(`^dsforms-backup-\d{4}-\d\d-\d\d-\d{6}\.db$`).MatchString(made[0].Name()) {
		t.Errorf("GRD-D13 the backup is called %s", made[0].Name())
	}
	path := filepath.Join(folder, made[0].Name())
	if said != "Backup created: "+path+"\n" {
		t.Errorf("GRD-R6 it said %q", said)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var message string
	if err := db.QueryRow("SELECT data FROM submissions WHERE id = 'm1'").Scan(&message); err != nil || !strings.Contains(message, "hello") {
		t.Errorf("GRD-AC11 the backup holds %q, %v", message, err)
	}
}

// TestABackupThatCannotBeWritten is GRD-AC11: an error, a failing exit code, no
// word of success, and no file that looks like a backup.
func TestABackupThatCannotBeWritten(t *testing.T) {
	newInstall(t)
	fails := func(t *testing.T, temp, start, reason string) {
		t.Helper()
		out, errOut, code := run("backup", "create")
		if code != 1 || !strings.HasPrefix(errOut, start) || !strings.Contains(errOut, reason) {
			t.Errorf("ended with %d and %q, want 1 and %q … %q", code, errOut, start, reason)
		}
		if out != "" || strings.Contains(errOut, "created") {
			t.Errorf("it speaks of success: %q %q", out, errOut)
		}
		if left := namesIn(t, temp); len(left) != 0 || strings.Contains(errOut, "preserved") {
			t.Errorf("the snapshot is left in %q, and it said %q", left, errOut)
		}
	}

	t.Run("GRD-AC11 the folder is a file", func(t *testing.T) {
		temp := ownTemp(t)
		file := filepath.Join(t.TempDir(), "file")
		if err := os.WriteFile(file, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		t.Setenv("BACKUP_LOCAL_DIR", file)
		fails(t, temp, "Error creating backup directory: ", "not a directory")
	})
	t.Run("GRD-AC11 this user may not write in the folder", func(t *testing.T) {
		temp := ownTemp(t)
		folder := t.TempDir()
		defer mayNotWrite(t, folder)()
		t.Setenv("BACKUP_LOCAL_DIR", folder)
		fails(t, temp, "Error writing backup to "+folder, "permission denied")
		if made, err := os.ReadDir(folder); err != nil || len(made) != 0 {
			t.Errorf("the folder holds %v, %v", made, err)
		}
	})
}

// ownTemp gives the commands a folder for temporary files that nothing else uses.
func ownTemp(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "tmp")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TMPDIR", dir)
	return dir
}

func namesIn(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

// onAnotherFilesystem makes every move from one folder to another fail as it
// does between two filesystems, after calling crossing. A move inside a folder
// goes to inside.
func onAnotherFilesystem(t *testing.T, crossing func(), inside func(from, to string) error) {
	t.Helper()
	real := rename
	t.Cleanup(func() { rename = real })
	rename = func(from, to string) error {
		if filepath.Dir(from) == filepath.Dir(to) {
			return inside(from, to)
		}
		crossing()
		return &os.LinkError{Op: "rename", Old: from, New: to, Err: syscall.EXDEV}
	}
}

// mayNotWrite makes a folder one that this user may not write in, until may is called. Rights
// stop everyone but root, whom the last step of a copy stops instead: its name is refused.
func mayNotWrite(t *testing.T, folder string) (may func()) {
	t.Helper()
	if err := os.Chmod(folder, 0o500); err != nil {
		t.Fatal(err)
	}
	real := rename
	may = func() {
		rename = real
		if err := os.Chmod(folder, 0o700); err != nil {
			t.Error(err)
		}
	}
	rename = func(from, to string) error {
		if filepath.Dir(to) == folder {
			return &os.LinkError{Op: "rename", Old: from, New: to, Err: syscall.EACCES}
		}
		return real(from, to)
	}
	return may
}

// TestABackupKeepsTheRightsItHad is GRD-R6: the file can be read by whom it could
// in 1.3.0, on one filesystem and on two. The rights were taken from the program
// built from the tag v1.3.0, run with these masks.
func TestABackupKeepsTheRightsItHad(t *testing.T) {
	newInstall(t)
	for _, two := range []bool{false, true} {
		for mask, want := range map[int]os.FileMode{0o022: 0o644, 0o027: 0o640, 0o077: 0o600} {
			t.Run(fmt.Sprintf("GRD-R6 mask %03o, two filesystems %v", mask, two), func(t *testing.T) {
				temp, folder := ownTemp(t), t.TempDir()
				t.Setenv("BACKUP_LOCAL_DIR", folder)
				if two {
					onAnotherFilesystem(t, func() {}, os.Rename)
				}
				before := syscall.Umask(mask)
				defer syscall.Umask(before)
				works(t, "backup", "create")
				made := namesIn(t, folder)
				if len(made) != 1 {
					t.Fatalf("the folder holds %q, want one backup", made)
				}
				info, err := os.Stat(filepath.Join(folder, made[0]))
				if err != nil {
					t.Fatal(err)
				}
				if info.Mode() != want {
					t.Errorf("the backup has the rights %v, want %v", info.Mode(), want)
				}
				if left := namesIn(t, temp); len(left) != 0 {
					t.Errorf("the temporary folder still holds %q", left)
				}
			})
		}
	}
}

// TestABackupOnAnotherFilesystem is GRD-AC11 and GRD-D13: a script that looks for
// backups by the start of their name finds a whole one or none.
func TestABackupOnAnotherFilesystem(t *testing.T) {
	newInstall(t)

	// backups are the files in the folder that a script takes for one.
	backups := func(t *testing.T, folder string) []string {
		return slices.DeleteFunc(namesIn(t, folder), func(name string) bool { return !strings.HasPrefix(name, "dsforms-backup-") })
	}
	whole := func(path string) error {
		db, err := sql.Open("sqlite", path)
		if err != nil {
			return err
		}
		defer db.Close()
		var state string
		if err := db.QueryRow("PRAGMA integrity_check").Scan(&state); err != nil || state != "ok" {
			return fmt.Errorf("integrity %q, %v", state, err)
		}
		return db.QueryRow("SELECT name FROM forms WHERE id = 'contact'").Scan(&state)
	}

	t.Run("GRD-AC11 it gets a backup's name when it is whole", func(t *testing.T) {
		temp, folder := ownTemp(t), t.TempDir()
		t.Setenv("BACKUP_LOCAL_DIR", folder)
		named := 0
		onAnotherFilesystem(t, func() {}, func(from, to string) error {
			named++
			if early := backups(t, folder); len(early) != 0 {
				t.Errorf("before it is done the folder holds %q", early)
			}
			if err := whole(from); err != nil {
				t.Errorf("it is named while it is not whole: %v", err)
			}
			return os.Rename(from, to)
		})
		works(t, "backup", "create")
		if named != 1 {
			t.Errorf("it was moved to its name %d times, want once, after it was written", named)
		}
		made := namesIn(t, folder)
		if len(made) != 1 || len(backups(t, folder)) != 1 {
			t.Fatalf("the folder holds %q, want one backup and nothing else", made)
		}
		if err := whole(filepath.Join(folder, made[0])); err != nil {
			t.Errorf("the backup is not whole: %v", err)
		}
		if left := namesIn(t, temp); len(left) != 0 {
			t.Errorf("the temporary folder still holds %q", left)
		}
	})

	t.Run("GRD-AC11 it is written and cannot get its name", func(t *testing.T) {
		temp, folder := ownTemp(t), t.TempDir()
		t.Setenv("BACKUP_LOCAL_DIR", folder)
		onAnotherFilesystem(t, func() {}, func(string, string) error { return syscall.EIO })
		failsAndLeavesNothing(t, temp, folder, "input/output error")
	})
}

// failsAndLeavesNothing holds a failed backup to what it must leave: nothing.
func failsAndLeavesNothing(t *testing.T, temp, folder, reason string) {
	t.Helper()
	out, errOut, code := run("backup", "create")
	if code != 1 || !strings.HasPrefix(errOut, "Error") || !strings.Contains(errOut, reason) {
		t.Errorf("ended with %d and %q, want 1 and an error with %q", code, errOut, reason)
	}
	if out != "" || strings.Contains(errOut, "created") {
		t.Errorf("it speaks of success: %q %q", out, errOut)
	}
	if left := namesIn(t, folder); len(left) != 0 {
		t.Errorf("the backup folder holds %q", left)
	}
	if left := namesIn(t, temp); len(left) != 0 || strings.Contains(errOut, "preserved") {
		t.Errorf("the temporary folder holds %q, and it said %q", left, errOut)
	}
}

// TestABackupThatIsCutOffPartWay is GRD-AC11. The system lets a file grow to 64 KB
// and then refuses, as a full disk does. The snapshot is there by then, and is larger.
// That holds for every file of a process, the log that go test keeps of a test
// included, so the test starts itself again as a process of its own, which keeps none.
func TestABackupThatIsCutOffPartWay(t *testing.T) {
	if !ownprocess.Is(t) {
		return
	}
	newInstall(t)
	temp, folder := ownTemp(t), t.TempDir()
	t.Setenv("BACKUP_LOCAL_DIR", folder)
	var limit syscall.Rlimit
	if err := syscall.Getrlimit(syscall.RLIMIT_FSIZE, &limit); err != nil {
		t.Fatal(err)
	}
	limit.Cur = 64 << 10
	onAnotherFilesystem(t, func() {
		if err := syscall.Setrlimit(syscall.RLIMIT_FSIZE, &limit); err != nil {
			t.Error(err)
		}
	}, os.Rename)
	failsAndLeavesNothing(t, temp, folder, "file too large")
}

// TestABackupRemovesOldUnfinishedOnes is GRD-AC11: one that was killed half way
// leaves a copy that is as large as a backup. The next one removes those older than
// a day. A younger one can be another backup that is still being written, and
// nothing else in the owner's folder is ours to remove.
func TestABackupRemovesOldUnfinishedOnes(t *testing.T) {
	newInstall(t)
	const backup = "dsforms-backup-" // how the name of one starts
	const old, young = 25 * time.Hour, 23 * time.Hour
	files := []struct {
		name string
		age  time.Duration
		goes bool
	}{
		{".unfinished-1-" + backup + "2026-12-19-030000.db", old, true},
		{".unfinished-48213-" + backup + "2025-01-02-030000.db", 400 * 24 * time.Hour, true},
		{".unfinished-2-" + backup + "2026-12-20-030000.db", young, false},
		{".unfinished-3-" + backup + "2026-12-21-030000.db", 0, false},
		{backup + "2025-01-02-030000.db", old, false},
		{"formward-backup-2025-01-02-030000.db", old, false},
		{"unfinished-1-" + backup + "2025-01-02-030000.db", old, false},
		{"my.unfinished-1-" + backup + "2025-01-02-030000.db", old, false},
		{".unfinished-1-" + backup + "2025-01-02-030000.db.gz", old, false},
		{".unfinished-1-" + backup + "mine.db", old, false}, // a command puts a time there and nothing else (T15-V5)
		{".unfinished-1-" + backup + "2025-01-02.db", old, false},
		{".unfinished-1-" + backup + "2025-01-02-030000-mine.db", old, false},
		{".unfinished-1-" + backup + ".db", old, false},
		{".unfinished-letter.txt", old, false},
		{".unfinished-mine-" + backup + "2025-01-02-030000.db", old, false},
		{"notes.txt", old, false},
	}
	for _, two := range []bool{false, true} {
		t.Run(fmt.Sprintf("GRD-AC11 two filesystems %v", two), func(t *testing.T) {
			folder := t.TempDir()
			t.Setenv("BACKUP_LOCAL_DIR", folder)
			ownTemp(t)
			aged := func(name string, age time.Duration) {
				t.Helper()
				when := time.Now().Add(-age)
				if err := os.Chtimes(filepath.Join(folder, name), when, when); err != nil {
					t.Fatal(err)
				}
			}
			var stay []string
			for _, f := range files {
				if err := os.WriteFile(filepath.Join(folder, f.name), []byte(f.name), 0o600); err != nil {
					t.Fatal(err)
				}
				aged(f.name, f.age)
				if !f.goes {
					stay = append(stay, f.name)
				}
			}
			// A folder with such a name is the owner's.
			const theirs = ".unfinished-4-" + backup + "2025-01-02-030000.db"
			if err := os.Mkdir(filepath.Join(folder, theirs), 0o700); err != nil {
				t.Fatal(err)
			}
			aged(theirs, old)
			stay = append(stay, theirs)
			if two {
				onAnotherFilesystem(t, func() {}, os.Rename)
			}

			said := works(t, "backup", "create")
			made := regexp.MustCompile(`^Backup created: (\S+)\n$`).FindStringSubmatch(said)
			if made == nil {
				t.Fatalf("it says %q", said)
			}
			want := slices.Sorted(slices.Values(append(stay, filepath.Base(made[1]))))
			if got := namesIn(t, folder); !slices.Equal(got, want) {
				t.Errorf("the folder holds\n%q, want\n%q", got, want)
			}
			for _, name := range stay {
				if content, err := os.ReadFile(filepath.Join(folder, name)); name != theirs && (err != nil || string(content) != name) {
					t.Errorf("%s was changed: %v", name, err)
				}
			}
		})
	}
}

// TestABackupRemovesOldSnapshots: the command's snapshot is made in the temporary
// folder, and one that was killed left it there, with every message in it.
func TestABackupRemovesOldSnapshots(t *testing.T) {
	newInstall(t)
	temp := ownTemp(t)
	t.Setenv("BACKUP_LOCAL_DIR", t.TempDir())
	for name, age := range map[string]time.Duration{"formward-backup-111": 25 * time.Hour, "formward-backup-222": 23 * time.Hour} {
		folder := filepath.Join(temp, name)
		if err := os.Mkdir(folder, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(folder, "snapshot.db"), []byte("every message"), 0o600); err != nil {
			t.Fatal(err)
		}
		when := time.Now().Add(-age)
		if err := os.Chtimes(folder, when, when); err != nil {
			t.Fatal(err)
		}
	}
	works(t, "backup", "create")
	if left := namesIn(t, temp); !slices.Equal(left, []string{"formward-backup-222"}) {
		t.Errorf("the temporary folder holds %q, want only the young one, which may still be written", left)
	}
}

// TestABackupGoesOnBesideUnfinishedOnesItCannotRemove is GRD-AC11: a folder that
// cannot be read, and files that cannot be removed. It says which, and the backup
// is made all the same.
func TestABackupGoesOnBesideUnfinishedOnesItCannotRemove(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root may read every folder and remove every file")
	}
	newInstall(t)
	const backup = "dsforms-backup-" // how the name of one starts
	left := []string{".unfinished-1-" + backup + "2025-01-02-030000.db", ".unfinished-2-" + backup + "2025-01-03-030000.db"}
	for _, tc := range []struct {
		what   string
		rights os.FileMode // of the folder, while the old ones are looked for
		says   func(folder string) string
	}{
		{"the folder cannot be read", 0o300, func(folder string) string {
			return "Warning: cannot look for unfinished copies in " + folder + ": open " + folder + ": permission denied\n"
		}},
		{"they cannot be removed", 0o500, func(folder string) string {
			var says string
			for _, name := range left {
				says += "Warning: cannot remove an unfinished copy: remove " + filepath.Join(folder, name) + ": permission denied\n"
			}
			return says
		}},
	} {
		t.Run("GRD-AC11 "+tc.what, func(t *testing.T) {
			folder := t.TempDir()
			t.Setenv("BACKUP_LOCAL_DIR", folder)
			ownTemp(t)
			old := time.Now().Add(-25 * time.Hour)
			for _, name := range left {
				if err := os.WriteFile(filepath.Join(folder, name), []byte(name), 0o600); err != nil {
					t.Fatal(err)
				}
				if err := os.Chtimes(filepath.Join(folder, name), old, old); err != nil {
					t.Fatal(err)
				}
			}
			open := func() {
				if err := os.Chmod(folder, 0o700); err != nil {
					t.Error(err)
				}
			}
			real := rename
			t.Cleanup(func() { rename = real; open() })
			rename = func(from, to string) error { // the backup itself may be written
				open()
				return real(from, to)
			}
			if err := os.Chmod(folder, tc.rights); err != nil {
				t.Fatal(err)
			}

			out, errOut, code := run("backup", "create")
			made := regexp.MustCompile(`^Backup created: (\S+)\n$`).FindStringSubmatch(out)
			if code != 0 || made == nil {
				t.Fatalf("it ended with %d, %q and %q; want a backup", code, out, errOut)
			}
			if want := tc.says(folder); errOut != want {
				t.Errorf("it warns\n%q, want\n%q", errOut, want)
			}
			if want := append(slices.Clone(left), filepath.Base(made[1])); !slices.Equal(namesIn(t, folder), want) {
				t.Errorf("the folder holds %q, want %q", namesIn(t, folder), want)
			}
			s, err := store.Open(made[1])
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			if form, err := s.GetForm("contact"); err != nil || form.Name != "Contact" {
				t.Errorf("the backup holds the form %+v, %v", form, err)
			}
		})
	}
}
