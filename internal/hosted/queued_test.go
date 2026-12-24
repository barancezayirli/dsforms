package hosted_test

import (
	"context"
	"database/sql/driver"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"modernc.org/sqlite"

	"github.com/barancezayirli/formward/internal/broadcaster"
	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/orgs"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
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
	r := f.starts(setup{still: true}) // or the organization's own sender would take the note at times
	r.must(r.orgs.Use(context.Background(), f.ids[0], func(o *orgs.Org) error {
		var meanwhile func()
		w := &broadcaster.Worker{Store: asked{o.Store, func() {
			if meanwhile != nil {
				meanwhile()
			}
		}}, Work: stopped()}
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
			w := &broadcaster.Worker{Store: o.Store, Work: stopped()}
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

// TestWhoeverQueuesWaitsForTheNoteOnATestsClock: a sender reads the note from a database that
// takes a second, and an email is queued meanwhile. The clock of a test (synctest) goes on only
// while everybody waits for a channel or for the time, and not past a sync.Mutex: with one, every
// test here that has a slow database could stand still for good.
func TestWhoeverQueuesWaitsForTheNoteOnATestsClock(t *testing.T) { // ORG-AC30, decided for T13
	t.Parallel()
	still := time.AfterFunc(support.Hangs, func() {
		panic("ORG-AC30 the clock stands still: whoever queues waits for the note's lock, and that is no channel")
	})
	defer still.Stop()
	synctest.Test(t, func(t *testing.T) {
		f := newFolder(t, 1)
		r := f.starts(setup{still: true})
		r.must(r.orgs.Use(context.Background(), f.ids[0], func(o *orgs.Org) error {
			w := &broadcaster.Worker{Store: o.Store, Work: stopped()}
			r.StartSender(o, w)
			q, slow := dbfail.Watch(t, r.base.DB()), true
			q.During(func(int) bool {
				if slow {
					slow = false
					time.Sleep(time.Second)
				}
				return false
			}, func() {
				began := time.Now()
				var all sync.WaitGroup
				all.Go(func() {
					_, err := w.Store.NextPendingDeliveries(1)
					r.must(err)
				})
				time.Sleep(time.Second / 2) // the sender has the lock
				all.Go(func() { r.must(r.Queue(o.ID, func() error { return nil })) })
				all.Wait()
				if took := time.Since(began); slow || took < time.Second || took > time.Second+time.Millisecond {
					t.Errorf("both took %v, want the second that the database takes, or this tests nothing", took)
				}
			})
			f.is("ORG-AC30 queued after it was read, noted are", f.noted(), "0")
			return nil
		}))
	})
}

// whileNoted is done once, while a note is read of an organization that has one: SQL calls it
// for the row.
var whileNoted atomic.Pointer[func()]

func init() {
	sqlite.MustRegisterScalarFunction("zz_while_noted", 1, func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
		if do := whileNoted.Swap(nil); do != nil {
			(*do)()
		}
		return args[0], nil
	})
}

// TestTheLookOfOneSenderWaitsForNoOther: every open organization has a sender, which looks every
// few seconds, and one that is looking can't be closed. The main database is slow to say what is
// noted of one of them, and the look of another goes on. If they went one after another, those
// of a thousand would never end, and none of the thousand could be closed.
func TestTheLookOfOneSenderWaitsForNoOther(t *testing.T) { // ORG-AC30, E12
	f := newFolder(t, 2)
	f.writes(0, 1)
	f.due(night, 0)
	r := f.starts(setup{still: true})
	_, err := r.base.DB().Exec(`ALTER TABLE mail_due RENAME TO zz_mail_due;
		CREATE VIEW mail_due AS SELECT organization_id, due, zz_while_noted(note) AS note FROM zz_mail_due`)
	r.must(err)
	looks := func(n int, done chan<- error) {
		done <- r.orgs.Use(context.Background(), f.ids[n], func(o *orgs.Org) error {
			w := &broadcaster.Worker{Store: o.Store, Work: stopped()}
			r.StartSender(o, w)
			_, err := w.Store.NextPendingDeliveries(1)
			return err
		})
	}
	reads, goOn := make(chan struct{}), make(chan struct{})
	slow := func() { close(reads); <-goOn }
	whileNoted.Store(&slow)
	one, other := make(chan error, 1), make(chan error, 1)
	go looks(0, one)
	select {
	case <-reads:
	case <-time.After(20 * time.Second):
		t.Fatal("after 20 seconds nobody read the note, so this tests nothing")
	}
	go looks(1, other)
	select {
	case err := <-other:
		r.must(err)
	case <-time.After(10 * time.Second):
		t.Error("ORG-AC30 after 10 seconds the look of one organization still waits for that of another")
	}
	close(goOn)
	r.must(<-one)
}
