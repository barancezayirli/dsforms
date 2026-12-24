package service_test

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/underway"
)

// What is noted beside a request is gathered for the whole service: while the main database has
// no turn to give, one write waits, with the newest of every organization or person.

// TestTheTalliesOfManyWaitAsOneWrite, and one of an organization that is gone keeps none out.
func TestTheTalliesOfManyWaitAsOneWrite(t *testing.T) { // ORG-AC30, ORG-R12, E4
	t.Parallel()
	if !ownprocess.Is(t) { // the log is one for the whole process
		return
	}
	w := newWorld(t)
	w.Work = new(underway.Work)
	const month, before = "2027-03", "2027-02"
	var ids []string
	for n := range 12 {
		name := fmt.Sprint("nr", n)
		ids = append(ids, w.organization(name, w.account(name)))
	}
	w.must(w.CopyTally(ids[0], month, service.Tally{Accepted: 1}))
	said := ownprocess.LogOf(t)

	letGo := dbfail.HoldTurn(t, filepath.Join(w.dir, "service.db"))
	for count := 1; count <= 20; count++ {
		for n, id := range append(ids[:6:6], append([]string{"zz-gone"}, ids[6:]...)...) {
			w.CopyTallyLater(id, month, service.Tally{Accepted: count * 10, Held: n})
		}
	}
	w.CopyTallyLater(ids[3], before, service.Tally{Accepted: 7}) // another month of one of them
	if n := w.left(); n != 1 {
		t.Errorf("ORG-AC30 after 261 tallies of 12 organizations %d writes are under way, want one", n)
	}
	letGo()
	w.settles()

	for n, id := range ids {
		if n >= 6 {
			n++ // the one that is gone was between them
		}
		got, err := w.Tally(id, month)
		w.must(err)
		if want := (service.Tally{Accepted: 200, Held: n}); got != want {
			t.Errorf("ORG-R12 organization %s has the tally %+v, want %+v", id, got, want)
		}
	}
	if got, err := w.Tally(ids[3], before); err != nil || got != (service.Tally{Accepted: 7}) {
		t.Errorf("ORG-R12 of the month before it has %+v, %v", got, err)
	}
	if got := said.String(); !strings.Contains(got, "zz-gone") || strings.Contains(got, ids[0]) {
		t.Errorf("E4 the log says %q, want it to name the one that is gone and no other", got)
	}
}

// TestATallyThatGotNoTurnKeepsNoLaterOneOut: what is lost then comes with the next message of
// the organization, or with the round.
func TestATallyThatGotNoTurnKeepsNoLaterOneOut(t *testing.T) { // ORG-AC30, E15
	t.Parallel()
	if !ownprocess.Is(t) { // the log is one for the whole process
		return
	}
	w := newWorld(t)
	w.Work = new(underway.Work)
	id, other := w.organization("One", w.account("one")), w.organization("Other", w.account("other"))
	said := ownprocess.LogOf(t)
	dbfail.Watch(t, w.DB()).During(func(int) bool { return true }, func() {
		w.CopyTallyLater(id, "2027-03", service.Tally{Accepted: 1})
		w.settles()
	})
	if !strings.Contains(said.String(), dbfail.Word) {
		t.Errorf("E15 the log says %q, want why nothing was written", said)
	}
	w.CopyTallyLater(other, "2027-03", service.Tally{Accepted: 2})
	w.CopyTallyLater(id, "2027-03", service.Tally{Accepted: 3})
	w.settles()
	for id, want := range map[string]int{id: 3, other: 2} {
		if got, err := w.Tally(id, "2027-03"); err != nil || got.Accepted != want {
			t.Errorf("E15 the next tally of %s is %+v, %v; want %d", id, got, err, want)
		}
	}
}

// TestTheLastUsesOfManyWaitAsOneWrite, and whoever is no member keeps none out.
func TestTheLastUsesOfManyWaitAsOneWrite(t *testing.T) { // ORG-AC30, ORG-R2, E16
	t.Parallel()
	w, mia, first, second, third := inBoth(t)
	w.Work = new(underway.Work)
	w.must(w.SetLastUsed(first, mia))
	jon := w.account("jon")
	of := map[string]string{mia: third}
	for name, id := range map[string]string{"omar": second, "eve": third} {
		who, err := w.GetUserByUsername(name + "@x.example")
		w.must(err)
		of[who.ID] = id
	}
	letGo := dbfail.HoldTurn(t, filepath.Join(w.dir, "service.db"))
	for range 20 {
		w.SetLastUsedLater(second, mia)
		w.SetLastUsedLater(second, jon.ID)
		for who, id := range of {
			w.SetLastUsedLater(id, who)
		}
	}
	if n := w.left(); n != 1 {
		t.Errorf("ORG-AC30 after 100 uses by four people %d writes are under way, want one", n)
	}
	letGo()
	w.settles()
	for who, id := range of {
		w.usedLast("after all of them", who, id)
	}
}
