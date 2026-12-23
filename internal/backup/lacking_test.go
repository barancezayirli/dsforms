package backup

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/sqlfile"
	"github.com/barancezayirli/formward/internal/store"
)

// F6: an upload can have our tables and still lack what the program needs of them. When
// it was restored, nobody could sign in, or no message was stored. What is needed is
// what the program gives an empty database, and is asked of one here.

// asked is what a query says of the database at path, a text for each row.
func asked(t *testing.T, path, query string, args ...any) (all []string) {
	t.Helper()
	db, err := sql.Open("sqlite", sqlfile.Address(path, "mode=rw"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	rows, err := db.Query(query, args...)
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

// columns are all of the database at path, as "users.id", but for those that SQLite and
// the search keep for themselves.
func columns(t *testing.T, path string) []string {
	t.Helper()
	return asked(t, path, `SELECT m.name || '.' || c.name FROM sqlite_master m, pragma_table_info(m.name) c
		WHERE m.type = 'table' AND m.name NOT LIKE 'sqlite_%' AND m.name NOT LIKE 'submissions_fts%' ORDER BY 1`)
}

// without gives these columns of the database at path another name.
func without(t *testing.T, path string, away []string) {
	t.Helper()
	do := []string{"BEGIN"}
	for _, name := range away {
		table, column, _ := strings.Cut(name, ".")
		do = append(do, "ALTER TABLE "+table+" RENAME COLUMN "+column+" TO theirs_"+column)
	}
	change(t, path, strings.Join(append(do, "COMMIT"), ";"))
}

// blamesTheUpload fails unless err says that the upload is the reason.
func blamesTheUpload(t *testing.T, err error) {
	t.Helper()
	if err == nil {
		t.Fatal("F6 it is restored") // and nothing of what was there is left
	}
	if !errors.Is(err, ErrRejected) || errors.Is(err, ErrNotAttempted) {
		t.Errorf("F6 it is refused with %v, want the upload to be the reason", err)
	}
}

// TestAnUploadWithoutAColumnOfOurs is F6, for every column of every table that the
// program makes. Those that this version adds to older data are added, and the data is
// restored and in use. For any other the upload is refused, and nothing has changed. A
// restore for each of a hundred columns takes minutes, so one upload lacks them all:
// the reason, which the log has, names each as "users.id", and no other.
func TestAnUploadWithoutAColumnOfOurs(t *testing.T) {
	t.Parallel()
	empty := filepath.Join(t.TempDir(), "empty.db")
	s, err := store.New(empty)
	if err := errors.Join(err, s.Close()); err != nil {
		t.Fatal(err)
	}
	ours := columns(t, empty)

	before, upload := made{word: old, messages: 5}, made{word: restored}
	live, path, uploaded := data(t, before, upload)
	tried := filepath.Join(t.TempDir(), "tried.db")
	// Tables and indexes of the same names, and nothing of ours in them.
	bare := asked(t, empty, `SELECT 'CREATE ' || type || ' ' || name || iif(type = 'index', ' ON ' || tbl_name, '') || ' (theirs)' FROM sqlite_master
		WHERE type IN ('table', 'index') AND sql IS NOT NULL AND name NOT LIKE 'sqlite_%' AND name NOT LIKE 'submissions_fts%' ORDER BY type DESC`)
	for _, file := range []string{uploaded, tried} {
		if err := os.WriteFile(file, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		change(t, file, strings.Join(bare, ";"), "INSERT INTO users VALUES ('somebody')")
	}
	if err := live.BringUpToDate(tried); err != nil {
		t.Fatal(err)
	}
	there := columns(t, tried)
	var added, lacking []string
	for _, name := range ours {
		if slices.Contains(there, name) {
			added = append(added, name)
		} else {
			lacking = append(lacking, name)
		}
	}
	if len(added) == 0 || len(lacking) == 0 {
		t.Fatalf("%q are added and %q are not, so this tests half of it", added, lacking)
	}
	names := func(err error) (all []string) {
		for _, name := range regexp.MustCompile(`\w+\.\w+`).FindAllString(err.Error(), -1) {
			if slices.Contains(ours, name) && !slices.Contains(all, name) {
				all = append(all, name)
			}
		}
		slices.Sort(all)
		return all
	}

	t.Run("F6 without any", func(t *testing.T) {
		t.Parallel()
		err := Restore(live, uploaded)
		blamesTheUpload(t, err)
		if got := names(err); !slices.Equal(got, lacking) {
			t.Errorf("F6 the reason names %q, want %q: %v", got, lacking, err)
		}
		before.serves(t, live, path, filepath.Base(uploaded))
	})
	// One alone is enough, in a table that every upload has and in one that few have.
	for _, name := range []string{"users.password", "deliveries.updated_at"} {
		t.Run("F6 without "+name, func(t *testing.T) {
			t.Parallel()
			live, path, uploaded := data(t, before, upload)
			without(t, uploaded, []string{name})
			err := Restore(live, uploaded)
			blamesTheUpload(t, err)
			if got := names(err); !slices.Equal(got, []string{name}) {
				t.Errorf("F6 the reason names %q, want %s: %v", got, name, err)
			}
			before.serves(t, live, path, filepath.Base(uploaded))
		})
	}
	t.Run("F6 without those that this version adds", func(t *testing.T) {
		t.Parallel()
		upload := made{word: restored, messages: 5}
		live, path, uploaded := data(t, before, upload)
		without(t, uploaded, added)
		if err := Restore(live, uploaded); err != nil {
			t.Fatalf("F6 without %q it is refused: %v", added, err)
		}
		if _, err := live.GetUserByUsername("admin"); err != nil {
			t.Errorf("F6 nobody can sign in: %v", err)
		}
		upload.serves(t, live, path, filepath.Base(uploaded))
	})
}

// TestAnOrganizationsDatabaseIsNoBackupOfAnInstall: that one has no people is as it should
// be on the hosted service, and changes nothing here: nobody could sign in to it.
func TestAnOrganizationsDatabaseIsNoBackupOfAnInstall(t *testing.T) { // ORG-AC29
	t.Parallel()
	before := made{word: old, messages: 5}
	live, path, uploaded := data(t, before, made{word: restored, messages: 5})
	if err := os.Remove(uploaded); err != nil {
		t.Fatal(err)
	}
	theirs, err := store.OpenWork(uploaded)
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(theirs.CreateForm(store.Form{ID: "f1", Name: "Theirs"}), theirs.Close()); err != nil {
		t.Fatal(err)
	}
	err = Restore(live, uploaded)
	blamesTheUpload(t, err)
	if !strings.Contains(err.Error(), "users") {
		t.Errorf("ORG-AC29 the reason does not say that nobody is in it: %v", err)
	}
	before.serves(t, live, path, filepath.Base(uploaded))
}

// TestACopyOfAnOrganizationsDatabaseIsStillOne: the number that says whose it is goes with it.
func TestACopyOfAnOrganizationsDatabaseIsStillOne(t *testing.T) { // ORG-AC29
	t.Parallel()
	path := filepath.Join(t.TempDir(), "work.db")
	s, err := store.OpenWork(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.CreateForm(store.Form{ID: "f1", Name: "Theirs"}); err != nil {
		t.Fatal(err)
	}
	copied, err := Export(s.DB())
	if err != nil {
		t.Fatal(err)
	}
	defer Discard(copied)
	const number = "PRAGMA application_id"
	if its, theirs := asked(t, copied, number), asked(t, path, number); !slices.Equal(its, theirs) || slices.Equal(its, []string{"0"}) {
		t.Errorf("ORG-AC29 the copy has the number %q, and the database %q; want the same, and not 0", its, theirs)
	}
	again, err := store.OpenWork(copied)
	if err != nil {
		t.Fatalf("ORG-AC29 the copy can't be opened: %v", err)
	}
	defer again.Close()
	if f, err := again.GetForm("f1"); err != nil || f.Name != "Theirs" {
		t.Errorf("ORG-AC29 the copy has the form %+v, %v", f, err)
	}
}

// TestAnUploadThatNobodyCouldUse is F6: all columns are there, and still nobody could
// sign in, or something could not be stored or found. It is refused, the reason names
// the table, and nothing has changed.
func TestAnUploadThatNobodyCouldUse(t *testing.T) {
	t.Parallel()
	type upload struct{ name, table, do string }
	all := []upload{
		{"nobody in it", "users", "DELETE FROM users"},
		{"a column that is worked out and takes nothing", "forms", "ALTER TABLE forms RENAME COLUMN name TO theirs; ALTER TABLE forms ADD COLUMN name TEXT GENERATED ALWAYS AS (theirs) VIRTUAL"},
	}
	// The search and the lists go by the numbers that SQLite gives these rows.
	for _, table := range []string{"submissions", "waitlist_entries", "deliveries", "spam_signals"} {
		all = append(all, upload{"no numbers for the rows of " + table, table, ""})
	}
	for _, tc := range all {
		t.Run("F6 "+tc.name, func(t *testing.T) {
			t.Parallel()
			before := made{word: old, messages: 5}
			live, path, uploaded := data(t, before, made{word: restored, messages: 5})
			if tc.do == "" {
				same := asked(t, uploaded, "SELECT replace(sql, 'AUTOINCREMENT', '') FROM sqlite_master WHERE type = 'table' AND name = ?", tc.table)
				tc.do = "DROP TABLE " + tc.table + "; " + same[0] + " WITHOUT ROWID"
			}
			change(t, uploaded, tc.do)
			err := Restore(live, uploaded)
			blamesTheUpload(t, err)
			if !strings.Contains(err.Error(), tc.table) {
				t.Errorf("F6 the reason does not name %s: %v", tc.table, err)
			}
			before.serves(t, live, path, filepath.Base(uploaded))
		})
	}
}
