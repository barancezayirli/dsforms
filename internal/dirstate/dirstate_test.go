package dirstate

import (
	"os"
	"path/filepath"
	"testing"
)

// TestEveryChangeOfAFolderShows holds the check to what the tests that use it
// rely on: none of these may pass as "nothing changed".
func TestEveryChangeOfAFolderShows(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]func(dir string) error{
		"another byte, same size": func(dir string) error { return os.WriteFile(filepath.Join(dir, "a"), []byte("onE"), 0o600) },
		"a new empty file":        func(dir string) error { return os.WriteFile(filepath.Join(dir, "b"), nil, 0o600) },
		"a new name":              func(dir string) error { return os.Rename(filepath.Join(dir, "a"), filepath.Join(dir, "c")) },
		"a removed file":          func(dir string) error { return os.Remove(filepath.Join(dir, "a")) },
		"a file in a folder":      func(dir string) error { return os.WriteFile(filepath.Join(dir, "in", "b"), nil, 0o600) },
		"other rights":            func(dir string) error { return os.Chmod(filepath.Join(dir, "a"), 0o400) },
		"another target": func(dir string) error {
			if err := os.Remove(filepath.Join(dir, "link")); err != nil {
				return err
			}
			return os.Symlink("elsewhere", filepath.Join(dir, "link"))
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			if err := os.Mkdir(filepath.Join(dir, "in"), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "a"), []byte("one"), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink("gone", filepath.Join(dir, "link")); err != nil {
				t.Fatal(err)
			}
			before := Of(t, dir)
			if again := Of(t, dir); again != before {
				t.Fatalf("read twice, it differs:\n%s\n%s", before, again)
			}
			if err := change(dir); err != nil {
				t.Fatal(err)
			}
			if Of(t, dir) == before {
				t.Errorf("the change does not show:\n%s", before)
			}
		})
	}
}
