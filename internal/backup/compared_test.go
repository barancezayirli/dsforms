package backup

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"

	"modernc.org/sqlite"

	"github.com/barancezayirli/formward/internal/ownprocess"
)

// TestAnEmptyDatabaseThatCantBeMadeDoesNotBlameTheUpload: what an upload lacks is told
// by an empty database that the program makes for it, in memory. When that one can't be
// made, nothing is known of the upload, and whoever sent it is not told to look for
// another. It has a process of its own, since the driver keeps what it is told here.
func TestAnEmptyDatabaseThatCantBeMadeDoesNotBlameTheUpload(t *testing.T) { // T15-AC2, F6
	t.Parallel()
	if !ownprocess.Is(t) {
		return
	}
	before, upload := made{word: old, messages: 5}, made{word: restored, messages: 5}
	live, _, uploaded := data(t, before, upload)
	do := func(statement string) func(sqlite.ExecQuerierContext) error {
		return func(conn sqlite.ExecQuerierContext) error {
			_, err := conn.ExecContext(context.Background(), statement, nil)
			return err
		}
	}
	var trouble func(sqlite.ExecQuerierContext) error
	var met atomic.Int32
	sqlite.RegisterConnectionHook(func(conn sqlite.ExecQuerierContext, dsn string) error {
		if trouble == nil || !strings.Contains(dsn, ":memory:") {
			return nil
		}
		met.Add(1)
		return trouble(conn)
	})
	for _, tc := range []struct {
		name string
		does func(sqlite.ExecQuerierContext) error
	}{
		{"it can't be opened", func(sqlite.ExecQuerierContext) error { return errors.New("no connection today") }},
		{"there is no room for it", do("PRAGMA max_page_count = 1")},
		{"a table of it can't be made", do("CREATE VIEW forms AS SELECT 1 AS id")},
	} {
		upload.at(t, uploaded)
		met.Store(0)
		trouble = tc.does
		err := Restore(live, uploaded)
		trouble = nil
		if met.Load() == 0 {
			t.Fatalf("%s: no database in memory was opened, so this tests nothing: %v", tc.name, err)
		}
		if !errors.Is(err, ErrRejected) || !errors.Is(err, ErrNotAttempted) {
			t.Errorf("T15-AC2 %s: %v, want that the upload is not the reason", tc.name, err)
		}
		before.holds(t, tc.name, live)
	}
	upload.at(t, uploaded)
	if err := Restore(live, uploaded); err != nil {
		t.Errorf("T15-AC2 when all is well again it is not restored: %v", err)
	}
	upload.holds(t, "when all is well again", live)
}
