package dbconn

import (
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
)

func TestADatabaseKeepsTheNumberOfItsKind(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "f.db")
	if err := Look(path, func(*sql.DB, int32) error { return nil }); err == nil {
		t.Error("a file that is not there is looked at")
	}
	if err := Create(path); err != nil {
		t.Fatal(err)
	}
	has := func() (number int32) {
		t.Helper()
		if err := Look(path, func(_ *sql.DB, n int32) error { number = n; return nil }); err != nil {
			t.Fatal(err)
		}
		return number
	}
	if n := has(); n != 0 {
		t.Errorf("a new file has the number %d", n)
	}
	db, _, err := OpenFile(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for range 2 {
		if err := Mark(db, 4711); err != nil {
			t.Fatal(err)
		}
	}
	if n := has(); n != 4711 {
		t.Errorf("after it was marked it has %d", n)
	}
	refused := errors.New("not this one")
	if err := Look(path, func(*sql.DB, int32) error { return refused }); !errors.Is(err, refused) {
		t.Errorf("what the question answers is lost: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if err := Mark(db, 1); err == nil {
		t.Error("a database that is closed is marked")
	}
}
