package dbconn_test

import (
	"database/sql"
	"errors"
	"path/filepath"
	"slices"
	"testing"

	"github.com/barancezayirli/formward/internal/dbconn"
)

func numbers(t *testing.T) *dbconn.DB {
	t.Helper()
	path := filepath.Join(t.TempDir(), "n.db")
	if err := dbconn.Create(path); err != nil {
		t.Fatal(err)
	}
	db, _, err := dbconn.OpenFile(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if _, err := db.Exec("CREATE TABLE t (n INTEGER)"); err != nil {
		t.Fatal(err)
	}
	return dbconn.Queued(db)
}

func number(row dbconn.RowScanner) (n int, err error) { return n, row.Scan(&n) }

// TestWriteIsAllOrNothing: what do wrote stays when it ends well, and only then.
func TestWriteIsAllOrNothing(t *testing.T) { // T15-AC2
	t.Parallel()
	db := numbers(t)
	refused := errors.New("no")
	insert := func(then error) func(*sql.Tx) error {
		return func(tx *sql.Tx) error {
			if _, err := tx.Exec("INSERT INTO t VALUES (1), (2)"); err != nil {
				return err
			}
			return then
		}
	}
	if err := dbconn.Write(db, "numbers", insert(refused)); err != refused {
		t.Errorf("a refused write says %v, want the refusal as it is", err)
	}
	if got, err := dbconn.All(db, number, "SELECT n FROM t"); err != nil || got != nil {
		t.Errorf("after it there is %v, %v", got, err)
	}
	if err := dbconn.Write(db, "numbers", insert(nil)); err != nil {
		t.Fatal(err)
	}
	if got, err := dbconn.All(db, number, "SELECT n FROM t ORDER BY n"); err != nil || !slices.Equal(got, []int{1, 2}) {
		t.Errorf("after a write there is %v, %v", got, err)
	}
}

// TestAllGivesEveryRowOrNone: a row that can't be read leaves no shorter list.
func TestAllGivesEveryRowOrNone(t *testing.T) { // T15-AC2
	t.Parallel()
	db := numbers(t)
	if _, err := db.Exec("INSERT INTO t VALUES (1), ('two')"); err != nil {
		t.Fatal(err)
	}
	got, err := dbconn.All(db, number, "SELECT n FROM t ORDER BY rowid")
	if err == nil || got != nil {
		t.Errorf("All = %v, %v, want no list and an error", got, err)
	}
}

// TestChangedAndReached: a statement that reached nothing is not one that failed.
func TestChangedAndReached(t *testing.T) { // T15-AC2
	t.Parallel()
	db := numbers(t)
	if _, err := db.Exec("INSERT INTO t VALUES (1), (2)"); err != nil {
		t.Fatal(err)
	}
	if n, err := dbconn.Changed(db.Exec("UPDATE t SET n = n")); n != 2 || err != nil {
		t.Errorf("Changed = %d, %v", n, err)
	}
	nothing := errors.New("nothing")
	res, err := db.Exec("UPDATE t SET n = 3 WHERE n = 9")
	if got := dbconn.Reached(res, err, nothing); got != nothing {
		t.Errorf("Reached of no row = %v", got)
	}
	res, err = db.Exec("UPDATE t SET n = 3 WHERE n = 1")
	if got := dbconn.Reached(res, err, nothing); got != nil {
		t.Errorf("Reached of a row = %v", got)
	}
	res, err = db.Exec("UPDATE gone SET n = 3")
	if got := dbconn.Reached(res, err, nothing); got == nil || got == nothing {
		t.Errorf("Reached of a refused statement = %v, want the refusal", got)
	}
}
