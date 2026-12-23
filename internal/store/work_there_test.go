package store

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

// TestOnlyADatabaseThatWasMadeIsOpenedThere: a database that is gone, or emptied, must not
// be made anew, or all of it would look deleted (design of phase 2, E3).
func TestOnlyADatabaseThatWasMadeIsOpenedThere(t *testing.T) { // ORG-AC19, E3
	t.Parallel()
	dir := t.TempDir()
	missing, empty, madeOne := filepath.Join(dir, "missing.db"), filepath.Join(dir, "empty.db"), filepath.Join(dir, "made.db")
	if err := os.WriteFile(empty, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{missing, empty} {
		if s, err := OpenWorkThere(path); err == nil {
			s.Close()
			t.Errorf("E3 %s is opened", filepath.Base(path))
		}
	}
	if _, err := os.Stat(missing); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("E3 a file was made: %v", err)
	}
	if info, err := os.Stat(empty); err != nil || info.Size() != 0 {
		t.Errorf("E3 the empty file holds something now: %v, %v", info, err)
	}
	s, err := OpenWork(madeOne)
	if err == nil {
		err = s.Close()
	}
	if err == nil {
		s, err = OpenWorkThere(madeOne)
	}
	if err != nil {
		t.Fatalf("E3 one that was made is not opened: %v", err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
}
