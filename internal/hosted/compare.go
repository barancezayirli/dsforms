package hosted

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"hash/crc32"
	"maps"
	"slices"
	"time"

	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/ratelimit"
	"github.com/barancezayirli/formward/internal/sender"
	"github.com/barancezayirli/formward/internal/service"
)

const unreadNews = "Stripe: what it told couldn't be looked at yet"

// unfound is an organization whose subscription Stripe says it doesn't have.
type unfound struct {
	organization string
	kept         pay.Standing
	asked        time.Time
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
// found by it. It asks for the list page by page, and for the one of what was paid lately, and
// then in full about those whose entry differs from what is kept, those that are marked as gone,
// those that paid lately, and a seventh of the others, so that each is asked about once a week,
// in that order. Each that is asked about has what was paid held beside what is there (paid.go).
// Where Stripe has too many questions it waits and goes on (patiently); it stops for the night
// where that doesn't help, or Stripe doesn't answer some in a row.
func (b *Background) compare(ctx context.Context) (found compared) {
	found.unsettled = map[string]bool{}
	if b.o.Till == nil {
		return
	}
	found.notes = b.warningNotes()
	ctx, done := b.endedByStop(ctx)
	defer done()
	ctx = pay.Paced(ctx, ratelimit.NewPace(asksASecond).Await)
	// Said once for a night, so that a trouble that lasts is one line.
	var failed []error
	defer func() {
		if !b.o.Work.Stopped() {
			b.say("Stripe: its subscriptions couldn't be compared", "", errors.Join(failed...))
		}
	}()
	said := func(err error) {
		if err != nil {
			failed = append(failed, err)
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
	paid, err := b.paidLately(ctx, begun, asked)
	if err != nil {
		ended = errors.Join(ended, err)
	}
	var missing []unfound
	var stopped error
	away, whole := 0, true
	var queue []toAsk
	for _, o := range organizations {
		if ctx.Err() != nil {
			return
		}
		kept, err := b.o.Main.Standing(o.ID)
		if err != nil {
			ended, whole, paid.whole = errors.Join(ended, err), false, false
			found.unsettled[o.ID] = true
			continue
		}
		of := func(customer string) ([]pay.Subscription, error) { return ofCustomer[customer], nil }
		if err := b.byHand(o.ID, kept.Customer, theirs[o.ID], of); err != nil {
			ended = errors.Join(ended, err)
		}
		goes := slices.ContainsFunc(theirs[o.ID], func(s pay.Subscription) bool { return s.State != pay.Ended })
		newest := paid.newest(kept.Customer, theirs[o.ID])
		was := paid.kept[o.ID]
		// One that ended and has a payment to judge is looked at all the same.
		if !goes && (kept.Subscription == "" || kept.State == pay.Ended && !toJudge(was, newest)) {
			if was.Differs != "" {
				ended = errors.Join(ended, b.judged(ctx, paid, o.ID, verdict{known: true}, newest))
			}
			continue
		}
		differs, err := b.differs(kept, theirs[o.ID])
		if err != nil {
			ended, whole, paid.whole = errors.Join(ended, err), false, false
			found.unsettled[o.ID] = true
			continue
		}
		b.mu.Lock()
		_, marked := b.till.lostSince[o.ID]
		b.mu.Unlock()
		// Whose paid month is over here may have been charged the next one with no news of it.
		over := !kept.PaidUntil.IsZero() && !asked.Before(kept.PaidUntil)
		one := toAsk{organization: o.ID, newest: newest}
		differed := was.Differs != ""
		switch {
		case differs || marked || over || slices.Contains(owing, o.ID) || slices.Contains(back, kept.Customer) || differed && !was.Told:
		case toJudge(was, newest):
			one.rank = 1
		case differed || (crc32.ChecksumIEEE([]byte(o.ID))+day)%7 == 0:
			one.rank = 2
		default:
			continue
		}
		queue = append(queue, one)
	}
	slices.SortStableFunc(queue, func(a, b toAsk) int { return cmp.Compare(a.rank, b.rank) })
	for n, one := range queue {
		if ctx.Err() != nil {
			return
		}
		id := one.organization
		// Its failure is said by the look, and it is looked at again another night.
		before := len(missing)
		err := b.lookAndJudge(ctx, begun, paid, id, one.newest, why{listed: append([]pay.Subscription{}, theirs[id]...), at: asked, lost: &missing},
			func() { missing = missing[:before] }) // what a try that is run again noted is not noted twice
		if err != nil {
			found.unsettled[id], paid.whole = true, false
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
			stopped, whole, paid.whole = err, false, false
			for _, left := range queue[n+1:] {
				found.unsettled[left.organization] = true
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
	said(b.tellDiffering(ctx))
	if paid.whole {
		said(b.o.Main.PaidNightDone(asked))
	}
	ours, err := b.anySold(all)
	if err != nil {
		said(err)
		return
	}
	b.judge(ctx, missing, ours, whole, found.notes)
	return
}

// toAsk is one that a comparison asks about in full. Those of a smaller rank come first: what
// shows that something differs, then who paid lately, then the rest.
type toAsk struct {
	organization string
	rank         int
	newest       time.Time // the last payment that the list of the night has of it
}

// comparing is how long a comparison may go on: the night waits for it before it deletes. Who is
// left is put off, and comes round with the day's starting place.
func (b *Background) comparing() time.Duration { return cmp.Or(b.o.ComparingFor, shortComparison) }

// shortComparison is its time where none is set.
const shortComparison = 40 * time.Second

// differs says whether Stripe's list says anything else of an organization than what is kept:
// its state, the month that runs, its prices, its end, a change that waits or the card.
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
	return now.Subscription != kept.Subscription || now.State != kept.State || now.Paused != kept.Paused || !now.PaidUntil.Equal(kept.PaidUntil) || !now.NextAt.Equal(kept.NextAt) ||
		now.Card != kept.Card || !pay.SameIDs(pay.IDs(now.Prices), pay.IDs(kept.Prices)) || !pay.SameIDs(pay.IDs(now.Next), pay.IDs(kept.Next)), nil
}

func goneEmail() email {
	return written("Stripe says that it has no such subscription", "Stripe says that it has no such subscription",
		"For more than one organization Stripe says that it has no subscription that was paid. Nothing was changed. Is STRIPE_KEY the key of the right account?",
		"", "", "What organizations have stays as it is until Stripe knows them again, or their subscriptions are ended there.")
}

// leftEmail names the organizations by our ids of them, which were read back from Stripe,
// where somebody may have typed anything.
func leftEmail(organizations []string) email {
	var lines []string
	for _, one := range organizations[:min(len(organizations), mostNamed)] {
		lines = append(lines, sender.OneLine(one, sender.BreaksOrTurns))
	}
	if more := len(organizations) - len(lines); more > 0 {
		lines = append(lines, fmt.Sprintf("and %d more", more))
	}
	return listed("Subscriptions of organizations that are not there",
		"Stripe has subscriptions that go on for organizations that this service doesn't have, and that no owner deleted here. None was ended, and nothing was paid back. Was the service started on an empty or an older data folder?",
		"The organizations are these:", lines, "Start it on the right data folder. A subscription that has no organization any more can be cancelled in Stripe.")
}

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
