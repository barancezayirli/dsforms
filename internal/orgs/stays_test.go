package orgs_test

import (
	"testing"

	"github.com/barancezayirli/formward/internal/orgs"
)

// TestWhatStaysHasOnePlaceOfTheWorkBehind: an organization whose list of emails is being sent
// stays busy long after it was opened. Of the places of the work behind such ones have one at a
// time, so that the others stay for what is soon done.
func TestWhatStaysHasOnePlaceOfTheWorkBehind(t *testing.T) { // ORG-AC30, E12
	t.Parallel()
	w, _ := full(t, 1, 1, 3)
	list := newGate()
	w.must(ends(t, "what begins a sending", begin(func() error {
		return w.UseToStay(t.Context(), "b1", func(o *orgs.Org) error {
			o.Work.Go("email", list.wait)
			return nil
		})
	})))
	happens(t, "what it began", list.came)
	next := w.stays(w.UseToStay, "b2")
	next.waits(t, "while one that stays has its place")
	for _, id := range []string{"b3", "b4"} {
		other := w.stays(w.UseBehind, id)
		happens(t, "other work behind to get in", other.in)
		other.ends(t)
	}
	close(list.open)
	happens(t, "the next that stays to have the place", next.in)
}

// TestThePlaceIsGivenBackWhenTheLastRunEnds: an organization that other work holds open for long,
// such as an export, gives up the place as soon as its run is over.
func TestThePlaceIsGivenBackWhenTheLastRunEnds(t *testing.T) { // ORG-AC30, E12
	t.Parallel()
	w, _ := full(t, 1, 1, 2)
	export := w.stays(w.UseBehind, "b1")
	happens(t, "the export to get in", export.in)
	run := newGate()
	over := begin(func() error {
		return w.UseToStay(t.Context(), "b1", func(o *orgs.Org) error {
			o.WaitToStay(t.Context())
			run.wait()
			return nil
		})
	})
	happens(t, "the run to have the place", run.came)
	next := w.stays(w.UseToStay, "b2")
	next.waits(t, "while the run has the place")
	close(run.open)
	w.must(ends(t, "the run", over))
	happens(t, "the next that stays to have the place", next.in)
	next.ends(t)
	export.ends(t)
}
