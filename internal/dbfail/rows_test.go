package dbfail

import (
	"database/sql"
	"path/filepath"
	"slices"
	"testing"
)

func TestTheRowsOfOthersAreComparedOneByOne(t *testing.T) {
	t.Parallel()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "x.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	do := func(statements ...string) {
		t.Helper()
		for _, one := range statements {
			if _, err := db.Exec(one); err != nil {
				t.Fatal(err)
			}
		}
	}
	do("CREATE TABLE a (id TEXT, n INTEGER)", "CREATE TABLE b (of TEXT, x BLOB)",
		"INSERT INTO a VALUES ('mine', 1), ('theirs', 2), ('theirs', 2), (NULL, 3)", "INSERT INTO b VALUES ('of mine', NULL), ('theirs', x'00ff')")
	want := []string{"a: 'theirs' 2", "a: 'theirs' 2", "a: NULL 3", "b: 'theirs' X'00FF'"}
	before := RowsWithout(t, db, "mine")
	if !slices.Equal(before, want) {
		t.Errorf("without those of mine there are %q, want %q", before, want)
	}
	for change, wrong := range map[string]int{
		"UPDATE a SET n = 9 WHERE id = 'mine'":                    0,
		"UPDATE a SET n = 3 WHERE id IS NULL":                     0,
		"UPDATE b SET x = x'00fe' WHERE of = 'theirs'":            2, // the old one is gone, and there is a new one
		"INSERT INTO a VALUES ('theirs', 2)":                      1,
		"DELETE FROM a WHERE rowid IN (SELECT max(rowid) FROM a)": 1,
	} {
		kept := RowsWithout(t, db, "mine")
		do("CREATE TABLE keep_a AS SELECT * FROM a", "CREATE TABLE keep_b AS SELECT * FROM b", change)
		after := slices.DeleteFunc(RowsWithout(t, db, "mine"), func(row string) bool { return row[:4] == "keep" })
		said := &noted{TB: t}
		SameRows(said, "x", after, kept)
		if len(said.said) != wrong {
			t.Errorf("after %q it says %d things, want %d", change, len(said.said), wrong)
		}
		do("DELETE FROM a", "DELETE FROM b", "INSERT INTO a SELECT * FROM keep_a", "INSERT INTO b SELECT * FROM keep_b", "DROP TABLE keep_a", "DROP TABLE keep_b")
	}
}
