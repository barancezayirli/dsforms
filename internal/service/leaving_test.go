package service_test

import (
	"testing"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/service"
)

// Whoever is out of an organization gets no new message of its forms (ORG-R9). Those stand in
// a file of the organization's own, so what is still to do there is noted with the removal.

func TestWhoeverIsOutIsNotedUntilTheFormsAreDone(t *testing.T) { // ORG-AC14
	t.Parallel()
	w := newWorld(t)
	ada, omar, mia := w.account("ada"), w.account("omar"), w.account("mia")
	id, other := w.organization("Boxworks", ada), w.organization("Other", omar)
	w.joins(id, ada, omar, service.Admin)
	w.joins(id, ada, mia, service.Member)
	w.joins(other, omar, mia, service.Member)
	are := func(what string, want ...string) {
		t.Helper()
		got, err := w.Leavers(id)
		w.must(err)
		if len(got)+len(want) > 0 {
			same(t, "ORG-AC14 "+what, got, want)
		}
		rest, err := w.Leavers(other)
		w.must(err)
		same(t, "ORG-AC14 "+what+", of the other organization", len(rest), 0)
	}
	are("with everybody there")
	w.must(w.SetRole(id, mia.ID, service.Admin, ada.ID))
	are("with another role")
	is(t, "ORG-AC13 the last owner leaves", w.RemoveMember(id, ada.ID, ada.ID), service.ErrLastOwner)
	are("after a refusal")

	w.must(w.RemoveMember(id, omar.ID, ada.ID))
	are("after one was removed", "omar@x.example")
	w.must(w.RemoveMember(id, mia.ID, mia.ID))
	are("after one left", "mia@x.example", "omar@x.example")

	// The address that stands on the forms is the one they had here.
	w.emailBecomes(omar, "omar.new@x.example")
	are("with another email since", "mia@x.example", "omar@x.example")
	w.must(w.LeaverDone(other, "omar@x.example"))
	are("after it was done somewhere else", "mia@x.example", "omar@x.example")
	w.must(w.LeaverDone(id, "OMAR@x.example"))
	are("after one was done", "mia@x.example")
	w.must(w.LeaverDone(id, "omar@x.example"))
	are("done twice", "mia@x.example")

	// Whoever is back gets the messages again.
	w.joins(id, ada, mia, service.Member)
	are("after she is back")
	w.must(w.RemoveMember(id, mia.ID, ada.ID))
	are("and out once more", "mia@x.example")
}

// TestAnyWayBackEndsTheNote: also with a new account for the address.
func TestAnyWayBackEndsTheNote(t *testing.T) { // ORG-AC14, ORG-AC11
	t.Parallel()
	w := newWorld(t)
	ada, mia := w.account("ada"), w.account("mia")
	id := w.organization("Boxworks", ada)
	w.joins(id, ada, mia, service.Member)
	leavers := func(what string, want int) {
		t.Helper()
		got, err := w.Leavers(id)
		w.must(err)
		same(t, "ORG-AC14 who is out "+what, len(got), want)
	}
	w.must(w.RemoveMember(id, mia.ID, ada.ID))
	leavers("after the removal", 1)
	_, made, err := w.CreateInvite(w.asked(id, ada, "MIA@x.example", service.Member))
	w.must(err)
	leavers("while an invite waits", 1)
	_, err = w.JoinInvited(made.ID, mia.ID)
	w.must(err)
	leavers("after she joined by the menu", 0)

	w.must(w.RemoveMember(id, mia.ID, ada.ID))
	w.must(w.DeleteUser(mia.ID))
	raw := w.invites(id, ada, "mia@x.example", service.Member)
	leavers("after her account went too", 1)
	_, _, err = w.JoinAnew(raw, hers, "2027-04")
	w.must(err)
	leavers("after she joined with a new account", 0)
}

// TestTheNoteIsMadeInTheSameWrite: when the program dies between the two databases, what is
// left to do can be found, and is found for nobody who is still there.
func TestTheNoteIsMadeInTheSameWrite(t *testing.T) { // ORG-AC14, ORG-AC13
	t.Parallel()
	for range 5 {
		w := newWorld(t)
		ada, omar := w.account("ada"), w.account("omar")
		id := w.organization("Boxworks", ada)
		w.joins(id, ada, omar, service.Owner)
		leaves := func(who access.User) func(m *service.Main) error {
			return func(m *service.Main) error { return m.RemoveMember(id, who.ID, who.ID) }
		}
		oneOf(t, "ORG-AC13 both leave", w.atOnce(leaves(ada), leaves(omar)), service.ErrLastOwner)
		got, err := w.Leavers(id)
		w.must(err)
		want := []string{"omar@x.example"}
		if w.people(id) == "omar=owner" {
			want = []string{"ada@x.example"}
		}
		same(t, "ORG-AC14 who is noted, with "+w.people(id), got, want)
		if _, err := w.DB().Exec("DELETE FROM organizations WHERE id = ?", id); err != nil {
			t.Errorf("ORG-R9 an organization with a note can't be deleted: %v", err)
		}
	}
}
