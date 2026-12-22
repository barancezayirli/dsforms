package backup

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/ownprocess"
)

// The folder of the data file can have any name. What stopped restores left in it goes,
// and nothing in a folder beside it does, whatever its name looks like.
func TestTheSweepIsOfThisFolderWhateverItsName(t *testing.T) { // T15-AC2, GRD-R5
	t.Parallel()
	for _, name := range []string{"plain", "data*", "data?", "data[1]", "data[", `data\`, "data 100%"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			above := t.TempDir()
			ours, theirs := filepath.Join(above, name), filepath.Join(above, "data1")
			for _, dir := range []string{ours, theirs} {
				if err := errors.Join(os.Mkdir(dir, 0o700), os.WriteFile(filepath.Join(dir, "formward-import-1.db"), nil, 0o600)); err != nil {
					t.Fatal(err)
				}
			}
			removed, err := SweepStagedUploads(ours)
			if err != nil || removed != 1 {
				t.Errorf("T15-AC2 it says %d removed, %v; want 1", removed, err)
			}
			if left, err := os.ReadDir(ours); err != nil || len(left) != 0 {
				t.Errorf("T15-AC2 %v stays (%v)", left, err)
			}
			if left, err := os.ReadDir(theirs); err != nil || len(left) != 1 {
				t.Errorf("T15-AC2 of the folder beside it %v is left (%v), want what was there", left, err)
			}
		})
	}
}

// One that can't be removed is named in the log. The others go, and only they count.
func TestTheSweepGoesOnPastWhatItCantRemove(t *testing.T) { // T15-AC2
	dir := t.TempDir()
	stuck := filepath.Join(dir, "formward-import-1.db") // a folder with something in it can't be removed as a file
	if err := os.MkdirAll(filepath.Join(stuck, "x"), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"formward-import-0.db", "formward-import-2.db", "formward-import-2.db-wal", "dsforms-import-3.db"} {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	var removed int
	var err error
	said := ownprocess.Logged(func() { removed, err = SweepStagedUploads(dir) })
	if err != nil || removed != 4 {
		t.Errorf("T15-AC2 it says %d removed, %v; want 4", removed, err)
	}
	left, err := filepath.Glob(filepath.Join(dir, "*"))
	if err != nil || !slices.Equal(left, []string{stuck}) {
		t.Errorf("T15-AC2 %q stays, want %s alone (%v)", left, stuck, err)
	}
	if !strings.Contains(said, stuck) || strings.Contains(said, "import-2") {
		t.Errorf("T15-AC2 the log says %q, want %s and no other", said, stuck)
	}
}

// Before the first start there is no folder, and so nothing in it. One that can't be
// listed is another matter: whoever reads the log learns that nobody looked.
func TestTheSweepSaysWhenItCouldNotLook(t *testing.T) { // T15-AC2
	t.Parallel()
	above := t.TempDir()
	if removed, err := SweepStagedUploads(filepath.Join(above, "not there")); err != nil || removed != 0 {
		t.Errorf("T15-AC2 with no folder it says %d removed, %v; want 0 and no error", removed, err)
	}
	file := filepath.Join(above, "a file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if removed, err := SweepStagedUploads(file); err == nil || removed != 0 {
		t.Errorf("T15-AC2 with a file in its place it says %d removed, %v; want 0 and an error", removed, err)
	}
}
