package main

import (
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/barancezayirli/formward/internal/sqlfile"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/underway"
)

// shared is a folder for what is made once for every test of this package.
var shared string

// TestMain also holds every test to one rule: the old data in the repository is
// read and never changed, not even by a file SQLite puts beside a database.
func TestMain(m *testing.M) {
	if set := os.Getenv(programSet); set != "" {
		beTheProgram(m, set)
		return
	}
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

// firstInstall is the data of an install that was started for the first time, in a
// file of the test's own.
func firstInstall(t *testing.T) (s *store.Store, path string) {
	t.Helper()
	path = filepath.Join(t.TempDir(), "routes.db") // a page names it
	s = installAt(t, oneCache(path))
	t.Cleanup(func() { closeAll(t, s) })
	return s, path
}

// installAt opens the data file at address, a path or what oneCache makes of one. When
// there is none it puts one there as the first start leaves it. That file is made once
// and copied: making one is most of what a small test would do. Starting without a file
// is tested in internal/store.
func installAt(t *testing.T, address string) *store.Store {
	t.Helper()
	path, _, _ := sqlfile.Parse(address)
	content, err := firstStart()
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err == nil {
		_, err = f.Write(content)
		err = errors.Join(err, f.Close())
	}
	if err != nil && !errors.Is(err, fs.ErrExist) {
		t.Fatal(err)
	}
	s, err := store.New(address)
	if err != nil {
		t.Fatalf("store.New: %v", err)
	}
	return s
}

var firstStart = sync.OnceValues(func() ([]byte, error) {
	path := filepath.Join(shared, "first-start.db")
	s, err := store.New(path)
	if err != nil {
		return nil, err
	}
	if err := s.Close(); err != nil {
		return nil, err
	}
	return os.ReadFile(path)
})

// shippedTemplates are the program's templates, read once for all tests. A test
// that changes one reads its own with parseTemplates.
func shippedTemplates(t *testing.T) map[string]*template.Template {
	t.Helper()
	all, err := readOnce()
	if err != nil {
		t.Fatalf("parseTemplates: %v", err)
	}
	return maps.Clone(all)
}

var readOnce = sync.OnceValues(parseTemplates)

// untilTheEnd is what goes on beside the requests of a program, such as the sweeping of its
// limits, until the test ends.
func untilTheEnd(t *testing.T) *underway.Work {
	w := new(underway.Work)
	t.Cleanup(w.Stop)
	return w
}

// onAClockThatStands runs a test in which no time passes while it works, however slow the
// computer is: how fast somebody sends, for how long a code is good or a new token is shown, and
// how long a page waits for a mail server go by the program's own clock, not by the test's. Time
// goes on only where everything sleeps or waits for time. Whoever listens does neither, so a
// server that the test needs is opened outside: or what sleeps, as a write that waits for its
// turn, sleeps for ever.
func onAClockThatStands(t *testing.T, test func(t *testing.T)) {
	t.Helper()
	for _, once := range []func() error{ // every test's are made by the real clock
		func() error { _, err := firstStart(); return err },
		func() error { _, err := readOnce(); return err },
	} {
		if err := once(); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now()
	synctest.Test(t, func(t *testing.T) {
		time.Sleep(time.Until(now)) // it begins in another year
		test(t)
	})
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
