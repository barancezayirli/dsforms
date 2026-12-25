package service_test

import (
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/service"
)

// inBoth is one person in three organizations, the first of which she made.
func inBoth(t *testing.T) (w *world, mia string, first, second, third string) {
	t.Helper()
	w = newWorld(t)
	ada, omar, eve, his := w.account("ada"), w.account("omar"), w.account("eve"), w.account("mia")
	first = w.organization("First", his)
	second, third = w.organization("Second", omar), w.organization("Third", eve)
	w.organization("Another", ada)
	w.now = w.now.Add(time.Hour)
	w.joins(second, omar, his, service.Member)
	w.now = w.now.Add(time.Hour)
	w.joins(third, eve, his, service.Admin)
	return w, his.ID, first, second, third
}

func (w *world) usedLast(what, who, want string) {
	w.t.Helper()
	got, err := w.LastUsed(who)
	if err != nil || got != want {
		w.t.Errorf("E16 %s: the one used last is %q, %v; want %q", what, got, err, want)
	}
}

func TestTheOrganizationSomebodyUsedLastIsKept(t *testing.T) { // ORG-R2, E16
	t.Parallel()
	w, mia, first, second, third := inBoth(t)
	// All in one second of the clock, which is what tells them apart least.
	for _, id := range []string{second, third, first, third, second, second, first} {
		w.must(w.SetLastUsed(id, mia))
		w.usedLast("just used", mia, id)
	}
	w.must(w.SetLastUsed(second, mia))
	if other := w.opened(); other != nil {
		if got, err := other.LastUsed(mia); err != nil || got != second {
			t.Errorf("E16 after a new start it is %q, %v; want %q", got, err, second)
		}
	}
}

// TestEachPersonHasAnOrganizationTheyUsedLast: it is hers, and not the organization's.
func TestEachPersonHasAnOrganizationTheyUsedLast(t *testing.T) { // ORG-R2
	t.Parallel()
	w := newWorld(t)
	ada, omar := w.account("ada"), w.account("omar")
	hers, his := w.organization("Hers", ada), w.organization("His", omar)
	w.joins(hers, ada, omar, service.Member)
	w.joins(his, omar, ada, service.Member)
	w.must(w.SetLastUsed(hers, omar.ID))
	w.must(w.SetLastUsed(his, ada.ID))
	w.usedLast("ada", ada.ID, his)
	w.usedLast("omar", omar.ID, hers)
}

func TestTheOneUsedLastIsOneTheyAreStillIn(t *testing.T) { // ORG-AC14, ORG-AC9
	t.Parallel()
	w, mia, first, second, third := inBoth(t)
	w.must(w.SetLastUsed(third, mia))
	w.must(w.SetLastUsed(second, mia))
	w.must(w.RemoveMember(second, mia, mia))
	w.usedLast("removed from the one used last", mia, third)
	w.must(w.RemoveMember(third, mia, mia))
	w.usedLast("removed from both", mia, first)
}

func TestWhoeverHasUsedNoneYetIsLedToOneOfTheirs(t *testing.T) { // ORG-R2
	t.Parallel()
	w, mia, first, second, third := inBoth(t)
	got, err := w.LastUsed(mia)
	if err != nil || got != first && got != second && got != third {
		t.Errorf("ORG-R2 whoever has used none yet is led to %q, %v; want one of theirs", got, err)
	}
	alone := w.account("jon")
	if got, err := w.LastUsed(alone.ID); got != "" {
		t.Errorf("ORG-AC9 whoever is in none is led to %q", got)
	} else {
		is(t, "ORG-R2 whoever is in none", err, service.ErrNotFound)
	}
	_, err = w.LastUsed("nobody")
	is(t, "ORG-R2 nobody", err, service.ErrNotFound)
}

func TestOnlyAMemberUsesAnOrganization(t *testing.T) { // ORG-AC9, ORG-AC14
	t.Parallel()
	w, mia, first, second, _ := inBoth(t)
	jon := w.account("jon")
	w.must(w.SetLastUsed(first, mia))
	w.must(w.RemoveMember(second, mia, mia))
	for what, tc := range map[string][2]string{
		"who was removed":       {second, mia},
		"who never was in it":   {first, jon.ID},
		"nobody":                {first, "nobody"},
		"in one that never was": {"never", mia},
	} {
		is(t, "ORG-AC9 it is used by "+what, w.SetLastUsed(tc[0], tc[1]), service.ErrNoMember)
	}
	w.usedLast("after it was refused for another", mia, first)
	if _, err := w.LastUsed(jon.ID); err == nil {
		t.Error("ORG-AC9 whoever is in none is led to one")
	}
	same(t, "ORG-AC9 the people", w.people(first), "mia=owner")
}
