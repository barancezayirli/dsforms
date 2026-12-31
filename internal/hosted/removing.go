package hosted

import (
	"context"
	"errors"
	"fmt"
	"log"
	"maps"
	"slices"
	"strings"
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
	b.askNow(ctx, organization)
}

// askNow has Stripe asked how an organization stands, for whoever was found to be allowed.
func (b *Background) askNow(ctx context.Context, organization string) {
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
	if err := b.o.Main.OrganizationGone(one.ID); err != nil {
		return err
	}
	b.forget(one.ID)
	return nil
}

// forget drops what is kept in memory of an organization that is no more.
func (b *Background) forget(organization string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	maps.DeleteFunc(b.failed, func(key, _ string) bool { return strings.HasSuffix(key, " "+organization) })
	delete(b.notes, organization)
	delete(b.stepNotes, organization)
	delete(b.turnedAway, organization)
	delete(b.till.failedAt, organization)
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
	// Each is ended whatever another one fails at.
	seconds, failed := b.endSeconds(ctx, one)
	for _, id := range all {
		if slices.Contains(seconds, id) {
			continue
		}
		noted, err := b.endDeleted(ctx, one, id, kept)
		toTell, failed = toTell || noted, errors.Join(failed, err)
	}
	if toTell {
		b.endForNobody(ctx)
	}
	if failed != nil {
		return nil, failed
	}
	return others, nil
}

// endDeleted ends one subscription of an organization that is being deleted, with what is to be
// done about money first: where it was being ended for want of a payment, or all of its month went
// back, what was paid since goes back too. Its open bill is closed. So does whatever was taken
// after the deletion. What Stripe doesn't take yet keeps the organization here, and the next start
// or night goes on with it. noted says that something is to be told of by a note.
func (b *Background) endDeleted(ctx context.Context, one service.Deleted, id string, kept service.Missing) (noted bool, err error) {
	organization, since := one.ID, time.Time{}
	sub, err := b.o.Till.Subscription(ctx, id)
	missing := errors.Is(err, pay.ErrMissing)
	if err != nil && !missing {
		return false, err
	}
	if !missing {
		if moved, err := b.another(organization, sub); err != nil || moved {
			return false, err
		}
	}
	if kept.Ending && kept.Subscription == id {
		since = kept.Since
	} else {
		if missing {
			return false, nil
		}
		if month, is := pay.MonthGone(sub, b.now()); is {
			since = month.At
			// Noted before anything is ended: the month may be told apart no longer later.
			if err := b.o.Main.MissingGone(organization, id, since); err != nil {
				return false, err
			}
		}
	}
	// What goes back for a month that had gone back takes what was taken after the deletion with
	// it, so that is noted first.
	if !since.IsZero() {
		if noted, err = b.noteTaken(ctx, one, id); err != nil {
			return noted, err
		}
		return noted, b.giveBackLate(ctx, organization, service.Missing{Subscription: id, Since: since})
	}
	if err := b.endSubscription(ctx, "delete-"+organization, organization, id); err != nil {
		return false, err
	}
	return b.noteTaken(ctx, one, id)
}

// noteTaken notes a subscription for which something is still to go back that was taken after the
// deletion. It is noted before any of it goes back, so that a stop loses neither: whoever goes by
// the note gives it back and tells of it, as of one that paid for nobody.
func (b *Background) noteTaken(ctx context.Context, one service.Deleted, id string) (bool, error) {
	owed, err := b.takenSince(ctx, one.ID, id)
	if err != nil || !owed {
		return false, err
	}
	if err := b.o.Main.NoteSecond(service.Second{Subscription: id, Customer: one.Customer}); err != nil {
		return false, err
	}
	return true, nil
}

// ofDeleted reads an ended subscription of a deleted organization, "" where Stripe is to say
// which that is, and when it was deleted, zero where nothing of it goes back.
func (b *Background) ofDeleted(ctx context.Context, organization, id string) (ended pay.Subscription, of string, at time.Time, err error) {
	ended, err = b.o.Till.Subscription(ctx, id)
	if errors.Is(err, pay.ErrMissing) {
		return ended, organization, time.Time{}, nil
	}
	if err != nil {
		return ended, organization, time.Time{}, err
	}
	of = organization
	if of == "" {
		of = ended.Organization
	}
	at, err = b.o.Main.DeletedAt(of)
	if err != nil || at.IsZero() {
		return ended, of, at, err
	}
	// Of one that was deleted while suspended, what was taken since the suspension goes back too.
	d, err := b.deedsOf(of)
	if since, is := d.suspended(); is && since.Before(at) {
		at = since
	}
	return ended, of, at, err
}

// takenAfter says of a payment that it was taken after a deletion at at. Both moments are whole
// seconds, of two machines, so none of them says which came first within one: a month that was
// paid then goes back, where it was for days from then on. What a change in the middle of a month
// cost then stays, as one that was made just before.
func takenAfter(at time.Time) func(pay.Payment) bool {
	return func(p pay.Payment) bool { return p.At.After(at) || p.At.Equal(at) && !p.Change && !p.From.Before(at) }
}

// takenSince says whether something that was taken after the deletion is still to go back.
func (b *Background) takenSince(ctx context.Context, organization, id string) (bool, error) {
	ended, _, at, err := b.ofDeleted(ctx, organization, id)
	if err != nil || at.IsZero() {
		return false, err
	}
	after := takenAfter(at)
	return slices.ContainsFunc(ended.Payments, func(p pay.Payment) bool {
		if !after(p) || p.Disputed {
			return false
		}
		if p.ByCredit > 0 {
			_, still := pay.Beyond(p, nil)
			return still
		}
		return p.PaidBack.Amount < p.Sum.Amount
	}), nil
}

// afterDeletion gives back what was taken for an ended subscription since its organization was
// deleted; "" for organization where Stripe is to say which that is. What was paid before stays
// paid. A credit goes back to the balance it came from, which is no more to be told of by itself.
func (b *Background) afterDeletion(ctx context.Context, organization, id string) (gaveBack, error) {
	ended, of, at, err := b.ofDeleted(ctx, organization, id)
	if err != nil || at.IsZero() {
		return gaveBack{}, err
	}
	given, err := b.giveBackSince(ctx, of, id, ended.Payments, takenAfter(at), false)
	if err == nil {
		err = b.leaveMoney(of, id, lateLeftOver, given.left)
	}
	return given, err
}

// endSeconds ends the second subscriptions that are noted for an organization that is being
// deleted, whoever pays them, and gives back what is owed of them: nobody else looks at them any
// more. Each stays on its note, by which whoever runs the service is told.
func (b *Background) endSeconds(ctx context.Context, one service.Deleted) (ids []string, err error) {
	noted, err := b.seconds(one.ID)
	if err != nil {
		return nil, err
	}
	customers := []string{one.Customer}
	for _, note := range noted {
		customers = append(customers, note.Customer)
	}
	customers = slices.DeleteFunc(customers, func(c string) bool { return c == "" })
	var failed []error
	for _, note := range noted {
		ids = append(ids, note.Subscription) // also where it fails: it is this one's to end
		if moved, err := b.anothers(ctx, one.ID, note.Subscription); err != nil || moved {
			failed = append(failed, err)
			continue
		}
		// Ended first, so that nothing is taken for it after what was taken has gone back. And what
		// was taken after the deletion goes back before its email, which is the one that tells.
		err := b.endSubscription(ctx, "second/"+note.Subscription, one.ID, note.Subscription)
		if err == nil {
			_, err = b.afterDeletion(ctx, one.ID, note.Subscription)
		}
		if err == nil {
			err = b.second(ctx, one.ID, pay.Subscription{ID: note.Subscription}, customers)
		}
		failed = append(failed, err)
	}
	return ids, errors.Join(failed...)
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
	err := b.endNow(ctx, key, subscription)
	if err == nil {
		return nil
	}
	if s, read := b.o.Till.Subscription(ctx, subscription); read == nil && s.State == pay.Ended {
		switch {
		case s.Open == nil:
			return nil
		case refused(err):
			return b.leaveBill(organization, s, billLeftOpen)
		}
	}
	return fmt.Errorf("end a subscription: %w", err)
}
