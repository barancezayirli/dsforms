package store

import (
	"database/sql"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/dbconn"
	"github.com/barancezayirli/formward/internal/sqlfile"
)

// The two kinds of file refuse each other. An organization's is known by the number that
// SQLite keeps for the program a file belongs to, PRAGMA application_id. An install's has
// none, as it never had.

// idOf is that number, read where the format of the file has it: four bytes at 68
// (https://www.sqlite.org/fileformat.html). Nobody has the file open.
func idOf(t *testing.T, path string) int32 {
	t.Helper()
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(content) < 100 {
		return 0 // no database yet
	}
	return int32(binary.BigEndian.Uint32(content[68:]))
}

// raw does something with a file that no store has looked at, and closes it.
func raw(t *testing.T, path string, queries ...string) {
	t.Helper()
	db, err := sql.Open("sqlite", sqlfile.Address(path, ""))
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	for _, query := range queries {
		if _, err := db.Exec(query); err != nil {
			t.Fatalf("%s: %v", query, err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
}

func setID(id int32) string { return fmt.Sprint("PRAGMA application_id = ", id) }

// aWorkFile is an organization's file with one form, and the number it has.
func aWorkFile(t *testing.T) (path string, id int32) {
	t.Helper()
	path = filepath.Join(t.TempDir(), "work.db")
	s := openWork(t, path)
	if err := errors.Join(s.CreateForm(Form{ID: "theirs", Name: "Theirs"}), s.Close()); err != nil {
		t.Fatal(err)
	}
	return path, idOf(t, path)
}

// refuses fails unless this way to open the file is an error that says something, and
// leaves the file byte for byte as it was.
func refuses(t *testing.T, what string, open func(string) (*Store, error), path, says string) {
	t.Helper()
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	s, err := open(path)
	if err == nil {
		s.Close()
		t.Errorf("ORG-AC29 %s was opened", what)
	} else if !strings.Contains(err.Error(), says) {
		t.Errorf("ORG-AC29 of %s it says %v, want %q in it", what, err, says)
	}
	if after, err := os.ReadFile(path); err != nil || !slices.Equal(after, before) {
		t.Errorf("ORG-AC29 %s is not as it was: %v", what, err)
	}
}

func TestAnOrganizationsFileIsKnownByItsNumber(t *testing.T) { // ORG-AC29
	t.Parallel()
	path, id := aWorkFile(t)
	if id == 0 {
		t.Error("ORG-AC29 it has no number")
	}
	if _, other := aWorkFile(t); other != id {
		t.Errorf("ORG-AC29 another organization's has the number %d, and this one %d; want one for all", other, id)
	}
	s := openWork(t, path)
	if got := formsIn(t, s); !slices.Equal(got, []string{"theirs"}) {
		t.Errorf("ORG-AC29 opened again it holds %q", got)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if again := idOf(t, path); again != id {
		t.Errorf("ORG-AC29 opened again it has the number %d, want %d", again, id)
	}
}

func TestAnInstallsFileIsNoOrganizations(t *testing.T) { // ORG-AC29
	t.Parallel()
	files := map[string]func(t *testing.T, path string){
		"an install's file": func(t *testing.T, path string) { dataFile(t, path, "mine") },
		// Opened as ours it would become a WAL one, and that is written into the file.
		"a copy of one, in no WAL mode": func(t *testing.T, path string) {
			from := filepath.Join(t.TempDir(), "from.db")
			dataFile(t, from, "mine")
			raw(t, from, "VACUUM INTO '"+path+"'")
		},
	}
	for _, version := range []string{"v1.3.0.db", "v1.1.0.db"} {
		files["the file of "+version] = func(t *testing.T, path string) {
			content, err := os.ReadFile(filepath.Join("../../testdata/upgrade", version))
			if err == nil {
				err = os.WriteFile(path, content, 0o600)
			}
			if err != nil {
				t.Fatal(err)
			}
		}
	}
	for _, table := range aboutPeople { // one that a start left half made has some of them
		files["a file with "+table+" alone"] = func(t *testing.T, path string) {
			raw(t, path, "CREATE TABLE "+table+" (id TEXT)")
		}
	}
	for what, fill := range files {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), "data.db")
			fill(t, path)
			refuses(t, what, OpenWork, path, "install")
		})
	}
	t.Run("one that an install has open", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), "data.db")
		dataFile(t, path, "mine")
		s, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		defer s.Close()
		refuses(t, "a file that an install has open", OpenWork, path, "install")
		if err := s.CreateForm(Form{ID: "next", Name: "Next"}); err != nil {
			t.Errorf("ORG-AC29 the install can't write any more: %v", err)
		}
		if got := formsIn(t, s); !slices.Equal(got, []string{"mine", "next"}) {
			t.Errorf("ORG-AC29 the install holds %q", got)
		}
	})
}

func TestAnOrganizationsFileIsNoInstalls(t *testing.T) { // ORG-AC29
	t.Parallel()
	for name, open := range map[string]func(string) (*Store, error){"New": New, "Open": Open} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			path, id := aWorkFile(t)
			refuses(t, "an organization's file", open, path, "")
			for _, one := range schemaDiffers(schemaOf(t, path), workSchema(t)) {
				t.Errorf("ORG-AC29 after %s %s", name, one)
			}
			if got := formsIn(t, openWork(t, path)); !slices.Equal(got, []string{"theirs"}) {
				t.Errorf("ORG-AC29 after %s the organization has the forms %q", name, got)
			}

			if id == 0 {
				t.Fatal("ORG-AC29 an organization's file has no number, so one without tables can't be known")
			}
			half := filepath.Join(t.TempDir(), "half.db")
			raw(t, half, setID(id))
			refuses(t, "an organization's file without tables", open, half, "")
			if made := schemaOf(t, half); len(made) != 0 {
				t.Errorf("ORG-AC29 %s made %d things in it", name, len(made))
			}
		})
	}
}

// TestAFileOfAnotherProgramIsRefused, whatever is in it: the number says whose it is.
func TestAFileOfAnotherProgramIsRefused(t *testing.T) { // ORG-AC29
	t.Parallel()
	_, ours := aWorkFile(t)
	for _, id := range []int32{0x0f055112, 1, -1, ours + 1} { // the first is Fossil's
		for what, fill := range map[string]func(t *testing.T, path string){
			"an empty file":         func(*testing.T, string) {},
			"one like an install's": func(t *testing.T, path string) { dataFile(t, path, "mine") },
			"one like an organization's": func(t *testing.T, path string) {
				made, _ := aWorkFile(t)
				if err := os.Rename(made, path); err != nil {
					t.Fatal(err)
				}
			},
		} {
			t.Run(fmt.Sprintf("%s with the number %d", what, id), func(t *testing.T) {
				t.Parallel()
				path := filepath.Join(t.TempDir(), "data.db")
				fill(t, path)
				raw(t, path, setID(id))
				for name, open := range map[string]func(string) (*Store, error){"New": New, "Open": Open, "OpenWork": OpenWork} {
					refuses(t, "for "+name+" "+what+" of another program", open, path, "")
				}
			})
		}
	}
}

// TestAnOrganizationsFileThatWasLeftHalfMadeIsFinished: the number comes before the first
// table, so a file with some of the tables is known, and the next opening makes the rest.
func TestAnOrganizationsFileThatWasLeftHalfMadeIsFinished(t *testing.T) { // ORG-AC29
	t.Parallel()
	_, id := aWorkFile(t)
	finished := func(t *testing.T, what, path string) {
		t.Helper()
		if err := openWork(t, path).Close(); err != nil {
			t.Fatal(err)
		}
		for _, one := range schemaDiffers(schemaOf(t, path), workSchema(t)) {
			t.Errorf("ORG-AC29 finished after %s, %s", what, one)
		}
		if got := idOf(t, path); got != id || got == 0 {
			t.Errorf("ORG-AC29 finished after %s it has the number %d, want that of every organization's, %d", what, got, id)
		}
	}
	t.Run("empty", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), "work.db")
		if err := os.WriteFile(path, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		finished(t, "nothing", path)
	})
	t.Run("the number and no table", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), "work.db")
		raw(t, path, setID(id))
		finished(t, "the number", path)
	})
	t.Run("wherever the room ended", func(t *testing.T) {
		t.Parallel()
		some := 0
		for room := 1; ; room++ {
			path := filepath.Join(t.TempDir(), "work.db")
			what := fmt.Sprintf("room for %d pages", room)
			s, err := OpenWork(sqlfile.Address(path, fmt.Sprintf("_pragma=max_page_count(%d)", room)))
			if err == nil { // there was room for all of it
				s.Close()
				break
			}
			if made := len(schemaOf(t, path)); made > 0 {
				some++
				if got := idOf(t, path); got != id || got == 0 {
					t.Fatalf("ORG-AC29 after %s it has %d things in it and the number %d, want %d: nobody can tell whose it is", what, made, got, id)
				}
			}
			finished(t, what, path)
		}
		if some < 5 {
			t.Errorf("the room ended %d times with some of the tables made, so this tests little", some)
		}
	})
	t.Run("a table was lost", func(t *testing.T) { // known by its number, not by what is in it
		t.Parallel()
		path, _ := aWorkFile(t)
		db, _, err := dbconn.OpenFile(path)
		if err == nil {
			_, err = db.Exec("DROP TABLE filter_rules")
			err = errors.Join(err, db.Close())
		}
		if err != nil {
			t.Fatal(err)
		}
		finished(t, "a table was lost", path)
	})
}

// TestNoBackupTakesAnInstallAnotherNumber: a restore copies the number too, and the next
// start would refuse the file that is in service by then.
func TestNoBackupTakesAnInstallAnotherNumber(t *testing.T) { // ORG-AC29
	t.Parallel()
	install := mustNew(t)
	_, ours := aWorkFile(t)
	for _, id := range []int32{ours, 1} {
		path := filepath.Join(t.TempDir(), "upload.db")
		dataFile(t, path, "theirs")
		if err := install.Usable(path); err != nil {
			t.Fatalf("ORG-AC29 without a number it is refused: %v", err)
		}
		raw(t, path, setID(id))
		if err := install.Usable(path); err == nil || !strings.Contains(err.Error(), "application_id") {
			t.Errorf("ORG-AC29 with the number %d it is taken: %v", id, err)
		}
	}
}
