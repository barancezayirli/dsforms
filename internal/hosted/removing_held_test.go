package hosted_test

import (
	"context"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/hosted"
	"github.com/barancezayirli/formward/internal/orgs"
	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// TestOneThatIsHeldHoldsUpNoOtherDeletion: somebody who is still in an organization, reading
// slowly, keeps its files, and the others that are being deleted are finished all the same.
func TestOneThatIsHeldHoldsUpNoOtherDeletion(t *testing.T) { // PAY-AC37, F7
	t.Parallel()
	f := newFolder(t, 2)
	r := f.starts(setup{})
	for n, id := range f.ids {
		if err := r.base.DeleteOrganization(id, called(n), f.ada); err != nil {
			t.Fatal(err)
		}
	}
	all, err := r.base.BeingDeleted()
	if err != nil || len(all) != 2 {
		t.Fatalf("there are %v, %v", all, err)
	}
	in, leaves, left := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	go func() {
		left <- r.orgs.UseBehind(context.Background(), all[0].ID, func(*orgs.Org) error {
			close(in)
			<-leaves
			return nil
		})
	}()
	support.Within(t, support.Hangs, in, "the one who is in the first")
	// One pass alone, a night's: the start makes two, and the second would hide a wait.
	night := make(chan struct{})
	go func() {
		defer close(night)
		r.Round(context.Background())
	}()
	deadline := time.Now().Add(support.Hangs)
	for {
		now, err := r.base.BeingDeleted()
		if err != nil {
			t.Fatal(err)
		}
		if len(now) == 1 && now[0].ID == all[0].ID {
			break
		}
		if time.Now().After(deadline) {
			t.Errorf("PAY-AC37 behind the one that is held there are still %v", now)
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	close(leaves)
	if err := support.Within(t, support.Hangs, left, "their leaving"); err != nil {
		t.Fatal(err)
	}
	support.Within(t, support.Hangs, night, "the end of the night")
	r.settled()
	if now, err := r.base.BeingDeleted(); err != nil || len(now) != 0 {
		t.Errorf("PAY-AC37 once they have left there is still %v, %v", now, err)
	}
}

// TestAPlanThatIsOverIsNotSaidToRunOn: a cancelled plan is over here from 00:00 of the 1st, ten
// hours before Stripe ends it. The question doesn't say that a paid month goes with the
// organization, and it is deleted at once.
func TestAPlanThatIsOverIsNotSaidToRunOn(t *testing.T) { // PAY-AC36, design E7
	t.Parallel()
	s, r := opensAt(t, 2, march)
	_, one := s.buys(0, "small")
	s.cancelsIt(one)
	s.hears(r)
	r.catchesUp()
	s.at(time.Date(march.Year(), march.Month()+1, 1, 0, 30, 0, 0, time.UTC))
	s.is("Stripe has it still as", s.status(one), "active")
	c := s.closes(r)
	if a := c.question(0); a.code != http.StatusOK || !a.says(noWayBack) || a.says(restIsGone) {
		t.Errorf("PAY-AC36 the question is answered %d: %s", a.code, a.words)
	}
	if a := c.readsAfter("over since midnight", c.presses(0, called(0))); !a.says(called(0) + " is deleted") {
		t.Errorf("PAY-AC36 the page after it reads %s", a.words)
	}
}

// heldAtThePage is a Stripe that keeps the first press waiting for its payment page.
type heldAtThePage struct {
	hosted.Till
	met  atomic.Bool
	goOn chan struct{}
}

func (h *heldAtThePage) Checkout(ctx context.Context, key string, order pay.Order) (pay.Page, error) {
	if h.met.CompareAndSwap(false, true) {
		<-h.goOn
	}
	return h.Till.Checkout(ctx, key, order)
}

// TestTheClosingWaitsForAPressThatIsAtThePage: else the press would open a page after the closing,
// for an organization that is gone.
func TestTheClosingWaitsForAPressThatIsAtThePage(t *testing.T) { // PAY-AC37, design E18
	t.Parallel()
	atTheTill(t, func(t *testing.T, b *buyer) {
		b.r.stops()
		held := &heldAtThePage{Till: b.client, goOn: make(chan struct{})}
		b.r = b.starts(setup{till: held, polls: day, clock: time.Now})
		pressed := make(chan struct{})
		go func() {
			defer close(pressed)
			if g := b.goesOn(ada, "small"); g.code != http.StatusNotFound {
				b.t.Errorf("PAY-AC37 a press while it is deleted is answered %d, to %q, want as where nothing is", g.code, g.to)
			}
		}()
		support.Passes(time.Second)
		b.must(b.r.deletes(0))
		support.Passes(time.Second)
		if all, err := b.r.base.BeingDeleted(); err != nil || len(all) != 1 {
			t.Errorf("PAY-AC37 with a press at the page %d deletions are, want 1: %v", len(all), err)
		}
		close(held.goOn)
		<-pressed
		b.r.settled()
		b.onlyOpen("once it is deleted", "")
		b.nothingOf("once it is deleted", 0)
	})
}

// TestWithoutStripeAnOpenPageIsWaitedFor: nobody can close it then, so the organization stays
// until the page has run out by itself.
func TestWithoutStripeAnOpenPageIsWaitedFor(t *testing.T) { // PAY-AC37, PAY-R4
	t.Parallel()
	s, pages, _ := onThePage(t)
	r := s.starts(setup{})
	s.must(r.deletes(0))
	r.settled()
	if all, err := r.base.BeingDeleted(); err != nil || len(all) != 1 {
		t.Errorf("PAY-AC37 with the page open %d deletions are, want 1: %v", len(all), err)
	}
	s.at(pages[0].Until.Add(time.Hour))
	r.round()
	r.settled()
	s.nothingOf("once the page has run out", 0)
}
