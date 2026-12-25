package dbconn

import (
	"database/sql"
	"testing"
	"testing/synctest"
	"time"
)

// TestAFirstOpeningDoesNotWaitForEver: when the other never lets go the answer is that the
// file is busy, after the wait that was asked for. The program asks for half a minute.
func TestAFirstOpeningDoesNotWaitForEver(t *testing.T) { // ORG-AC29, A1
	t.Parallel()
	for _, tc := range []struct {
		name string
		wait time.Duration
		open func(path string) (*sql.DB, error)
	}{
		{"a short wait", 300 * time.Millisecond, func(path string) (*sql.DB, error) {
			db := sql.OpenDB(&Connector{address: openedWith(path, "")})
			return db, ping(db, 300*time.Millisecond)
		}},
		{"the program's", 30 * time.Second, func(path string) (*sql.DB, error) {
			db, _, err := OpenFile(path)
			return db, err
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				path, _ := aHeldFile(t)
				from := time.Now()
				db, err := tc.open(path)
				if db != nil {
					defer db.Close()
				}
				waited := time.Since(from)
				if !Busy(err) || waited < tc.wait || waited > tc.wait+200*time.Millisecond {
					t.Errorf("ORG-AC29 after %s it says %v; want after %s that it is busy", waited, err, tc.wait)
				}
			})
		})
	}
}
