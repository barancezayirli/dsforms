package hosted

import (
	"context"
	"errors"
	"log"
	"slices"

	"github.com/barancezayirli/formward/internal/handler"
	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/service"
)

// A subscription of an organization that isn't there, and that nobody deleted here: an older
// copy of the service was put back, or somebody paid on a page that was still open (design, E23).
// It is ended, and whoever runs the service is told of it once, by its id at Stripe, to pay back
// what they see fit. Until they are told it is noted as news that nobody has looked at.

// EndForNobody is for a look at Stripe that found s: nothing happens where its organization is
// there or is being deleted, or where it has ended. It returns once it is noted and was tried;
// what failed is tried again by LookAtStripe.
func (b *Background) EndForNobody(ctx context.Context, s pay.Subscription) error {
	if s.State == pay.Ended || s.Organization == "" {
		return nil
	}
	switch there, err := b.isThere(s.Organization); {
	case err != nil:
		return err
	case there:
		return nil
	}
	err := b.o.Main.NoteNews(pay.News{ID: "nobody:" + s.ID, Kind: "paid for nobody", About: pay.ASubscriptionForNobody,
		Subscription: s.ID, At: b.now()})
	if err != nil {
		return err
	}
	b.endForNobody(ctx)
	return nil
}

// isThere says whether an organization is there, also one that is being deleted.
func (b *Background) isThere(organization string) (bool, error) {
	if _, err := b.o.Main.Organization(organization); !errors.Is(err, service.ErrNotFound) {
		return err == nil, err
	}
	all, err := b.o.Main.BeingDeleted()
	if err != nil {
		return false, err
	}
	return slices.ContainsFunc(all, func(one service.Deleted) bool { return one.ID == organization }), nil
}

// endForNobody ends those that are noted and tells of them.
func (b *Background) endForNobody(ctx context.Context) {
	if b.o.Till == nil {
		return
	}
	select {
	case b.till.nobody <- struct{}{}:
	case <-b.o.Work.Stopping():
		return
	}
	defer func() { <-b.till.nobody }()
	all, err := b.o.Main.NewsToLookAt(pay.ASubscriptionForNobody)
	if err != nil {
		log.Printf("Stripe: %v", err)
		return
	}
	for _, one := range all {
		if ctx.Err() != nil {
			return
		}
		err := b.endSubscription(ctx, one.ID, one.Subscription)
		if err == nil {
			err = b.tellOfNobody(one.Subscription)
		}
		b.say("Stripe: subscription "+one.Subscription+" pays for no organization", "", err)
		if err != nil {
			continue
		}
		if err := b.o.Main.NewsLookedAt(one.ID); err != nil {
			log.Printf("Stripe: %v", err)
		}
	}
}

func (b *Background) tellOfNobody(subscription string) error {
	if b.o.Accounts == nil {
		log.Printf("Stripe: subscription %s paid for no organization and is ended; see there whether to pay it back", subscription)
		return nil
	}
	done := b.o.Work.Begin("email")
	defer done()
	err := b.o.Accounts.mail(b.o.Accounts.Contact, written("A payment for nobody", "A payment for nobody",
		"A subscription at Stripe paid for an organization that isn't there. It is ended now. Nothing was paid back: see in Stripe whether to do that.",
		"", "", "Its id at Stripe: "+subscription), "whoever runs the service")
	if handler.Unsure(err) { // it may have arrived, so it is not sent again
		return nil
	}
	return err
}
