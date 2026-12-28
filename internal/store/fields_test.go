package store

import (
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"slices"
	"sync"
	"testing"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/fields"
)

// Which fields a form accepts, and the name of its trap (T38 of phase 4), as they are kept.

func rulesOf(any bool, list ...fields.Field) fields.Rules { return fields.Rules{Any: any, List: list} }

var (
	quote = rulesOf(false, fields.Field{Name: "name", Kind: fields.Text, Required: true}, fields.Field{Name: "Größe", Kind: fields.Number},
		fields.Field{Name: "email", Kind: fields.Email, Required: true}, fields.Field{Name: `<b> "x"`, Kind: fields.Long})
	turned = rulesOf(false, fields.Field{Name: `<b> "x"`, Kind: fields.Text}, fields.Field{Name: "name", Kind: fields.Long})
)

// accepts fails unless a form accepts this, with this trap. A list without a field is as good as none.
func (b *box) accepts(what, form string, want fields.Rules, trap string) {
	b.t.Helper()
	got, err := b.FieldRules(form)
	if err != nil || got.Any != want.Any || len(got.List) != len(want.List) || len(want.List) > 0 && !reflect.DeepEqual(got.List, want.List) {
		b.t.Errorf("ACT-R12 %s, %s accepts %+v, %v; want %+v", what, form, got, err, want)
	}
	if f, err := b.GetForm(form); err != nil || f.Trap != trap {
		b.t.Errorf("ACT-R13 %s, the trap of %s is %q, %v; want %q", what, form, f.Trap, err, trap)
	}
}

func TestAFormAcceptsWhatWasChosenForItAlone(t *testing.T) { // ACT-R12, ACT-R13
	t.Parallel()
	b := inMemoryBox(t)
	b.accepts("before anybody chose", "f1", rulesOf(true), "_honeypot")
	b.must(b.SaveFields("f1", quote, "website"))
	b.accepts("chosen", "f1", quote, "website")
	b.accepts("chosen for another", "f2", rulesOf(true), "_honeypot")
	b.must(b.SaveFields("f2", quote, "_honeypot"))
	b.must(b.SaveFields("f1", turned, "website"))
	b.accepts("in another order, with other kinds", "f1", turned, "website")
	b.accepts("when another was changed", "f2", quote, "_honeypot")
	any := turned
	any.Any = true
	b.must(b.SaveFields("f1", any, "website"))
	b.accepts("any field again, and the list is kept", "f1", any, "website")

	forms, err := b.Forms(access.AllForms())
	b.must(err)
	for _, f := range forms {
		if want := map[string]string{"f1": "website", "f2": "_honeypot"}[f.ID]; f.Trap != want {
			t.Errorf("ACT-R13 in the list of forms the trap of %s is %q, want %q", f.ID, f.Trap, want)
		}
	}

	b.must(b.DeleteForm("f1"))
	if _, err := b.FieldRules("f1"); !errors.Is(err, ErrNotFound) {
		t.Errorf("ACT-R12 of a form that is deleted: %v, want that it is not there", err)
	}
	if err := b.SaveFields("f1", quote, "website"); !errors.Is(err, ErrNotFound) {
		t.Errorf("ACT-R12 saved for a form that is deleted: %v, want that it is not there", err)
	}
	b.must(b.CreateForm(Form{ID: "f1", Name: "Another"}))
	b.accepts("one with the id of a deleted one", "f1", rulesOf(true), "_honeypot")
	b.accepts("when another was deleted", "f2", quote, "_honeypot")
}

// TestRulesThatAreNotWholeAreAnError: they are never read as if any field were accepted, and never
// as fewer than were chosen.
func TestRulesThatAreNotWholeAreAnError(t *testing.T) { // ACT-R12, design E46
	t.Parallel()
	b, _ := inFile(t)
	b.must(b.SaveFields("f1", quote, "_honeypot"))
	kept := dbfail.Keep(t, b.DB())
	for _, damage := range []string{
		"UPDATE form_fields SET kind = 'zz' WHERE name = 'email'",
		"UPDATE form_fields SET kind = '' WHERE name = 'email'",
		"UPDATE form_fields SET required = 'zz' WHERE name = 'email'",
		"UPDATE form_fields SET name = x'00ff' WHERE name = 'email'",
		"UPDATE forms SET chosen_fields = 'zz' WHERE id = 'f1'",
		"DELETE FROM form_fields", // only the chosen ones, and none is left
		"ALTER TABLE form_fields RENAME TO zz_away",
	} {
		b.must2("PRAGMA ignore_check_constraints = ON")
		b.must2(damage)
		if got, err := b.FieldRules("f1"); err == nil || errors.Is(err, ErrNotFound) || got.Any {
			t.Errorf("ACT-R12 after %s it accepts %+v, %v; want an error that is no 'not found'", damage, got, err)
		}
		if damage[:5] != "ALTER" { // which is the last
			kept.Back()
		}
	}
}

// TestTwoWhoSaveTheFieldsAtOnce: the last one saved stands whole, and nobody reads half of one.
func TestTwoWhoSaveTheFieldsAtOnce(t *testing.T) { // ACT-AC23, ACT-R12
	t.Parallel()
	b, path := inFile(t)
	is := func() string {
		rules, err := b.FieldRules("f1")
		if err != nil {
			return err.Error()
		}
		return fmt.Sprintf("%+v", rules)
	}
	one, other := fmt.Sprintf("%+v", quote), fmt.Sprintf("%+v", turned)
	for range 10 {
		for _, err := range dbfail.Together(t, b.Store, func() *Store { return openWork(t, path) },
			func(s *Store) error { return s.SaveFields("f1", quote, "one") }, func(s *Store) error { return s.SaveFields("f1", turned, "other") }) {
			b.must(err)
		}
		f, err := b.GetForm("f1")
		b.must(err)
		if got := is(); got != map[string]string{"one": one, "other": other}[f.Trap] {
			t.Fatalf("ACT-AC23 of two who saved, the trap of %q stands with %s", f.Trap, got)
		}
	}

	var saving sync.WaitGroup
	saving.Go(func() {
		for i := range 200 {
			if err := b.SaveFields("f1", []fields.Rules{quote, turned}[i%2], "one"); err != nil {
				t.Error(err)
			}
		}
	})
	for range 200 {
		if got := is(); got != one && got != other {
			t.Errorf("ACT-R12 while it is saved it accepts %s, which nobody chose", got)
			break
		}
	}
	saving.Wait()
}

// TestAnOlderFileAcceptsAnyField: one that was made before there was a choice, and is opened now.
func TestAnOlderFileAcceptsAnyField(t *testing.T) { // ACT-R12, design §2
	t.Parallel()
	path := filepath.Join(t.TempDir(), "old.db")
	b := newBox(t, path)
	b.must(b.SaveFields("f1", quote, "website"))
	for _, back := range []string{"DROP TABLE form_fields", "ALTER TABLE forms DROP COLUMN chosen_fields", "ALTER TABLE forms DROP COLUMN trap"} {
		b.must2(back)
	}
	b.must(b.Close())
	old := &box{Store: openWork(t, path), t: t, now: noon}
	old.accepts("in an older file", "f1", rulesOf(true), "_honeypot")
	old.must(old.SaveFields("f1", quote, "website"))
	old.accepts("chosen in an older file", "f1", quote, "website")
}

// TestEachSectionIsSavedByItself.
func TestEachSectionIsSavedByItself(t *testing.T) { // ACT-AC52
	t.Parallel()
	b := inMemoryBox(t)
	b.must(b.SaveFields("f1", quote, "website"))
	form := func() Form {
		f, err := b.GetForm("f1")
		b.must(err)
		return f
	}
	want := form()
	for what, save := range map[string]func() error{
		"basics": func() error {
			want.Name, want.EmailTo = "New name", "ada@b.example"
			return b.SaveBasics("f1", "New name", "ada@b.example.")
		},
		"strictness": func() error { want.SpamThreshold = 4; return b.SaveStrictness("f1", 4) },
		"after a submit": func() error {
			want.Redirect, want.WebhookURL, want.WebhookFormat = "https://a.example/t", "https://a.example/h", "discord"
			return b.SaveAfterSubmit("f1", "https://a.example/t", "https://a.example/h", "discord")
		},
	} {
		b.must(save())
		if got := form(); got != want {
			t.Errorf("ACT-AC52 after %s the form is %+v, want %+v", what, got, want)
		}
	}
	b.accepts("after the other sections", "f1", quote, "website")
	for what, err := range map[string]error{
		"basics": b.SaveBasics("gone", "n", ""), "strictness": b.SaveStrictness("gone", 1), "after a submit": b.SaveAfterSubmit("gone", "", "", ""),
	} {
		if !errors.Is(err, ErrNotFound) {
			t.Errorf("ACT-AC52 %s of a form that is not there: %v", what, err)
		}
	}
}

// TestWhatCanNotBeSavedIsNotSaved, and what is refused is said.
func TestWhatCanNotBeSavedIsNotSaved(t *testing.T) { // ACT-AC23, ACT-R13
	t.Parallel()
	b, _ := inFile(t)
	b.must(b.SaveFields("f1", quote, "website"))
	message := func(id, data string, held bool) {
		b.must2(fmt.Sprintf("INSERT INTO submissions (id, form_id, data, is_held) VALUES ('%s', 'f1', '%s', %v)", id, data, held))
	}
	message("m1", `{" Company ":"Boxworks","empty":"\u00a0\n"}`, false)
	message("m2", `{"fax":"1"}`, true)
	for name, want := range map[string]bool{"company": true, "COMPANY": true, "empty": false, "fax": false, "gone": false} {
		if got, err := b.FieldFilledIn("f1", name); err != nil || got != want {
			t.Errorf("ACT-R13 %q filled in: %v, %v; want %v", name, got, err, want)
		}
	}
	twice := rulesOf(false, fields.Field{Name: "a", Kind: fields.Text}, fields.Field{Name: "A", Kind: fields.Text})
	for what, tc := range map[string]struct {
		rules fields.Rules
		trap  string
	}{
		"a name twice":                   {twice, "website"},
		"none":                           {rulesOf(false), "website"},
		"a trap that people filled in":   {quote, "Company"},
		"any, and such a trap":           {rulesOf(true), "company"},
		"a trap named like what is read": {quote, "_redirect"},
	} {
		var mistakes fields.Mistakes
		if err := b.SaveFields("f1", tc.rules, tc.trap); !errors.As(err, &mistakes) {
			t.Errorf("ACT-AC23 %s is saved: %v", what, err)
		}
		b.accepts(what, "f1", quote, "website")
	}
	b.must(b.SaveFields("f1", rulesOf(true, twice.List...), " fax "))
	kept := quote
	kept.Any = true
	b.accepts("any field, with a mistake in the rows", "f1", kept, "fax")
	b.must(b.SaveFields("f1", rulesOf(false, fields.Field{Name: " size ", Kind: fields.Number}), "fax"))
	b.accepts("a name with blanks", "f1", rulesOf(false, fields.Field{Name: "size", Kind: fields.Number}), "fax")
	// Under the trap that it has nothing is held against it, also after such a message was let in.
	b.must2("UPDATE submissions SET is_held = 0 WHERE id = 'm2'")
	b.must(b.SaveFields("f1", quote, "fax"))
}

func TestWhatTheLastAcceptedMessageLacks(t *testing.T) { // ACT-AC25, design E49
	t.Parallel()
	b, _ := inFile(t)
	lacks := func(what string, want ...string) {
		t.Helper()
		if got, err := b.LackedByLast("f1"); err != nil || !slices.Equal(got, want) {
			t.Errorf("ACT-AC25 %s: %q, %v; want %q", what, got, err, want)
		}
	}
	b.must(b.SaveFields("f1", quote, "website"))
	lacks("without a message")
	for i, m := range []struct {
		data string
		held int
	}{{`{"name":"a","email":"a@b.example"}`, 0}, {`{"NAME":"a"}`, 0}, {`{}`, 1}} {
		b.must2(fmt.Sprintf("INSERT INTO submissions (id, form_id, data, is_held, created_at) VALUES ('m%d', 'f1', '%s', %d, '2027-01-0%d 00:00:00')", i, m.data, m.held, i+1))
	}
	lacks("the last one that is in", "email")
	if _, err := b.LackedByLast("gone"); !errors.Is(err, ErrNotFound) {
		t.Errorf("ACT-AC25 of a form that is not there: %v", err)
	}
}
