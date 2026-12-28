package hosted

import (
	"context"
	"errors"
	"maps"
	"slices"

	"github.com/barancezayirli/formward/internal/letter"
	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/service"
)

// second ends a subscription that is paid beside one that goes before it, and gives back what was
// paid for days that another one paid for too, and for those after its end. It is noted already,
// and this is in the organization's turn. customers are those of all that were found.
func (b *Background) second(ctx context.Context, organization string, one pay.Subscription, customers []string) error {
	noted, err := b.seconds(organization)
	if err != nil {
		return err
	}
	for _, note := range noted {
		if note.Subscription != one.ID || note.PaidBack {
			continue
		}
		return b.endSecond(ctx, note, customers)
	}
	return nil
}

// endSecond ends the subscription of a note, closes what it owes, and gives back. The note is
// done only after that, so that a bill that can't be closed for now is closed by a later look.
func (b *Background) endSecond(ctx context.Context, note service.Second, customers []string) (err error) {
	// However it ends, one that is not done with is put off: once, however often it is tried before
	// that time has come.
	defer func() {
		if ctx.Err() == nil && !note.Due.After(b.now()) {
			err = errors.Join(seldom(note.Tried, err), b.o.Main.PutOffSecond(note.Subscription, b.dueAgain(note.Tried, refused(err))))
		}
	}()
	switch s, err := b.o.Till.Subscription(ctx, note.Subscription); {
	case errors.Is(err, pay.ErrMissing):
	case err != nil:
		return err
	default:
		if left, err := b.notToEnd(ctx, note, s); err != nil || left {
			return err
		}
	}
	if err := b.endSubscription(ctx, "second/"+note.Subscription, note.Organization, note.Subscription); err != nil {
		return err
	}
	ended, err := b.o.Till.Subscription(ctx, note.Subscription)
	if errors.Is(err, pay.ErrMissing) { // nothing is there to pay back
		return b.paidBack(note)
	}
	if err != nil {
		return err
	}
	return b.payBack(ctx, note, ended, customers)
}

// another says whether a subscription that a note of ours is about names another organization
// by now, one that is here. Nothing of it is to be touched then, neither ended nor given back, and
// our notes of it go. Whatever ends or gives back by a note asks here first. of is the
// organization the note is for, "" where it is nobody's.
func (b *Background) another(of string, s pay.Subscription) (bool, error) {
	if s.Organization == "" || s.Organization == of {
		return false, nil
	}
	switch _, err := b.o.Main.Organization(s.Organization); {
	case errors.Is(err, service.ErrNotFound):
		return false, nil
	case err != nil:
		return false, err
	}
	if err := b.o.Main.NoSecond(s.ID); err != nil {
		return false, err
	}
	if of == "" {
		return true, nil
	}
	missing, err := b.o.Main.Missing(of)
	if err == nil && missing.Subscription == s.ID {
		err = b.o.Main.MissingOver(of)
	}
	if err != nil {
		return false, err
	}
	change, err := b.o.Main.PaidChange(of)
	if err != nil {
		return false, err
	}
	for _, one := range append([]service.PaidChange{change}, change.Left...) {
		if one.Subscription == s.ID {
			if err := b.o.Main.PaidChangeOver(of, one.Key); err != nil {
				return false, err
			}
		}
	}
	return true, nil
}

// anothers is another for one that isn't read yet. One that Stripe doesn't have is nobody's.
func (b *Background) anothers(ctx context.Context, of, subscription string) (bool, error) {
	s, err := b.o.Till.Subscription(ctx, subscription)
	if errors.Is(err, pay.ErrMissing) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return b.another(of, s)
}

// notToEnd says that the second subscription of a note is not to be ended by that note: it is
// another organization's by now, or it goes on and names none, so that nobody knows whose it is.
// Whoever runs the service is told of that one once, and then its note goes too. One that names a
// deleted organization by now pays for nobody: its note becomes one of those. Of one that names an
// organization that nobody here knows the note goes: the email about what goes on for
// organizations that are not there tells of it.
func (b *Background) notToEnd(ctx context.Context, note service.Second, s pay.Subscription) (bool, error) {
	if moved, err := b.another(note.Organization, s); err != nil || moved {
		return moved, err
	}
	if s.State == pay.Ended || s.Organization == note.Organization {
		return false, nil
	}
	if s.Organization != "" {
		return b.forNobody(ctx, s)
	}
	if !b.once("formward.byhand/"+s.ID, func() bool {
		return b.toRunner("the email about a subscription that was made by hand", byHandEmail(note.Organization, true))
	}) {
		return true, nil
	}
	return true, b.o.Main.NoSecond(s.ID)
}

// forNobody takes over the note of a second subscription that names another organization, none of
// those that live, and says whether it is done with. Where an owner has deleted that one, or is at
// it, it is noted for nobody, in the place of whatever note there was, and ended.
func (b *Background) forNobody(ctx context.Context, s pay.Subscription) (bool, error) {
	at, err := b.o.Main.DeletedAt(s.Organization)
	if err != nil {
		return false, err
	}
	if at.IsZero() {
		if there, err := b.isThere(s.Organization); err != nil || there {
			return false, err
		}
		return true, b.o.Main.NoSecond(s.ID)
	}
	if err := b.o.Main.NoteSecond(service.Second{Subscription: s.ID, Customer: s.Customer}); err != nil {
		return false, err
	}
	b.endForNobody(ctx)
	return true, nil
}

// seconds is what is noted of the second subscriptions of one organization.
func (b *Background) seconds(organization string) ([]service.Second, error) {
	all, err := b.o.Main.Seconds()
	return slices.DeleteFunc(all, func(s service.Second) bool { return s.Organization != organization }), err
}

// owed goes on with the notes of second subscriptions that a look didn't end: one that stands
// itself by now is none, and of one that has ended only the pay back is left.
func (b *Background) owed(ctx context.Context, organization string) error {
	noted, err := b.seconds(organization)
	if err != nil || len(noted) == 0 {
		return err
	}
	kept, err := b.o.Main.Standing(organization)
	if err != nil && !errors.Is(err, service.ErrNotFound) {
		return err
	}
	var failed []error
	for _, note := range noted {
		switch {
		case note.PaidBack:
			b.tellSecond(note)
		case note.Subscription == kept.Subscription && (kept.State == pay.Active || kept.State == pay.Late):
			failed = append(failed, b.o.Main.NoSecond(note.Subscription))
		default:
			one, err := b.o.Till.Subscription(ctx, note.Subscription)
			switch {
			case errors.Is(err, pay.ErrMissing):
				err = b.paidBack(note)
			case err == nil:
				var left bool
				if left, err = b.notToEnd(ctx, note, one); err == nil && !left && one.State == pay.Ended {
					err = b.endSecond(ctx, note, nil)
				}
			}
			failed = append(failed, err)
		}
	}
	return errors.Join(failed...)
}

// paidBeside are the payments of the organization's other subscriptions, those of every customer
// that it is known to have, the ended ones too. What is owed of one and not given back yet counts
// as back. One that can't be read fails all of it: a sum that is worked out without it would stay.
func (b *Background) paidBeside(ctx context.Context, organization string, but pay.Subscription, found []string) (out []pay.Payment, err error) {
	kept, err := b.o.Main.Standing(organization)
	if err != nil && !errors.Is(err, service.ErrNotFound) {
		return nil, err
	}
	notes, err := b.seconds(organization)
	if err != nil {
		return nil, err
	}
	customers := append([]string{but.Customer, kept.Customer}, found...)
	ids := []string{kept.Subscription}
	owed := map[string]pay.Money{} // by invoice
	for _, note := range notes {
		customers, ids = append(customers, note.Customer), append(ids, note.Subscription)
		maps.Copy(owed, note.Owed)
	}
	slices.Sort(customers)
	for _, customer := range slices.Compact(customers) {
		if customer == "" {
			continue
		}
		all, err := b.theirs(ctx, customer)
		if err != nil {
			return nil, err
		}
		for _, one := range all {
			if one.Organization == organization {
				ids = append(ids, one.ID)
			}
		}
	}
	slices.Sort(ids)
	for _, id := range slices.Compact(ids) {
		if id == "" || id == but.ID {
			continue
		}
		one, err := b.o.Till.Subscription(ctx, id)
		if errors.Is(err, pay.ErrMissing) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if one.Organization != organization {
			continue
		}
		for _, payment := range one.Payments {
			if back, is := owed[payment.Invoice]; is && back.Amount > payment.PaidBack.Amount {
				payment.PaidBack = back
			}
			out = append(out, payment)
		}
	}
	return out, nil
}

// payBack gives back what is owed for one that has ended. That is worked out once, and kept
// before the first of it is given back: what becomes of the others meanwhile changes nothing of
// it. Each step can be done twice.
func (b *Background) payBack(ctx context.Context, note service.Second, ended pay.Subscription, customers []string) error {
	if note.Owed == nil {
		beside, err := b.paidBeside(ctx, note.Organization, ended, customers)
		if err != nil {
			return err
		}
		note.Owed = map[string]pay.Money{}
		for _, paid := range ended.Payments {
			if owed := pay.GoesBack(paid, ended.EndedAt, beside); owed.Amount > 0 {
				note.Owed[paid.Invoice] = owed
			}
		}
		if err := b.o.Main.NoteSecond(note); err != nil {
			return err
		}
	}
	var left []string
	for _, paid := range ended.Payments {
		owed, is := note.Owed[paid.Invoice]
		if !is {
			continue
		}
		back := paid.PaidBack
		if back.Amount < owed.Amount {
			var err error
			back, err = b.o.Till.PayBackPart(ctx, "second/"+paid.Invoice, paid.Invoice, owed)
			if refused(err) {
				left = append(left, paid.Invoice)
				continue
			}
			if err != nil {
				return err
			}
		}
		note.Back.Amount, note.Back.Currency = note.Back.Amount+back.Amount, owed.Currency
	}
	if len(left) > 0 {
		if err := b.leaveMoney(note.Organization, note.Subscription, "What was paid twice with a second subscription was not all given back.", left); err != nil {
			return err
		}
		// Nothing is left to ask for, and the email that says what came back isn't sent beside.
		if err := b.o.Main.SecondPaidBack(note.Subscription, note.Back); err != nil {
			return err
		}
		return b.o.Main.SecondTold(note.Subscription)
	}
	return b.paidBack(note)
}

// paidBack notes that nothing is left to give back, and tells whoever runs the service.
func (b *Background) paidBack(note service.Second) error {
	if err := b.o.Main.SecondPaidBack(note.Subscription, note.Back); err != nil {
		return err
	}
	b.tellSecond(note)
	return nil
}

// tellSecond writes the email about one that was ended, in the organization's turn. The note is
// read anew there: who had the turn before may have told of it. It asks nothing of Stripe: where
// the email doesn't go out, the note stays and it is tried again.
func (b *Background) tellSecond(of service.Second) {
	noted, err := b.seconds(of.Organization)
	b.say("the note of a second subscription", of.Organization, err)
	for _, note := range noted {
		if note.Subscription != of.Subscription || note.Told {
			continue
		}
		if b.toRunner("the email about a second subscription", secondEmail(note.Organization, note.Back)) {
			b.say("the note of a second subscription", note.Organization, b.o.Main.SecondTold(note.Subscription))
		}
	}
}

func secondEmail(organization string, back pay.Money) email {
	e := written("A second subscription was ended", "A second subscription was ended",
		"An organization paid for two subscriptions at once. One of them stands and the other was ended. Given back is what was paid for it for days that another one has paid for too, and for days after its end.",
		"", "", "Nothing has to be done. The organization, and what was given back:")
	given := "nothing was paid twice"
	if back.Amount > 0 {
		given = back.String()
	}
	e.Body = []letter.Span{{Text: organization + "\n" + given}}
	return e
}
