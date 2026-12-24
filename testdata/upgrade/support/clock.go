package support

import (
	"testing/synctest"
	"time"
)

// Passes lets time go by on a test's clock (synctest), with all that is done in it. For that
// synctest.Wait alone is not enough while a database is asked: SQLite sleeps for a microsecond
// now and then until it has a lock, and that counts as "everybody waits". So a test that has
// something happen lets a second go by.
func Passes(d time.Duration) {
	time.Sleep(d)
	synctest.Wait()
}
