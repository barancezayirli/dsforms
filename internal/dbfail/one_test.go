package dbfail

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/dbconn"
	"github.com/barancezayirli/formward/internal/sqlfile"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// readsBesideItsWrite holds the connection of its write and asks for another.
func readsBesideItsWrite(db *sql.DB) error {
	return dbconn.Write(db, "write", func(*sql.Tx) error { return countsThem(db) })
}

func countsThem(db *sql.DB) error {
	var n int
	return db.QueryRow("SELECT count(*) FROM a").Scan(&n)
}

// readsBesideItsRows does so with the rows of an answer that it still reads.
func readsBesideItsRows(db *sql.DB) error {
	return dbconn.Each(db, dbconn.Text, func(string) error { return countsThem(db) }, "SELECT n FROM a")
}

// TestWhoeverAsksForASecondConnectionIsNamed, and the test goes on to its end. Nobody is who has
// done with the first one, and nobody who waits for somebody else that will be done.
func TestWhoeverAsksForASecondConnectionIsNamed(t *testing.T) { // T32
	t.Parallel()
	const within = time.Second
	for name, tc := range map[string]struct {
		do   func(db *sql.DB) error
		says []string // nothing: all is well
	}{
		"a write that reads beside itself": {readsBesideItsWrite, []string{"dbfail.countsThem < ", "readsBesideItsWrite"}},
		"rows with a question for each":    {readsBesideItsRows, []string{"dbfail.countsThem < ", "readsBesideItsRows"}},
		"one after another": {func(db *sql.DB) error {
			for range 3 {
				if err := countsThem(db); err != nil {
					return err
				}
			}
			return nil
		}, nil},
		"many who wait for each other in turn, for longer than one may": {func(db *sql.DB) error {
			var all sync.WaitGroup
			for range 6 {
				all.Go(func() {
					for end := time.Now().Add(2 * within); time.Now().Before(end); {
						if err := countsThem(db); err != nil {
							t.Error(err)
						}
					}
				})
			}
			all.Wait()
			return nil
		}, nil},
		"one who holds it for long, and nobody waits": {func(db *sql.DB) error {
			conn, err := db.Conn(context.Background())
			if err != nil {
				return err
			}
			time.Sleep(2 * within) // what is looked for would have been said by then
			return conn.Close()
		}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			db, err := sql.Open("sqlite", sqlfile.Address(filepath.Join(t.TempDir(), "own.db"), "_pragma=journal_mode(WAL)&_pragma=busy_timeout(30000)"))
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			if _, err := db.Exec("CREATE TABLE a (n TEXT); INSERT INTO a VALUES ('one')"); err != nil {
				t.Fatal(err)
			}
			n := &noted{TB: t}
			oneConnection(n, db, within)
			done := make(chan error, 1)
			go func() { done <- tc.do(db) }()
			select {
			case err := <-done:
				if err != nil {
					t.Errorf("it ends with %v", err)
				}
			case <-time.After(support.Hangs):
				t.Fatal("it does not go on once it is named")
			}
			said := strings.Join(n.all(), "\n")
			if (said != "") != (tc.says != nil) {
				t.Errorf("it says %q", said)
			}
			for _, want := range tc.says {
				if !strings.Contains(said, want) {
					t.Errorf("it says %q, and nothing of %q", said, want)
				}
			}
		})
	}
}
