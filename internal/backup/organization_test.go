package backup_test

import (
	"database/sql"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/barancezayirli/formward/internal/backup"
	"github.com/barancezayirli/formward/internal/store"
)

// workAt is the database of an organization with one form.
func workAt(t *testing.T, path, form string) *store.Store {
	t.Helper()
	s, err := store.OpenWork(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	if err := s.CreateForm(store.Form{ID: form, Name: form}); err != nil {
		t.Fatal(err)
	}
	return s
}

// execIn runs statements on a file.
func execIn(t *testing.T, path, statements string) {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(statements); err != nil {
		t.Fatal(err)
	}
}

func TestACopyIsForItsOwnerAlone(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	s := workAt(t, filepath.Join(dir, "mine.db"), "f1")
	for name, copies := range map[string]func(string) error{
		"of an organization": func(to string) error { return backup.CopyTo(s.DB(), to) },
		"of the service":     func(to string) error { return backup.CopyServiceTo(s.DB(), to) },
	} {
		to := filepath.Join(dir, name)
		if err := copies(to); err != nil {
			t.Fatal(err)
		}
		if info, err := os.Stat(to); err != nil || info.Mode().Perm() != 0o600 {
			t.Errorf("the copy %s has the rights %v, %v", name, info.Mode(), err)
		}
		if err := backup.ValidateWork(to); err != nil {
			t.Errorf("the copy %s: %v", name, err)
		}
		if err := copies(to); err == nil {
			t.Errorf("the copy %s was written over", name)
		}
		if err := copies(filepath.Join(dir, "none", name)); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("a copy %s into a folder that is not there: %v", name, err)
		}
	}
}

func TestAStagedCopyIsItsOwnFile(t *testing.T) {
	t.Parallel()
	given := filepath.Join(t.TempDir(), "given")
	if err := os.WriteFile(given, []byte("content"), 0o400); err != nil {
		t.Fatal(err)
	}
	staged, err := backup.Stage(given)
	if err != nil {
		t.Fatal(err)
	}
	defer backup.Discard(staged)
	content, err := os.ReadFile(staged)
	info, statErr := os.Stat(staged)
	if err != nil || statErr != nil || string(content) != "content" || info.Mode().Perm() != 0o600 || staged == given {
		t.Errorf("staged is %s with %q, %v, %v", staged, content, err, statErr)
	}
	for name, path := range map[string]string{"nothing": given + "-not", "a folder": t.TempDir()} {
		if _, err := backup.Stage(path); err == nil {
			t.Errorf("%s is staged", name)
		}
	}
}

func TestADamagedFileIsSaidToBe(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "mine.db")
	s := workAt(t, path, "f1")
	if _, err := s.DB().Exec("PRAGMA writable_schema = ON; UPDATE sqlite_master SET rootpage = " +
		"(SELECT rootpage FROM sqlite_master WHERE name = 'waitlists') WHERE name = 'filter_rules'; PRAGMA writable_schema = RESET"); err != nil {
		t.Fatal(err)
	}
	if err := backup.ValidateWork(path); !errors.Is(err, backup.ErrDamaged) {
		t.Errorf("two tables on one page: %v, want damaged", err)
	}
}

func TestWhatIsTheComputers(t *testing.T) {
	t.Parallel()
	for _, err := range []error{syscall.ENOSPC, syscall.EFBIG, &fs.PathError{Op: "write", Err: syscall.EDQUOT}} {
		if !backup.OfTheMachine(err) {
			t.Errorf("%v is not the computer's", err)
		}
	}
	if backup.OfTheMachine(fs.ErrNotExist) {
		t.Error("a file that is not there is the computer's")
	}
}

func TestAnOrganizationIsRestoredOnlyFromASoundOne(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	s := workAt(t, filepath.Join(dir, "mine.db"), "f1")
	other := workAt(t, filepath.Join(dir, "other.db"), "f2")
	for name, tc := range map[string]struct {
		change string
		says   string
	}{
		"as it is":         {"", ""},
		"a table of later": {"CREATE TABLE zz (n)", "zz"},
		"a column":         {"ALTER TABLE forms ADD COLUMN zz TEXT", "forms.zz"},
	} {
		staged := filepath.Join(dir, name)
		if err := backup.CopyTo(other.DB(), staged); err != nil {
			t.Fatal(err)
		}
		if tc.change != "" {
			if err := store.SetLabel(staged, store.Label{Organization: "o"}); err != nil {
				t.Fatal(err)
			}
			execIn(t, staged, tc.change)
		}
		put := false
		err := backup.RestoreOrganization(store.Restoring{Store: s, Put: func(string) error { put = true; return nil }}, staged)
		switch {
		case tc.says == "" && (err != nil || !put):
			t.Errorf("%s: %v, and it was put in: %v", name, err, put)
		case tc.says != "" && (!errors.Is(err, store.ErrNewer) || !strings.Contains(err.Error(), tc.says) || put):
			t.Errorf("%s: %v, and it was put in: %v", name, err, put)
		}
	}
}
