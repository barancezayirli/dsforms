package dbconn

import (
	"context"
	"database/sql/driver"
	"errors"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/barancezayirli/formward/internal/dbfail"
)

// heldRead is a connection whose reads are held up.
type heldRead struct{ driverConn }

func (heldRead) QueryContext(context.Context, string, []driver.NamedValue) (driver.Rows, error) {
	return nil, dbfail.Held
}

// toldBusy fails the test unless err says that the database is busy, in our words alone.
func toldBusy(t *testing.T, err error) {
	t.Helper()
	if !errors.Is(err, dbfail.Held) || !errors.Is(err, errBusy) {
		t.Fatalf("ORG-AC31 it has lost its cause, or does not say that it is busy: %v", err)
	}
	if said := err.Error(); !strings.HasSuffix(said, errBusy.Error()) || strings.Contains(said, dbfail.Held.Error()) {
		t.Errorf("ORG-AC31 it says %q", said)
	}
}

func TestAReadThatIsHeldUpIsToldWhatToDo(t *testing.T) { // ORG-AC31
	t.Parallel()
	_, err := (&Guarded{driverConn: heldRead{}}).QueryContext(t.Context(), "SELECT 1", nil)
	toldBusy(t, err)
}

// An opening to look asks again for as long as a write waits, and then says so. The
// clock is the test's own, so nobody waits for it.
func TestALookThatStaysHeldUpIsToldWhatToDo(t *testing.T) { // ORG-AC31
	path := t.TempDir() + "/held.db"
	if err := Create(path); err != nil {
		t.Fatal(err)
	}
	q := dbfail.WatchFile(t, path)
	q.With(dbfail.Held)
	synctest.Test(t, func(t *testing.T) {
		var err error
		asked := q.During(func(int) bool { return true }, func() { _, err = OpenToLook(path) })
		if asked < 2 {
			t.Fatalf("it was asked %d times: this does not reach the last one", asked)
		}
		toldBusy(t, err)
	})
}
