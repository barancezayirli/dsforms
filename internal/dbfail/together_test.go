package dbfail

import (
	"database/sql"
	"errors"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/barancezayirli/formward/internal/sqlfile"
)

type program struct{ db *sql.DB }

func (p program) DB() *sql.DB { return p.db }

// TestTogetherNobodyWritesBeforeAllHaveBegun, and each answer comes back in its place.
func TestTogetherNobodyWritesBeforeAllHaveBegun(t *testing.T) { // ORG-AC19
	t.Parallel()
	path := sqlfile.Address(filepath.Join(t.TempDir(), "own.db"), "_pragma=journal_mode(WAL)&_pragma=busy_timeout(30000)&_txlock=immediate")
	open := func() program {
		db, err := sql.Open("sqlite", path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { db.Close() })
		return program{db}
	}
	holder, programs := open(), []program{open(), open()}
	if _, err := holder.db.Exec("CREATE TABLE a (n INTEGER)"); err != nil {
		t.Fatal(err)
	}
	const all = 5
	var begun atomic.Int32
	refusal := errors.New("the fourth says no")
	var things []func(program) error
	for i := range all {
		things = append(things, func(p program) error {
			begun.Add(1)
			if _, err := p.db.Exec("INSERT INTO a VALUES (?)", i); err != nil {
				return err
			}
			if n := begun.Load(); n != all {
				t.Errorf("ORG-AC19 number %d has written when %d of %d have begun", i, n, all)
			}
			if i == 3 {
				return refusal
			}
			return nil
		})
	}
	for i, got := range Together(t, holder, programs, things...) {
		if want := map[int]error{3: refusal}[i]; got != want {
			t.Errorf("ORG-AC19 number %d answers %v, want %v", i, got, want)
		}
	}
	var rows int
	if err := holder.db.QueryRow("SELECT COUNT(DISTINCT n) FROM a").Scan(&rows); err != nil || rows != all {
		t.Errorf("ORG-AC19 %d of them have written, %v; want %d", rows, err, all)
	}
}
