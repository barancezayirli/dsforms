package dbconn

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestLookingAtAFileSetsNothing: whose file it is gets asked before it is opened for use,
// so another's is left in the journal mode it has.
func TestLookingAtAFileSetsNothing(t *testing.T) { // ORG-AC29
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "data.db")
	if err := Create(path); err != nil {
		t.Fatal(err)
	}
	db, err := OpenToLook(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var mode string
	if err := db.QueryRow("PRAGMA journal_mode").Scan(&mode); err != nil || mode != "delete" {
		t.Errorf("ORG-AC29 the journal mode is %q, %v; want delete, as SQLite makes a file", mode, err)
	}

	other := filepath.Join(dir, "other.db")
	if err := os.WriteFile(other, []byte(strings.Repeat("no database ", 1000)), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		path string
		says string
	}{{other, "not a database"}, {filepath.Join(dir, "none.db"), "none.db"}} {
		db, err := OpenToLook(c.path)
		if err == nil {
			db.Close()
		}
		if err == nil || !strings.Contains(err.Error(), c.says) {
			t.Errorf("ORG-AC29 of %s it says %v, want %q in it", filepath.Base(c.path), err, c.says)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "none.db")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("ORG-AC29 looking made a file: %v", err)
	}
}
