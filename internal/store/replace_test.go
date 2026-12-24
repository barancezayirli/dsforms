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
