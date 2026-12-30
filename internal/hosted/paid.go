package hosted

// Each night what was paid is held beside what is there, and whoever runs the service is told
// once of what differs. Nothing is changed by it, here or at Stripe. What was paid is what the
// invoices say, and what is there is what the organization had at the last moment of the month
// that was paid. What a night found is kept (service.PaidCheck), so that one difference is told
// once, again when it came back after it was right, and tried again where the email failed.
//
// A payment that was seen is judged, or named as one that couldn't be. Where a night can tell
// nothing of one, it stays to be judged (service.PaidCheck: Due, and Looked, the moment up to
// which the payments of it are judged).

import (
	"context"
	"errors"
	"fmt"
	"slices"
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

// unjudged is said of a payment whose month is over, where nothing here says any more what
// there was in that month. Stripe doesn't keep it, so it is not guessed.
const unjudged = "paid in a month that is over, which couldn't be judged in time"

// billed is how long after a month began its bill is surely confirmed, and unpaid how long
// after that a month without a paid bill is one that nobody paid.
const billed, unpaid = 2 * time.Hour, 24 * time.Hour

// paidNight is what a comparison knows of what was paid.
type paidNight struct {
	lately map[string]time.Time // of each customer on the list, when the last payment was
	since  time.Time            // from when on the list was asked for
	kept   map[string]service.PaidCheck
	blind  bool // what was kept can't be read: nothing is judged or told
	whole  bool // nothing went wrong so far
}

// verdict is what a look says of one organization.
type verdict struct {
	line  string    // what differs, "" for nothing
	month time.Time // the end of the paid month
	known bool      // else nothing is known of the running month, and what was found before stays
	upTo  time.Time // the last payment that was judged, zero for none
	aside bool      // it is suspended: nothing is said of it, also not what was still to be told
}

// paidLately reads what the last nights kept, and the list of what was paid lately. With an
// error the night is not whole, and what could be read is there.
func (b *Background) paidLately(ctx context.Context, begun, asked time.Time) (*paidNight, error) {
	p := &paidNight{lately: map[string]time.Time{}, kept: map[string]service.PaidCheck{}}
	kept, err := b.o.Main.PaidChecks()
	if err == nil {
		p.kept = kept
	}
	p.blind = err != nil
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
	for after := ""; ; {
		var some []pay.Paid
		var next string
		listErr := b.patiently(ctx, begun, func() (err error) {
			some, next, err = b.o.Till.PaidSince(ctx, since, after)
			return err
		})
		if listErr != nil {
			return p, errors.Join(err, listErr)
		}
		for _, one := range some {
			if one.At.After(p.lately[one.Customer]) {
				p.lately[one.Customer] = one.At
			}
		}
		if next == "" {
			p.whole = err == nil
			return p, err
		}
		after = next
	}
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

// keep changes what is kept of one, and writes it where that is a change.
func (b *Background) keep(p *paidNight, organization string, change func(*service.PaidCheck)) error {
	now := p.kept[organization]
	change(&now)
	if p.blind || now == p.kept[organization] {
		return nil
	}
	p.kept[organization] = now
	return b.o.Main.KeepPaidCheck(organization, now)
}

// toJudge says that there is a payment of one that isn't judged yet.
func toJudge(c service.PaidCheck, newest time.Time) bool { return c.Due || newest.After(c.Looked) }

// judgedOrNot keeps how far one is judged after a look: up to the payments that it judged.
// Where it could say nothing of the running month and there is a payment to judge, it stays to
// be judged.
func (b *Background) judgedOrNot(p *paidNight, organization string, says verdict, newest time.Time) error {
	return b.keep(p, organization, func(c *service.PaidCheck) {
		due := !says.known && toJudge(*c, newest)
		if says.upTo.After(c.Looked) {
			c.Looked = says.upTo
		}
		c.Due = due
		if due && c.Looked.IsZero() {
			c.Looked = p.since
		}
	})
}

// lookAndJudge looks at one, with patience, and holds what was paid beside what is there. That
// is done too where a later step of the look fails, as closing what waits for the bank: how it
// stands is known then. What differs, and isn't what was found before, is read once more first:
// something may have been paid between one request of the look and the next. again is called
// before each try. newest is the last payment that the list has of it. The error is the look's,
// or that of the judging.
func (b *Background) lookAndJudge(ctx context.Context, begun time.Time, p *paidNight, organization string, newest time.Time, reason why, again func()) error {
	// What was here before the look is all that says what there was in a month that is over.
	before, err := b.o.Main.Standing(organization)
	if err != nil {
		return err
	}
	// A suspended one, and one whose restore is under way, is not named.
	deeds, err := b.deedsOf(organization)
	if err != nil {
		return err
	}
	var first, second []pay.Subscription
	reason.found = &first
	looked := b.patiently(ctx, begun, func() error {
		again()
		return b.look(ctx, organization, reason)
	})
	// A look that lifted a pause of ours has written it down beside what was read here.
	b.takeLifted(p, organization)
	if first == nil {
		return errors.Join(looked, b.judgedOrNot(p, organization, verdict{}, newest))
	}
	was := beforeLook{organization: organization, before: before, p: p}
	says := verdict{aside: true}
	if _, is := deeds.suspended(); !is && deeds.owes == "" {
		if says, err = b.heldBeside(was, first); err != nil {
			return errors.Join(looked, err)
		}
	}
	if says.line != "" && says.line != p.kept[organization].Differs {
		looked = b.patiently(ctx, begun, func() error { return b.look(ctx, organization, why{found: &second}) })
		b.takeLifted(p, organization)
		// What has ended is found by the first read alone: it stays as that one says.
		now, err := b.o.Main.Standing(organization)
		if err != nil {
			return errors.Join(looked, err)
		}
		switch _, again := byID(second, now.Subscription); {
		case again:
			if says, err = b.heldBeside(was, second); err != nil {
				return errors.Join(looked, err)
			}
		case looked != nil:
			return errors.Join(looked, b.judgedOrNot(p, organization, verdict{}, newest))
		}
	}
	return errors.Join(looked, b.judged(p, organization, says), b.judgedOrNot(p, organization, says, newest))
}

// beforeLook is what a look is held beside: what was here before it.
type beforeLook struct {
	organization string
	before       pay.Standing
	p            *paidNight
}

func byID(all []pay.Subscription, id string) (pay.Subscription, bool) {
	i := slices.IndexFunc(all, func(s pay.Subscription) bool { return s.ID == id })
	if i < 0 {
		return pay.Subscription{}, false
	}
	return all[i], true
}

// heldBeside is what differs after a look that found these: of the month that is running, and
// of one that is over in which something was paid that no night has judged.
func (b *Background) heldBeside(h beforeLook, found []pay.Subscription) (verdict, error) {
	d, err := b.deedsOf(h.organization)
	if err != nil {
		return verdict{}, err
	}
	if _, is := d.suspended(); is || d.owes != "" {
		return verdict{aside: true}, nil
	}
	kept, err := b.o.Main.Standing(h.organization)
	if err != nil {
		return verdict{}, err
	}
	sub, is := byID(found, kept.Subscription)
	if !is {
		return verdict{known: kept.State == pay.Ended}, nil
	}
	// What is failing or disputed is told of elsewhere, and is not settled. Nor is a change that
	// was won after it had lapsed.
	if sub.State != pay.Ended && sub.State != pay.Active ||
		slices.ContainsFunc(sub.Payments, func(p pay.Payment) bool {
			return p.Disputed || p.Until.Equal(sub.PaidUntil) && pay.WonTooLate(p)
		}) {
		return verdict{}, nil
	}
	sold, err := b.soldNames()
	if err != nil {
		return verdict{}, err
	}
	past := b.monthsOver(h, kept, sub, sold)
	out := verdict{known: true}
	if sub.State != pay.Ended {
		if out, err = b.running(h.organization, d, kept, sub, sold); err != nil {
			return verdict{}, err
		}
	}
	// Here it may have ended with the month, while Stripe has not turned it yet: that is judged
	// by running.
	if past.upTo.After(out.upTo) {
		out.upTo = past.upTo
	}
	switch {
	case past.line == "":
	case out.line == "":
		out.line, out.month = past.line, past.month
	default:
		out.line += "; " + past.line
	}
	return out, nil
}

// monthsOver judges what was paid in a month that is over and that no night has judged. What
// there was in it is told by what was here before the look, where that was still of that month.
// Where it wasn't, a month in which something was bought that isn't there any more is named as
// one that couldn't be judged.
func (b *Background) monthsOver(h beforeLook, kept pay.Standing, sub pay.Subscription, sold soldNames) (out verdict) {
	c := h.p.kept[h.organization]
	after := c.Looked
	if after.IsZero() {
		after = h.p.since
	}
	at := b.now()
	var until time.Time // the newest such month
	for _, one := range sub.Payments {
		if !one.At.After(after) || pay.WentBack(one) || pay.WonTooLate(one) || one.Until.After(at) || !one.Until.Before(sub.PaidUntil) && sub.State != pay.Ended {
			continue
		}
		if one.At.After(out.upTo) {
			out.upTo = one.At
		}
		if one.Until.After(until) {
			until = one.Until
		}
	}
	if until.IsZero() {
		return out
	}
	last := pay.MonthBegins(until).Add(-time.Second)
	paid, whole, ok := paidIn(sub, until, last)
	if !ok {
		return out
	}
	out.month = until
	now := kept.At(b.now()).Prices
	if h.before.Subscription != sub.ID || h.before.State != pay.Active || !h.before.PaidUntil.Equal(until) {
		// What was bought in it and is there still was not lost. Else it can't be said any more.
		var bought []pay.Price
		for _, one := range sub.Payments {
			if one.Change && one.Until.Equal(until) && !pay.WentBack(one) {
				bought = append(bought, one.Prices...)
			}
		}
		// One that ended at another time than with that month was ended on purpose.
		onPurpose := sub.State == pay.Ended && sub.EndedAt.Sub(until).Abs() > 24*time.Hour
		if !onPurpose && differsFrom(bought, now, false) {
			out.line = unjudged
		}
		return out
	}
	has := h.before.At(last).Prices
	if differsFrom(paid, has, whole) {
		out.line = "paid " + sold.of(paid) + ", has " + sold.of(has)
	}
	return out
}

// paidIn is what was paid for the month that ends at until. whole is false where the month's own
// bill isn't paid and only what was bought in it is: then what is paid need not be all that there
// is. ok is false where nothing of the month is paid.
func paidIn(sub pay.Subscription, until, last time.Time) (paid []pay.Price, whole, ok bool) {
	if paid, ok = pay.PaidFor(sub, until, last); ok {
		return paid, true, true
	}
	for _, one := range sub.Payments {
		// What a change took the place of is credited on its bill, paid for or not.
		if one.Change && one.Until.Equal(until) && !pay.WentBack(one) {
			paid, ok = append(paid, one.Prices...), true
		}
	}
	return paid, false, ok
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
	// Choices are kept to the full second, so the last moment of a month is a second before the next.
	last := pay.MonthBegins(sub.PaidUntil).Add(-time.Second)
	has := waited(pay.StandsDue(sub, last), change)
	if has.State == pay.Ended {
		return verdict{known: true}, nil
	}
	if has.State != pay.Active {
		return verdict{}, nil
	}
	paid, whole, ok := paidIn(sub, sub.PaidUntil, last)
	billedFor := slices.ContainsFunc(sub.Payments, func(p pay.Payment) bool { return !p.Change && p.Until.Equal(sub.PaidUntil) })
	if !whole && sub.Paused { // nothing is charged while it is paused: what was paid last
		if before, is := pay.PaidFor(sub, time.Time{}, last); is {
			paid, whole, ok = before, true, true
		}
	}
	// A month without a paid bill, well after it began, is one that nobody paid: unless we had
	// it paused when it was to be charged, and so nothing was asked for.
	began := sub.PaidUntil.AddDate(0, -1, 0)
	free := slices.ContainsFunc(d.spans, func(s span) bool {
		return s.from.Before(began.Add(billed)) && (s.to.IsZero() || s.to.After(began))
	})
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
		out.line += ", paused at Stripe"
	}
	return out, nil
}

// restoredLately says that the log has a restore of the last days: a pause of ours that is found
// now is one of that suspension, asked for before it and landed after.
func (d deeds) restoredLately(now time.Time) bool {
	n := len(d.spans)
	return n > 0 && !d.spans[n-1].to.IsZero() && now.Sub(d.spans[n-1].to) < 8*24*time.Hour
}

// notePaused writes down a pause of ours that is lifted and that the log doesn't account for, as
// one from before a copy was put back, so that whoever runs the service is told at night.
func (b *Background) notePaused(organization string, kept pay.Standing, sub pay.Subscription) error {
	all, err := b.o.Main.PaidChecks()
	if err != nil {
		return err
	}
	sold, err := b.soldNames()
	if err != nil {
		return err
	}
	last := pay.MonthBegins(sub.PaidUntil).Add(-time.Second)
	paid, _, ok := paidIn(sub, sub.PaidUntil, last)
	if !ok {
		paid, _ = pay.PaidFor(sub, time.Time{}, last)
	}
	line := "paid " + sold.of(paid) + ", has " + sold.of(kept.At(b.now()).Prices) + ", paused at Stripe"
	c := all[organization]
	c.Told = c.Told && c.Differs == line
	// With no month: being lifted mends nothing, so a later look doesn't drop it untold.
	c.Differs, c.Month = line, time.Time{}
	b.mu.Lock()
	b.till.lifted[organization] = true
	b.mu.Unlock()
	return b.o.Main.KeepPaidCheck(organization, c)
}

// takeLifted takes over what a look wrote down of a pause that it lifted.
func (b *Background) takeLifted(p *paidNight, organization string) {
	b.mu.Lock()
	lifted := b.till.lifted[organization]
	delete(b.till.lifted, organization)
	b.mu.Unlock()
	if !lifted || p.blind {
		return
	}
	all, err := b.o.Main.PaidChecks()
	if err != nil {
		p.blind = true
		return
	}
	p.kept[organization] = all[organization]
}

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
type soldNames []struct{ product, name string }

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
	add := func(product, name string) {
		all = append(all, struct{ product, name string }{product, name})
	}
	for _, one := range plans {
		add(one.Product, one.Name)
	}
	for _, one := range extras {
		add(one.Product, one.Name)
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
		if !slices.ContainsFunc(all, func(one struct{ product, name string }) bool { return one.product == p.Product }) {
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

// judged keeps what a look says. What was told is forgotten once it is right, so that it is told
// when it comes back. What is still to be told is dropped where it was mended within its month:
// that the month is over mends nothing.
func (b *Background) judged(p *paidNight, organization string, says verdict) error {
	forget := func(c *service.PaidCheck) { c.Differs, c.Month, c.Told = "", time.Time{}, false }
	return b.keep(p, organization, func(c *service.PaidCheck) {
		switch {
		case says.aside:
			if !c.Told {
				forget(c)
			}
		case says.line != "":
			if c.Differs != says.line {
				c.Differs, c.Month, c.Told = says.line, says.month, false
			}
		case !says.known:
		case c.Told || says.month.Equal(c.Month):
			forget(c)
		}
	})
}

// tellDiffering writes to whoever runs the service, in one email, what differs and wasn't told.
func (b *Background) tellDiffering(p *paidNight, organizations []service.Organization) error {
	if p.blind {
		return nil
	}
	var untold []string
	for _, one := range organizations {
		if kept := p.kept[one.ID]; kept.Differs != "" && !kept.Told {
			untold = append(untold, one.ID)
		}
	}
	slices.Sort(untold)
	if len(untold) == 0 {
		return nil
	}
	// Those beyond what one email names are for the next night.
	named := untold[:min(len(untold), mostNamed)]
	var lines []string
	for _, id := range named {
		lines = append(lines, sender.OneLine(id, sender.BreaksOrTurns)+": "+p.kept[id].Differs)
	}
	if !b.toRunner("the email about what was paid", differingEmail(lines, len(untold)-len(named))) {
		return nil
	}
	var failed []error
	for _, id := range named {
		failed = append(failed, b.keep(p, id, func(c *service.PaidCheck) { c.Told = true }))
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
