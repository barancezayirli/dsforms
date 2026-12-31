package hosted

// Each night what was paid is held beside what is there, and whoever runs the service is told
// once of what differs. Nothing is changed by it, here or at Stripe. What was paid is what the
// invoices say, and what is there is what the organization had at the last moment of the month
// that was paid. What a night found is kept (service.PaidCheck), so that one difference is told
// once, again when it came back after it was right, and tried again where the email failed.
//
// A payment that was seen is judged, or named as one that couldn't be. Where a night can tell
// nothing of one, it stays to be judged (service.PaidCheck: Due, and Looked, the moment up to
// which the payments of it are judged). That its month is over by then changes nothing: what there
// was is kept with how the subscription stands (paid_over.go).

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/sender"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/sqlfile"
)

const (
	// asksASecond is how many requests a comparison begins within any second at most. Stripe
	// allows more, and those who buy at that hour have to fit beside it.
	asksASecond = 25

	// The list of what was paid reaches back to so long before the last whole night began, for
	// an invoice is listed by when it was made, and can be confirmed a day later. Before the
	// first whole night it reaches back a week, and never further than the longest: older days
	// are of a month that is over.
	paidMargin, paidFirst, paidLongest = 24 * time.Hour, 8 * 24 * time.Hour, 40 * 24 * time.Hour
)

// billed is how long after a month began its bill is surely confirmed, and unpaid how long
// after that a month without a paid bill is one that nobody paid.
const billed, unpaid = 2 * time.Hour, 24 * time.Hour

// paidNight is what a comparison knows of what was paid.
type paidNight struct {
	lately map[string]time.Time         // of each customer on the list, when the last payment was
	since  time.Time                    // from when on the list was asked for
	kept   map[string]service.PaidCheck // as the night began
	whole  bool                         // nothing went wrong so far
}

// verdict is what a look says of one organization.
type verdict struct {
	line  string    // what differs in the running month, "" for nothing
	month time.Time // the end of that month
	known bool      // else nothing is known of it, and what was found before stays
	over  []string  // what differs in months that are over
	upTo  time.Time // the last payment that was judged, zero for none
	again bool      // something was found, and could not be read once more: the next night looks
}

// paidLately reads what the last nights kept, and the list of what was paid lately. With an
// error the night is not whole, and what could be read is there.
func (b *Background) paidLately(ctx context.Context, begun, asked time.Time) (*paidNight, error) {
	p := &paidNight{lately: map[string]time.Time{}}
	var err error
	p.kept, err = b.o.Main.PaidChecks()
	since := asked.Add(-paidFirst)
	last, noted := b.o.Main.PaidNight()
	// A night noted in the future is one of a clock that ran ahead, and counts as none.
	if !last.IsZero() && !last.After(asked) {
		since = last.Add(-paidMargin)
	}
	if oldest := asked.Add(-paidLongest); since.Before(oldest) {
		since = oldest
	}
	p.since = since
	err = errors.Join(err, noted)
	listErr := pay.EveryPage(func(after string) (some []pay.Paid, next string, err error) {
		err = b.patiently(ctx, begun, func() (err error) {
			some, next, err = b.o.Till.PaidSince(ctx, since, after)
			return err
		})
		return some, next, err
	}, func(some []pay.Paid) {
		for _, one := range some {
			if one.At.After(p.lately[one.Customer]) {
				p.lately[one.Customer] = one.At
			}
		}
	})
	if listErr != nil {
		return p, errors.Join(err, listErr)
	}
	p.whole = err == nil
	return p, err
}

// newest is the last payment on the list of a customer of this organization.
func (p *paidNight) newest(customer string, listed []pay.Subscription) time.Time {
	newest := p.lately[customer]
	for _, one := range listed {
		if at := p.lately[one.Customer]; at.After(newest) {
			newest = at
		}
	}
	return newest
}

// checked is what is kept of one organization now.
func (b *Background) checked(organization string) (service.PaidCheck, error) {
	all, err := b.o.Main.PaidChecks(organization)
	return all[organization], err
}

// keep changes what is kept of one, and writes it where that is a change. It has the organization's
// turn for that: a look that goes on by day writes there too.
func (b *Background) keep(ctx context.Context, organization string, change func(*service.PaidCheck)) error {
	// Also once a stop begins, which ends whatever has the turn: what was told is noted.
	release, _ := b.turnAt(context.WithoutCancel(ctx), organization)
	defer release()
	return b.keepInTurn(organization, change)
}

func (b *Background) keepInTurn(organization string, change func(*service.PaidCheck)) error {
	was, err := b.checked(organization)
	if err != nil {
		return err
	}
	now := was
	if change(&now); now == was {
		return nil
	}
	return b.o.Main.KeepPaidCheck(organization, now)
}

// owe has a line be told whatever comes after it, beside those that are still to be told.
func owe(c *service.PaidCheck, line string) {
	switch {
	case isOwed(*c, line):
	case c.Owed == "":
		c.Owed = line
	default:
		c.Owed += between + line
	}
}

const between = "; "

func isOwed(c service.PaidCheck, line string) bool {
	return slices.Contains(strings.Split(c.Owed, between), line)
}

// toJudge says that there is a payment of one that isn't judged yet.
func toJudge(c service.PaidCheck, newest time.Time) bool { return c.Due || newest.After(c.Looked) }

// lookAndJudge looks at one, with patience, and holds what was paid beside what is there. That
// is done too where a later step of the look fails, as closing what waits for the bank: how it
// stands is known then. What differs, and isn't what was found before, is read once more first:
// something may have been paid between one request of the look and the next. again is called
// before each try. newest is the last payment that the list has of it. The error is the look's,
// or that of the judging.
func (b *Background) lookAndJudge(ctx context.Context, begun time.Time, p *paidNight, organization string, newest time.Time, reason why, again func()) error {
	kept, err := b.o.Main.Standing(organization)
	if err != nil {
		return err
	}
	if kept.State == pay.Ended && !slices.ContainsFunc(reason.listed, func(s pay.Subscription) bool { return s.State != pay.Ended }) {
		return b.judgeEnded(ctx, begun, p, organization, kept.Subscription, newest)
	}
	var first, second []pay.Subscription
	reason.found = &first
	looked := b.patiently(ctx, begun, func() error {
		again()
		return b.look(ctx, organization, reason)
	})
	if first == nil {
		return errors.Join(looked, b.judged(ctx, p, organization, verdict{}, newest))
	}
	says, err := b.heldBeside(ctx, p, organization, newest, first)
	if err != nil {
		return errors.Join(looked, err)
	}
	if len(says.over) > 0 || says.line != "" && says.line != p.kept[organization].Differs {
		looked = b.patiently(ctx, begun, func() error { return b.look(ctx, organization, why{found: &second}) })
		// What has ended is found by the first read alone: it stays as that one says.
		now, err := b.o.Main.Standing(organization)
		if err != nil {
			return errors.Join(looked, err)
		}
		switch _, again := byID(second, now.Subscription); {
		case again:
			if says, err = b.heldBeside(ctx, p, organization, newest, second); err != nil {
				return errors.Join(looked, err)
			}
		case looked != nil:
			says = verdict{}
		}
		says.again = !says.known && says.line == "" && len(says.over) == 0
	}
	return errors.Join(looked, b.judged(ctx, p, organization, says, newest))
}

func byID(all []pay.Subscription, id string) (pay.Subscription, bool) {
	i := slices.IndexFunc(all, func(s pay.Subscription) bool { return s.ID == id })
	if i < 0 {
		return pay.Subscription{}, false
	}
	return all[i], true
}

// heldBeside is what differs after a look that found these: of the month that is running, and of
// those that are over in which something was paid that no night has judged. Of one that is suspended,
// or whose restore is under way, nothing is known.
func (b *Background) heldBeside(ctx context.Context, p *paidNight, organization string, newest time.Time, found []pay.Subscription) (verdict, error) {
	d, err := b.deedsOf(organization)
	if err != nil {
		return verdict{}, err
	}
	if d.shut() {
		return verdict{}, nil
	}
	kept, err := b.o.Main.Standing(organization)
	if err != nil {
		return verdict{}, err
	}
	sub, is := byID(found, kept.Subscription)
	if !is {
		return verdict{known: kept.State == pay.Ended}, nil
	}
	if !settled(sub) {
		return verdict{}, nil
	}
	sold, err := b.soldNames()
	if err != nil {
		return verdict{}, err
	}
	c, err := b.checked(organization)
	if err != nil {
		return verdict{}, err
	}
	out := verdict{known: true}
	if sub.State != pay.Ended {
		if out, err = b.running(organization, d, kept, sub, sold); err != nil {
			return verdict{}, err
		}
	}
	over, err := b.monthsOver(p, c, sub, sold)
	if err != nil {
		return verdict{}, err
	}
	if over.waits { // only as far as that: what comes after it is judged with it
		out.upTo, out.known = time.Time{}, false
	}
	all := []monthsPaid{over}
	if toJudge(c, newest) {
		before, err := b.before(ctx, p, organization, c, sub, sold)
		if err != nil {
			return verdict{}, err
		}
		if before.waits {
			return verdict{line: out.line, month: out.month}, nil
		}
		all = []monthsPaid{before, over}
	}
	for _, one := range all {
		out.over = append(out.over, one.lines...)
		if one.upTo.After(out.upTo) {
			out.upTo = one.upTo
		}
	}
	return out, nil
}

// settled says that nothing of the payments of sub is open: what is failing or disputed is told of
// elsewhere. Nor is a change that was won after it had lapsed.
func settled(sub pay.Subscription) bool {
	return (sub.State == pay.Ended || sub.State == pay.Active) && !slices.ContainsFunc(sub.Payments, func(p pay.Payment) bool {
		return p.Disputed || p.Until.Equal(sub.PaidUntil) && pay.WonTooLate(p)
	})
}

// paidIn is what was paid for the month that ends at until, beside what there was as it ended. whole is
// false where the month's own bill isn't paid and only what was bought in it is: then what is paid need
// not be all that there is. ok is false where nothing of the month is paid.
func (all soldNames) paidIn(sub pay.Subscription, until time.Time, has []pay.Price) (paid []pay.Price, whole, ok bool) {
	if paid, ok = pay.PaidFor(sub, until, pay.LastMoment(until)); ok {
		// More of it can have gone back than by its bills alone, for a wish that Stripe didn't take.
		if pay.LeftFor(sub, until, has) {
			paid = has
		}
		return all.onePlan(paid), true, true
	}
	paid = all.bought(sub, until)
	return paid, false, len(paid) > 0
}

// bought is what was bought for the month that ends at until, and stood as it ended.
func (all soldNames) bought(sub pay.Subscription, until time.Time) (out []pay.Price) {
	for _, one := range pay.Bought(sub, until) {
		out = append(out, one.Prices...)
	}
	return all.onePlan(out)
}

// onePlan is these with the last plan of them alone, where they are in the order in which they were
// bought: it takes the place of the one before it, also where its bill doesn't say so, as in the last
// minutes of a month, when what is left of that one comes to nothing.
func (all soldNames) onePlan(prices []pay.Price) []pay.Price {
	isPlan := func(p pay.Price) bool {
		return slices.ContainsFunc(all, func(one soldName) bool { return one.plan && one.product == p.Product })
	}
	var out []pay.Price
	seen := false
	for _, p := range slices.Backward(prices) {
		if is := isPlan(p); !is || !seen {
			out, seen = append(out, p), seen || is
		}
	}
	return out
}

// differsFrom says whether what was paid is not what there is. Where not all of the month is
// paid, only what was paid and isn't there counts.
func differsFrom(paid, has []pay.Price, whole bool) bool {
	if whole {
		return !sameProducts(paid, has)
	}
	return slices.ContainsFunc(paid, func(p pay.Price) bool {
		return !slices.ContainsFunc(has, func(one pay.Price) bool { return one.Product == p.Product })
	})
}

// running is what differs in the month that is running.
func (b *Background) running(organization string, d deeds, kept pay.Standing, sub pay.Subscription, sold soldNames) (verdict, error) {
	change, err := b.o.Main.PaidChange(organization)
	if err != nil {
		return verdict{}, err
	}
	plans, err := b.o.Main.Plans()
	if err != nil {
		return verdict{}, err
	}
	// One that came late is undone by the looks, which say so where it can't be.
	if _, late := latePurchase(plans, sub); late {
		return verdict{}, nil
	}
	last := pay.LastMoment(sub.PaidUntil)
	has := waited(pay.StandsDue(sub, last), change)
	if has.State == pay.Ended {
		return verdict{known: true}, nil
	}
	if has.State != pay.Active {
		return verdict{}, nil
	}
	paid, whole, ok := sold.paidIn(sub, sub.PaidUntil, has.Prices)
	billedFor := slices.ContainsFunc(sub.Payments, func(p pay.Payment) bool { return !p.Change && p.Until.Equal(sub.PaidUntil) })
	if !whole && sub.Paused { // nothing is charged while it is paused: what was paid last
		if before, is := pay.PaidFor(sub, time.Time{}, last); is {
			paid, whole, ok = before, true, true
		}
	}
	// A month without a paid bill, well after it began, is one that nobody paid: unless we had
	// it paused when it was to be charged, and so nothing was asked for.
	began := sub.PaidUntil.AddDate(0, -1, 0)
	free := d.freeAt(began)
	// While its bill is still to come, what a change brought says nothing of the month yet.
	due := b.now().Sub(began) > unpaid
	if !ok && !billedFor && !free && due {
		paid, whole, ok = nil, true, true
	}
	if !ok || !whole && !free && !due {
		return verdict{}, nil
	}
	// What holds after this month, here and at Stripe.
	here := kept.At(kept.PaidUntil).Prices
	there := pay.Standing{Prices: sub.Prices, Next: sub.Next, NextAt: sub.NextAt}.At(sub.PaidUntil).Prices
	if !sub.EndsAt.IsZero() && !sub.EndsAt.After(sub.PaidUntil) {
		there = nil
	}
	out := verdict{month: sub.PaidUntil, known: true}
	for _, one := range sub.Payments {
		if one.At.After(out.upTo) {
			out.upTo = one.At
		}
	}
	// What Stripe goes on with is no difference yet while what was chosen is still being asked of
	// it: that is tried again, and whoever runs the service is told where Stripe doesn't take it.
	asking := pending(current(change, sub.ID))
	differsPaid, differsOn := differsFrom(paid, has.Prices, whole), !asking && !sameProducts(there, here)
	if !differsPaid && !differsOn && !sub.Paused {
		return out, nil
	}
	out.line = "paid " + sold.of(paid) + ", has " + sold.of(has.Prices)
	switch {
	case !differsOn:
	case len(there) == 0:
		out.line += ", Stripe does not go on"
	default:
		out.line += ", Stripe goes on with " + sold.of(there)
	}
	if sub.Paused {
		out.line += pausedThere
	}
	return out, nil
}

// notePaused writes down a pause of ours that is lifted and that is of no suspension of the log, as
// one from before a copy was put back, so that whoever runs the service is told at night. It is
// called in the organization's turn.
func (b *Background) notePaused(organization string, kept pay.Standing, sub pay.Subscription) error {
	sold, err := b.soldNames()
	if err != nil {
		return err
	}
	has := kept.At(b.now()).Prices
	paid, _, ok := sold.paidIn(sub, sub.PaidUntil, has)
	if !ok {
		paid, _ = pay.PaidFor(sub, time.Time{}, pay.LastMoment(sub.PaidUntil))
	}
	line := "paid " + sold.of(paid) + ", has " + sold.of(has) + pausedThere
	return b.keepInTurn(organization, func(c *service.PaidCheck) {
		if !strings.HasSuffix(c.Differs, pausedThere) {
			owe(c, line)
		} else if !c.Told { // a night has found it, while Stripe doesn't take that it ends
			c.Told = true
			owe(c, c.Differs)
		}
	})
}

// pausedThere ends what is said of one that is paused at Stripe.
const pausedThere = ", paused at Stripe"

// sameProducts says whether two lists of prices are for the same things: a price from before is
// for the same as the one of now.
func sameProducts(a, b []pay.Price) bool {
	products := func(all []pay.Price) (out []string) {
		for _, one := range all {
			out = append(out, one.Product)
		}
		return out
	}
	return pay.SameIDs(products(a), products(b))
}

// soldNames are what is sold, or was, the plans first, each with its place.
type soldNames []soldName

type soldName struct {
	product, name string
	plan          bool
}

func (b *Background) soldNames() (soldNames, error) {
	plans, err := b.o.Main.Plans()
	if err != nil {
		return nil, err
	}
	extras, err := b.o.Main.Extras()
	if err != nil {
		return nil, err
	}
	var all soldNames
	for _, one := range plans {
		all = append(all, soldName{one.Product, one.Name, true})
	}
	for _, one := range extras {
		all = append(all, soldName{one.Product, one.Name, false})
	}
	return all, nil
}

// of names these prices: "Big and Email".
func (all soldNames) of(prices []pay.Price) string {
	var out []string
	var unknown int
	for _, one := range all {
		if one.product != "" && slices.ContainsFunc(prices, func(p pay.Price) bool { return p.Product == one.product }) {
			out = append(out, sender.OneLine(one.name, sender.BreaksOrTurns))
		}
	}
	for _, p := range prices {
		if !slices.ContainsFunc(all, func(one soldName) bool { return one.product == p.Product }) {
			unknown++
		}
	}
	if unknown > 0 {
		out = append(out, "something that isn't sold here")
	}
	if len(out) == 0 {
		return "nothing"
	}
	return sqlfile.List(out)
}

// judged keeps what a look says, and how far one is judged after it. Where nothing is known of the
// running month and there is a payment to judge, or something was found and not confirmed, it stays to be
// judged. What was told is forgotten once
// it is right, so that it is told when it comes back. What is still to be told of the running month
// gives way to what is so now, and that of a month that is over is told whatever comes.
func (b *Background) judged(ctx context.Context, p *paidNight, organization string, says verdict, newest time.Time) error {
	return b.keep(ctx, organization, func(c *service.PaidCheck) {
		due := !says.known && (says.again || toJudge(*c, newest))
		if says.upTo.After(c.Looked) {
			c.Looked = says.upTo
		}
		if c.Due = due; due && c.Looked.IsZero() {
			c.Looked = p.since
		}
		for _, line := range says.over {
			owe(c, line)
		}
		if says.line == c.Differs || says.line == "" && !says.known {
			return
		}
		if c.Differs != "" && !c.Told && !c.Month.Equal(says.month) {
			owe(c, c.Differs)
		}
		c.Differs, c.Month, c.Told = says.line, says.month, false
		if says.line == "" {
			c.Month = time.Time{}
		} else if isOwed(*c, says.line) { // and so it is told
			c.Told = true
		}
	})
}

// tellDiffering writes to whoever runs the service, in one email, what differs and wasn't told. Of one
// that is suspended, or whose restore is under way, it waits.
func (b *Background) tellDiffering(ctx context.Context) error {
	kept, err := b.o.Main.PaidChecks()
	if err != nil {
		return err
	}
	log, err := b.o.Main.ServiceLog()
	if err != nil {
		return err
	}
	deeds, said := readDeeds(log), map[string]string{}
	for id, c := range kept {
		if c.Differs != "" && !c.Told {
			owe(&c, c.Differs)
		}
		if c.Owed != "" && !deeds[id].shut() {
			said[id] = c.Owed
		}
	}
	untold := slices.Sorted(maps.Keys(said))
	if len(untold) == 0 {
		return nil
	}
	// Those beyond what one email names are for the next night.
	named := untold[:min(len(untold), mostNamed)]
	var lines []string
	for _, id := range named {
		lines = append(lines, sender.OneLine(id, sender.BreaksOrTurns)+": "+said[id])
	}
	if !b.toRunner("the email about what was paid", differingEmail(lines, len(untold)-len(named))) {
		return nil
	}
	var failed []error
	for _, id := range named {
		failed = append(failed, b.keep(ctx, id, func(c *service.PaidCheck) {
			// What a look has added since is still to be told.
			c.Owed = strings.TrimPrefix(strings.TrimPrefix(c.Owed, kept[id].Owed), between)
			c.Told = c.Told || c.Differs != "" && c.Differs == kept[id].Differs
		}))
	}
	return errors.Join(failed...)
}

func differingEmail(lines []string, more int) email {
	then := "Look at each subscription and its invoices in Stripe."
	if more > 0 {
		then = fmt.Sprintf("%s There are %d more, for a later night.", then, more)
	}
	return listed("What was paid differs from what is there",
		"For these organizations what was paid is not what they have, or not what Stripe goes on with. Nothing was changed, here or at Stripe.",
		"Each line has the number of the organization and what differs:", lines, then)
}
