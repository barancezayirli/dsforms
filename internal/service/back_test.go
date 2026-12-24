package service_test

import (
	"testing"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/service"
)

// TestComingBackClearsNoOtherLeaversAddress: somebody who had an address first comes back after
// whoever had it next is out. It is the second one's, and no message goes there again.
func TestComingBackClearsNoOtherLeaversAddress(t *testing.T) { // ORG-AC14, S1
	t.Parallel()
	w := newWorld(t)
	ada, mia, jon := w.account("ada"), w.account("mia"), w.account("jon")
	id := w.organization("Boxworks", ada)
	w.joins(id, ada, mia, service.Member)
	w.joins(id, ada, jon, service.Member)
	w.must(w.moves(mia, "mia2"))
	w.must(w.moves(jon, "mia"))
	w.must(w.RemoveMember(id, jon.ID, jon.ID))
	w.must(w.RemoveMember(id, mia.ID, mia.ID))
	mia.Username = "mia2@x.example"
	w.joins(id, ada, mia, service.Member)
	w.out("after the first one is back", id, "jon mia")
}

// TestComingBackIsToOneOrganizationAlone: who is out of two and joins one again is still out of
// the other one, and what an address was in one says nothing of it in the other.
func TestComingBackIsToOneOrganizationAlone(t *testing.T) { // ORG-AC14, ORG-AC9, ORG-R9
	t.Parallel()
	for what, tc := range map[string]struct {
		before      func(w *world, one, other string, ada, mia, jon access.User) // Mia joins one then
		one, others string                                                       // whose addresses are left there
	}{
		"she is out of both": {func(w *world, one, other string, ada, mia, _ access.User) {
			for _, id := range []string{one, other} {
				w.joins(id, ada, mia, service.Member)
				w.must(w.RemoveMember(id, mia.ID, ada.ID))
			}
		}, "", "mia"},
		"her address there was his here": {func(w *world, one, other string, ada, mia, jon access.User) {
			w.joins(other, ada, mia, service.Member)
			w.must(w.moves(mia, "mia2"))
			w.must(w.RemoveMember(other, mia.ID, ada.ID))
			w.must(w.moves(jon, "mia"))
			jon.Username = "mia@x.example"
			w.joins(one, ada, jon, service.Member)
			w.must(w.moves(jon, "jon2"))
			w.must(w.RemoveMember(one, jon.ID, ada.ID))
		}, "jon2 mia", "mia mia2"},
		"who has her address now was only there": {func(w *world, one, other string, ada, mia, jon access.User) {
			w.joins(one, ada, mia, service.Member)
			w.must(w.RemoveMember(one, mia.ID, ada.ID))
			w.must(w.moves(mia, "mia2"))
			w.must(w.moves(jon, "mia"))
			jon.Username = "mia@x.example"
			w.joins(other, ada, jon, service.Member)
			w.must(w.RemoveMember(other, jon.ID, ada.ID))
		}, "", "mia"},
		"who has her address now is out here and still there": {func(w *world, one, other string, ada, mia, jon access.User) {
			w.joins(one, ada, mia, service.Member)
			w.joins(one, ada, jon, service.Member)
			w.joins(other, ada, jon, service.Member)
			w.must(w.moves(mia, "mia2"))
			w.must(w.moves(jon, "mia"))
			w.must(w.RemoveMember(one, jon.ID, ada.ID))
			w.must(w.RemoveMember(one, mia.ID, ada.ID))
		}, "jon mia", ""},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			ada, mia, jon := w.account("ada"), w.account("mia"), w.account("jon")
			one := w.organization("Boxworks", ada)
			w.must(w.PutOnPlan(one, big)) // or there could be no second one of hers
			other := w.organization("Other", ada)
			tc.before(w, one, other, ada, mia, jon)
			is, err := w.GetUserByID(mia.ID)
			w.must(err)
			w.joins(one, ada, is, service.Member)
			w.out("where she is back", one, tc.one)
			w.out("of the other organization", other, tc.others)
		})
	}
}
