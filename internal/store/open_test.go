package store

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/dirstate"
)

// Open is for a data file that was found. It can be gone a moment later, and what then
// happens to the owner's data is decided here.

// awkward are names whose characters mean something in an address. As a file's
// name they mean nothing.
var awkward = []string{
	"plain.db", "my shop.db", "what?.db", "what?mode=memory", "a#b.db", "100%.db", "a%20b.db", "a%3Fb.db", "a&b=c+d;e.db",
	"\u00e9t\u00e9.db", "a'b\"c.db", "a:b.db", "a\\b.db",
}

// dataFile makes a data file with one form, <mark>, under any name at all: it is
// made under a plain one and moved.
func dataFile(t *testing.T, path, mark string) {
	t.Helper()
	made := filepath.Join(t.TempDir(), "made.db")
	s, err := New(made)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.CreateForm(Form{ID: mark, Name: mark}); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(made, path); err != nil {
		t.Fatal(err)
	}
}

func formsIn(t *testing.T, s *Store) []string {
	t.Helper()
	forms, err := s.ListForms(access.AllForms())
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, f := range forms {
		ids = append(ids, f.ID)
	}
	slices.Sort(ids)
	return ids
}

// only fails unless the folder holds this one file, not counting its log.
func only(t *testing.T, dir, name string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Name() != name && e.Name() != name+"-wal" && e.Name() != name+"-shm" {
			t.Errorf("the folder holds %q, want %q alone", e.Name(), name)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
		t.Error(err)
	}
}

// TestADataFileCanHaveAnyName is GRD-R5: each way to open a file opens the one
// that has exactly this name, and no other is made.
func TestADataFileCanHaveAnyName(t *testing.T) {
	t.Parallel()
	for _, name := range awkward {
		for _, folder := range []string{"data", "my data ?#%25"} {
			in := func(t *testing.T) string {
				t.Helper()
				dir := filepath.Join(t.TempDir(), folder)
				if err := os.Mkdir(dir, 0o700); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { only(t, filepath.Dir(dir), folder) })
				return dir
			}
			t.Run("GRD-R5 Open "+folder+" "+name, func(t *testing.T) {
				t.Parallel()
				dir := in(t)
				dataFile(t, filepath.Join(dir, name), "mine")
				s, err := Open(filepath.Join(dir, name))
				if err != nil {
					t.Fatal(err)
				}
				defer s.Close()
				if got := formsIn(t, s); !slices.Equal(got, []string{"mine"}) {
					t.Errorf("it holds %q", got)
				}
				only(t, dir, name)
			})
			t.Run("GRD-R5 New "+folder+" "+name, func(t *testing.T) {
				t.Parallel()
				dir := in(t)
				s, err := New(filepath.Join(dir, name))
				if err != nil {
					t.Fatal(err)
				}
				defer s.Close()
				only(t, dir, name)
			})
		}
	}
}

// TestAFileThatIsGoneIsNeverMade is GRD-AC10: a file that was found and is gone when it
// is opened is somewhere else, set aside or moved by its owner. An empty one made in its
// place would be taken for the owner's data.
func TestAFileThatIsGoneIsNeverMade(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		path func(dir string) string
		file string // what is in the folder
	}{
		{"nothing is there", func(dir string) string { return dir + "/x.db" }, ""},
		{"its parked copy is there", func(dir string) string { return dir + "/x.db" }, "x.db.rollback"},
		{"its log is there", func(dir string) string { return dir + "/x.db" }, "x.db-wal"},
		{"an address", func(dir string) string { return "file:" + dir + "/x.db" }, "x.db.rollback"},
		{"an address that asks to make one", func(dir string) string { return "file:" + dir + "/x.db?mode=rwc" }, "x.db.rollback"},
		{"a link to it", func(dir string) string { return dir + "/link" }, "x.db.rollback"},
		{"its folder is gone", func(dir string) string { return dir + "/gone/x.db" }, ""},
	} {
		t.Run("GRD-AC10 "+tc.name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.Symlink(filepath.Join(dir, "x.db"), filepath.Join(dir, "link")); err != nil {
				t.Fatal(err)
			}
			if tc.file != "" {
				if err := os.WriteFile(filepath.Join(dir, tc.file), []byte("the owner's data"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			before := dirstate.Of(t, dir)
			if s, err := Open(tc.path(dir)); err == nil {
				s.Close()
				t.Error("a file that is not there was opened")
			}
			if after := dirstate.Of(t, dir); after != before {
				t.Errorf("the folder changed.\nbefore:\n%s\nafter:\n%s", before, after)
			}
		})
	}
}

// TestLookingFirstIsNotEnough is GRD-AC10: a store opens the file by its path again
// for every further connection, and at any of them it can be gone. So the way it is
// opened must be one that makes no file, not a look before it.
func TestLookingFirstIsNotEnough(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "x.db")
	dataFile(t, path, "mine")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	first, err := s.DB().Conn(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	if err := os.Rename(path, path+".rollback"); err != nil {
		t.Fatal(err)
	}
	// A store that never opens a second connection waits here until the
	// time is up, and is right too.
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	if second, err := s.DB().Conn(ctx); err == nil {
		defer second.Close()
		_, _ = second.ExecContext(ctx, "SELECT count(*) FROM forms")
	}
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		t.Errorf("a second connection made a data file in the place of the one that was set aside: %v", err)
	}
}

// TestAFoundFileIsOpenedAsANewOneIs is GRD-R6: the two ways to open differ in
// nothing else. A file with nothing in it is found too, and 1.3.0 filled it.
func TestAFoundFileIsOpenedAsANewOneIs(t *testing.T) {
	t.Parallel()
	settings := func(t *testing.T, s *Store) string {
		t.Helper()
		var said []string
		for _, name := range []string{"journal_mode", "foreign_keys", "busy_timeout"} {
			var value string
			if err := s.DB().QueryRow("PRAGMA " + name).Scan(&value); err != nil {
				t.Fatal(err)
			}
			said = append(said, name+" "+value)
		}
		return strings.Join(said, ", ")
	}
	const want = "journal_mode wal, foreign_keys 1, busy_timeout 30000" // F3: a rush of visitors waits its turn

	t.Run("GRD-R6 a file with nothing in it", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), "x.db")
		if err := os.WriteFile(path, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		s, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		defer s.Close()
		if got := settings(t, s); got != want {
			t.Errorf("it has %s, want %s", got, want)
		}
		if _, err := s.GetUserByUsername("admin"); err != nil {
			t.Errorf("there is no first admin: %v", err)
		}
	})
	t.Run("GRD-R5 an address keeps its options and gets ours", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), "x.db")
		dataFile(t, path, "mine")
		s, err := Open("file:" + path + "?_pragma=user_version(77)&cache=private")
		if err != nil {
			t.Fatal(err)
		}
		defer s.Close()
		if got := settings(t, s); got != want {
			t.Errorf("it has %s, want %s", got, want)
		}
		var option int
		if err := s.DB().QueryRow("PRAGMA user_version").Scan(&option); err != nil || option != 77 {
			t.Errorf("the option of the address did nothing: %d, %v", option, err)
		}
		if got := formsIn(t, s); !slices.Equal(got, []string{"mine"}) {
			t.Errorf("it holds %q", got)
		}
	})
}
