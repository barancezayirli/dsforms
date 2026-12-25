package dbconn_test

import (
	"database/sql"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/dbconn"
	"github.com/barancezayirli/formward/internal/sqlfile"
)

// TestAttachedIsOneWrite: what do wrote from the second database is there whole, or not at
// all, and the connection goes back without it.
func TestAttachedIsOneWrite(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	open := func(name string, statements ...string) (*sql.DB, string) {
		path := filepath.Join(dir, name)
		if err := dbconn.Create(path); err != nil {
			t.Fatal(err)
		}
		db, _, err := dbconn.OpenFile(path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = db.Close() })
		for _, one := range statements {
			if _, err := db.Exec(one); err != nil {
				t.Fatal(err)
			}
		}
		return db, path
	}
	db, _ := open("mine.db", "CREATE TABLE t (n INTEGER)")
	_, theirs := open("theirs.db", "CREATE TABLE t (n INTEGER)", "INSERT INTO t VALUES (7)")
	db.SetMaxOpenConns(1)
	count := func() (n int) {
		if err := db.QueryRow("SELECT count(*) FROM t").Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	copies := func(tx *sql.Tx) error {
		_, err := tx.Exec("INSERT INTO t SELECT n FROM other.t")
		return err
	}
	address := sqlfile.Address(theirs, "mode=rw")
	refused := errors.New("no")
	err := dbconn.Queued(db).Attached(address, func(tx *sql.Tx) error {
		if err := copies(tx); err != nil {
			return err
		}
		return refused
	})
	if !errors.Is(err, refused) || count() != 0 {
		t.Errorf("a write that was refused gives %v and leaves %d rows", err, count())
	}
	for want := 1; want <= 2; want++ { // twice: the first leaves nothing attached
		if err := dbconn.Queued(db).Attached(address, copies); err != nil || count() != want {
			t.Fatalf("it gives %v and leaves %d rows, want %d", err, count(), want)
		}
	}
	if err := dbconn.Queued(db).Attached(sqlfile.Address(filepath.Join(dir, "none.db"), "mode=rw"), copies); err == nil {
		t.Error("a database that is not there is attached")
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if err := dbconn.Queued(db).Attached(address, copies); err == nil {
		t.Error("a write into a database that was closed")
	}
}

// TestWhatCanNotBeOpenedOrMarkedIsAnError, and nothing is made where there was none.
func TestWhatCanNotBeOpenedOrMarkedIsAnError(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	db, err := sql.Open("sqlite", filepath.Join(dir, "only.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	for _, one := range []string{"PRAGMA journal_mode = WAL", "CREATE TABLE a (n INTEGER)", "PRAGMA query_only = 1"} {
		if _, err := db.Exec(one); err != nil {
			t.Fatal(one, err)
		}
	}
	if err := dbconn.Mark(db, 9); err == nil {
		t.Error("a database that can't be written is marked")
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if err := dbconn.Mark(db, 1); err == nil {
		t.Error("a database that was closed is marked")
	}
	none := filepath.Join(dir, "none.db")
	if _, err := dbconn.OpenToLook(none); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a database that is not there is looked at: %v", err)
	}
	if _, err := os.Lstat(none); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a database that was looked for is there: %v", err)
	}
	if _, _, err := dbconn.OpenFile(""); err == nil {
		t.Error("a database without a name is opened")
	}
	if err := dbconn.CreatePrivate(filepath.Join(dir, "none", "x.db")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a database is made in a folder that is not there: %v", err)
	}
	words := filepath.Join(dir, "words")
	if err := os.WriteFile(words, []byte(strings.Repeat("no database ", 900)), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := dbconn.Look(words, func(*sql.DB, int32) error { return nil }); err == nil {
		t.Error("what is no database is of a kind")
	}
}
