package dbconn

import "testing"

// TestAWriteIsKnownByItsFirstWord: comments stand before many of the store's statements,
// and a write that isn't known as one would not wait for its turn.
func TestAWriteIsKnownByItsFirstWord(t *testing.T) { // T15-AC2
	t.Parallel()
	for query, want := range map[string]bool{
		"INSERT INTO a": true, "\n\t update a": true, "Delete\nFROM a": true, "REPLACE INTO a": true,
		"CREATE TABLE a": true, "DROP TABLE a": true, "ALTER TABLE a": true,
		"-- first\n-- second\nDELETE FROM a": true, "/* why */ /* and */ UPDATE a": true,
		"SELECT 1": false, "/* INSERT */ SELECT 1": false, "-- INSERT\nSELECT 1": false,
		"WITH a AS (SELECT 1) SELECT 1": false, "PRAGMA x": false, "BEGIN": false,
		"": false, "-- DELETE": false, "/* DELETE": false, "INSERTED": false,
	} {
		if got := writes(query); got != want {
			t.Errorf("T15-AC2 %q is a write: %v, want %v", query, got, want)
		}
	}
}
