package dbconn

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/barancezayirli/formward/internal/dirstate"
	"github.com/barancezayirli/formward/internal/sqlfile"
)

// opened is the pool of a data file that is there.
func opened(t *testing.T, path string) (*sql.DB, *Connector) {
	t.Helper()
	db, pool, err := OpenFile(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db, pool
}

// aFile is the path of a data file with a note in it, called first, and replies to notes.
func aFile(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "data.db")
	if err := Create(path); err != nil {
		t.Fatal(err)
	}
	db, _, err := OpenFile(path)
	if err == nil {
		_, err = db.Exec(`CREATE TABLE notes (id TEXT PRIMARY KEY, text TEXT);
			CREATE TABLE replies (id TEXT PRIMARY KEY, note TEXT NOT NULL REFERENCES notes(id));
			INSERT INTO notes VALUES ('first', 'N')`)
		err = errors.Join(err, db.Close())
	}
	if err != nil {
		t.Fatal(err)
	}
	return path
}

// notesIn are the ids of the notes there are.
func notesIn(t *testing.T, db *sql.DB) []string {
	t.Helper()
	var all sql.NullString
	if err := db.QueryRow("SELECT group_concat(id, ' ') FROM (SELECT id FROM notes ORDER BY id)").Scan(&all); err != nil {
		t.Fatal(err)
	}
	return strings.Fields(all.String)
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
			if db, _, err := OpenFile(tc.path(dir)); err == nil {
				db.Close()
				t.Error("a file that is not there was opened")
			}
			if after := dirstate.Of(t, dir); after != before {
				t.Errorf("the folder changed.\nbefore:\n%s\nafter:\n%s", before, after)
			}
		})
	}
}

// TestLookingFirstIsNotEnough is GRD-AC10: a pool opens the file by its path again
// for every further connection, and at any of them it can be gone. So the way it is
// opened must be one that makes no file, not a look before it.
func TestLookingFirstIsNotEnough(t *testing.T) {
	t.Parallel()
	path := aFile(t)
	db, _ := opened(t, path)
	first, err := db.Conn(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	if err := os.Rename(path, path+".rollback"); err != nil {
		t.Fatal(err)
	}
	// A pool that never opens a second connection waits here until the
	// time is up, and is right too.
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	if second, err := db.Conn(ctx); err == nil {
		defer second.Close()
		_, _ = second.ExecContext(ctx, "SELECT count(*) FROM notes")
	}
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		t.Errorf("a second connection made a data file in the place of the one that was set aside: %v", err)
	}
}

// TestEveryConnectionIsOpenedAsOurs is GRD-R6, whichever way a file came to be, and
// GRD-R5: an address keeps its options and gets ours, and can't take one of ours away.
func TestEveryConnectionIsOpenedAsOurs(t *testing.T) {
	t.Parallel()
	const want = "journal_mode wal, foreign_keys 1, busy_timeout 30000" // F3: a rush of visitors waits its turn
	settings := func(t *testing.T, conn *sql.Conn) string {
		t.Helper()
		var said []string
		for _, name := range []string{"journal_mode", "foreign_keys", "busy_timeout"} {
			var value string
			if err := conn.QueryRowContext(t.Context(), "PRAGMA "+name).Scan(&value); err != nil {
				t.Fatal(err)
			}
			said = append(said, name+" "+value)
		}
		return strings.Join(said, ", ")
	}
	for _, tc := range []struct {
		name string
		path func(t *testing.T) string
	}{
		{"GRD-R6 a file with nothing in it", func(t *testing.T) string {
			path := filepath.Join(t.TempDir(), "x.db")
			if err := os.WriteFile(path, nil, 0o600); err != nil {
				t.Fatal(err)
			}
			return path
		}},
		{"GRD-R6 a file with data", aFile},
		{"GRD-R5 an address with options", func(t *testing.T) string {
			return "file:" + aFile(t) + "?_pragma=user_version(77)&cache=private"
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			path := tc.path(t)
			db, _ := opened(t, path)
			for range 3 { // each stays open, so the next is another
				conn, err := db.Conn(t.Context())
				if err != nil {
					t.Fatal(err)
				}
				defer conn.Close()
				if got := settings(t, conn); got != want {
					t.Errorf("a connection has %s, want %s", got, want)
				}
			}
			if !strings.HasPrefix(path, "file:") {
				return
			}
			var option int
			if err := db.QueryRow("PRAGMA user_version").Scan(&option); err != nil || option != 77 {
				t.Errorf("the option of the address did nothing: %d, %v", option, err)
			}
			if got := notesIn(t, db); !slices.Equal(got, []string{"first"}) {
				t.Errorf("it holds %q", got)
			}
		})
	}
}

// TestAFileIsMadeOnlyWhereThereIsNone: what is there is somebody's data, whatever is in it.
func TestAFileIsMadeOnlyWhereThereIsNone(t *testing.T) { // GRD-AC10
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "new.db")
	if err := Create(path); err != nil {
		t.Fatal(err)
	}
	if made, err := os.ReadFile(path); err != nil || len(made) != 0 {
		t.Errorf("GRD-AC10 the new file holds %d bytes, %v; want an empty one", len(made), err)
	}
	if err := os.WriteFile(path, []byte("the owner's data"), 0o600); err != nil {
		t.Fatal(err)
	}
	before := dirstate.Of(t, dir)
	if err := Create(path); err != nil {
		t.Errorf("GRD-AC10 a file that is there is an error: %v", err)
	}
	if err := Create(filepath.Join(dir, "gone", "x.db")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("GRD-AC10 in a folder that is gone it says %v, want that it is not there", err)
	}
	if after := dirstate.Of(t, dir); after != before {
		t.Errorf("GRD-AC10 the folder changed.\nbefore:\n%s\nafter:\n%s", before, after)
	}
}

// TestWhatIsNoDatabaseIsNotOpened: the start says so, and not the first page somebody asks for.
func TestWhatIsNoDatabaseIsNotOpened(t *testing.T) { // T15-AC2
	t.Parallel()
	dir := t.TempDir()
	none := filepath.Join(dir, "none.db")
	if err := os.WriteFile(none, []byte(strings.Repeat("no database ", 1000)), 0o600); err != nil {
		t.Fatal(err)
	}
	before := dirstate.Of(t, dir)
	for what, tc := range map[string]struct{ path, says string }{
		"a file of another kind":            {none, "not a database"},
		"a folder":                          {dir, "unable to open"},
		"a file, with an option that fails": {"file:" + aFile(t) + "?_pragma=zz(", "SQL logic error"},
	} {
		if db, _, err := OpenFile(tc.path); err == nil || !strings.Contains(err.Error(), tc.says) {
			t.Errorf("T15-AC2 of %s it says %v, want %q", what, err, tc.says)
			if err == nil {
				db.Close()
			}
		}
	}
	if after := dirstate.Of(t, dir); after != before {
		t.Errorf("T15-AC2 the folder changed.\nbefore:\n%s\nafter:\n%s", before, after)
	}
}

// aHeldFile is a new file, in no WAL mode yet, and the turn to write to it, which another
// connection has: SQLite then refuses at once to make it a WAL one, whatever the busy_timeout.
func aHeldFile(t *testing.T) (path string, turn *sql.Tx) {
	t.Helper()
	path = filepath.Join(t.TempDir(), "new.db")
	if err := Create(path); err != nil {
		t.Fatal(err)
	}
	other, err := sql.Open("sqlite", sqlfile.Address(path, "_txlock=immediate"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { other.Close() })
	turn, err = other.Begin()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = turn.Rollback() }) // a second time it does nothing
	return path, turn
}

// TestAFirstOpeningWaitsForAnother, as long as a write waits for its turn. The time is a
// made one, which goes on only when all of them wait.
func TestAFirstOpeningWaitsForAnother(t *testing.T) { // ORG-AC29
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		const holds = 25 * time.Second
		path, turn := aHeldFile(t)
		from := time.Now()
		time.AfterFunc(holds, func() { _ = turn.Rollback() })
		db, _, err := OpenFile(path)
		if err != nil {
			t.Fatalf("ORG-AC29 refused after %s: %v", time.Since(from), err)
		}
		defer db.Close()
		if waited := time.Since(from); waited < holds {
			t.Fatalf("it was opened after %s, before the other let go, so this tests nothing", waited)
		}
		var mode string
		if err := db.QueryRow("PRAGMA journal_mode").Scan(&mode); err != nil || mode != "wal" {
			t.Errorf("ORG-AC29 it is in the mode %q, %v; want wal", mode, err)
		}
	})
}
