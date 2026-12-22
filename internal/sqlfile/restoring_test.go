//go:build !windows

package sqlfile

import (
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func TestRestoringSaysSoWhileARestoreHoldsTheFolder(t *testing.T) {
	t.Parallel()
	name := filepath.Join(t.TempDir(), "own.db")
	if err := Restoring(name); err != nil {
		t.Fatalf("F3 with no restore: %v", err)
	}
	release, err := HoldForRestore(name, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := Restoring(name); !errors.Is(err, ErrRestoring) {
		t.Errorf("F3 while the folder is held it says %v", err)
	}
	if again, err := HoldForRestore(name, 20*time.Millisecond); err == nil {
		t.Error("F3 the folder was held twice")
		if err := again(); err != nil {
			t.Error(err)
		}
	}
	if err := release(); err != nil {
		t.Fatal(err)
	}
	if err := Restoring(name); err != nil {
		t.Errorf("F3 after the restore: %v", err)
	}
}

func TestAFolderThatIsGoneCanNotBeAskedOrHeld(t *testing.T) {
	t.Parallel()
	name := filepath.Join(t.TempDir(), "gone", "own.db")
	if err := Restoring(name); err == nil {
		t.Error("F3 it can't be found out, and it says there is no restore")
	}
	if _, err := HoldForRestore(name, 0); err == nil {
		t.Error("F3 a folder that is not there was held")
	}
}
