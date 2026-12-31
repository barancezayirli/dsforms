package hosted

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/barancezayirli/formward/internal/handler"
	"github.com/barancezayirli/formward/internal/letter"
	"github.com/barancezayirli/formward/internal/orgs"
	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/sender"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/urlsafe"
)

// The email to the owners about a payment that failed (email.account.failed). It goes out as
// an email of a limit does, once, and says what is so at the moment that it goes out.

// tellPayments sends the emails of a payment of an organization, of those that failed no more
// than tried times.
func (b *Background) tellPayments(ctx context.Context, id string, tried int) error {
	due, err := readInTurn(b, func() ([]service.PaymentEmail, error) { return b.o.Main.PaymentsDue(id, tried) })
	if err != nil {
		return err
	}
	return b.sendPayments(ctx, id, tried, due)
}

// sendPayments sends those of due, as tellPayments does.
func (b *Background) sendPayments(ctx context.Context, id string, tried int, due []service.PaymentEmail) error {
	return tellEach(ctx, b, id, due, func(o *orgs.Org, one service.PaymentEmail) error {
		return b.tellOnce(o.Work, "a payment", onceEmail{
			claim:   func() (bool, error) { return b.o.Main.ClaimPayment(one, b.now().Add(store.SendingFor), tried) },
			write:   func() (string, email, bool, error) { return b.paymentEmail(one) },
			settle:  func() error { return b.o.Main.SettlePayment(one) },
			unclaim: func() error { return b.o.Main.UnclaimPayment(one) },
			sent:    func() error { return b.o.Main.PaymentSent(one) },
			failed:  func() (int, error) { return b.o.Main.PaymentFailed(one) },
		}, "organization "+one.Organization, "person "+one.User)
	})
}

// paymentEmail is the email of one, to whom it goes, and whether it is so still: the payment is
// missing since then, the two weeks aren't over, and the person is an owner.
func (b *Background) paymentEmail(one service.PaymentEmail) (to string, e email, so bool, err error) {
	standing, err := b.o.Main.Standing(one.Organization)
	if err != nil {
		return "", email{}, false, err
	}
	now := b.now()
	if standing.At(now).State != pay.Late || !standing.Failed.Equal(one.Since) {
		return "", email{}, false, nil
	}
	// It waits out a suspension, and then names the last day of that time. That of a dispute doesn't wait.
	if !standing.Disputed && b.suspendedNow(one.Organization) {
		return "", email{}, false, errSuspended
	}
	ends, err := b.endsUnpaid(one.Organization, one.Since, standing.Disputed)
	if err != nil || !now.Before(ends) {
		return "", email{}, false, err
	}
	members, err := b.o.Main.Members(one.Organization)
	if err != nil {
		return "", email{}, false, err
	}
	for _, owner := range owners(members) {
		if owner.UserID == one.User {
			to = owner.Email
		}
	}
	if to == "" {
		return "", email{}, false, nil
	}
	what, err := b.failureOf(one.Organization)
	if err != nil {
		return "", email{}, false, err
	}
	organization, err := b.o.Main.Organization(one.Organization)
	if err != nil {
		return "", email{}, false, err
	}
	root, ok := urlsafe.Root(organization.ID)
	if !ok {
		return "", email{}, false, service.ErrNotFound
	}
	return to, failedEmail(organization.Name, what, b.o.Accounts.at(root+"/admin/plan/fix")), true, nil
}

// failedEmail is email.account.failed, and what it says where the bank asks, or the payment is
// disputed, neither of which is drawn.
func failedEmail(organization string, what failure, fix string) email {
	title, button := "Your payment did not go through", "Fix payment"
	says := what.refusedSays() + " "
	switch {
	case what.disputed:
		title, button = "Your payment is disputed", "See your payment"
		says = "The payment of " + handler.Day(what.paid) + " is disputed, and the bank has taken the money back until that is decided. "
	case what.confirm:
		title = "Confirm your payment"
		says = "Your bank wants you to confirm the payment. "
	case what.noCard:
		says = noCardAny + " "
	case !what.tries.IsZero():
		says += "We try again on " + handler.Day(what.tries) + ". "
	}
	says += "On " + handler.Day(what.ends) + " "
	switch gone := what.lapses; {
	case gone.back != "":
		says += quoted(organization) + " goes back to the " + letter.Apart(gone.back) + " plan" + gone.andStops() + ", and nothing is deleted."
	case len(gone.stops) > 0:
		says += gone.stopping() + " for " + quoted(organization) + ". The " + letter.Apart(gone.stays) + " plan stays, and nothing is deleted."
	default:
		says += quoted(organization) + " goes to the " + letter.Apart(handler.Unmarked(what.first)) + " plan, and nothing is deleted."
	}
	return written(title, title, says, button, fix, "")
}

// failure is what a page and an email say of a payment that is missing.
type failure struct {
	disputed, confirm bool
	noCard            bool      // none is there to take it from, so that no bank says anything
	card              pay.Card  // the one that the bank said no to
	tries             time.Time // when we try again, zero once that is past
	ends              time.Time
	first             string    // the name of the plan that they go to
	lapses            lapses    // where only a change is disputed, what goes in its place
	paid              time.Time // of a disputed one, the day of the payment
}

// refusedSays names how it was paid, where that is known.
func (f failure) refusedSays() string {
	if f.card.Kind == "" {
		return "The bank said no."
	}
	return "The bank said no to " + handler.CardName(f.card.Kind, f.card.Brand, f.card.Last4) + "."
}

func (b *Background) failureOf(organization string) (f failure, err error) {
	kept, err := b.o.Main.Missing(organization)
	if err != nil {
		return f, err
	}
	plans, err := b.o.Main.Plans()
	if err != nil {
		return f, err
	}
	for _, one := range plans {
		if one.First {
			f.first = one.Name
		}
	}
	standing, err := b.o.Main.Standing(organization)
	if err != nil {
		return f, err
	}
	f.disputed, f.confirm, f.card = kept.Disputed, kept.Confirm, kept.Refused
	if f.disputed {
		f.paid = disputedPayment(standing)
		if f.lapses, err = b.lapsesOf(standing.Prices); err != nil {
			return f, err
		}
	}
	f.noCard = !f.disputed && !f.confirm && standing.Card.Kind == ""
	ends, err := b.endsUnpaid(organization, kept.Since, kept.Disputed)
	if err != nil {
		return f, err
	}
	from, err := b.countsFrom(organization, kept.Since)
	if err != nil {
		return f, err
	}
	f.ends = ends.UTC()
	if at := pay.TriesAgain(from); !kept.Seventh && b.now().Before(at) {
		f.tries = at.UTC()
	}
	return f, nil
}

// What is left to whoever runs the service, after a payment that was missing.
const (
	paidBackLeftOpen = "A plan whose month was paid back was to end, and an open invoice could not be closed."
	billLeftOpen     = "A subscription was ended, and an open invoice of it could not be closed."
	creditLeft       = "A plan has ended. A credit for what it was charged too much stays on the customer's balance at Stripe."
	lateLeftOver     = "A plan has ended. What was paid for it since was not all given back."
	chargedTooHigh   = "A month was charged too high, and the rest could not be given back."
	creditTooHigh    = "A month was charged too high, and what a credit paid beyond that could not be given back to the balance."
)

// What of a subscription is refused: whoever runs the service is told once of each, of money and
// of a credit once for each invoice.
const (
	theBill   = "bill"
	theMoney  = "money"
	theCredit = "credit"
	theGiven  = "given" // not refused: the note is of givenEmail, and this is its what too
)

// byHandOwed begins the note of an email that whoever runs the service is still to have.
const byHandOwed = service.OwedByHand

// leaveToRunner notes that Stripe refuses something for good, so that whoever runs the service is told
// once of each such thing of a subscription, in whichever words. The note comes first and the email is owed: with the mail server away
// nothing of it is asked of Stripe again.
func (b *Background) leaveToRunner(organization, subscription, thing, what string) error {
	if err := b.noteForRunner(organization, subscription, thing, what); err != nil {
		return err
	}
	b.tellByHand()
	return nil
}

// noteForRunner is leaveToRunner without the email, which is owed from here on.
func (b *Background) noteForRunner(organization, subscription, thing, what string) error {
	err := b.o.Main.NoteWarned(strings.Join([]string{byHandOwed + subscription + "/" + thing, organization, what}, "\n"))
	b.till.noted.Store(true)
	return err
}

// tellNoted is tellByHand where something was noted since the last time, so that a run which notes
// nothing reads nothing.
func (b *Background) tellNoted() {
	if b.till.noted.Swap(false) {
		b.tellByHand()
	}
}

// tellByHand sends the emails of noteForRunner that are owed, until one doesn't go. What is owed
// of one subscription and says the same, as of several months at once, goes in one, which names
// each invoice that it is about.
func (b *Background) tellByHand() {
	owed, err := b.o.Main.WarningsFrom(byHandOwed)
	if err != nil {
		b.say("the emails about what Stripe refuses", "", err)
		return
	}
	type same struct{ subscription, organization, what string }
	var all []same // in the order of the notes
	notes, names := map[same][]string{}, map[same][]string{}
	invoices := map[same][]string{} // by the places of names, "" where it is about none
	for _, note := range owed {
		parts := strings.SplitN(strings.TrimPrefix(note, byHandOwed), "\n", 3)
		if len(parts) != 3 {
			continue
		}
		refusal := parts[0] // the subscription and the thing
		subscription, thing, _ := strings.Cut(refusal, "/")
		_, invoice, _ := strings.Cut(thing, "/")
		of := same{subscription, parts[1], parts[2]}
		if len(notes[of]) == 0 {
			all = append(all, of)
		}
		notes[of], names[of] = append(notes[of], note), append(names[of], "refused/"+refusal)
		invoices[of] = append(invoices[of], invoice)
	}
	for _, of := range all {
		o, err := b.o.Main.Organization(of.organization)
		if err != nil && !errors.Is(err, service.ErrNotFound) {
			b.say("the emails about what Stripe refuses", "", err)
			return
		}
		if !b.onceOfNew(names[of], func(untold []int) bool {
			if of.what == theGiven {
				return b.toRunner("the email about a subscription that was given to another organization", givenEmail(of.organization, of.subscription))
			}
			var about []string
			for _, n := range untold {
				if invoices[of][n] != "" {
					about = append(about, invoices[of][n])
				}
			}
			return b.toRunner("the email about what Stripe refuses", refusedEmail(o.Name, of.organization, of.what, about))
		}) {
			return
		}
		for _, note := range notes[of] {
			b.say("the note of an email about what Stripe refuses", "", b.o.Main.WarningOver(note))
		}
	}
}

func refusedEmail(name, organization, what string, invoices []string) email {
	return listed("Something is to be done by hand at Stripe",
		"Stripe refuses what the service asked of it, so it is not asked again. "+what,
		"The organization:", append([]string{sender.OneLine(name, sender.BreaksOrTurns), organization}, invoices...), "Do it by hand at Stripe.")
}
