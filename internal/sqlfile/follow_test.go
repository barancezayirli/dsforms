package sqlfile

import (
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"

	_ "modernc.org/sqlite"
)

// linked is a folder with a data file, two more folders, and links by name.
func linked(t *testing.T, links map[string]string) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, sub := range []string{"sub", "other/deep"} {
		if err := os.MkdirAll(filepath.Join(dir, sub), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"x.db", "other/x.db"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(name), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for link, to := range links {
		if err := os.Symlink(strings.Replace(to, "DIR", dir, 1), filepath.Join(dir, link)); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// A name leads to the file the system opens for it, however many links are on the
// way. For one that leads nowhere it is the name that is missing.
func TestFollowLeadsWhereTheSystemDoes(t *testing.T) { // T15-AC1, GRD-R5
	t.Parallel()
	dir := linked(t, map[string]string{
		"to-file": "x.db", "whole": "DIR/x.db", "twice": "to-file", "sub/up": "../x.db", "far": "sub/up", "round": "sub/../x.db",
		"deep": "other/deep", "left": "deep/../x.db", "to-folder": "sub",
		"lost": "gone.db", "lost-twice": "lost", "lost-below": "gone/x.db",
	})
	for _, tt := range []struct {
		name, want string
		missing    bool
	}{
		{name: "x.db", want: "x.db"},
		{name: "to-file", want: "x.db"},
		{name: "whole", want: "x.db"},
		{name: "twice", want: "x.db"},
		{name: "sub/up", want: "x.db"},
		{name: "far", want: "x.db"}, // sub/up leads on from its own folder
		{name: "round", want: "x.db"},
		{name: "left", want: "other/x.db"}, // deep leads into other, so the folder above it is other
		{name: "sub", want: "sub"},
		{name: "to-folder", want: "sub"},
		{name: "gone.db", want: "gone.db", missing: true},
		{name: "lost", want: "gone.db", missing: true},
		{name: "lost-twice", want: "gone.db", missing: true},
		{name: "lost-below", want: "gone/x.db", missing: true},
	} {
		name := filepath.Join(dir, tt.name)
		system, err := filepath.EvalSymlinks(name)
		if want := filepath.Join(dir, tt.want); !tt.missing && (err != nil || system != want) || tt.missing && !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("%s: the system says %q, %v; this case is wrong", tt.name, system, err)
		}
		target, info, err := Follow(name, os.Lstat)
		if err != nil || target != filepath.Join(dir, tt.want) || (info == nil) != tt.missing {
			t.Errorf("T15-AC1 %s leads to %q (%v, %v), want %s, missing: %v", tt.name, target, info, err, tt.want, tt.missing)
			continue
		}
		if there, err := os.Lstat(target); !tt.missing && (err != nil || !os.SameFile(info, there)) {
			t.Errorf("T15-AC1 %s: what is said of it is not of %s (%v)", tt.name, target, err)
		}
	}
}

// Links that lead back to themselves end, with the error the system has for them,
// also when only a folder on the way does. As many as the limit are no loop.
func TestFollowEndsInALoop(t *testing.T) { // T15-AC1
	t.Parallel()
	links := map[string]string{"self": "self", "a": "b", "b": "a", "past": "a/../x.db", "l0": "x.db"}
	for i := 1; i <= mostLinks; i++ {
		links[fmt.Sprint("l", i)] = fmt.Sprint("l", i-1)
	}
	dir := linked(t, links)
	for _, name := range []string{"self", "a", "past", fmt.Sprint("l", mostLinks)} {
		if target, info, err := Follow(filepath.Join(dir, name), os.Lstat); !errors.Is(err, syscall.ELOOP) || info != nil {
			t.Errorf("T15-AC1 %s leads to %q, %v, %v; want too many links", name, target, info, err)
		}
	}
	if got, err := Clean(dir + "/a/../x.db"); !errors.Is(err, syscall.ELOOP) {
		t.Errorf("T15-AC1 past a loop is %q, %v; want too many links", got, err)
	}
	last := fmt.Sprint("l", mostLinks-1)
	if target, info, err := Follow(filepath.Join(dir, last), os.Lstat); err != nil || info == nil || target != filepath.Join(dir, "x.db") {
		t.Errorf("T15-AC1 over %d links it leads to %q, %v; want x.db", mostLinks, target, err)
	}
}

// What can't be looked at is not missing: a start would make an empty database there.
func TestFollowDoesNotCallMissingWhatItCantSee(t *testing.T) { // T15-AC1
	t.Parallel()
	dir := linked(t, map[string]string{"to-file": "sub/x.db"})
	seen := errors.New("the disk does not answer")
	for _, name := range []string{"x.db", "to-file"} {
		look := func(path string) (fs.FileInfo, error) {
			if filepath.Base(path) == "x.db" {
				return nil, seen
			}
			return os.Lstat(path)
		}
		if target, info, err := Follow(filepath.Join(dir, name), look); !errors.Is(err, seen) || info != nil {
			t.Errorf("T15-AC1 %s leads to %q, %v, %v; want the reason", name, target, info, err)
		}
	}

	// A link that somebody removes between the two looks is missing.
	link := filepath.Join(dir, "to-file")
	target, info, err := Follow(link, func(path string) (fs.FileInfo, error) {
		is, err := os.Lstat(path)
		return is, errors.Join(err, os.Remove(path))
	})
	if err != nil || info != nil || target != link {
		t.Errorf("T15-AC1 a link that has just gone leads to %q, %v, %v; want it missing", target, info, err)
	}
}

// SQLite itself says which files a database has: one with a log, and one with a journal.
func TestFilesAreThoseSQLiteKeeps(t *testing.T) { // T15-AC1
	t.Parallel()
	found := map[string]bool{}
	for _, mode := range []string{"WAL", "DELETE"} {
		dir := t.TempDir()
		db, err := sql.Open("sqlite", Address(filepath.Join(dir, "x.db"), "_pragma=journal_mode("+mode+")"))
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		db.SetMaxOpenConns(1)
		for _, do := range []string{"CREATE TABLE made (x)", "BEGIN", "INSERT INTO made VALUES (1)"} {
			if _, err := db.Exec(do); err != nil {
				t.Fatal(err)
			}
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range entries {
			found[strings.TrimPrefix(e.Name(), "x.db")] = true
		}
	}
	for _, part := range Files() {
		if !found[part] {
			t.Errorf("T15-AC1 SQLite keeps no %q", part)
		}
	}
	for part := range found {
		if !slices.Contains(Files(), part) {
			t.Errorf("T15-AC1 SQLite keeps %q, which is not among %q", part, Files())
		}
	}
}

// What stands beside a link goes to the database the link leads to.
func TestAMoveOntoTheDatabaseALinkLeadsTo(t *testing.T) { // T15-AC1
	t.Parallel()
	got := Move([]string{"/a/link.db.rollback", "/a/link.db.rollback-wal"}, " to ", "/b/real.db")
	if want := "move /a/link.db.rollback to /b/real.db and /a/link.db.rollback-wal to /b/real.db-wal"; got != want {
		t.Errorf("T15-AC1 it says %q, want %q", got, want)
	}
}
