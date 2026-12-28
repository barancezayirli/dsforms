package hosted_test

import (
	"context"
	"testing"

	"github.com/barancezayirli/formward/internal/broadcaster"
	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/orgs"
)

// TestASenderWithNothingToSendLeavesTheMainDatabaseAlone: every open organization looks every few
// seconds. Once it is seen that there is no note of it, only an email that is queued makes one,
// and until then a look asks the main database nothing.
func TestASenderWithNothingToSendLeavesTheMainDatabaseAlone(t *testing.T) { // ORG-AC30, E12
	t.Parallel()
	f := newFolder(t, 1)
	// A note of an email that was never put into the queue: a killed program leaves one.
	f.due(night, 0)
	r := f.starts(setup{still: true})
	r.must(r.orgs.Use(context.Background(), f.ids[0], func(o *orgs.Org) error {
		w := &broadcaster.Worker{Store: o.Store, Work: stopped()}
		r.StartSender(o, w)
		main := dbfail.Watch(t, r.base.DB())
		asked := func(looks int) int {
			return main.During(func(int) bool { return false }, func() {
				for range looks {
					_, err := w.Store.NextPendingDeliveries(1)
					r.must(err)
				}
			})
		}
		if n := asked(1); n == 0 {
			t.Fatal("the first look asked the main database nothing, so this tests nothing")
		}
		f.is("ORG-AC30 with nothing to send, noted are", f.noted(), "")
		_ = asked(1) // finds that there is no note
		if n := asked(5); n != 0 {
			t.Errorf("ORG-AC30 five looks with nothing to send asked the main database %d times, want none", n)
		}

		r.must(r.Queue(o.ID, func() error { return nil }))
		f.is("queued, noted are", f.noted(), "0")
		if n := asked(1); n == 0 {
			t.Error("E4 after an email was queued the main database is not asked for its note")
		}
		f.is("E4 looked at with nothing left, noted are", f.noted(), "")
		return nil
	}))
}
