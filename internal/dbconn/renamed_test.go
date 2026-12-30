package dbconn

import (
	"path/filepath"
	"strings"
	"testing"
)

// A renamed pool runs the same statements on tables of its own, however they are sent: by themselves, in a
// transaction, or prepared first.
func TestARenamedPoolHasTablesOfItsOwn(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "two.db")
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(Create(path))
	plain, _, err := OpenFile(path)
	must(err)
	defer plain.Close()
	names := strings.NewReplacer("api_", "owner_")
	owners, err := OpenFileRenamed(path, names, plain)
	must(err)
	defer owners.Close()

	const made = "CREATE TABLE api_things (v TEXT)"
	_, err = plain.Exec(made)
	must(err)
	tx, err := plain.Begin()
	must(err)
	_, err = Renamed(tx, names).Exec(made)
	must(err)
	must(tx.Commit())

	const add = "INSERT INTO api_things (v) VALUES (?)"
	_, err = owners.Exec(add, "api_by itself")
	must(err)
	tx, err = owners.Begin()
	must(err)
	_, err = tx.Exec(add, "in a transaction")
	must(err)
	must(tx.Commit())
	prepared, err := owners.Prepare(add)
	must(err)
	_, err = prepared.Exec("prepared")
	must(err)
	must(prepared.Close())

	for table, want := range map[string]string{"api_things": "", "owner_things": "api_by itself,in a transaction,prepared"} {
		var got string
		must(plain.QueryRow("SELECT coalesce(group_concat(v), '') FROM " + table).Scan(&got))
		if got != want {
			t.Errorf("%s has %q, want %q", table, got, want)
		}
	}
	var there string
	must(owners.QueryRow("SELECT group_concat(v) FROM api_things").Scan(&there))
	if there != "api_by itself,in a transaction,prepared" {
		t.Errorf("the renamed pool reads %q", there)
	}
}
