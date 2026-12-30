package hosted

import (
	"context"
	"errors"
	"log"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/service"
)

// What is done about a payment that is missing (design E11, E28, E32): all goes on for two
// weeks, the bank is asked once more on the seventh day and once for each other card, and then
// the plan ends. And about money that went back. All of it is done by the look, in the
// organization's turn, from what Settle kept, so that a stop at any step loses nothing.

// endRefused begins the note that Stripe refuses to end a plan whose month went back.
const endRefused = "end refused/"

// whatIsMissing does what is due, after how the organization stands was read. chosen is the
// subscription that says it, the zero one where Stripe has none. It says whether something
// was done at Stripe, so that it is read anew.
func (b *Background) whatIsMissing(ctx context.Context, organization string, chosen pay.Subscription) (acted bool, err error) {
	// Of one that is being deleted the deletion does all that is left (removing.go).
	if gone, err := b.isLeaving(organization); err != nil || gone {
		return false, err
	}
	kept, err := b.o.Main.Missing(organization)
	if err != nil {
		return false, err
	}
	going := chosen.State == pay.Active || chosen.State == pay.Late
	// All of the month went back: it is over at once, and what was paid for it since, a change or
	// the month that Stripe turned before anybody looked, goes back too.
	// Also where it has ended meanwhile, by a noted end: the month takes its changes with it.
	month, is := pay.MonthGone(chosen, b.now())
	if is && (going || chosen.State == pay.Ended) {
		since := func(p pay.Payment) bool { return p.At.After(month.At) && !p.Disputed && !pay.WentBack(p) }
		if !slices.ContainsFunc(chosen.Payments, since) {
			if !going {
				return false, nil
			}
			if err := b.endPaidBack(ctx, organization, chosen.ID); err != nil {
				return true, err
			}
			// A month that Stripe has made and not charged yet is never charged now, and what a
			// credit paid of it is there only from here on.
			ended, err := b.o.Till.Subscription(ctx, chosen.ID)
			if err != nil || ended.State != pay.Ended || !slices.ContainsFunc(ended.Payments, since) {
				return true, err
			}
		}
		if err := b.o.Main.MissingGone(organization, chosen.ID, month.At); err != nil {
			return false, err
		}
		return true, b.giveBackLate(ctx, organization, service.Missing{Subscription: chosen.ID, Since: month.At})
	}
	// A subscription with nothing missing of its own: what was paid back of it is undone, also
	// while something is left to do about an earlier one.
	if kept.Subscription == "" {
		return false, b.undoPaidBack(ctx, organization, chosen)
	}
	// Also beside a dispute that goes on: an older one may have run out.
	if kept.Subscription != chosen.ID || kept.Disputed {
		undone := b.undoPaidBack(ctx, organization, chosen)
		defer func() { err = errors.Join(err, undone) }()
	}
	sub := chosen
	if sub.ID != kept.Subscription {
		if sub, err = b.o.Till.Subscription(ctx, kept.Subscription); errors.Is(err, pay.ErrMissing) {
			return false, b.o.Main.MissingOver(organization)
		} else if err != nil {
			return false, err
		}
	}
	if moved, err := b.another(organization, sub); err != nil || moved {
		return false, err
	}
	if kept.Ending && sub.State == pay.Ended {
		return true, b.giveBackLate(ctx, organization, kept)
	}
	if sub.State != pay.Active && sub.State != pay.Late {
		return false, nil
	}
	// The days of a suspension are none of the two weeks. A dispute runs as ever.
	from := kept.Since
	if !kept.Disputed {
		if from, err = b.countsFrom(organization, from); err != nil {
			return false, err
		}
	}
	now, ends := b.now(), pay.EndsUnpaid(from)
	// Of a change alone nothing ends: the next look reads it as lost, also where the two weeks
	// ran out between the question to Stripe and here.
	if kept.Disputed && !pay.MonthDisputed(sub) && !now.Before(ends) {
		return false, nil
	}
	// A card that wasn't tried is tried before anybody is written to: where it pays nobody is, and
	// else the email is of that card and of what comes now.
	done, tried, failed := b.tryAgain(ctx, organization, kept, sub)
	if done {
		return true, failed
	}
	// Nobody is asked, told or ended while it is suspended. A dispute runs as ever: the bank has a last day for
	// an answer.
	if !kept.Disputed && b.suspendedNow(organization) {
		return false, failed
	}
	if now.Before(ends) {
		// What a try did, or did before it failed, is asked first: nobody reads that the bank
		// refused what is paid.
		if tried || failed != nil {
			if _, _, err := b.ask(ctx, organization, why{}); err != nil {
				return false, errors.Join(failed, err)
			}
			if still, err := b.o.Main.Missing(organization); err != nil || !still.Since.Equal(kept.Since) {
				return false, errors.Join(failed, err)
			}
		}
		to, err := b.ownersOf(organization)
		if err != nil {
			return false, err
		}
		if err := b.o.Main.NotePayment(organization, kept.Since, to); err != nil {
			return false, err
		}
		b.sendNoted(organization, nil)
	}
	if failed != nil {
		return false, failed
	}
	if !now.Before(ends) {
		if err := b.o.Main.MissingEnding(organization); err != nil {
			return false, err
		}
		if err := b.endUnpaid(ctx, sub.ID); err != nil && !refused(err) {
			return false, err
		}
		return true, b.giveBackLate(ctx, organization, kept)
	}
	next := pay.TriesAgain(from)
	if !now.Before(next) {
		next = ends
	}
	return false, b.o.Main.MissingNext(organization, next)
}

// tryAgain switches Stripe's own tries off, and has the open payment tried: once with each card
// that wasn't tried, and once on the seventh day, or later where that was missed. It says
// whether nothing is missing any more, and whether the bank was asked. Only a Stripe that is away is an error: it puts off the
// end too, which is Stripe's as well.
func (b *Background) tryAgain(ctx context.Context, organization string, kept service.Missing, sub pay.Subscription) (done, tried bool, err error) {
	if sub.Open == nil {
		return false, false, nil
	}
	if err := b.o.Till.StopTries(ctx, "stop/"+sub.Open.ID, sub.Open.ID); err != nil {
		if putsOff(ctx, err) {
			return false, false, err
		}
		log.Printf("organization %s: Stripe's own tries of an open payment go on: %v", organization, err)
	}
	// A dispute leaves an open one of a later month, which waits for its turn. With no card
	// there is nothing to try.
	if kept.Disputed || sub.Card.Kind == "" || b.suspendedNow(organization) {
		return false, false, nil
	}
	now := b.now()
	other := service.WayKey(sub.Method, sub.Card) != kept.Tried
	from, err := b.countsFrom(organization, kept.Since)
	if err != nil {
		return false, false, err
	}
	seventh := !now.Before(pay.TriesAgain(from))
	if !other && (kept.Seventh || !seventh) {
		return false, false, nil
	}
	// A key of its own for each card: asked twice with one, the bank is asked once.
	key := "seventh/" + sub.Open.ID
	if other {
		key = fixKey(sub.Open.ID, service.WayKey(sub.Method, sub.Card))
	}
	// It may have begun to be deleted since this look began.
	if gone, err := b.isLeaving(organization); err != nil || gone {
		return false, false, err
	}
	got, err := b.o.Till.PayAgain(ctx, key, sub.Open.ID)
	switch {
	case errors.Is(err, pay.ErrNothingToPay):
		return true, true, nil
	case err != nil && putsOff(ctx, err):
		return false, false, err
	case err != nil:
		// It counts as a try that was refused. The error has no id of Stripe.
		log.Printf("organization %s: an open payment couldn't be tried: %v", organization, err)
	}
	if err := b.o.Main.MissingTried(organization, sub.Card, kept.Seventh || seventh, got.Outcome == pay.Refused); err != nil {
		return false, false, err
	}
	return got.Outcome == pay.Done, true, nil
}

// putsOff says that a call is to be made again: Stripe is away, so that nothing is known of
// what was asked, or the program stops.
func putsOff(ctx context.Context, err error) bool {
	return errors.Is(err, pay.ErrAway) || ctx.Err() != nil
}

// fixKey is the key with which an open payment is tried with another card, by the look and by
// whoever comes back from Stripe's page of the card.
func fixKey(invoice, way string) string { return "fix/" + invoice + "/" + way }

// unpaidKey is what Stripe is asked with to end a subscription for want of its money.
func unpaidKey(subscription string) string { return "unpaid/" + subscription }

// endUnpaid ends a subscription at once and closes what is open of it, and leaves what Stripe
// refuses to whoever called.
func (b *Background) endUnpaid(ctx context.Context, subscription string) error {
	return b.endNow(ctx, unpaidKey(subscription), subscription)
}

// endNow ends a subscription at once; one that Stripe doesn't have at all is ended.
func (b *Background) endNow(ctx context.Context, key, subscription string) error {
	err := b.o.Till.EndNow(ctx, key, subscription)
	if errors.Is(err, pay.ErrMissing) {
		return nil
	}
	return err
}

// giveBackLate gives back what was paid since the payment was missing, once the plan has ended
// for want of it: nobody has both lost the plan and paid. What is disputed is the bank's. What
// Stripe refuses for good is left to whoever runs the service, and the rest is done all the
// same.
func (b *Background) giveBackLate(ctx context.Context, organization string, kept service.Missing) error {
	if moved, err := b.anothers(ctx, organization, kept.Subscription); err != nil || moved {
		return err
	}
	// What a stop left between ending it and closing what is open is closed here.
	closing := b.endUnpaid(ctx, kept.Subscription)
	if closing != nil && !refused(closing) {
		return closing
	}
	ended, err := b.o.Till.Subscription(ctx, kept.Subscription)
	if errors.Is(err, pay.ErrMissing) {
		return b.o.Main.MissingOver(organization)
	}
	if err != nil {
		return err
	}
	if closing != nil && ended.State != pay.Ended { // the end itself wasn't taken
		return closing
	}
	given, err := b.giveBackSince(ctx, organization, kept.Subscription, ended.Payments,
		func(p pay.Payment) bool { return p.At.After(kept.Since) }, true)
	if err != nil {
		return err
	}
	if closing != nil {
		if err := b.leaveBill(organization, ended, billLeftOpen); err != nil {
			return err
		}
	}
	if err := b.leaveMoney(organization, kept.Subscription, lateLeftOver, given.left); err != nil {
		return err
	}
	return b.o.Main.MissingOver(organization)
}

// gaveBack is what became of the payments since a moment.
type gaveBack struct {
	took bool      // something was taken since
	back pay.Money // and so much of it is back on the card
	left []string  // the invoices of which Stripe refuses some for good
}

// leaveBill tells whoever runs the service that what s still owes could not be closed, by the id
// of its open invoice.
func (b *Background) leaveBill(organization string, s pay.Subscription, what string) error {
	thing := theBill
	if s.Open != nil {
		thing += "/" + s.Open.ID
	}
	return b.leaveToRunner(organization, s.ID, thing, what)
}

// leaveMoney notes of each of these invoices that not all of it went back, and what to say of it,
// and tells whoever runs the service of them together.
func (b *Background) leaveMoney(organization, subscription, what string, invoices []string) error {
	for _, invoice := range invoices {
		if err := b.noteForRunner(organization, subscription, theMoney+"/"+invoice, what); err != nil {
			return err
		}
	}
	if len(invoices) > 0 {
		b.tellByHand()
	}
	return nil
}

// giveBackSince gives back the payments of an ended subscription that since picks: asked again,
// each goes back once. What is disputed is the bank's.
func (b *Background) giveBackSince(ctx context.Context, organization, subscription string, payments []pay.Payment, since func(pay.Payment) bool, ended bool) (out gaveBack, err error) {
	defer b.tellNoted() // what is noted as left, of all months at once
	for _, p := range payments {
		// What a credit paid of it goes back too, to the balance: it should have asked for nothing.
		byCredit := p.ByCredit > 0
		if !since(p) || p.Disputed || !byCredit && p.Sum.Amount <= 0 {
			continue
		}
		out.took = true
		back := p.PaidBack
		var err error
		switch {
		case byCredit:
			back, err = b.giveBackBeyond(ctx, organization, subscription, p, nil, ended)
			if err == nil {
				out.left, err = b.refusedBefore(p, out.left)
			}
		case back.Amount < p.Sum.Amount:
			back, err = b.o.Till.PayBack(ctx, "late/"+p.Invoice, p.Invoice)
		}
		switch {
		case refused(err):
			out.left = append(out.left, p.Invoice)
		case err != nil:
			return out, err
		default: // also where a credit paid all of it, and it went back to the balance alone
			out.back.Amount, out.back.Currency = out.back.Amount+back.Amount, p.Sum.Currency
		}
	}
	return out, nil
}

// isLeaving says that an organization is being deleted, or is gone: nobody finds it any more.
func (b *Background) isLeaving(organization string) (bool, error) {
	_, err := b.o.Main.Organization(organization)
	if errors.Is(err, service.ErrNotFound) {
		return true, nil
	}
	return false, err
}

// refused says that Stripe refuses a request for good: asking again doesn't help.
func refused(err error) bool { return errors.Is(err, pay.ErrRequest) }

// endPaidBack ends a plan whose money went back. What Stripe refuses for good is left to whoever
// runs the service, and not asked again.
func (b *Background) endPaidBack(ctx context.Context, organization, subscription string) error {
	if told, err := b.o.Main.Warned(endRefused + subscription); err != nil || told {
		return err
	}
	err := b.endUnpaid(ctx, subscription)
	if refused(err) {
		s, read := b.o.Till.Subscription(ctx, subscription) // for the id of what stays open
		if read != nil {
			return read
		}
		if err = b.leaveBill(organization, s, paidBackLeftOpen); err == nil {
			err = b.o.Main.NoteWarned(endRefused + subscription)
		}
	}
	return err
}

// undone begins the key of a change that puts back what was paid back.
const undone = "undone/"

// undoPaidBack does what a change that was paid back leaves to be done. What a month was charged
// beyond what it should have been goes back, and what Stripe still has of that change is noted
// to be put back (finish). By our own standing they have at once what there is without it. What
// was noted for the 1st stays the wish it was, without that change.
func (b *Background) undoPaidBack(ctx context.Context, organization string, sub pay.Subscription) error {
	defer b.tellNoted() // what is noted as left, of all months at once
	if sub.ID == "" {
		return nil // there is nothing of theirs
	}
	kept, err := b.o.Main.PaidChange(organization)
	if err != nil {
		return err
	}
	change := current(kept, sub.ID)
	if mending(change) && !change.CopiedAt.IsZero() {
		change = service.PaidChange{} // out of a copy: nothing of it counts (finishOne)
	}
	// One that is being put back knows what was noted then, and gives back by that (putBack).
	if change.Kind == service.ChangeBack {
		return nil
	}
	want := pay.Due(sub, b.now())
	ended := sub.State == pay.Ended || len(want) == 0
	back := func(sub pay.Subscription) error {
		for _, m := range pay.Months(sub, b.now()) {
			if _, err := b.giveBackBeyond(ctx, organization, sub.ID, m.Payment, m.Should, ended); err != nil {
				return err
			}
		}
		return nil
	}
	if err := back(sub); err != nil || sub.State == pay.Ended {
		return err
	}
	// Nothing is left of it, so it has ended. A month that Stripe has made and not charged yet is
	// never charged then, and what a credit paid of it is there only now.
	if len(want) == 0 {
		if err := b.endPaidBack(ctx, organization, sub.ID); err != nil {
			return err
		}
		is, err := b.o.Till.Subscription(ctx, sub.ID)
		if err != nil {
			return err
		}
		return back(is)
	}
	// It is put back once Stripe has it as before, and no line of putting it back is left.
	if sub.State != pay.Active || pay.SamePrices(want, sub.Prices) && !sub.Loose {
		return nil
	}
	// Where the money of what this row bought is back before anything was done for it, it was
	// never bought: what was noted before it holds, or what has been noted since.
	went := change.Kind == service.ChangeMore && slices.ContainsFunc(sub.Payments, func(p pay.Payment) bool {
		return p.Change && p.Wish == change.Key && pay.Gone(p)
	})
	wish := wished(change, notedAt(sub))
	if went {
		if wish = notedAt(sub); wish == nil {
			wish = change.Before
		}
	}
	after := pay.WishWithout(wish, sub.Prices, want, sub.Payments)
	then := func(after, now []pay.Price) []pay.Price {
		if after == nil {
			return now
		}
		return after
	}
	since := pay.DueSince(sub, b.now())
	// What else is under way is finished first. What is held for the 1st gives way where another
	// change of its month went back since, and it is another wish now. Where the running month was
	// charged for the wrong thing, what an owner chose for the next 1st is noted first as well: else
	// that they keep their plan would be lost, since Stripe's note would still say the end.
	switch {
	case change.Key == "" || went:
	case since.IsZero() && (change.Kind == service.ChangeLess || change.Kind == service.ChangeKeep):
	case change.Kind == service.ChangeOwed:
	case change.Kind == service.ChangeRefused || change.Kind == service.ChangeUnread || change.Kind == service.ChangeDenied:
	case change.Kind == service.ChangeHeld && !pay.SamePrices(then(change.After, change.Prices), then(after, want)):
	default:
		return nil
	}
	// Where the running month was charged for the wrong thing, the change is kept until it is known
	// to be charged (putBackTurned). What is wished for the next 1st is kept with its date.
	turn := sub.PaidUntil
	if !since.IsZero() {
		turn = since
	}
	next := service.PaidChange{
		Key:  undone + sub.ID + "/" + strconv.FormatInt(sub.PaidUntil.Unix(), 10) + "/" + strings.Join(sorted(pay.IDs(want)), "+"),
		Kind: service.ChangeBack, Prices: want, Later: after, NextFrom: sub.PaidUntil.Truncate(time.Second), Held: sub.Prices,
		Turn: turn.Truncate(time.Second), Subscription: sub.ID,
	}
	if err := b.o.Main.KeepPaidChange(organization, next); err != nil {
		return err
	}
	// Said at once: Stripe may be away from here until past the day that the wish is for.
	return b.settleDue(organization, sub, next, b.now())
}

// refusedBeyond, with the id of an invoice, is of one whose sum beyond Stripe refuses to give back.
const refusedBeyond = "beyond refused/"

// refusedBefore is left, with this payment where giveBackBeyond has left it to whoever runs the
// service.
func (b *Background) refusedBefore(p pay.Payment, left []string) ([]string, error) {
	told, err := b.o.Main.Warned(refusedBeyond + p.Invoice)
	if told {
		left = append(left, p.Invoice)
	}
	return left, err
}

// giveBackBeyond has what a month was charged beyond these be back: asked twice, it goes back
// once. What Stripe refuses for good is left to whoever runs the service. So is what of an ended
// plan is on the customer's balance, where no month is left for it to come off. What is left is
// only noted here: who calls sends it with tellByHand, once all of a run is noted.
func (b *Background) giveBackBeyond(ctx context.Context, organization, subscription string, p pay.Payment, should []pay.Price, ended bool) (back pay.Money, _ error) {
	inAll, still := pay.Beyond(p, should)
	back = p.PaidBack
	// toldOnce has whoever runs the service told of this about the payment, once.
	toldOnce := func(about, thing, what string) error {
		if told, err := b.o.Main.Warned(about + p.Invoice); err != nil || told {
			return err
		}
		if err := b.noteForRunner(organization, subscription, thing+"/"+p.Invoice, what); err != nil {
			return err
		}
		return b.o.Main.NoteWarned(about + p.Invoice)
	}
	if still {
		if told, err := b.o.Main.Warned(refusedBeyond + p.Invoice); err != nil || told {
			return back, err
		}
		answered, err := b.o.Till.PayBackPart(ctx, "turned/"+p.Invoice, p.Invoice, inAll)
		if refused(err) {
			what := chargedTooHigh
			switch {
			case ended:
				what = lateLeftOver
			case p.ByCredit > 0:
				what = creditTooHigh
			}
			return back, toldOnce(refusedBeyond, theMoney, what)
		}
		if err != nil {
			return back, err
		}
		back = answered
	}
	if ended && (p.ToBalance > 0 || still && inAll.Amount > p.Sum.Amount) {
		return back, toldOnce("balance left/", theCredit, creditLeft)
	}
	return back, nil
}
