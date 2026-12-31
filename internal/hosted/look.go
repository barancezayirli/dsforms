package hosted

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/barancezayirli/formward/internal/pay"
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
	// found, where it is not nil, gets those of the organization that go on, as they were read
	// before anything was done. It stays nil where how it stands couldn't be read and written.
	found *[]pay.Subscription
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
	d, err := b.deedsOf(organization)
	if err != nil {
		return err
	}
	var found []pay.Subscription
	asker := reason.found
	reason.found = &found
	chosen, beside, err := b.ask(ctx, organization, reason)
	if err != nil {
		// Also where it can't be said how it stands, and never can: a suspended one is not charged, and one
		// that was opened again is.
		if _, is := d.suspended(); (is || d.owes == service.DidCharge) && !b.o.Work.Stopped() {
			_, stopped := b.forDeed(ctx, organization, d, pay.Subscription{}, nil)
			return errors.Join(err, stopped)
		}
		return errors.Join(err, b.waitsForDeed(organization, d))
	}
	// Given also where a later step fails: how it stands is read and written by now.
	if asker != nil {
		*asker = append([]pay.Subscription{}, found...)
	}
	// Each step goes by itself: what one of them is refused, or can't do now, keeps no other
	// from its turn.
	owed := b.owed(ctx, organization)
	// Before anything else at Stripe: what a suspension or its end asks for.
	held, forDeed := b.forDeed(ctx, organization, d, chosen, found)
	// Where what was found isn't believed yet (lost), nothing is done about money either.
	acted, missing := b.whatIsMissing(ctx, organization, chosen)
	if acted {
		_, more, err := b.ask(ctx, organization, why{})
		missing = errors.Join(missing, more, err)
	}
	missing = errors.Join(missing, forDeed)
	var taken []string
	var wrote bool
	var finished error
	if !held { // nothing that was chosen is done at Stripe meanwhile
		wrote, finished = b.finish(ctx, organization, reason.listed != nil, &taken)
	}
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
	if reason.found != nil {
		*reason.found = found
	}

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
	if chosen, err = b.backToNewer(ctx, organization, chosen); err != nil {
		return chosen, nil, err
	}
	if change, err = b.o.Main.PaidChange(organization); err != nil {
		return chosen, nil, err
	}
	if err := b.boughtBesideACopy(organization, kept, chosen, change); err != nil {
		return chosen, nil, err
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

// settleDue writes how an organization stands by sub at the moment at, with what waits to be
// done of it.
func (b *Background) settleDue(organization string, sub pay.Subscription, change service.PaidChange, at time.Time) error {
	return b.o.Main.Settle(organization, waited(pay.StandsDue(sub, at), change))
}

// boughtBesideACopy takes up a purchase of which nothing is kept here while something is noted:
// what is here comes out of a copy from before it. It is taken up as a choice before it, so that
// the note that the copy knows, and no other, gives way to it (finishOne).
func (b *Background) boughtBesideACopy(organization string, kept pay.Standing, sub pay.Subscription, change service.PaidChange) error {
	// The note is Stripe's where a request of ours made it, and else the one that the copy knows.
	before := notedAt(sub)
	if !sub.NotedHere {
		if before = nil; !kept.NextAt.IsZero() {
			before = append([]pay.Price{}, kept.Next...)
		}
	}
	if kept.Subscription != sub.ID || before == nil || current(change, sub.ID).Key != "" {
		return nil
	}
	turn := kept.PaidUntil.Truncate(time.Second)
	then := service.PaidChange{Held: kept.Prices, Before: before, Turn: turn, Until: turn}
	paid, is := boughtSince(sub, then, time.Time{})
	// Of a note that the copy doesn't know, made at the very moment of the purchase, nothing says
	// which came first: it stays.
	if !is || !b.now().Before(turn) || kept.NextAt.IsZero() && paid.Asked.Equal(sub.NotedAsked) {
		return nil
	}
	// One that is watched is not out of a copy: it is looked for by itself (findWatched).
	watched, err := b.o.Main.Watched(organization)
	if err != nil || slices.ContainsFunc(watched, func(w service.Watched) bool { return w.Change.Key == paid.Key }) {
		return err
	}
	if paid.After, err = b.carried(paid.Prices, then.Before, then.Held); err != nil {
		return err
	}
	paid.Subscription = sub.ID
	return b.o.Main.KeepPaidChange(organization, paid)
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
	err := pay.EveryPage(func(after string) ([]pay.Subscription, string, error) {
		return b.o.Till.Subscriptions(ctx, customer, after)
	},
		func(some []pay.Subscription) { all = append(all, some...) })
	if err != nil {
		return nil, err
	}
	return all, nil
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

// waited is how an organization stands with what is wished while a change that was paid back is
// put back: Stripe may not have it until that is done, and it holds from its day all the same.
func waited(s pay.Standing, c service.PaidChange) pay.Standing {
	c = current(c, s.Subscription)
	back := c.Kind == service.ChangeBack
	// What was bought does away with what was noted, which Stripe may not have been told yet.
	if isIn(c, s.Prices) && !s.PaidUntil.After(c.Turn) {
		s.Next, s.NextAt = c.After, time.Time{}
		if c.After != nil {
			s.NextAt = pay.MonthBegins(c.Turn)
		}
		return s
	}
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
