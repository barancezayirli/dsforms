package dbfail

import (
	"database/sql"
	"slices"
	"strings"
	"testing"
)

// RowsWithout is each row of every table as one line that starts with the table, sorted, but for
// those that have one of these words in them. It is what is somebody else's.
func RowsWithout(t testing.TB, db *sql.DB, words ...string) (all []string) {
	t.Helper()
	of := map[string][]string{}
	for _, column := range Columns(t, db) {
		table, name, _ := strings.Cut(column, ".")
		of[table] = append(of[table], `quote("`+name+`")`)
	}
	for table, columns := range of {
		rows, err := db.Query(`SELECT ` + strings.Join(columns, " || ' ' || ") + ` FROM "` + table + `"`)
		if err != nil {
			t.Fatal(err)
		}
		for rows.Next() {
			var row string
			if err := rows.Scan(&row); err != nil {
				t.Fatal(err)
			}
			if !slices.ContainsFunc(words, func(word string) bool { return strings.Contains(row, word) }) {
				all = append(all, table+": "+row)
			}
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		_ = rows.Close()
	}
	slices.Sort(all)
	return all
}

// SameRows fails for each line that only one of the two has.
func SameRows(t testing.TB, what string, got, want []string) {
	t.Helper()
	only := func(these, those []string) (all []string) {
		times := map[string]int{}
		for _, one := range those {
			times[one]++
		}
		for _, one := range these {
			if times[one]--; times[one] < 0 {
				all = append(all, one)
			}
		}
		return all
	}
	if gone := only(want, got); len(gone) > 0 {
		t.Errorf("%s: gone, or another now:\n%s", what, strings.Join(gone, "\n"))
	}
	if more := only(got, want); len(more) > 0 {
		t.Errorf("%s: new, or another now:\n%s", what, strings.Join(more, "\n"))
	}
}
