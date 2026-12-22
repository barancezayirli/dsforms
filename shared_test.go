package main

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// shared is a folder for what is made once for every test of this package.
var shared string

// TestMain also holds every test to one rule: the old data in the repository is
// read and never changed, not even by a file SQLite puts beside a database.
func TestMain(m *testing.M) {
	os.Exit(func() int {
		var err error
		if shared, err = os.MkdirTemp("", "formward-tests-"); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		defer os.RemoveAll(shared)
		before, err := contentsOf(oldFolder)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		code := m.Run()
		after, err := contentsOf(oldFolder)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		for _, change := range changes(before, after) {
			fmt.Fprintf(os.Stderr, "FAIL: a test changed %s: %s. Tests work on a copy: see copyTo.\n", oldFolder, change)
			code = 1
		}
		return code
	}())
}

// contentsOf reads every file directly in a folder.
func contentsOf(folder string) (map[string]string, error) {
	entries, err := os.ReadDir(folder)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		content, err := os.ReadFile(filepath.Join(folder, e.Name()))
		if err != nil {
			return nil, err
		}
		out[e.Name()] = string(content)
	}
	return out, nil
}

// changes says what is different in a folder, a line for each file.
func changes(before, after map[string]string) []string {
	var out []string
	for name, content := range before {
		if now, there := after[name]; !there {
			out = append(out, name+" is gone")
		} else if now != content {
			out = append(out, name+" is different")
		}
	}
	for name := range after {
		if _, there := before[name]; !there {
			out = append(out, name+" is new")
		}
	}
	return out
}

func TestAChangeOfTheOldDataIsSeen(t *testing.T) { // T8: a test never changes the file in the repository
	t.Parallel()
	dir := t.TempDir()
	write := func(name, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	look := func() map[string]string {
		t.Helper()
		found, err := contentsOf(dir)
		if err != nil {
			t.Fatal(err)
		}
		return found
	}
	write("a.db", "old data")
	before := look()
	if got := changes(before, look()); len(got) != 0 {
		t.Errorf("nothing changed, and it says %q", got)
	}
	write("a.db", "Old data")
	if got := changes(before, look()); len(got) != 1 || got[0] != "a.db is different" {
		t.Errorf("one letter changed, and it says %q", got)
	}
	write("a.db", "old data")
	write("a.db-shm", "")
	if got := changes(before, look()); len(got) != 1 || got[0] != "a.db-shm is new" {
		t.Errorf("a file was put beside it, and it says %q", got)
	}
}
