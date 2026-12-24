package dbconn_test

import (
	"database/sql"
	"errors"
	"path/filepath"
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
}
