package hosted_test

import (
	"context"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// What a look at Stripe does with a subscription of an organization that was deleted
// (design, E23). The look itself is tested in look_odd_test.go and removing_test.go.

// ofNobody is a subscription as a look would find it, for organization n.
func (s *shop) ofNobody(n int, id string) pay.Subscription {
	return pay.Subscription{ID: id, Organization: s.ids[n], State: pay.Active}
}

func TestASubscriptionForNobodyIsEndedAndToldOnce(t *testing.T) { // PAY-AC30, design E23
	t.Parallel()
	s, r := opensAt(t, 2, march)
	_, one := s.buys(0, "small")
	found := s.ofNobody(0, one)
	s.isDeleted(0)
	s.answers(func(string) error { return fmt.Errorf("zz the mail server is away") })
	s.must(r.EndForNobody(context.Background(), found))
	r.settled()
	s.is("design E23 it is", s.status(one), "canceled")
	r.stops()
	s.answers(nil)
	r = s.opens() // the next program tells what this one could not
	r.catchesUp()
	s.names("when the mail server is back", s.hasWritten("when the mail server is back", 1), one)
	s.must(r.EndForNobody(context.Background(), found))
	r.catchesUp()
	s.hasWritten("found once more", 1)
}

func TestNothingIsDoneForASubscriptionThatIsSomebodys(t *testing.T) { // design E18, E23
	t.Parallel()
	s, r := opensAt(t, 2, march)
	_, one := s.buys(0, "small")
	ended := s.ofNobody(1, one)
	ended.State = pay.Ended
	s.must(r.EndForNobody(context.Background(), s.ofNobody(0, one))) // it is there
	s.isGone(1)
	s.must(r.EndForNobody(context.Background(), s.ofNobody(1, one))) // nobody deleted it here
	s.isDeleted(1)
	s.must(r.EndForNobody(context.Background(), ended))
	r.settled()
	s.is("design E23 it is", s.status(one), "active")
	s.hasWritten("of one that is there, that nobody deleted, and that has ended", 0)
}

// TestWhatStripeDoesNotSayOfOneForNobody is no reason to end it or to write of it. Where Stripe is
// away that is said, so that it is asked again.
func TestWhatStripeDoesNotSayOfOneForNobody(t *testing.T) { // design E23, E2
	t.Parallel()
	s, r := opensAt(t, 1, march)
	_, one := s.buys(0, "small")
	found := s.ofNobody(0, one)
	s.isDeleted(0)
	s.must(r.EndForNobody(context.Background(), s.ofNobody(0, "sub_zzNoSuchOne")))
	mended := s.stripe.Breaks("* *", stripetest.Away)
	if err := r.EndForNobody(context.Background(), found); err == nil {
		t.Error("design E23 with Stripe away it is said to be done")
	}
	mended()
	r.catchesUp()
	s.is("design E23 it is", s.status(one), "active")
	s.hasWritten("of one that Stripe doesn't have, and of one that it said nothing of", 0)
	s.must(r.EndForNobody(context.Background(), found))
	r.settled()
	s.is("design E23 once Stripe answers it is", s.status(one), "canceled")
	s.names("once Stripe answers", s.hasWritten("once Stripe answers", 1), one)
}

// TestANoteForNobodyIsNotTakenForASecondSubscription: the news is looked at while the email about it
// has not gone out. It is told as what it is, and nothing is given back: it was paid before the deletion.
func TestANoteForNobodyIsNotTakenForASecondSubscription(t *testing.T) { // PAY-AC30, design E23
	t.Parallel()
	s, r := opensAt(t, 2, march)
	customer, one := s.buys(0, "small")
	found := s.ofNobody(0, one)
	s.isDeleted(0)
	var tries atomic.Int32
	s.answers(func(string) error { // the two tries before the news is looked at are refused
		if tries.Add(1) <= 2 {
			return fmt.Errorf("zz the mail server is away")
		}
		return nil
	})
	s.must(r.EndForNobody(context.Background(), found))
	r.catchesUp()
	r.catchesUp()
	s.names("once the mail server is back", s.hasWritten("once the mail server is back", 1), one)
	if is := s.money(customer); !strings.HasSuffix(is, " 0 back") {
		t.Errorf("design E23 there are %s, and what was paid before the deletion isn't given back by itself", is)
	}
}
