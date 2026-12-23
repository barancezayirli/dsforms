package dbconn

import (
	"database/sql"
	"slices"
	"strings"
	"testing"
	"time"
)

// TestAPoolCopiesAnotherOverItselfInItsTurn: it stands in the queue before it has a
// connection, and one that gets no turn takes none.
func TestAPoolCopiesAnotherOverItselfInItsTurn(t *testing.T) { // ORG-AC30, F6
	t.Parallel()
	from := theirs(t, "theirs")

	w := newWriters(t, 300*time.Millisecond)
	if err := w.ends("a copy while another has the turn", w.now(func() error { return w.db.CopyOver(from) })); !Busy(err) {
		t.Errorf("F6 it was told %v, want that it is busy", err)
	}
	w.letGo()
	if err := w.db.CopyOver(from); err != nil {
		t.Fatal(err)
	}
	if got := notesIn(t, w.db.DB); !slices.Equal(got, []string{"theirs"}) {
		t.Errorf("F6 the notes are %q, want the other's", got)
	}
	w.waits(0)

	if err := w.db.Close(); err != nil {
		t.Fatal(err)
	}
	if err := w.db.CopyOver(from); err == nil {
		t.Error("F6 a closed pool says that it was copied over")
	}
	w.waits(0)

	none, err := sql.Open("sqlite", "file::memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer none.Close()
	if err := Queued(none).CopyOver(from); err == nil || !strings.Contains(err.Error(), "no file") {
		t.Errorf("F6 a database with no file: %v", err)
	}
}
