package service_test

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

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/dirstate"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/sqlfile"
	"github.com/barancezayirli/formward/internal/store"
)

// raw does something with a file that nothing else has open.
func raw(t *testing.T, path string, statements ...string) {
	t.Helper()
	db, err := sql.Open("sqlite", sqlfile.Address(path, ""))
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	for _, one := range statements {
		if _, err := db.Exec(one); err != nil {
			t.Fatalf("%s: %v", one, err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
}

// numberOf is the application_id of a file nobody has open, where the format of the file
// has it: four bytes at 68 (https://www.sqlite.org/fileformat.html).
func numberOf(t *testing.T, path string) int32 {
	t.Helper()
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(content) < 100 {
		t.Fatalf("%s is no database yet", path)
	}
	return int32(binary.BigEndian.Uint32(content[68:]))
}

func organizationsFile(t *testing.T, dir string) string {
	t.Helper()
	path := filepath.Join(dir, "orgs", "a1b2.db")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	s, err := store.OpenWork(path)
	if err == nil {
		err = errors.Join(s.CreateForm(store.Form{ID: "theirs", Name: "Theirs"}), s.Close())
	}
	if err != nil {
		t.Fatal(err)
	}
	return path
}

func TestANewServiceBeginsWithNobodyAndNoPlan(t *testing.T) { // ORG-AC29, ORG-AC16
	t.Parallel()
	w := bare(t)
	if _, err := os.Stat(mainFile(w.dir)); err != nil {
		t.Errorf("ORG-AC29 the main database is not service.db: %v", err)
	}
	people, err := w.ListUsers()
	w.must(err)
	if len(people) != 0 {
		t.Errorf("ORG-AC29 a new service has the accounts %+v, and nobody made one", people)
	}
	plans, err := w.Plans()
	w.must(err)
	all, err := w.Organizations()
	w.must(err)
	if len(plans) != 0 || len(all) != 0 {
		t.Errorf("ORG-AC29 a new service has the plans %+v and the organizations %+v", plans, all)
	}
}

func TestWhatTheMainDatabaseHoldsIsThereAfterANewStart(t *testing.T) { // ORG-AC29
	t.Parallel()
	w := newWorld(t)
	ada := w.account("ada")
	id := w.organization("Boxworks", ada)
	w.must(w.Close())
	w.Main = w.opened()
	if got := w.people(id); got != "ada=owner" {
		t.Errorf("ORG-AC29 opened again, the organization has %q", got)
	}
	if first, err := w.FirstPlan(); err != nil || first.ID != small {
		t.Errorf("ORG-AC29 opened again, the first plan is %q, %v", first.ID, err)
	}
}

// TestTheMainDatabaseHasNoTableForMessages: its tables are those of the design (§2). A new
// one is judged here first: nothing in it may be a word, a sender or an address of a visitor.
func TestTheMainDatabaseHasNoTableForMessages(t *testing.T) { // ORG-AC29
	t.Parallel()
	w := bare(t)
	rows, err := w.DB().Query("SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite!_%' ESCAPE '!' ORDER BY name")
	w.must(err)
	defer rows.Close()
	var got []string
	for rows.Next() {
		var name string
		w.must(rows.Scan(&name))
		got = append(got, name)
	}
	w.must(rows.Err())
	want := append([]string{"email_links", "terms_accepted", "organizations", "members", "invites",
		"addresses", "plans", "exceptions", "usage"}, access.Tables...)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("ORG-AC29 the main database has the tables %q, want %q", got, want)
	}
}

// TestAMissingMainDatabaseBesideOrganizationsIsNoNewService: an empty one in its place would
// lose who belongs where, and every customer at once.
func TestAMissingMainDatabaseBesideOrganizationsIsNoNewService(t *testing.T) { // ORG-AC29, E15
	t.Parallel()
	for what, fill := range map[string]func(t *testing.T, dir string){
		"it is not there": func(*testing.T, string) {},
		"an empty file is there": func(t *testing.T, dir string) {
			if err := os.WriteFile(mainFile(dir), nil, 0o600); err != nil {
				t.Fatal(err)
			}
		},
		// Without its tables it was never one: a start was stopped, or somebody made it.
		"a database without a table is there": func(t *testing.T, dir string) {
			raw(t, mainFile(dir), "CREATE TABLE a (n)", "DROP TABLE a")
		},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			organizationsFile(t, dir)
			fill(t, dir)
			before := dirstate.Of(t, dir)
			m, err := service.Open(dir)
			if err == nil {
				m.Close()
				t.Fatal("E15 the service starts with an empty main database beside an organization's")
			}
			if !strings.Contains(err.Error(), mainFile(dir)) {
				t.Errorf("E15 it says %q, and does not name %s", err, mainFile(dir))
			}
			if after := dirstate.Of(t, dir); after != before {
				t.Errorf("E15 the folder changed.\nbefore:\n%s\nafter:\n%s", before, after)
			}
		})
	}
	t.Run("whether there are any can't be seen", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		if err := os.Symlink("orgs", filepath.Join(dir, "orgs")); err != nil { // it leads to itself
			t.Fatal(err)
		}
		m, err := service.Open(dir)
		if err == nil {
			m.Close()
			t.Error("E15 it starts, and could not look for organizations")
		}
		if _, err := os.Lstat(mainFile(dir)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("E15 a main database was made: %v", err)
		}
	})
	t.Run("the folder for them is there and empty", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		if err := os.Mkdir(filepath.Join(dir, "orgs"), 0o755); err != nil {
			t.Fatal(err)
		}
		m, err := service.Open(dir)
		if err != nil {
			t.Fatalf("a new service does not start: %v", err)
		}
		m.Close()
	})
	t.Run("the main database is there", func(t *testing.T) {
		t.Parallel()
		w := newWorld(t)
		id := w.organization("Boxworks", w.account("ada"))
		organizationsFile(t, w.dir)
		w.must(w.Close())
		w.Main = w.opened()
		if got := w.people(id); got != "ada=owner" {
			t.Errorf("E15 the organization has %q", got)
		}
	})
}

func TestAFolderThatIsNotThereIsNoNewService(t *testing.T) { // ORG-AC29
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "typo")
	m, err := service.Open(dir)
	if err == nil {
		m.Close()
		t.Error("ORG-AC29 a service was made in a folder that isn't there")
	} else if !strings.Contains(err.Error(), dir) {
		t.Errorf("ORG-AC29 it says %q, and does not name the folder", err)
	}
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("ORG-AC29 the folder was made: %v", err)
	}
}

// TestAServiceWhoseFirstStartWasStoppedIsFinished: nothing was in it yet.
func TestAServiceWhoseFirstStartWasStoppedIsFinished(t *testing.T) { // ORG-AC29
	t.Parallel()
	of := bare(t)
	of.must(of.Close())
	number := numberOf(t, mainFile(of.dir))
	for what, fill := range map[string]func(t *testing.T, path string){
		"an empty file": func(t *testing.T, path string) {
			if err := os.WriteFile(path, nil, 0o600); err != nil {
				t.Fatal(err)
			}
		},
		"its number alone": func(t *testing.T, path string) { raw(t, path, fmt.Sprint("PRAGMA application_id = ", number)) },
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			w := &world{t: t, dir: t.TempDir(), now: noon}
			fill(t, mainFile(w.dir))
			w.Main = w.opened()
			w.plan(small, settings(1, 1, 1, 1, true, true, true))
			w.organization("Boxworks", w.account("ada"))
		})
	}
}

// TestNoKindOfFileIsTakenForAnother: the main database, an organization's and an install's
// refuse each other, and so does a file of another program. Nothing is written into it.
func TestNoKindOfFileIsTakenForAnother(t *testing.T) { // ORG-AC29
	t.Parallel()
	refused := func(t *testing.T, what, path string, open func() (interface{ Close() error }, error)) {
		t.Helper()
		before, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if s, err := open(); err == nil {
			s.Close()
			t.Errorf("ORG-AC29 %s is opened", what)
		}
		if after, err := os.ReadFile(path); err != nil || !slices.Equal(after, before) {
			t.Errorf("ORG-AC29 %s is not as it was: %v", what, err)
		}
	}
	made := func(t *testing.T, open func(string) (*store.Store, error)) string {
		t.Helper()
		path := filepath.Join(t.TempDir(), "made.db")
		s, err := open(path)
		if err == nil {
			err = s.Close()
		}
		if err != nil {
			t.Fatal(err)
		}
		return path
	}
	for what, from := range map[string]func(t *testing.T) string{
		"an install's file":      func(t *testing.T) string { return made(t, store.New) },
		"an organization's file": func(t *testing.T) string { return made(t, store.OpenWork) },
		"another program's": func(t *testing.T) string {
			p := filepath.Join(t.TempDir(), "f")
			raw(t, p, "PRAGMA application_id = 252006674")
			return p
		},
		"a file that is no database": func(t *testing.T) string {
			p := filepath.Join(t.TempDir(), "f")
			if err := os.WriteFile(p, []byte(strings.Repeat("a letter to nobody ", 100)), 0o600); err != nil {
				t.Fatal(err)
			}
			return p
		},
	} {
		t.Run(what+" as the main one", func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			if err := os.Rename(from(t), mainFile(dir)); err != nil {
				t.Fatal(err)
			}
			refused(t, what, mainFile(dir), func() (interface{ Close() error }, error) { return service.Open(dir) })
		})
	}
	for name, open := range map[string]func(string) (*store.Store, error){"New": store.New, "Open": store.Open, "OpenWork": store.OpenWork} {
		t.Run("the main one by store."+name, func(t *testing.T) {
			t.Parallel()
			w := bare(t)
			w.must(w.Close())
			refused(t, "the main database", mainFile(w.dir), func() (interface{ Close() error }, error) { return open(mainFile(w.dir)) })
		})
	}
}

// TestTheServerAndACommandCanOpenItForTheFirstTime at once.
func TestTheServerAndACommandCanOpenItForTheFirstTime(t *testing.T) { // ORG-AC29, ORG-AC16
	t.Parallel()
	for range 20 {
		dir := t.TempDir()
		begin, ended := make(chan struct{}), make(chan error)
		for range 3 {
			go func() {
				<-begin
				m, err := service.Open(dir)
				if err == nil {
					_, err = m.Plans()
					err = errors.Join(err, m.Close())
				}
				ended <- err
			}()
		}
		close(begin)
		for range 3 {
			if err := <-ended; err != nil {
				t.Errorf("ORG-AC29 one of three that open it at once: %v", err)
			}
		}
	}
}
