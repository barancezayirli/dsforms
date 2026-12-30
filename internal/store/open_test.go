package store

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/barancezayirli/formward/internal/access"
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

// TestOpenIsForAFileThatIsThere is GRD-AC10: the data was found there, so when it is gone
// an empty file in its place would be taken for it. New is for the first start. GRD-R6: a
// file with nothing in it is there too, and 1.3.0 filled it.
func TestOpenIsForAFileThatIsThere(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "x.db")
	if s, err := Open(path); !os.IsNotExist(errors.Unwrap(err)) {
		if err == nil {
			s.Close()
		}
		t.Errorf("GRD-AC10 of a file that is gone it says %v, want that", err)
	}
	if left, err := os.ReadDir(dir); err != nil || len(left) != 0 {
		t.Fatalf("GRD-AC10 the folder holds %v, %v; want nothing", left, err)
	}
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err := s.GetUserByUsername("admin"); err != nil {
		t.Errorf("GRD-R6 there is no first admin: %v", err)
	}
}

// TestAnInstallHasNoMostOfConnections: the main database of the hosted service has one (design
// E12), and an install's has as many as are asked for, as before.
func TestAnInstallHasNoMostOfConnections(t *testing.T) { // T32
	t.Parallel()
	for name, open := range map[string]func(string) (*Store, error){"New": New, "Open": Open} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), "data.db")
			dataFile(t, path, "f1")
			s, err := open(path)
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			const many = 70 // more than the service has
			for n := range many {
				if may := s.DB().Stats().MaxOpenConnections; may > 0 && n >= may {
					t.Fatalf("it has at most %d connections, want no most", may)
				}
				one, err := s.DB().Conn(t.Context())
				if err != nil {
					t.Fatalf("reader %d of %d at once: %v", n+1, many, err)
				}
				defer one.Close()
			}
			if now := s.DB().Stats(); now.InUse != many || now.WaitCount != 0 {
				t.Errorf("%d read at once and %d had to wait, want %d and none", now.InUse, now.WaitCount, many)
			}
		})
	}
}
