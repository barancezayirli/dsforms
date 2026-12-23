package hosted_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/barancezayirli/formward/internal/broadcaster"
	"github.com/barancezayirli/formward/internal/orgs"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/underway"
)

// asked is the store of a sender, with something done while its queue is asked.
type asked struct {
	broadcaster.Store
	meanwhile func()
}

func (a asked) NextPendingDeliveries(limit int) ([]store.Delivery, error) {
	all, err := a.Store.NextPendingDeliveries(limit)
	if a.meanwhile != nil {
		a.meanwhile()
	}
	return all, err
}

// TestTheNoteOfAnEmailThatIsBeingQueuedStays: a sender reads the note and finds nothing
// to send while the email is on its way into the queue. Taken then, the note would be gone
// for an email that a killed program leaves unsent.
func TestTheNoteOfAnEmailThatIsBeingQueuedStays(t *testing.T) { // ORG-AC30, E4
	t.Parallel()
	f := newFolder(t, 1)
	r := f.starts(setup{})
	stopped := new(underway.Work) // the sender does not run by itself
	stopped.Stop()
	r.must(r.orgs.Use(context.Background(), f.ids[0], func(o *orgs.Org) error {
		var meanwhile func()
		w := &broadcaster.Worker{Store: asked{o.Store, func() {
			if meanwhile != nil {
				meanwhile()
			}
		}}, Work: stopped}
		r.StartSender(o, w)
		asks := func() {
			_, err := w.Store.NextPendingDeliveries(1)
			r.must(err)
		}
		queued, done := make(chan struct{}), make(chan error)
		go func() {
			done <- r.Queue(o.ID, func() error {
				queued <- struct{}{}
				<-queued
				return nil
			})
		}()
		<-queued
		// It is queued after the sender asked, and before it takes the note.
		meanwhile = func() {
			meanwhile = nil
			queued <- struct{}{}
			r.must(<-done)
		}
		asks()
		f.is("ORG-AC30 queued while it was asked, noted are", f.noted(), "0")
		asks()
		f.is("ORG-AC30 asked with nothing on its way, noted are", f.noted(), "")
		return nil
	}))
}

// TestASenderThatIsBeingClosedTakesNoPlace: it asks its queue once more as its organization
// is closed. Counted then, it would be for good, and no other opened in its place.
func TestASenderThatIsBeingClosedTakesNoPlace(t *testing.T) { // ORG-AC30, E12
	t.Parallel()
	f := newFolder(t, 3)
	f.writes(2, 1)
	r := f.starts(setup{open: 4}) // two may be open for their emails
	for n := range 2 {
		r.must(r.orgs.Use(context.Background(), f.ids[n], func(o *orgs.Org) error {
			o.Work.Stop()
			r.settled()
			f.writes(n, 1)
			stopped := new(underway.Work)
			stopped.Stop()
			w := &broadcaster.Worker{Store: o.Store, Work: stopped}
			r.StartSender(o, w)
			r.settled()
			all, err := w.Store.NextPendingDeliveries(1)
			f.is("ORG-AC30 its queue has", fmt.Sprint(len(all)), "1")
			return err
		}))
	}
	f.due(night, 2)
	r.sends(1)
	f.hasTold("ORG-AC30 of the third", newsOf(2, 1)...)
}
