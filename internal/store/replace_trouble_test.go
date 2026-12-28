package store

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/sqlfile"
)

// An organization is put back from a copy, and something fails on the way. What was there stays
// there, whole: nobody has another copy of it. The command is in internal/backup.

// filled is a database of an organization with something of its own in every table, and its path.
func filled(t *testing.T, name string) (*Store, string) {
	t.Helper()
	b, path := inFile(t)
	b.must(b.UpdateForm(Form{ID: "f1", Name: name, EmailTo: "gone@example.com"}))
	b.comes("m-"+name, 100)
	b.spam("h-"+name, 100)
	b.joins("p-"+name, 100)
	_, err := b.AddFilterRule("block", "domain", name+".example", "")
	b.must(err)
	_, err = b.BroadcastToWaitlist(Broadcast{ID: "b-" + name, WaitlistID: "w1", Subject: name, Body: "Soon."}, nil)
	b.must(err)
	return b.Store, path
}

func TestARestoreThatFailsHalfWayChangesNothing(t *testing.T) { // ORG-AC31, T15-AC2
	t.Parallel()
	mine, _ := filled(t, "mine")
	_, given := filled(t, "given")
	r := Restoring{Store: mine}
	free := func() error { return nil }
	also := Replacement{Stop: []string{"gone@example.com"}, Mark: 7, Months: []Month{{Month: "2026-01", Tally: Tally{Accepted: 3}}}}
	all := map[string]dbfail.Method[Restoring]{
		"putting a copy in": {Writes: true, Ask: func(r Restoring) error {
			holds, err := r.Replace(given, free, func(_, _ []Named) (Replacement, error) { return also, nil })
			if err != nil && holds != (Holds{}) {
				t.Errorf("ORG-AC31 it says %v, and that it holds %+v", err, holds)
			}
			return err
		}},
		"what goes with it": {Writes: true, Ask: func(r Restoring) error { return r.Also(also) }},
	}
	if half := dbfail.Half(t, mine.DB(), r, all); half < 8 {
		t.Errorf("ORG-AC31 there are %d second tables, so this tests little of it", half)
	}
}

// TestARestoreThatIsRefusedBeforeItBeginsTakesNothingOut: by whoever has to make room for it, and
// by a file that is no database of an organization.
func TestARestoreThatIsRefusedBeforeItBeginsTakesNothingOut(t *testing.T) { // ORG-AC31, T15-AC2
	t.Parallel()
	mine, _ := filled(t, "mine")
	_, given := filled(t, "given")
	r := Restoring{Store: mine}
	kept := dbfail.Keep(t, mine.DB())
	refused, asked := errors.New("zz no"), 0
	none := func(_, _ []Named) (Replacement, error) { asked++; return Replacement{}, nil }
	if _, err := r.Replace(given, func() error { return refused }, none); !errors.Is(err, refused) || asked != 0 {
		t.Errorf("ORG-AC31 refused before, it says %v, and the rest was asked %d times", err, asked)
	}
	folder := t.TempDir()
	letter := filepath.Join(folder, "letter")
	if err := os.WriteFile(letter, []byte(strings.Repeat("Dear all, ", 900)), 0o600); err != nil {
		t.Fatal(err)
	}
	empty := filepath.Join(folder, "empty.db")
	if err := os.WriteFile(empty, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	r.Put = func(string) error { t.Error("ORG-AC31 what could not be made ready is put in"); return nil }
	for what, path := range map[string]string{"a letter": letter, "an empty file": empty, "a file that is not there": filepath.Join(folder, "gone.db")} {
		if _, err := r.Replace(path, func() error { return nil }, none); err == nil {
			t.Errorf("ORG-AC31 %s is put in", what)
		}
		if err := r.CopyFrom(path); !errors.Is(err, sqlfile.ErrNotMadeReady) {
			t.Errorf("ORG-AC31 %s is made ready: %v", what, err)
		}
	}
	for what, do := range map[string]func(string) error{"brought up to date": r.BringUpToDate, "found usable": r.Usable} {
		if err := do(letter); err == nil {
			t.Errorf("ORG-AC31 a letter is %s", what)
		}
	}
	if changed := kept.Changed(); changed != "" || asked != 0 {
		t.Errorf("ORG-AC31 it was refused each time, and the rest was asked %d times, and this changed:\n%s", asked, changed)
	}
}

// TestWhatARestoreAsksOfADatabaseThatIsClosedIsAnError, and not that nothing is there: whoever
// restores would take the forms of the organization for gone.
func TestWhatARestoreAsksOfADatabaseThatIsClosedIsAnError(t *testing.T) { // ORG-AC31, T15-AC2
	t.Parallel()
	mine, _ := filled(t, "mine")
	r := Restoring{Store: mine}
	if named, err := r.Named(); err != nil || len(named) != 4 {
		t.Fatalf("there are %v, %v", named, err)
	}
	if err := mine.Close(); err != nil {
		t.Fatal(err)
	}
	if mark, err := r.Mark(); err == nil {
		t.Errorf("ORG-AC31 its mark is %d", mark)
	}
	if named, err := r.Named(); err == nil {
		t.Errorf("ORG-AC31 there are %v", named)
	}
	if err := r.Also(Replacement{Mark: 9}); err == nil {
		t.Error("ORG-AC31 a write went well")
	}
}
