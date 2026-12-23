package dbconn

import (
	"strings"
	"testing"
)

// TestAColumnIsAddedOnceAndKeepsWhatItHolds: each start asks for all of them again.
func TestAColumnIsAddedOnceAndKeepsWhatItHolds(t *testing.T) { // GRD-R4
	t.Parallel()
	db, _ := opened(t, aFile(t))
	alters := []string{
		"ALTER TABLE notes ADD COLUMN seen TEXT NOT NULL DEFAULT 'no'",
		"ALTER TABLE replies ADD COLUMN seen TEXT NOT NULL DEFAULT 'no'",
	}
	indexes := []string{"CREATE INDEX IF NOT EXISTS seen_notes ON notes(seen)"} // over a new column
	for start := range 2 {
		if err := Alter(db, alters, indexes); err != nil {
			t.Fatalf("GRD-R4 at start %d: %v", start+1, err)
		}
		want := []string{"no", "yes"}[start]
		var seen string
		if err := db.QueryRow("SELECT seen FROM notes INDEXED BY seen_notes WHERE seen = ?", want).Scan(&seen); err != nil {
			t.Errorf("GRD-R4 at start %d no note says %q: %v", start+1, want, err)
		}
		if _, err := db.Exec("UPDATE notes SET seen = 'yes'"); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec("SELECT seen FROM replies"); err != nil {
		t.Errorf("GRD-R4 the second column is not there: %v", err)
	}
}

// TestOnlyAColumnThatIsThereIsPassedOver: any other trouble ends the start, which would
// go on without the column.
func TestOnlyAColumnThatIsThereIsPassedOver(t *testing.T) { // T15-AC2
	t.Parallel()
	db, _ := opened(t, aFile(t))
	for _, tc := range []struct {
		alter, index, says string
	}{
		{"ALTER TABLE gone ADD COLUMN a TEXT", "CREATE INDEX i ON notes(text)", "no such table: gone"},
		{"ALTER TABLE notes ADD COLUMN text TEXT", "CREATE INDEX i ON notes(gone)", "no such column: gone"},
	} {
		if err := Alter(db, []string{tc.alter}, []string{tc.index}); err == nil || !strings.Contains(err.Error(), tc.says) {
			t.Errorf("T15-AC2 %s, %s says %v, want %q", tc.alter, tc.index, err, tc.says)
		}
	}
}
