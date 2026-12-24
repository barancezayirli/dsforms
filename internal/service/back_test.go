package service_test

import (
	"testing"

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
