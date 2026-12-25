package hosted

import (
	"context"
	"errors"
	"fmt"
	"log"
	"slices"
	"time"

	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/service"
)

// askedWithin is how long Stripe has to say how a subscription stands, while whoever deletes
// waits for a page.
const askedWithin = 15 * time.Second

// Delete deletes an organization for good, for an owner who has typed its name (design, E18). It
// returns once nobody finds it any more. What is left is done behind, in this order: its
// subscription is ended at Stripe, its database is closed and deleted with its exports, and then
// what the main database has of it goes. Wherever that is cut off, a start and each night go on
// from there.
//
// Whether something is paid that goes on is asked of Stripe first, where it is a customer there:
// it may have been cancelled a moment ago. Where Stripe doesn't answer what is kept here counts.
// The errors are those of service.DeleteOrganization, and nothing is changed then.
func (b *Background) Delete(ctx context.Context, organization, typed, by string) error {
	b.askHowItStands(ctx, organization, by)
	if err := b.o.Main.DeleteOrganization(organization, typed, by); err != nil {
		return err
	}
	b.o.Work.Go("", func() { b.finishDeletions(untilStop{context.Background(), b.o.Work}) })
	return nil
}

// askHowItStands has Stripe asked, for whoever may delete: nobody else has it asked anything.
// Who may not is told so by the deleting, as is a failure to read who they are.
func (b *Background) askHowItStands(ctx context.Context, organization, by string) {
	if b.o.Till == nil {
		return
	}
	if role, err := b.o.Main.Role(organization, by); err != nil || !roles.As(role).Can(roles.DeleteOrganization) {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, askedWithin)
	defer cancel()
	if err := b.Look(ctx, organization); err != nil {
		log.Printf("deleting organization %s: how it stands at Stripe is not known: %s", organization, withoutPaths(err))
	}
}

// finishDeletions does what is left of each organization that is being deleted and that nobody
// here is at work on. One that fails is left for the next start or night, with a line in the log,
// and holds up no other.
func (b *Background) finishDeletions(ctx context.Context) {
	all, err := b.o.Main.BeingDeleted()
	if err != nil {
		log.Printf("deleting organizations: %s", withoutPaths(err))
		return
	}
	for _, one := range all {
		if ctx.Err() != nil {
			return
		}
		if !b.claimDeletion(one.ID) {
			continue
		}
		err := b.finishDeletion(ctx, one)
		b.mu.Lock()
		delete(b.deleting, one.ID)
		b.mu.Unlock()
		if err != nil && ctx.Err() == nil {
			log.Printf("deleting organization %s: %s; the next start or night goes on with it", one.ID, withoutPaths(err))
		}
	}
}

func (b *Background) claimDeletion(organization string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.deleting[organization] {
		return false
	}
	b.deleting[organization] = true
	return true
}

// finishDeletion does the steps after the first one. Each can be done twice.
func (b *Background) finishDeletion(ctx context.Context, one service.Deleted) error {
	if err := b.endAtStripe(ctx, one); err != nil {
		return err
	}
	if err := b.o.Orgs.Remove(one.ID); err != nil {
		return err
	}
	if b.o.Exports != nil {
		if err := b.o.Exports.Drop(one.ID); err != nil {
			return err
		}
	}
	return b.o.Main.OrganizationGone(one.ID)
}

// endAtStripe ends every subscription of an organization that is being deleted: the one that is
// kept here, and any that Stripe has for its customer and that isn't known here yet. A payment
// that was still to be made is not asked for any more.
func (b *Background) endAtStripe(ctx context.Context, one service.Deleted) error {
	if one.Customer == "" && one.Subscription == "" {
		return nil
	}
	if b.o.Till == nil {
		return errors.New("it has a subscription at Stripe, which can't be ended without Stripe")
	}
	var all []string
	if one.Subscription != "" {
		all = append(all, one.Subscription)
	}
	for after := ""; one.Customer != ""; {
		some, next, err := b.o.Till.Subscriptions(ctx, one.Customer, after)
		if err != nil {
			return err
		}
		for _, s := range some {
			if s.State != pay.Ended && !slices.Contains(all, s.ID) {
				all = append(all, s.ID)
			}
		}
		if after = next; after == "" {
			break
		}
	}
	for _, id := range all {
		if err := b.endSubscription(ctx, "delete-"+one.ID, id); err != nil {
			return err
		}
	}
	return nil
}

// endSubscription ends one now. One that Stripe has as ended is done, also one that never began
// and so can't be cancelled.
func (b *Background) endSubscription(ctx context.Context, key, subscription string) error {
	err := b.o.Till.EndNow(ctx, key, subscription)
	if err == nil {
		return nil
	}
	if s, read := b.o.Till.Subscription(ctx, subscription); read == nil && s.State == pay.Ended {
		return nil
	}
	return fmt.Errorf("end the subscription %s: %w", subscription, err)
}
