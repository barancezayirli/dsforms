package dbfail

import (
	"database/sql"
	"slices"
	"strings"
	"testing"
)

// Columns is every column of every table: "users.id".
func Columns(t testing.TB, db *sql.DB) (all []string) {
	t.Helper()
	rows, err := db.Query(`SELECT m.name || '.' || c.name FROM sqlite_master m, pragma_table_info(m.name) c
		WHERE m.type = 'table' AND m.name NOT LIKE 'sqlite!_%' ESCAPE '!' ORDER BY 1`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var one string
		if err := rows.Scan(&one); err != nil {
			t.Fatal(err)
		}
		all = append(all, one)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return all
}

// Holding is each column that has one of these words in a row, wherever it stands in it and
// however it is written.
func Holding(t testing.TB, db *sql.DB, words ...string) (those []string) {
	t.Helper()
	args := make([]any, len(words))
	for i, word := range words {
		args[i] = word
	}
	for _, column := range Columns(t, db) {
		table, name, _ := strings.Cut(column, ".")
		one := `instr(lower(CAST("` + name + `" AS TEXT)), lower(?)) > 0`
		var there bool
		if err := db.QueryRow(`SELECT EXISTS (SELECT 1 FROM "`+table+`" WHERE `+strings.Join(slices.Repeat([]string{one}, len(words)), " OR ")+")", args...).Scan(&there); err != nil {
			t.Fatal(err)
		}
		if there {
			those = append(those, column)
		}
	}
	return those
}

// StaysOfADeleted is what the main database keeps of an organization that its owner deleted: that
// it was, and when, so that a payment for it that comes later is known for what it is.
const StaysOfADeleted = "deleted_organizations.id"

// StaysInTheLog is what whoever runs the service did to it, by its id: lines are only added there.
const StaysInTheLog = "service_log.about"

// StaysOfTheQuestion is which one a deletion was asked for, by its id: the page of the question stays closed.
const StaysOfTheQuestion = "deletions_asked.about"

// Left is Holding without those three, for one that was deleted.
func Left(t testing.TB, db *sql.DB, words ...string) []string {
	t.Helper()
	return slices.DeleteFunc(Holding(t, db, words...), func(column string) bool {
		return column == StaysOfADeleted || column == StaysInTheLog || column == StaysOfTheQuestion
	})
}
