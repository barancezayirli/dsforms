package store

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/sqlfile"
)

func TestACopySaysWhoseItIs(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "work.db")
	s, err := OpenWork(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := LabelOf(path); !errors.Is(err, ErrNoLabel) {
		t.Errorf("without a label: %v", err)
	}
	made := time.Date(2027, 3, 15, 3, 30, 0, 0, time.UTC)
	for _, organization := range []string{"one", "another"} {
		if err := SetLabel(path, Label{Organization: organization, Made: made}); err != nil {
			t.Fatal(err)
		}
		if got, err := LabelOf(path); err != nil || got != (Label{organization, made}) {
			t.Errorf("it says %+v, %v; want %s", got, err, organization)
		}
	}
	install := filepath.Join(dir, "install.db")
	i, err := New(install)
	if err != nil {
		t.Fatal(err)
	}
	if err := i.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := LabelOf(install); !errors.Is(err, ErrNoCopy) {
		t.Errorf("an install: %v", err)
	}
	letter := filepath.Join(dir, "letter")
	if err := os.WriteFile(letter, []byte(strings.Repeat("Dear all, ", 100)), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LabelOf(letter); err == nil {
		t.Error("a letter says whose it is")
	}
	if err := SetLabel(letter, Label{}); err == nil {
		t.Error("a letter is given a label")
	}
}

// TestReplacePutsInWhatOwesNothing: the rows of the other database in one write, the counts
// as they were, and nothing left to send.
func TestReplacePutsInWhatOwesNothing(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	open := func(name string, statements ...string) (*Store, string) {
		path := filepath.Join(dir, name)
		s, err := OpenWork(path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = s.Close() })
		for _, one := range statements {
			if _, err := s.DB().Exec(one); err != nil {
				t.Fatal(one, err)
			}
		}
		return s, path
	}
	mine, _ := open("mine.db", "INSERT INTO forms (id, name) VALUES ('since', 'since')", "INSERT INTO tally VALUES ('2027-03', 8, 2)")
	_, given := open("given.db",
		"INSERT INTO forms (id, name, email_to) VALUES ('f', 'f', 'gone@example.com')",
		"INSERT INTO waitlists (id, name) VALUES ('w', 'w')",
		"INSERT INTO submissions (id, form_id, data, notified, chat_notice, send_tries) VALUES ('in', 'f', '{}', 0, 1, 2)",
		"INSERT INTO submissions (id, form_id, data, is_held, notified, chat_notice) VALUES ('held', 'f', '{}', 1, 0, 1)",
		"INSERT INTO submissions (id, form_id, data, is_held, notified) VALUES ('waits', 'f', '{}', 2, 0)",
		"INSERT INTO waitlist_entries (id, waitlist_id, email, confirm_owed) VALUES ('e', 'w', 'e@example.com', 1)",
		"INSERT INTO tally VALUES ('2027-03', 1, 1)")
	r := Restoring{Store: mine}
	r.Put = func(path string) error {
		var here, comes []Named
		holds, err := r.Replace(path, func() error { return nil }, func(h, c []Named) (Replacement, error) {
			here, comes = h, c
			return Replacement{Stop: []string{"gone@example.com"}, Mark: 41}, nil
		})
		if err != nil {
			return err
		}
		if holds != (Holds{Forms: 1, Messages: 2}) {
			t.Errorf("it holds %+v", holds)
		}
		if !slices.Equal(here, []Named{{ID: "since"}}) || !slices.Equal(comes, []Named{{ID: "f"}, {ID: "w", Waitlist: true}}) {
			t.Errorf("here are %+v and come %+v", here, comes)
		}
		return nil
	}
	if err := r.BringUpToDate(given); err != nil {
		t.Fatal(err)
	}
	if err := r.Usable(given); err != nil {
		t.Fatal(err)
	}
	if err := r.CopyFrom(given); err != nil {
		t.Fatal(err)
	}
	var got string
	err := mine.DB().QueryRow(`SELECT group_concat(x, ' ') FROM (
		SELECT id || ':' || notified || chat_notice || send_tries AS x FROM submissions
		UNION ALL SELECT id || ':' || confirm_owed FROM waitlist_entries
		UNION ALL SELECT id || ':' || email_to FROM forms
		UNION ALL SELECT accepted || ':' || held FROM tally ORDER BY 1)`).Scan(&got)
	if err != nil {
		t.Fatal(err)
	}
	if want := "8:2 e:0 f: held:000 in:120 waits:000"; got != want {
		t.Errorf("there is %q, want %q", got, want)
	}
	if mark, err := r.Mark(); err != nil || mark != 41 {
		t.Errorf("the mark is %d, %v", mark, err)
	}
	refused := errors.New("no")
	if _, err := r.Replace(given, func() error { return nil }, func(_, _ []Named) (Replacement, error) { return Replacement{Mark: 9}, refused }); !errors.Is(err, refused) {
		t.Errorf("a refused write: %v", err)
	}
	var mark sql.NullInt64
	if err := mine.DB().QueryRow("PRAGMA user_version").Scan(&mark); err != nil || mark.Int64 != 41 {
		t.Errorf("after it the mark is %v, %v", mark, err)
	}
}

// TestAValueThatIsNotOneOfItsColumnIsRefused: by the columns of this version's own tables.
func TestAValueThatIsNotOneOfItsColumnIsRefused(t *testing.T) {
	t.Parallel()
	for what, statement := range map[string]string{
		"a word for a number":   "UPDATE forms SET spam_threshold = 'zz'",
		"bytes for a text":      "UPDATE forms SET name = x'00ff'",
		"no date":               "UPDATE forms SET created_at = 'zz'",
		"a state there is not":  "UPDATE submissions SET notified = 2",
		"an empty date is none": "UPDATE submissions SET held_at = ''",
	} {
		path := filepath.Join(t.TempDir(), "given.db")
		s, err := OpenWork(path)
		if err != nil {
			t.Fatal(err)
		}
		for _, one := range []string{
			"INSERT INTO forms (id, name) VALUES ('f', 'f')",
			"INSERT INTO submissions (id, form_id, data) VALUES ('m', 'f', '{}')",
			statement,
		} {
			if _, err := s.DB().Exec(one); err != nil {
				t.Fatal(one, err)
			}
		}
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}
		err = Restoring{}.Usable(path)
		if sound := what == "an empty date is none"; sound != (err == nil) || !sound && !errors.Is(err, sqlfile.ErrWrongValue) {
			t.Errorf("%s: %v", what, err)
		}
	}
}

// TestEveryColumnRefusesAValueThatIsNotItsOwn: SQLite keeps any of them, and a page that meets one
// breaks, for good. The columns are those of an empty database of an organization, so a new one is
// asked too. That a restore asks this is for TestACopyWithAWrongValueIsRefused of the command.
func TestEveryColumnRefusesAValueThatIsNotItsOwn(t *testing.T) { // ORG-AC31, E3
	t.Parallel()
	path := filepath.Join(t.TempDir(), "theirs.db")
	if err := openWork(t, path).Close(); err != nil {
		t.Fatal(err)
	}
	ours := openWork(t, filepath.Join(t.TempDir(), "ours.db")).DB()
	ours.SetMaxOpenConns(1) // what is attached and begun is of one connection
	do := func(query string, args ...any) {
		t.Helper()
		if _, err := ours.Exec(query, args...); err != nil {
			t.Fatalf("%s: %v", query, err)
		}
	}
	do("PRAGMA foreign_keys = OFF")
	do("PRAGMA ignore_check_constraints = ON")
	do("ATTACH ? AS theirs", sqlfile.Address(path, "mode=rw"))
	pairs := func(query string, args ...any) (all [][2]string) {
		t.Helper()
		rows, err := ours.Query(query, args...)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		for rows.Next() {
			var one [2]string
			if err := rows.Scan(&one[0], &one[1]); err != nil {
				t.Fatal(err)
			}
			all = append(all, one)
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		return all
	}
	// A number that is none of a state's. The states that are words are in the schema's own checks.
	numbers := map[string]string{"submissions.read": "2", "submissions.is_held": "3", "submissions.notified": "2",
		"submissions.unread_text": "2", "submissions.chat_notice": "3", "waitlist_entries.confirm_owed": "2", "forms.steps_made": "2", "steps.is_on": "2", "steps.waits": "2", "steps.on_for_tag": "2", "tags.by_agent": "2", "gifts.on_page": "2", "runs.for_tag": "2"}
	wrong := map[string][]string{
		"INTEGER":  {"'zz'", "1.5", "x'00ff'"},
		"TEXT":     {"x'00ff'"},
		"DATETIME": {"'zz'", "'2027-02-31 25:00:00'", "17", "x'00ff'"},
		"BLOB":     {"'zz'", "17"},
	}
	right := map[string]string{"INTEGER": "1", "TEXT": "'zz'", "DATETIME": "'2027-01-02 03:04:05'", "BLOB": "x'00ff'"}
	type column struct{ table, name, kind string }
	var columns []column
	// The search is made anew, and the counts of the months are not taken from a copy.
	for _, of := range pairs(`SELECT name, '' FROM main.sqlite_master WHERE type = 'table' AND name <> 'tally'
		AND name NOT LIKE 'sqlite!_%' ESCAPE '!' AND name NOT LIKE 'submissions!_fts%' ESCAPE '!'`) {
		var names, values []string
		for _, c := range pairs("SELECT name, upper(type) FROM pragma_table_info(?, 'main')", of[0]) {
			columns = append(columns, column{of[0], c[0], c[1]})
			names, values = append(names, c[0]), append(values, right[c[1]])
		}
		do("INSERT INTO theirs." + of[0] + " (" + strings.Join(names, ", ") + ") VALUES (" + strings.Join(values, ", ") + ")")
	}
	if err := soundValues(ours); err != nil {
		t.Fatalf("a right value in every column: %v", err)
	}
	asked, stated := 0, 0
	for _, c := range columns {
		of := c.table + "." + c.name
		if of == "spam_signals.id" {
			continue // the number of the row itself: SQLite takes no other
		}
		if wrong[c.kind] == nil {
			t.Errorf("%s is of the type %s, and nothing is known of it here", of, c.kind)
		}
		values := slices.Clone(wrong[c.kind])
		if n, ok := numbers[of]; ok {
			stated++
			values = append(values, n)
		}
		for _, value := range values {
			asked++
			do("BEGIN")
			do("UPDATE theirs." + c.table + " SET " + c.name + " = " + value)
			err := soundValues(ours)
			do("ROLLBACK")
			if !errors.Is(err, sqlfile.ErrWrongValue) || !strings.HasSuffix(err.Error(), "in "+of) {
				t.Errorf("ORG-AC31 with %s in %s it says %v", value, of, err)
			}
		}
	}
	if stated != len(numbers) || asked < 100 {
		t.Errorf("of %d states %d were asked, and %d values in all", len(numbers), stated, asked)
	}
}

// TestAlsoIsAWriteOfItsOwn: counts where there are none, the addresses that are told nothing,
// and the mark, all or none.
func TestAlsoIsAWriteOfItsOwn(t *testing.T) {
	t.Parallel()
	s := openWork(t, filepath.Join(t.TempDir(), "made.db"))
	r := Restoring{Store: s}
	if err := s.CreateForm(Form{ID: "f", Name: "f", EmailTo: "gone@example.com"}); err != nil {
		t.Fatal(err)
	}
	months := []Month{{Month: "2027-03", Tally: Tally{Accepted: 8, Held: 2}}}
	if err := r.Also(Replacement{Stop: []string{"gone@example.com"}, Mark: 5, Months: months}); err != nil {
		t.Fatal(err)
	}
	if err := r.Also(Replacement{Mark: 6, Months: months}); err == nil {
		t.Error("a month is counted twice")
	}
	f, formErr := s.GetForm("f")
	got, tallyErr := s.Tally("2027-03")
	mark, markErr := r.Mark()
	named, namedErr := r.Named()
	if err := errors.Join(formErr, tallyErr, markErr, namedErr); err != nil {
		t.Fatal(err)
	}
	if f.EmailTo != "" || got != (Tally{Accepted: 8, Held: 2}) || mark != 5 || !slices.Equal(named, []Named{{ID: "f"}}) {
		t.Errorf("%q, %+v, %d, %+v", f.EmailTo, got, mark, named)
	}
}
