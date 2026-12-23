package dbconn

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/sqlfile"
)

// A restore copies another database over this one, on one connection (F6).

// copyOver does that.
func copyOver(t *testing.T, db *sql.DB, path string) error {
	t.Helper()
	conn, err := db.Conn(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	return conn.Raw(func(c any) error { return c.(*Guarded).CopyOver(path) })
}

// theirs is a data file with the one note of that name.
func theirs(t *testing.T, name string, before ...string) string {
	t.Helper()
	path := aFile(t)
	db, err := sql.Open("sqlite", sqlfile.Address(path, ""))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	for _, do := range append(before, "UPDATE notes SET id = '"+name+"'") {
		if _, err := db.Exec(do); err != nil {
			t.Fatalf("%s: %v", do, err)
		}
	}
	return path
}

// TestACopyIsAWriteInItsTurn: what was written before it is gone, and what comes after it
// is written into the other's data.
func TestACopyIsAWriteInItsTurn(t *testing.T) { // F6, F3
	t.Parallel()
	w := newWriters(t, 0)
	from := theirs(t, "theirs", "CREATE TABLE turns (n INTEGER PRIMARY KEY, id TEXT)")
	before := w.joins(w.note("before"))
	copied := w.joins(func() error { return copyOver(t, w.db.DB, from) })
	after := w.joins(w.note("after"))
	w.letGo()
	for what, ended := range map[string]<-chan error{"the write before it": before, "the copy": copied, "the write after it": after} {
		if err := w.ends(what, ended); err != nil {
			t.Errorf("F6 %s: %v", what, err)
		}
	}
	if got := notesIn(t, w.db.DB); !slices.Equal(got, []string{"after", "theirs"}) {
		t.Errorf("F6 the notes are %q, want the other's and the one after it", got)
	}
	w.waits(0)
}

// TestACopyThatFailsChangesNothing, and the next in the queue has its turn.
func TestACopyThatFailsChangesNothing(t *testing.T) { // F6, F3
	t.Parallel()
	dir := t.TempDir()
	none, missing := filepath.Join(dir, "none.db"), filepath.Join(dir, "missing.db")
	if err := os.WriteFile(none, []byte(strings.Repeat("no database ", 1000)), 0o600); err != nil {
		t.Fatal(err)
	}
	for what, from := range map[string]string{
		"a file that is no database": none,
		"a file that is not there":   missing,
		"pages of another size":      theirs(t, "theirs", "PRAGMA journal_mode = DELETE", "PRAGMA page_size = 1024", "VACUUM"),
	} {
		db, pool := opened(t, aFile(t))
		if err := copyOver(t, db, from); err == nil {
			t.Errorf("F6 %s was copied", what)
		}
		if got := notesIn(t, db); !slices.Equal(got, []string{"first"}) {
			t.Errorf("F6 after %s the notes are %q, want them as they were", what, got)
		}
		if n := pool.inLine(); n != 0 {
			t.Fatalf("F3 after %s %d writes are in the queue, want none", what, n)
		}
		if _, err := db.Exec(insert, "next"); err != nil {
			t.Errorf("F3 after %s nothing can be written: %v", what, err)
		}
	}
	if _, err := os.Stat(missing); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("F6 the missing file was made: %v", err)
	}
}

// TestACopyGivesUpLikeAnyWrite: it is told so in a sentence, and nothing is copied later.
func TestACopyGivesUpLikeAnyWrite(t *testing.T) { // F6, F3
	t.Parallel()
	w := newWriters(t, 300*time.Millisecond)
	from := theirs(t, "theirs")
	for _, place := range []string{"first", "second"} { // the first asks SQLite, the second waits in the queue
		var ahead <-chan error
		if place == "second" {
			ahead = w.joins(w.note("ahead"))
		}
		err := w.ends("a copy that may wait less than a second", w.now(func() error { return copyOver(t, w.db.DB, from) }))
		if !Busy(err) || !strings.Contains(err.Error(), "Wait and try again.") {
			t.Errorf("F6 the %s in the queue was told %v, want that it is busy", place, err)
		}
		// Who asked SQLite keeps what it said beside the sentence. The second may get to ask
		// too, for what is left of its time when the one ahead gives up.
		var coded interface{ Code() int }
		if place == "first" && (!errors.As(err, &coded) || coded.Code()&0xff != 5) {
			t.Errorf("F6 the cause of %#v is not SQLITE_BUSY", err)
		}
		if ahead != nil && w.ends("the write ahead of it", ahead) == nil {
			t.Error("F3 a write was done while another had the turn")
		}
	}
	w.waits(0)
	w.letGo()
	if got := notesIn(t, w.db.DB); !slices.Equal(got, []string{"first"}) {
		t.Errorf("F6 the notes are %q, want them as they were", got)
	}
}

// TestTheLogOfACopyIsGivenBackWithoutWaiting: the log holds the whole database after a
// copy. Its room is given back, but not while somebody reads: the copy does not wait for
// that, and who reads goes on in what there was. Either way the connection waits for its
// next turn as long as any.
func TestTheLogOfACopyIsGivenBackWithoutWaiting(t *testing.T) { // F6
	t.Parallel()
	for _, reads := range []bool{false, true} {
		path := aFile(t)
		db, _ := opened(t, path)
		db.SetMaxIdleConns(1) // the connection of the copy is the one asked after it
		var look *sql.Tx
		if reads {
			other, err := sql.Open("sqlite", sqlfile.Address(path, "mode=ro"))
			if err != nil {
				t.Fatal(err)
			}
			defer other.Close()
			if look, err = other.Begin(); err != nil {
				t.Fatal(err)
			}
			defer look.Rollback() //nolint:errcheck // it only reads
			var n int
			if err := look.QueryRow("SELECT count(*) FROM notes").Scan(&n); err != nil {
				t.Fatal(err)
			}
		}
		from := theirs(t, "theirs")
		conn, err := db.Conn(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		ended := make(chan error, 1)
		go func() { ended <- conn.Raw(func(c any) error { return c.(*Guarded).CopyOver(from) }) }()
		select {
		case err := <-ended:
			if err != nil {
				t.Fatalf("F6 while somebody reads, %v: %v", reads, err)
			}
		case <-time.After(20 * time.Second): // it would be 30 for a turn
			t.Fatal("F6 after 20 seconds the copy still waits for who reads")
		}
		if log, err := os.Stat(path + "-wal"); err != nil || (log.Size() == 0) == reads {
			t.Errorf("F6 while somebody reads, %v, the log is %v, %v; want it empty only when nobody does", reads, log, err)
		}
		var wait int
		if err := conn.QueryRowContext(t.Context(), "PRAGMA busy_timeout").Scan(&wait); err != nil || wait != 30000 {
			t.Errorf("F6 while somebody reads, %v, the connection then waits %d ms, %v; want 30000", reads, wait, err)
		}
		if reads {
			var id string
			if err := look.QueryRow("SELECT id FROM notes").Scan(&id); err != nil || id != "first" {
				t.Errorf("F6 who reads finds %q, %v; want what there was", id, err)
			}
		}
		if got := notesIn(t, db); !slices.Equal(got, []string{"theirs"}) {
			t.Errorf("F6 the notes are %q, want the other's", got)
		}
	}
}
