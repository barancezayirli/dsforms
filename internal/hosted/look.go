package hosted

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"hash/crc32"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/barancezayirli/formward/internal/handler"
	"github.com/barancezayirli/formward/internal/letter"
	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/sender"
	"github.com/barancezayirli/formward/internal/service"
)

// How a subscription stands is written down here alone, after Stripe was asked: news, whoever
// is back from the payment page and the round of the night give a reason to ask, and nothing
// they say is written down. Every step can be done twice, so that after a stop anywhere the
// next look ends the same.

const (
	// goneKind and leftKind are of the troubles: Stripe has no such thing for what was paid,
	// and subscriptions go on for organizations that this database doesn't have.
	goneKind, leftKind = "formward.gone", "formward.left"
	// believedGone is how long after the first answer that Stripe has no such subscription
	// a round believes it.
	believedGone = time.Hour
	// mostAway is after how many organizations in a row that Stripe didn't answer about a
	// night stops asking.
	mostAway = 3

	unknownStanding = "Stripe: how a subscription stands couldn't be taken over, and stays as it was"
	unreadNews      = "Stripe: what it told couldn't be looked at yet"
)

// why is the reason for a look, and what is known already.
type why struct {
	customers []string // that news or Stripe's list name as the organization's
	// listed are the organization's subscriptions as Stripe's whole list had them, nil where
	// that wasn't asked, and at is when it was.
	listed []pay.Subscription
	at     time.Time
	// lost collects, for a round, those for which Stripe has no such subscription: they are
	// judged when all have been looked at. nil is a look by itself.
	lost *[]unfound
}

// unfound is an organization whose subscription Stripe says it doesn't have.
type unfound struct {
	organization string
	kept         pay.Standing
	asked        time.Time
}

// orgTurn has the looks at one organization take turns. It is a channel of one, for the reason
// of mailNote.held; of more where so many may go on at once (turnsIn).
type orgTurn struct {
	turn  chan struct{}
	users int // that have it or wait for it, under Background.mu
}

// Look asks Stripe how the subscription of an organization stands, and writes that down. It is
// the only way in: news, somebody who is back from the payment page and the round of the night
// have it look, and none of them writes anything of what it was told. Two looks at one
// organization take turns, and those at two don't wait for each other.
//
// The error says that it isn't known now how it stands, and then all stays as it was. There is
// none where there is nothing to ask: without Stripe, and for an organization that Stripe
// doesn't know as a customer.
func (b *Background) Look(ctx context.Context, organization string) error {
	if b.o.Till == nil {
		return nil
	}
	ctx, done := b.endedByStop(ctx)
	defer done()
	return b.look(ctx, organization, why{})
}

// endedByStop is ctx, ended also once a stop begins: Stripe may take longer for an answer than
// a stop waits.
func (b *Background) endedByStop(ctx context.Context) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(ctx)
	b.o.Work.Go("", func() {
		select {
		case <-b.o.Work.Stopping():
			cancel()
		case <-ctx.Done():
		}
	})
	return ctx, cancel
}

// turnAt waits for the turn of an organization. ok is false where ctx ended first.
func (b *Background) turnAt(ctx context.Context, organization string) (release func(), ok bool) {
	return b.turnIn(ctx, b.till.looks, organization)
}

// turnIn waits for the turn of an organization among those in turns.
func (b *Background) turnIn(ctx context.Context, turns map[string]*orgTurn, organization string) (release func(), ok bool) {
	return b.turnsIn(ctx, turns, organization, 1)
}

// turnsIn is turnIn where so many of an organization go on at once. Every call with the same
// turns says the same number.
func (b *Background) turnsIn(ctx context.Context, turns map[string]*orgTurn, organization string, atOnce int) (release func(), ok bool) {
	b.mu.Lock()
	of := turns[organization]
	if of == nil {
		of = &orgTurn{turn: make(chan struct{}, atOnce)}
		turns[organization] = of
	}
	of.users++
	b.mu.Unlock()
	leave := func() {
		b.mu.Lock()
		defer b.mu.Unlock()
		if of.users--; of.users == 0 {
			delete(turns, organization)
		}
	}
	select {
	case of.turn <- struct{}{}:
		return func() { <-of.turn; leave() }, true
	case <-ctx.Done():
		leave()
		return nil, false
	}
}

// look is Look for a reason, with its failure said once.
func (b *Background) look(ctx context.Context, organization string, reason why) error {
	release, ok := b.turnAt(ctx, organization)
	if !ok {
		return ctx.Err()
	}
	defer release()
	err := b.askAll(ctx, organization, reason)
	if err != nil && b.o.Work.Stopped() { // that has not failed: the next start looks
		return err
	}
	b.say(unknownStanding, organization, err)
	return err
}

// askAll is a look in the organization's turn: how it stands, what is owed to it, and what is
// left of a change that was chosen.
func (b *Background) askAll(ctx context.Context, organization string, reason why) error {
	chosen, beside, err := b.ask(ctx, organization, reason)
	if err != nil {
		return err
	}
	// Each step goes by itself: what one of them is refused, or can't do now, keeps no other
	// from its turn.
	owed := b.owed(ctx, organization)
	// Where what was found isn't believed yet (lost), nothing is done about money either.
	acted, missing := b.whatIsMissing(ctx, organization, chosen)
	if acted {
		_, more, err := b.ask(ctx, organization, why{})
		missing = errors.Join(missing, more, err)
	}
	var taken []string
	wrote, finished := b.finish(ctx, organization, reason.listed != nil, &taken)
	// Whether a look after it failed, which no row keeps.
	var unseen error
	if wrote {
		_, more, err := b.ask(ctx, organization, why{})
		// What Stripe has just taken stays noted until a look has seen it there.
		for _, key := range taken {
			if err != nil {
				break
			}
			err = b.o.Main.PaidChangeOver(organization, key)
		}
		unseen = errors.Join(more, err)
	}
	failed := errors.Join(beside, owed, finished)
	var fresh young
	if failed != nil && !errors.As(failed, &fresh) && missing == nil && unseen == nil {
		return onRows{failed}
	}
	return errors.Join(failed, missing, unseen)
}

// onRows is the failure of a look of which all that failed stands on a row that says when it is
// due again. News that led to the look need not be kept for it.
type onRows struct{ error }

func (e onRows) Unwrap() error { return e.error }

// ask does the look, in the organization's turn, and gives the subscription that says how it
// stands, the zero one where Stripe has none. beside is what went wrong with a second
// subscription, which holds up nothing: with err nothing is known.
func (b *Background) ask(ctx context.Context, organization string, reason why) (chosen pay.Subscription, beside, _ error) {
	kept, err := b.o.Main.Standing(organization)
	if errors.Is(err, service.ErrNotFound) {
		return chosen, nil, nil // what goes on for one that isn't here is for leftOver
	}
	if err != nil {
		return chosen, nil, err
	}
	// Taken before the first question: an answer is as old as that.
	asked, listed := reason.at, reason.listed
	if listed == nil {
		asked = b.now()
		customers := reason.customers
		if kept.Customer != "" {
			customers = append([]string{kept.Customer}, customers...)
		}
		for n, customer := range customers {
			if slices.Index(customers, customer) != n {
				continue
			}
			all, err := b.theirs(ctx, customer)
			if err != nil {
				return chosen, nil, err
			}
			listed = append(listed, all...)
		}
		// Only news, which may be of one that was made by hand, asks the more.
		if len(reason.customers) > 0 {
			if err := b.byHand(organization, kept.Customer, listed, func(customer string) ([]pay.Subscription, error) {
				return b.o.Till.Unnamed(ctx, customer)
			}); err != nil {
				return chosen, nil, err
			}
		}
	}

	// Those that go on, and the one that is kept, unless that has ended.
	var ids []string
	for _, one := range listed {
		if one.Organization == organization && one.State != pay.Ended && !slices.Contains(ids, one.ID) {
			ids = append(ids, one.ID)
		}
	}
	if kept.Subscription != "" && kept.State != pay.Ended && !slices.Contains(ids, kept.Subscription) {
		ids = append(ids, kept.Subscription)
	}
	// News of one that has ended may be of money that went back since.
	if len(ids) == 0 && kept.Subscription != "" && len(reason.customers) > 0 {
		ids = append(ids, kept.Subscription)
	}
	var found []pay.Subscription
	var given *pay.Subscription // the kept one, where it names somebody else by now
	missing := false
	for _, id := range ids {
		one, err := b.o.Till.Subscription(ctx, id)
		switch {
		case errors.Is(err, pay.ErrMissing):
			missing = missing || id == kept.Subscription
		case err != nil:
			return chosen, nil, err
		case one.Organization == organization:
			found = append(found, one)
		case id == kept.Subscription && kept.State != pay.Ended:
			given = &one
		}
	}
	if len(found) == 0 {
		if given != nil {
			return chosen, nil, b.givenAway(organization, *given, asked)
		}
		if missing {
			one := unfound{organization, kept, asked}
			if reason.lost != nil {
				*reason.lost = append(*reason.lost, one)
				return chosen, nil, nil
			}
			b.missed(one)
		}
		return chosen, nil, nil
	}
	b.mu.Lock()
	delete(b.till.lostSince, organization)
	b.mu.Unlock()

	// Only what can be taken over stands beside others, and only that is ended. Where nothing
	// can, what is wrong with it is Settle's to say.
	sold, err := b.sold(found)
	if err != nil {
		return chosen, nil, err
	}
	change, err := b.o.Main.PaidChange(organization)
	if err != nil {
		return chosen, nil, err
	}
	var others []pay.Subscription
	if len(sold) > 0 {
		chosen, others = counts(endedByChoice(sold, change), kept.Subscription, asked)
	} else {
		chosen, _ = counts(endedByChoice(found, change), kept.Subscription, asked)
	}
	// Written before the other one is ended: else the organization could be left with neither.
	switch err := b.settleDue(organization, chosen, change, asked); {
	case errors.Is(err, service.ErrNotFound):
		return pay.Subscription{}, nil, nil // it is being deleted, which ends what it has
	case err != nil:
		return chosen, nil, err
	}
	b.letInNow(organization)
	// All of them are noted before the first is worked out, and each is given the customers of
	// all: one that is done with is noted no longer.
	customers := []string{chosen.Customer}
	for _, one := range others {
		note := service.Second{Subscription: one.ID, Customer: one.Customer, Organization: organization}
		if err := b.o.Main.NoteSecond(note); err != nil {
			return chosen, nil, err
		}
		customers = append(customers, one.Customer)
	}
	var ended []error
	for _, one := range others {
		ended = append(ended, b.second(ctx, organization, one, customers))
	}
	return chosen, errors.Join(ended...), nil
}

// byHand tells whoever runs the service, once for each, of subscriptions of an organization that
// somebody made at Stripe by a mistake that only they can mend: one for nothing that was ever
// sold here, and one that names no organization, so that who pays for it gets nothing. named are
// those that name an organization. The organization's customers are the one that is kept and
// those that something of ours was bought on: another one that merely names it counts for
// nothing. unnamedOf are those of a customer that name none. Nothing is changed.
func (b *Background) byHand(organization, customer string, named []pay.Subscription,
	unnamedOf func(customer string) ([]pay.Subscription, error)) error {
	customers := []string{customer}
	var odd []madeByHand
	for _, one := range named {
		if one.Organization != organization {
			continue
		}
		some, _, err := b.o.Main.Sold(one.Prices)
		if err != nil {
			return err
		}
		if some {
			customers = append(customers, one.Customer)
		} else {
			odd = append(odd, madeByHand{one, false})
		}
	}
	slices.Sort(customers)
	customers = slices.DeleteFunc(slices.Compact(customers), func(c string) bool { return c == "" })
	for _, c := range customers {
		unnamed, err := unnamedOf(c)
		if err != nil {
			return err
		}
		for _, one := range unnamed {
			some, _, err := b.o.Main.Sold(one.Prices)
			if err != nil {
				return err
			}
			odd = append(odd, madeByHand{one, some})
		}
	}
	for _, one := range odd {
		if one.State != pay.Ended && slices.Contains(customers, one.Customer) {
			b.once("formward.byhand/"+one.ID, func() bool {
				return b.toRunner("the email about a subscription that was made by hand", byHandEmail(organization, one.sold))
			})
		}
	}
	return nil
}

// madeByHand is one of them, and whether it is for something that is sold here: else its
// product says nothing of what it gives.
type madeByHand struct {
	pay.Subscription
	sold bool
}

func byHandEmail(organization string, sold bool) email {
	title := "A subscription for nothing that is sold here"
	what := "An organization's customer at Stripe has a subscription for a product without the settings of this service. Nothing was changed, and it gives the organization nothing."
	then := "End it in Stripe, or give its product the settings. The organization:"
	if sold {
		title = "A subscription that names no organization"
		what = "An organization's customer at Stripe has a subscription that names no organization. Nothing was changed, and it gives the organization nothing."
		then = "End it in Stripe. The organization:"
	}
	e := written(title, title, what, "", "", then)
	e.Body = []letter.Span{{Text: organization}}
	return e
}

// sold are those that can be taken over: all they are for is or was sold here.
func (b *Background) sold(all []pay.Subscription) (out []pay.Subscription, err error) {
	for _, one := range all {
		_, whole, err := b.o.Main.Sold(one.Prices)
		if err != nil {
			return nil, err
		}
		if whole {
			out = append(out, one)
		}
	}
	return out, nil
}

// givenAway settles an organization as one without a plan where the subscription that it had is
// another one's by now, one that is here. Nothing is paid back, and whoever runs the service is
// told once: the email is noted as owed before anything is settled, since no look comes here
// again. Where it names one that nobody knows nothing changes.
func (b *Background) givenAway(organization string, s pay.Subscription, asked time.Time) error {
	if moved, err := b.another(organization, s); err != nil || !moved {
		return err
	}
	if err := b.noteForRunner(organization, s.ID, theGiven, theGiven); err != nil {
		return err
	}
	defer b.tellByHand() // after the settling, which doesn't wait for the mail
	ended := s
	ended.State, ended.EndedAt = pay.Ended, asked
	err := b.settleDue(organization, ended, service.PaidChange{}, asked)
	if errors.Is(err, service.ErrNotFound) {
		return nil // it is being deleted
	}
	if err == nil {
		b.letInNow(organization)
	}
	return err
}

// settleDue writes how an organization stands by sub at the moment at, with what waits to be
// done of it.
func (b *Background) settleDue(organization string, sub pay.Subscription, change service.PaidChange, at time.Time) error {
	return b.o.Main.Settle(organization, waited(pay.StandsDue(sub, at), change))
}

// endedByChoice are these, where there are several, with the end that was chosen for one of them
// and that Stripe has yet to hear of: it counts from the midnight at which its month begins here,
// so that nothing is paid beside it.
func endedByChoice(found []pay.Subscription, c service.PaidChange) []pay.Subscription {
	if len(found) < 2 {
		return found
	}
	out := slices.Clone(found)
	for n, one := range out {
		of := current(c, one.ID)
		if of.Subscription == one.ID && pending(of) && of.EndsAll() && one.EndsAt.IsZero() {
			out[n].EndsAt = pay.MonthBegins(of.Turn)
		}
	}
	return out
}

// counts is which of an organization's subscriptions says how it stands, and those that are
// paid beside it. One that is paid and goes on stands before one that is paid and ends, that one
// before one that is late, and else the one that began earlier. kept is the id of the one that was kept:
// of two that began in the same second it stands, and where neither is kept the smaller id does, so
// that the choice doesn't hang on the order in which Stripe names them.
// One whose end is there by at, as it counts here, is none of them: it charges nothing any more,
// so that nothing is paid beside it, and it is left to run out.
func counts(found []pay.Subscription, kept string, at time.Time) (chosen pay.Subscription, others []pay.Subscription) {
	over := func(s pay.Subscription) bool {
		s.Payments = nil // one whose month went back still charges the next, until it is ended
		return pay.Stands(s, at).State == pay.Ended
	}
	paid := slices.DeleteFunc(slices.Clone(found), func(s pay.Subscription) bool {
		return s.State != pay.Active && s.State != pay.Late || over(s)
	})
	if len(paid) > 0 {
		behind := func(s pay.Subscription) int {
			switch {
			case s.State != pay.Active:
				return 2
			case s.EndsAt.IsZero():
				return 0
			}
			return 1
		}
		other := func(s pay.Subscription) int {
			if s.ID == kept {
				return 0
			}
			return 1
		}
		slices.SortFunc(paid, func(a, b pay.Subscription) int {
			return cmp.Or(behind(a)-behind(b), a.Began.Compare(b.Began), other(a)-other(b), cmp.Compare(a.ID, b.ID))
		})
		return paid[0], paid[1:]
	}
	// None is paid: one that may yet be, or else the kept one, which has ended.
	for _, one := range found {
		if !over(one) {
			return one, nil
		}
	}
	for _, one := range found {
		if one.ID == kept {
			return one, nil
		}
	}
	return found[0], nil
}

// subscriptions are all of a customer, or all of Stripe's list for "": page by page, and all
// of them or an error.
func (b *Background) subscriptions(ctx context.Context, customer string) ([]pay.Subscription, error) {
	all := []pay.Subscription{} // not nil: that says that nobody asked
	for after := ""; ; {
		some, next, err := b.o.Till.Subscriptions(ctx, customer, after)
		if err != nil {
			return nil, err
		}
		all = append(all, some...)
		if next == "" {
			return all, nil
		}
		after = next
	}
}

// theirs are the subscriptions of one customer. One that this account never had has none: it
// is kept from another account or from a test one, and the others are still to be asked.
func (b *Background) theirs(ctx context.Context, customer string) ([]pay.Subscription, error) {
	all, err := b.subscriptions(ctx, customer)
	if errors.Is(err, pay.ErrMissing) {
		return nil, nil
	}
	return all, err
}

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

// toRunner writes to whoever runs the service, and says whether it is done with: one that may
// have arrived is not sent again.
func (b *Background) toRunner(what string, e email) bool {
	if b.o.Accounts == nil {
		return true
	}
	return b.send(what, b.o.Accounts.Contact, e, "whoever runs the service")
}

// send writes to one address, as toRunner does.
func (b *Background) send(what, to string, e email, whose string) bool {
	done := b.o.Work.Begin("email")
	defer done()
	err := b.o.Accounts.mail(to, e, whose)
	if handler.Unsure(err) {
		err = nil
	}
	b.say(what, "", err)
	return err == nil
}

// warn tells whoever runs the service of a trouble, once until it is mended.
func (b *Background) warn(kind string, e email) {
	b.warnOfNew([]string{kind}, func([]int) email { return e })
}

// warnOfNew is one email about those of the troubles that they weren't told of, by their places.
func (b *Background) warnOfNew(kinds []string, write func(untold []int) email) {
	b.onceOfNew(kinds, func(untold []int) bool {
		return b.toRunner("the email about a trouble with Stripe", write(untold))
	})
}

// once sends an email under a name of its own that is noted when it has gone, so that it goes
// out once until the name is forgotten. It says whether it has gone.
func (b *Background) once(kind string, send func() bool) bool {
	return b.onceOfNew([]string{kind}, func([]int) bool { return send() })
}

// onceOfNew sends one email about those of the names that nothing went out under yet, by their
// places, and notes them when it has gone. It says whether all of them are told of.
func (b *Background) onceOfNew(kinds []string, send func(untold []int) bool) bool {
	b.till.warning <- struct{}{}
	defer func() { <-b.till.warning }()
	var untold []int
	var err error
	for n, kind := range kinds {
		var warned bool
		if warned, err = b.o.Main.Warned(kind); err != nil {
			break
		}
		if !warned {
			untold = append(untold, n)
		}
	}
	if err == nil && len(untold) > 0 {
		if !send(untold) {
			return false
		}
		for _, n := range untold {
			err = errors.Join(err, b.o.Main.NoteWarned(kinds[n]))
		}
	}
	b.say("the note of a trouble with Stripe", "", err)
	return err == nil
}

// mended forgets that whoever runs the service was told of a trouble.
func (b *Background) mended(kind string) {
	b.say("the note of a trouble with Stripe", "", b.o.Main.WarningOver(kind))
}

// warningNotes are the troubles that were told of and aren't over, read once for all of a night.
func (b *Background) warningNotes() map[string]time.Time {
	notes, err := b.o.Main.Warnings()
	b.say("the notes of troubles with Stripe", "", err)
	return notes
}

// mendedOf is mended where there is such a note: there is none to take away else.
func (b *Background) mendedOf(notes map[string]time.Time, kind string) {
	if _, told := notes[kind]; told {
		b.mended(kind)
	}
}

// marked keeps when Stripe first had no such subscription for an organization, and says
// whether that is so of another one too.
func (b *Background) marked(one unfound) (first time.Time, several bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	first, known := b.till.lostSince[one.organization]
	if !known {
		first = one.asked
		b.till.lostSince[one.organization] = first
	}
	return first, len(b.till.lostSince) > 1
}

// missed is one answer to a look by itself that Stripe has no such subscription. It is only
// marked: that it is so is believed by a round, which sees the rest of the account.
func (b *Background) missed(one unfound) {
	if _, several := b.marked(one); several {
		b.warn(goneKind, goneEmail())
	}
}

// judge is what a round makes of those for which Stripe has no such subscription. ours says
// whether Stripe's list has anything of what is sold here: an account without is more likely
// the wrong one, however many pay. One alone is believed to be gone where it was marked an
// hour before or more, and never while another one is marked. whole says that all that had a
// reason to be asked about were: then a mark of one that wasn't missed this time is dropped.
func (b *Background) judge(ctx context.Context, all []unfound, ours, whole bool, notes map[string]time.Time) {
	if whole {
		b.mu.Lock()
		maps.DeleteFunc(b.till.lostSince, func(organization string, _ time.Time) bool {
			return !slices.ContainsFunc(all, func(one unfound) bool { return one.organization == organization })
		})
		b.mu.Unlock()
	}
	if ours {
		for _, one := range all {
			b.marked(one)
		}
		b.mu.Lock()
		none := len(b.till.lostSince) == 0
		b.mu.Unlock()
		if none {
			b.mendedOf(notes, goneKind)
		}
	}
	switch {
	case len(all) == 0:
	case len(all) > 1 || !ours:
		b.warn(goneKind, goneEmail())
	default:
		release, ok := b.turnAt(ctx, all[0].organization)
		if !ok {
			return
		}
		defer release()
		b.say(unknownStanding, all[0].organization, b.believe(all[0]))
	}
}

// believe writes down that the subscription of one organization has ended, where that is to be
// believed.
func (b *Background) believe(one unfound) error {
	first, several := b.marked(one)
	switch {
	case several:
		b.warn(goneKind, goneEmail())
		return nil
	case one.asked.Sub(first) < believedGone:
		return nil
	}
	err := b.o.Main.Settle(one.organization, pay.Standing{Subscription: one.kept.Subscription, Customer: one.kept.Customer,
		State: pay.Ended, PaidUntil: one.kept.PaidUntil, Asked: one.asked})
	if err == nil {
		b.letInNow(one.organization)
		b.mu.Lock()
		delete(b.till.lostSince, one.organization)
		b.mu.Unlock()
	}
	if errors.Is(err, service.ErrNotFound) { // it is being deleted
		return nil
	}
	return err
}

// anySold says whether one of these is for something that is sold here, or was.
func (b *Background) anySold(all []pay.Subscription) (bool, error) {
	for _, one := range all {
		if some, _, err := b.o.Main.Sold(one.Prices); some || err != nil {
			return some, err
		}
	}
	return false, nil
}

// leftOver ends what goes on for an organization that an owner deleted (EndForNobody). Nothing
// else is ended for having no organization here: one that this database never had may be a
// customer all the same, with an older folder put back, or another business's on the same
// account. For those that are for something of ours whoever runs the service is told, once.
func (b *Background) leftOver(ctx context.Context, all []pay.Subscription, notes map[string]time.Time) error {
	deleted, there := map[string]bool{}, map[string]bool{} // of each organization, asked once
	var unknown []string
	var failed []error
	for _, one := range all {
		of := one.Organization
		if of == "" || one.State == pay.Ended {
			continue
		}
		was, asked := deleted[of]
		if !asked {
			var err error
			var at time.Time
			at, err = b.o.Main.DeletedAt(of)
			if was = !at.IsZero(); err != nil {
				return err
			}
			deleted[of] = was
		}
		if was {
			failed = append(failed, b.EndForNobody(ctx, one))
			continue
		}
		ours, _, err := b.o.Main.Sold(one.Prices)
		if err != nil {
			return err
		}
		if !ours || there[of] || slices.Contains(unknown, of) {
			continue
		}
		switch _, err := b.o.Main.Standing(of); {
		case errors.Is(err, service.ErrNotFound):
			unknown = append(unknown, of)
		case err != nil:
			return err
		default:
			there[of] = true
			b.mendedOf(notes, leftKind+"/"+of)
		}
	}
	kinds := make([]string, len(unknown))
	for n, of := range unknown {
		kinds[n] = leftKind + "/" + of
	}
	b.warnOfNew(kinds, func(untold []int) email {
		var of []string
		for _, n := range untold {
			of = append(of, unknown[n])
		}
		return leftEmail(of)
	})
	return errors.Join(failed...)
}

// newsAway is how long a turn of the news goes on once Stripe didn't answer about one.
const newsAway = 25 * time.Second

// lookAtCustomers looks at whoever Stripe told something of, once for each organization. What
// couldn't be looked at stays noted.
func (b *Background) lookAtCustomers(ctx context.Context) {
	select {
	case b.till.news <- struct{}{}:
	case <-ctx.Done():
		return
	}
	defer func() { <-b.till.news }()
	clean := true
	said := func(err error) {
		if err != nil && !b.o.Work.Stopped() {
			clean = false
			b.say(unreadNews, "", err)
		}
	}
	defer func() {
		if clean { // so that the next failure is said again
			b.say(unreadNews, "", nil)
		}
	}()
	all, err := b.o.Main.NewsToLookAt(pay.ACustomer)
	if err != nil {
		said(err)
		return
	}
	noted, err := b.o.Main.Seconds()
	if err != nil {
		said(err)
		return
	}
	owes := map[string]bool{}
	// A turn has its time from here on, for all that it asks. Once Stripe didn't answer and the
	// time is over, or didn't answer a few times in a row, what is left is for another turn: one
	// that doesn't answer takes long enough that a few of them are more than the time there is.
	away, began := 0, time.Now() // away is how many in a row
	spent := func() bool { return away >= mostAway || away > 0 && time.Since(began) >= newsAway }
	answered := func(err error) {
		if errors.Is(err, pay.ErrAway) {
			away++
		} else {
			away = 0
		}
	}
	of := map[string]string{} // the organization of a customer, as other news name it
	for _, n := range all {
		if n.Organization != "" && n.Customer != "" {
			of[n.Customer] = n.Organization
		}
	}
	var done []string
	waits := map[string][]string{} // of each news that has organizations to look at
	hints := map[string][]string{} // the customers of each organization
	var order []string             // those that are to be looked at next
	add := func(organization, customer string) {
		if !slices.Contains(order, organization) {
			order = append(order, organization)
		}
		if customer != "" {
			hints[organization] = append(hints[organization], customer)
		}
	}
	failed := map[string]bool{} // by organization
	var gone []string
	lookAll := func() {
		failedLast(b, order, func(id string) string { return id })
		for _, organization := range order {
			// What isn't come to isn't done: its news stays.
			if ctx.Err() != nil || spent() {
				failed[organization] = true
				continue
			}
			switch _, err := b.o.Main.Standing(organization); {
			case errors.Is(err, service.ErrNotFound):
				gone = append(gone, organization)
				if owes[organization] {
					_ = b.look(ctx, organization, why{}) // said by the look, and noted until it is done
				}
			case err != nil:
				said(err)
				failed[organization] = true
			default:
				err := b.look(ctx, organization, why{customers: hints[organization]})
				b.asking(organization, err)
				var kept onRows
				failed[organization] = err != nil && !errors.As(err, &kept)
				answered(err)
			}
		}
		order = nil
	}

	// Those that are named need no asking who it is, and come first. With them what is left to do
	// with a second subscription: an email that didn't go out asks nothing of Stripe, and for
	// money that isn't back the organization is looked at.
	var unnamed []pay.News
	for _, n := range all {
		if n.Organization == "" {
			unnamed = append(unnamed, n)
			continue
		}
		waits[n.ID] = []string{n.Organization}
		add(n.Organization, n.Customer)
	}
	for _, note := range noted {
		if note.Organization == "" { // for nobody: endForNobody's, and nothing is paid back by itself
			continue
		}
		if note.PaidBack {
			if release, ok := b.turnAt(ctx, note.Organization); ok {
				b.tellSecond(note)
				release()
			}
			continue
		}
		if note.Due.After(b.now()) {
			continue
		}
		owes[note.Organization] = true
		add(note.Organization, note.Customer)
	}
	lookAll()

	// A change that was chosen and isn't finished.
	due, err := b.o.Main.ChangesDue(b.now())
	said(err)
	for _, one := range due {
		add(one, "")
	}
	// A payment that is missing, when something is to be done about it.
	owing, err := b.o.Main.MissingDue(b.now())
	said(err)
	for _, one := range owing {
		add(one, "")
	}
	lookAll()

	failedLast(b, unnamed, func(n pay.News) string { return n.ID })
	for _, n := range unnamed {
		if ctx.Err() != nil {
			return
		}
		customer := n.Customer
		if customer != "" && of[customer] != "" {
			waits[n.ID] = []string{of[customer]}
			continue
		}
		if spent() {
			continue
		}
		var err error
		if customer == "" && n.Payment != "" {
			customer, err = b.o.Till.Payer(ctx, n.Payment)
			answered(err)
			if errors.Is(err, pay.ErrMissing) {
				err = nil
			}
		}
		var organizations []string
		switch {
		case err != nil:
		case of[customer] != "":
			organizations = []string{of[customer]}
		case customer != "":
			var theirs []pay.Subscription
			theirs, err = b.theirs(ctx, customer)
			answered(err)
			for _, one := range theirs {
				if !slices.Contains(organizations, one.Organization) {
					organizations = append(organizations, one.Organization)
				}
			}
		}
		b.asking(n.ID, err)
		if err != nil {
			said(err)
			continue
		}
		if len(organizations) == 0 {
			done = append(done, n.ID)
			continue
		}
		waits[n.ID] = organizations
		// Looked at as it is found: after all of them the time could be over, each turn anew.
		for _, one := range organizations {
			if !slices.Contains(hints[one], customer) {
				add(one, customer)
			}
		}
		lookAll()
	}
	if len(gone) > 0 {
		list, err := b.subscriptions(ctx, "")
		if err == nil {
			err = b.leftOver(ctx, list, b.warningNotes())
		}
		said(err)
		for _, one := range gone {
			failed[one] = err != nil
		}
	}
	for id, organizations := range waits {
		if !slices.ContainsFunc(organizations, func(one string) bool { return failed[one] }) {
			done = append(done, id)
		}
	}
	if len(done) > 0 {
		said(b.o.Main.NewsLookedAt(done...))
	}
}

// compare holds Stripe's list against what is kept, once a night: what never came as news is
// found by it. It asks for the list page by page, and then in full about those whose entry
// there differs from what is kept, those that are marked as gone, and a seventh of the others,
// so that each is asked about once a week. Where Stripe has too many questions it waits and goes
// on (patiently); it stops for the night where that doesn't help, or Stripe doesn't answer some
// in a row.
func (b *Background) compare(ctx context.Context) (found compared) {
	found.unsettled = map[string]bool{}
	if b.o.Till == nil {
		return
	}
	found.notes = b.warningNotes()
	ctx, done := b.endedByStop(ctx)
	defer done()
	said := func(err error) {
		if !b.o.Work.Stopped() {
			b.say("Stripe: its subscriptions couldn't be compared", "", err)
		}
	}
	asked := b.now()
	begun := time.Now()
	// The same walk has those that name no organization, which the list leaves out.
	var nameless, all []pay.Subscription
	err := b.patiently(ctx, begun, func() (err error) {
		nameless = nil
		all, err = b.subscriptions(pay.WithNameless(ctx, &nameless), "")
		return err
	})
	if err != nil {
		said(err)
		return
	}
	theirs := map[string][]pay.Subscription{}
	for _, one := range all {
		if one.Organization != "" {
			theirs[one.Organization] = append(theirs[one.Organization], one)
		}
	}
	ofCustomer := map[string][]pay.Subscription{}
	for _, one := range nameless {
		ofCustomer[one.Customer] = append(ofCustomer[one.Customer], one)
	}
	ended := b.leftOver(ctx, all, found.notes)
	organizations, err := b.o.Main.Organizations()
	if err != nil {
		said(errors.Join(ended, err))
		return
	}
	// Which seventh it is goes by the day and the id, and by nothing that the program remembers
	// or that changes with who else there is: it may start anew each day.
	day := uint32(asked.Unix() / int64(24*60*60))
	// Where it begins goes by the day too: what ends the round at one of them does so at another
	// one the next night.
	slices.SortFunc(organizations, func(a, b service.Organization) int { return cmp.Compare(a.ID, b.ID) })
	if n := len(organizations); n > 0 {
		from := int(day) % n
		organizations = append(organizations[from:], organizations[:from]...)
	}
	// Each with a payment that is missing: what to do about it shows in no list.
	owing, err := b.o.Main.MissingAll()
	if err != nil {
		ended = errors.Join(ended, err)
	}
	// Money that went back changes no subscription: a week of it is asked for, and whatever is
	// older a seventh has come to.
	var back []string
	err = b.patiently(ctx, begun, func() (err error) {
		back, err = b.o.Till.GoneBack(ctx, asked.Add(-8*24*time.Hour))
		return err
	})
	if err != nil {
		ended = errors.Join(ended, err)
	}
	var missing []unfound
	var stopped error
	away, whole := 0, true
	for n, o := range organizations {
		if ctx.Err() != nil {
			return
		}
		kept, err := b.o.Main.Standing(o.ID)
		if err != nil {
			ended, whole = errors.Join(ended, err), false
			found.unsettled[o.ID] = true
			continue
		}
		of := func(customer string) ([]pay.Subscription, error) { return ofCustomer[customer], nil }
		if err := b.byHand(o.ID, kept.Customer, theirs[o.ID], of); err != nil {
			ended = errors.Join(ended, err)
		}
		goes := slices.ContainsFunc(theirs[o.ID], func(s pay.Subscription) bool { return s.State != pay.Ended })
		if !goes && (kept.Subscription == "" || kept.State == pay.Ended) {
			continue
		}
		differs, err := b.differs(kept, theirs[o.ID])
		if err != nil {
			ended, whole = errors.Join(ended, err), false
			found.unsettled[o.ID] = true
			continue
		}
		b.mu.Lock()
		_, marked := b.till.lostSince[o.ID]
		b.mu.Unlock()
		// Whose paid month is over here may have been charged the next one with no news of it.
		over := !kept.PaidUntil.IsZero() && !asked.Before(kept.PaidUntil)
		if !differs && !marked && !over && !slices.Contains(owing, o.ID) && !slices.Contains(back, kept.Customer) && (crc32.ChecksumIEEE([]byte(o.ID))+day)%7 != 0 {
			continue
		}
		// Its failure is said by the look, and it is looked at again another night.
		before := len(missing)
		err = b.patiently(ctx, begun, func() error {
			missing = missing[:before] // what a try that is run again noted is not noted twice
			return b.look(ctx, o.ID, why{listed: append([]pay.Subscription{}, theirs[o.ID]...), at: asked, lost: &missing})
		})
		if err != nil {
			found.unsettled[o.ID] = true
		}
		if errors.Is(err, pay.ErrAway) {
			away++
		} else {
			away = 0
		}
		if away >= mostAway {
			// The list was just read: where it can be read again, the trouble is theirs alone.
			if _, _, again := b.o.Till.Subscriptions(ctx, "", ""); again == nil {
				away = 0
			}
		}
		if errors.Is(err, pay.ErrBusy) || away >= mostAway || time.Since(begun) >= b.comparing() {
			stopped, whole = err, false
			for _, left := range organizations[n+1:] {
				found.unsettled[left.ID] = true // whether the list names it or not
			}
			break
		}
	}
	said(errors.Join(ended, stopped))
	if ctx.Err() != nil {
		return
	}
	// One that Stripe has no more, as it says, isn't known to have nothing until that is
	// believed.
	for _, one := range missing {
		found.unsettled[one.organization] = true
	}
	found.listed = true
	ours, err := b.anySold(all)
	if err != nil {
		said(err)
		return
	}
	b.judge(ctx, missing, ours, whole, found.notes)
	return
}

// comparing is how long a comparison may go on: the night waits for it before it deletes. Who is
// left is put off, and comes round with the day's starting place.
func (b *Background) comparing() time.Duration { return cmp.Or(b.o.ComparingFor, shortComparison) }

// shortComparison is its time where none is set.
const shortComparison = 40 * time.Second

// After an answer that there are too many questions the comparison waits as long as Stripe
// says, a few seconds where it says nothing, and never longer than longestWait. It asks the
// same so many times more.
const (
	usualWait, longestWait = 3 * time.Second, 10 * time.Second
	mostWaits              = 3
)

// patiently is ask, asked again after a wait while Stripe has too many questions. It gives up
// where the wait would go past the time of a comparison that began at begun.
func (b *Background) patiently(ctx context.Context, begun time.Time, ask func() error) error {
	for n := 0; ; n++ {
		err := ask()
		if !errors.Is(err, pay.ErrBusy) || n >= mostWaits {
			return err
		}
		wait := min(cmp.Or(pay.Wait(err), usualWait), longestWait)
		if time.Since(begun)+wait >= b.comparing() {
			return err
		}
		select {
		case <-ctx.Done():
			return err
		case <-time.After(wait):
		}
	}
}

// differs says whether Stripe's list says anything else of an organization than what is kept:
// its state, the month that runs, its prices, its end or a change that waits.
func (b *Background) differs(kept pay.Standing, listed []pay.Subscription) (bool, error) {
	going := slices.DeleteFunc(slices.Clone(listed), func(s pay.Subscription) bool { return s.State == pay.Ended })
	sold, err := b.sold(going)
	if err != nil {
		return false, err
	}
	if len(sold) > 0 {
		going = sold
	}
	if len(going) != 1 {
		return len(going) > 1 || kept.Subscription != "" && kept.State != pay.Ended, nil
	}
	now := pay.StandsDue(going[0], kept.Asked)
	ids := func(all []pay.Price) (out []string) {
		for _, one := range all {
			out = append(out, one.ID)
		}
		slices.Sort(out)
		return out
	}
	return now.Subscription != kept.Subscription || now.State != kept.State || !now.PaidUntil.Equal(kept.PaidUntil) || !now.NextAt.Equal(kept.NextAt) ||
		!slices.Equal(ids(now.Prices), ids(kept.Prices)) || !slices.Equal(ids(now.Next), ids(kept.Next)), nil
}

// givenEmail names the two organizations by our ids of them.
func givenEmail(organization, subscription string) email {
	e := written("A subscription was given to another organization", "A subscription was given to another organization",
		"At Stripe, the subscription of an organization names another one now. The first one has no subscription any more and is on the first plan. Nothing at Stripe was changed, and nothing was paid back.",
		"", "", "The organization that had it, and its id at Stripe:")
	e.Body = []letter.Span{{Text: organization + "\n" + subscription}}
	return e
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

func goneEmail() email {
	return written("Stripe says that it has no such subscription", "Stripe says that it has no such subscription",
		"For more than one organization Stripe says that it has no subscription that was paid. Nothing was changed. Is STRIPE_KEY the key of the right account?",
		"", "", "What organizations have stays as it is until Stripe knows them again, or their subscriptions are ended there.")
}

// leftEmail names the organizations by our ids of them, which were read back from Stripe,
// where somebody may have typed anything.
func leftEmail(organizations []string) email {
	e := written("Subscriptions of organizations that are not there", "Subscriptions of organizations that are not there",
		"Stripe has subscriptions that go on for organizations that this service doesn't have, and that no owner deleted here. None was ended, and nothing was paid back. Was the service started on an empty or an older data folder?",
		"", "", "Start it on the right data folder. A subscription that has no organization any more can be cancelled in Stripe. The organizations are these:")
	var lines []string
	for _, one := range organizations[:min(len(organizations), mostNamed)] {
		lines = append(lines, sender.OneLine(one, sender.BreaksOrTurns))
	}
	if more := len(organizations) - len(lines); more > 0 {
		lines = append(lines, fmt.Sprintf("and %d more", more))
	}
	e.Body = []letter.Span{{Text: strings.Join(lines, "\n")}}
	return e
}

// waited is how an organization stands with what is wished while a change that was paid back is
// put back: Stripe may not have it until that is done, and it holds from its day all the same.
func waited(s pay.Standing, c service.PaidChange) pay.Standing {
	c = current(c, s.Subscription)
	back := c.Kind == service.ChangeBack
	if s.State != pay.Active && s.State != pay.Late || !back && !(c.Kind == service.ChangeLess && strings.HasPrefix(c.Key, undone)) {
		return s
	}
	// The month that the wish was for has come, and Stripe isn't set to it yet.
	if back && c.After != nil && s.PaidUntil.After(c.Turn) {
		s.Prices = c.After
	}
	from, wish := c.NextFrom, c.Later
	if from.IsZero() {
		if c.After == nil {
			return s
		}
		from, wish = c.Turn, c.After
	}
	s.Next, s.NextAt = wish, time.Time{}
	if wish != nil {
		s.NextAt = pay.MonthBegins(from)
	}
	return s
}
