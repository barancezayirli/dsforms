package dbfail

import (
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/sqlfile"
)

// TestADatabaseIsSlowToClose, once, however many connections it has, and at nothing else.
func TestADatabaseIsSlowToClose(t *testing.T) { // not parallel: it is so for the whole process
	const slow = 400 * time.Millisecond
	SlowToClose(slow)
	t.Cleanup(func() { slowBy = 0 })
	db, err := sql.Open("sqlite", sqlfile.Address(filepath.Join(t.TempDir(), "own.db"), "_pragma=journal_mode(WAL)"))
	if err != nil {
		t.Fatal(err)
	}
	var waited int
	watched := func(what string, do func() error) time.Duration {
		t.Helper()
		began := time.Now()
		if err := do(); err != nil {
			t.Fatalf("%s: %v", what, err)
		}
		return time.Since(began)
	}
	for range 200 { // each would wait, were it a write that is slow
		if watched("a write", func() error {
			_, err := db.Exec("CREATE TABLE IF NOT EXISTS t (n); INSERT INTO t VALUES (1)")
			return err
		}) >= slow {
			waited++
		}
	}
	if waited > 100 {
		t.Errorf("%d of 200 writes waited as if they closed it", waited)
	}
	if took := watched("closing", db.Close); took < slow {
		t.Errorf("closing took %v, want %v and more", took, slow)
	}
}
