package dbfail

import (
	"database/sql"
	"path/filepath"
	"slices"
	"testing"
)

func TestHoldingFindsAWordInEveryColumn(t *testing.T) {
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "a.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE a (id TEXT, "to" TEXT, n INTEGER); CREATE TABLE b (raw BLOB, none TEXT);
		INSERT INTO a VALUES ('x', 'Mia <MIA@x.example>', 12), ('y', '', 3);
		INSERT INTO b VALUES (CAST('["mia@x.example"]' AS BLOB), NULL)`); err != nil {
		t.Fatal(err)
	}
	if got, want := Columns(t, db), []string{"a.id", "a.n", "a.to", "b.none", "b.raw"}; !slices.Equal(got, want) {
		t.Errorf("the columns are %q, want %q", got, want)
	}
	for word, want := range map[string][]string{"mia@x.example": {"a.to", "b.raw"}, "12": {"a.n"}, "zz": nil, "%": nil} {
		if got := Holding(t, db, "zz-never", word); !slices.Equal(got, want) {
			t.Errorf("%q stands in %q, want %q", word, got, want)
		}
	}
}
