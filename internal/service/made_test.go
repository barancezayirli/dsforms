package service_test

import (
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/underway"
)

// An organization stands here before its database is made. It is noted as one whose database
// is still to be made until that was opened, and only such a one is ever made anew.
func TestAnOrganizationIsNotedUntilItsDatabaseWasOpened(t *testing.T) { // ORG-AC13
	t.Parallel()
	w := newWorld(t)
	w.Work = new(underway.Work)
	ada, omar := w.account("ada"), w.account("omar")
	id := w.organization("Boxworks", ada)
	other := w.organization("Other", omar)
	toMake := func(what, id string, want bool) {
		t.Helper()
		o, err := w.Organization(id)
		w.must(err)
		if o.DatabaseToMake != want {
			t.Errorf("ORG-AC13 %s: to be made is %v, want %v", what, o.DatabaseToMake, want)
		}
	}
	toMake("as it was made", id, true)
	w.DatabaseMadeLater(id)
	w.settles()
	toMake("after it was opened", id, false)
	toMake("another", other, true)
}

// TestAMainDatabaseFromBeforeGetsTheColumn: what was there has its database, and keeps all
// that was stored of it.
func TestAMainDatabaseFromBeforeGetsTheColumn(t *testing.T) { // ORG-AC13, ORG-AC29
	t.Parallel()
	w := newWorld(t)
	ada := w.account("ada")
	id := w.organization("Boxworks", ada)
	before, err := w.Organization(id)
	w.must(err)
	w.must(w.Close())
	raw(t, mainFile(w.dir), "ALTER TABLE organizations DROP COLUMN to_make")
	w.Main = w.opened()
	after, err := w.Organization(id)
	w.must(err)
	before.DatabaseToMake = false
	same(t, "ORG-AC29 what was stored", after, before)
	same(t, "ORG-AC29 the people", w.people(id), "ada=owner")
	next := w.organization("Next", w.account("omar"))
	o, err := w.Organization(next)
	w.must(err)
	if !o.DatabaseToMake {
		t.Error("ORG-AC13 one made after that is not noted")
	}
}

// TestAMadeDatabaseThatCanNotBeNotedIsLogged: it stays noted, and the next opening tries again.
func TestAMadeDatabaseThatCanNotBeNotedIsLogged(t *testing.T) { // ORG-AC13, E15
	t.Parallel()
	if !ownprocess.Is(t) { // the log is one for the whole process
		return
	}
	w := newWorld(t)
	w.Work = new(underway.Work)
	id := w.organization("Boxworks", w.account("ada"))
	said := ownprocess.LogOf(t)
	_, err := w.DB().Exec("CREATE TRIGGER refuses BEFORE UPDATE ON organizations BEGIN SELECT RAISE(ABORT, 'no room'); END")
	w.must(err)
	w.DatabaseMadeLater(id)
	w.settles()
	if got := said.String(); !strings.Contains(got, "no room") || !strings.Contains(got, id) {
		t.Errorf("E15 the log says %q, want the reason and the organization", got)
	}
	o, err := w.Organization(id)
	w.must(err)
	if !o.DatabaseToMake {
		t.Error("ORG-AC13 it is noted as made")
	}
}
