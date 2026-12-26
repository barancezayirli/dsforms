package hosted

import (
	"context"
	"errors"
	"fmt"
	"log"
	"slices"
	"sync"
	"time"

	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/sender"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/urlsafe"
)

// askedWithin is how long Stripe has to say how a subscription stands, while whoever deletes
// waits for a page.
const askedWithin = 15 * time.Second

// atStripeAtOnce is of how many organizations being deleted Stripe is asked at one moment.
const atStripeAtOnce = 4

// otherKind, with the id of a subscription, is of one that the customer of a deleted
// organization pays for another one (warn).
const otherKind = "formward.other/"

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
// here is at work on. One that fails is left for the next start or night, with a line in the log.
// Each goes by itself, so that none waits for another: somebody who reads very slowly holds the
// files of one for as long as that takes. A stop ends what is being asked of Stripe, whoever
// began this.
func (b *Background) finishDeletions(ctx context.Context) {
	ctx, done := b.endedByStop(ctx)
	defer done()
	all, err := b.o.Main.BeingDeleted()
	if err != nil {
		log.Printf("deleting organizations: %s", withoutPaths(err))
		return
	}
	var each sync.WaitGroup
	defer each.Wait()
	places := make(chan struct{}, atStripeAtOnce)
	for _, one := range all {
		if ctx.Err() != nil {
			return
		}
		if !b.claimDeletion(one.ID) {
			continue
		}
		each.Add(1)
		b.o.Work.Go("", func() {
			defer each.Done()
			defer func() {
				b.mu.Lock()
				delete(b.deleting, one.ID)
				b.mu.Unlock()
			}()
			if err := b.finishDeletion(ctx, places, one); err != nil && ctx.Err() == nil {
				log.Printf("deleting organization %s: %s; the next start or night goes on with it", one.ID, withoutPaths(err))
			}
		})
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
func (b *Background) finishDeletion(ctx context.Context, atStripe chan struct{}, one service.Deleted) error {
	others, err := func() ([]pay.Subscription, error) {
		atStripe <- struct{}{}
		defer func() { <-atStripe }() // also where it breaks
		return b.endAtStripe(ctx, one)
	}()
	if err != nil {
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
	// Before the last row: an email that doesn't go out is tried again with the next night.
	for _, s := range others {
		b.warn(otherKind+s.ID, otherEmail(s))
		switch told, err := b.o.Main.Warned(otherKind + s.ID); {
		case err != nil:
			return err
		case !told:
			return errors.New("whoever runs the service is still to be told what else its customer pays for")
		}
	}
	return b.o.Main.OrganizationGone(one.ID)
}

// endAtStripe ends every subscription of an organization that is being deleted: the one that is
// kept here, and any that Stripe has for it and that isn't known here yet. A payment that was
// still to be made is not asked for any more. others are those that the same customer pays for
// another organization that is here, which stay as they are.
//
// One that goes on and that nobody knew of is money for nobody, as one that comes once all is
// gone: it is noted as such, ended and told of by the same path (endForNobody).
func (b *Background) endAtStripe(ctx context.Context, one service.Deleted) (others []pay.Subscription, err error) {
	if b.o.Till != nil {
		// First, so that nothing can be paid once the others are looked for.
		if err := b.closePage(ctx, one); err != nil {
			return nil, err
		}
	} else if err := b.pageRunOut(one); err != nil {
		return nil, err
	}
	if one.Customer == "" && one.Subscription == "" {
		return nil, nil
	}
	// Without Stripe only one whose subscription has ended is done with: any other waits until
	// Stripe is set up again, also one that was cancelled and whose last day is still to come.
	if b.o.Till == nil {
		stands, err := b.o.Main.Standing(one.ID)
		if err != nil || stands.Subscription == "" || stands.State == pay.Ended {
			return nil, err
		}
		return nil, errors.New("it has a subscription at Stripe, which can't be ended without Stripe")
	}
	var all []string
	if one.Subscription != "" {
		all = append(all, one.Subscription)
	}
	toTell := false // by a note of a subscription for nobody
	if one.Customer != "" {
		theirs, err := b.theirs(ctx, one.Customer)
		if err != nil {
			return nil, err
		}
		noted, err := b.seconds(one.ID)
		if err != nil {
			return nil, err
		}
		for _, s := range theirs {
			switch {
			case s.State == pay.Ended || slices.Contains(all, s.ID):
			case s.Organization != one.ID:
				// One for an organization that isn't here is for the comparison (leftOver).
				switch _, err := b.o.Main.Organization(s.Organization); {
				case err == nil:
					others = append(others, s)
				case !errors.Is(err, service.ErrNotFound):
					return nil, err
				}
			case !b.goesOn(s) || slices.ContainsFunc(noted, func(n service.Second) bool { return n.Subscription == s.ID }):
				all = append(all, s.ID)
			default:
				// Noted before it is ended, so that a stop loses neither.
				if err := b.o.Main.NoteSecond(service.Second{Subscription: s.ID, Customer: s.Customer}); err != nil {
					return nil, err
				}
				toTell = true
			}
		}
	}
	// One that was being ended for want of a payment has more to do than its end.
	kept, err := b.o.Main.Missing(one.ID)
	if err != nil {
		return nil, err
	}
	if kept.Ending && !slices.Contains(all, kept.Subscription) {
		all = append(all, kept.Subscription)
	}
	for _, id := range all {
		given, err := b.endDeleted(ctx, one.ID, id, kept)
		if err != nil {
			return nil, err
		}
		// Where some of it is refused, they were told that already, and not that it went back.
		if given.took && !given.left {
			if err := b.noteGivenBack(one, id, given.back); err != nil {
				return nil, err
			}
			toTell = true
		}
	}
	if toTell {
		b.endForNobody(ctx)
	}
	return others, nil
}

// endDeleted ends one subscription of an organization that is being deleted, with what is to be
// done about money first: where it was being ended for want of a payment, or all of its month went
// back, what was paid since goes back too. Its open bill is closed. So does whatever was taken
// after the deletion. What Stripe doesn't take yet keeps the organization here, and the next start
// or night goes on with it.
func (b *Background) endDeleted(ctx context.Context, organization, id string, kept service.Missing) (gaveBack, error) {
	since := time.Time{}
	if kept.Ending && kept.Subscription == id {
		since = kept.Since
	} else {
		sub, err := b.o.Till.Subscription(ctx, id)
		if errors.Is(err, pay.ErrMissing) {
			return gaveBack{}, nil
		}
		if err != nil {
			return gaveBack{}, err
		}
		if month, is := pay.MonthGone(sub, b.now()); is {
			since = month.At
			// Noted before anything is ended: the month may be told apart no longer later.
			if err := b.o.Main.MissingGone(organization, id, since); err != nil {
				return gaveBack{}, err
			}
		}
	}
	var err error
	if !since.IsZero() {
		err = b.giveBackLate(ctx, organization, service.Missing{Subscription: id, Since: since})
	} else {
		err = b.endSubscription(ctx, "delete-"+organization, organization, id)
	}
	if err != nil {
		return gaveBack{}, err
	}
	return b.afterDeletion(ctx, organization, id)
}

// afterDeletion gives back what was taken for an ended subscription since its organization was
// deleted; "" for organization where Stripe is to say which that is. What was paid before stays
// paid.
func (b *Background) afterDeletion(ctx context.Context, organization, id string) (gaveBack, error) {
	ended, err := b.o.Till.Subscription(ctx, id)
	if errors.Is(err, pay.ErrMissing) {
		return gaveBack{}, nil
	}
	if err != nil {
		return gaveBack{}, err
	}
	if organization == "" {
		organization = ended.Organization
	}
	var at time.Time
	if was, err := b.o.Main.WasDeleted(organization, &at); err != nil || !was {
		return gaveBack{}, err
	}
	given, err := b.giveBackSince(ctx, organization, id, ended.Payments, at)
	if err == nil && given.left {
		err = b.leaveToRunner(organization, id, lateLeftOver)
	}
	return given, err
}

// noteGivenBack notes a subscription for which something was taken after the deletion and has
// gone back, so that whoever runs the service is told of it once, as of one that paid for nobody.
func (b *Background) noteGivenBack(one service.Deleted, subscription string, back pay.Money) error {
	// One that was noted as a second one of this organization would have nobody to tell of it.
	noted, err := b.seconds(one.ID)
	if err != nil {
		return err
	}
	if slices.ContainsFunc(noted, func(n service.Second) bool { return n.Subscription == subscription }) {
		if err := b.o.Main.NoSecond(subscription); err != nil {
			return err
		}
	}
	if err := b.o.Main.NoteSecond(service.Second{Subscription: subscription, Customer: one.Customer}); err != nil {
		return err
	}
	return b.o.Main.SecondPaidBack(subscription, back)
}

// pageLives is the longest that a payment page can be paid after its way was kept, where no
// answer said until when: Stripe's longest page, asked for again for as long as a press is led
// to it.
const pageLives = 24*time.Hour + givenAgain

// closePage has the payment page of an organization that is being deleted paid no more. It waits
// for a press that is at the page.
func (b *Background) closePage(ctx context.Context, one service.Deleted) error {
	release, ok := b.turnIn(ctx, b.paying.turns, one.ID)
	if !ok {
		return ctx.Err()
	}
	defer release()
	kept, err := b.o.Main.Checkout(one.ID)
	if err != nil || kept.Key == "" {
		return err
	}
	base := ""
	if b.o.Accounts != nil {
		base = b.o.Accounts.BaseURL
	}
	root, _ := urlsafe.Root(one.ID)
	err = b.endPage(ctx, kept, orderAt(base, root, one.ID, one.Customer, kept.Prices))
	// Whatever Stripe refuses, nobody pays on a page whose time is over.
	if err != nil && !b.now().Before(payableUntil(kept)) {
		return nil
	}
	// What was paid on it before it could be closed is found among the others, which ends it and
	// tells of it.
	if errors.As(err, new(pay.PaidAlready)) {
		return nil
	}
	return err
}

// payableUntil is until when the page of a way can be paid, at the longest.
func payableUntil(kept service.Checkout) time.Time {
	if kept.Page == "" {
		return kept.Since.Add(pageLives)
	}
	return kept.Until
}

// pageRunOut is for a service without Stripe, where a page can't be closed: an error for as long
// as that of one can be paid.
func (b *Background) pageRunOut(one service.Deleted) error {
	kept, err := b.o.Main.Checkout(one.ID)
	if err != nil || kept.Page == "" && (kept.Key == "" || one.Customer == "") {
		return err
	}
	if b.now().Before(payableUntil(kept)) {
		return errors.New("its payment page may still be paid, and can't be closed without Stripe")
	}
	return nil
}

// goesOn says of a subscription that it is paid, or will be, and that nothing ends it.
func (b *Background) goesOn(s pay.Subscription) bool {
	switch s.State {
	case pay.Ended, pay.NotBegun:
		return false
	case pay.Unsure:
		return s.EndsAt.IsZero()
	}
	return s.EndsAt.IsZero() && pay.Stands(s, b.now()).GoesOn()
}

func otherEmail(s pay.Subscription) email {
	return written("A subscription that was left at Stripe", "A subscription that was left at Stripe",
		"An organization was deleted. Its customer at Stripe also pays for another organization. That subscription was not ended, and nothing was paid back.",
		"", "", "Its id at Stripe: "+s.ID+", for the organization "+sender.OneLine(s.Organization, sender.BreaksOrTurns))
}

// endSubscription ends one now, and closes what it owes. One that Stripe has as ended with nothing
// open is done, also one that never began and so can't be cancelled, and one that Stripe doesn't
// have at all. A bill that Stripe refuses for good to close is left to whoever runs the service.
// organization is "" where it is nobody's.
func (b *Background) endSubscription(ctx context.Context, key, organization, subscription string) error {
	err := b.o.Till.EndNow(ctx, key, subscription)
	if err == nil || errors.Is(err, pay.ErrMissing) {
		return nil
	}
	if s, read := b.o.Till.Subscription(ctx, subscription); read == nil && s.State == pay.Ended {
		switch {
		case s.Open == nil:
			return nil
		case refused(err):
			return b.leaveToRunner(organization, subscription, billLeftOpen)
		}
	}
	return fmt.Errorf("end a subscription: %w", err)
}
