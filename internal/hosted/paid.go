package hosted

// Each night what was paid is held beside what is there, and whoever runs the service is told
// once of what differs. Nothing is changed by it, here or at Stripe. What was paid is what the
// invoices say, and what is there is what the organization had at the last moment of the month
// that was paid. What a night found is kept (service.PaidCheck), so that one difference is told
// once, again when it came back after it was right, and tried again where the email failed.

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

// paidNight is what a comparison knows of what was paid.
type paidNight struct {
	lately map[string]time.Time // of each customer on the list, when the last payment was
	kept   map[string]service.PaidCheck
	whole  bool // nothing went wrong so far
}

// verdict is what a look says of one organization.
type verdict struct {
	line  string    // what differs, "" for nothing
	month time.Time // the end of the paid month
	known bool      // else nothing is known, and what was found before stays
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
	since := asked.Add(-paidFirst)
	last, noted := b.o.Main.PaidNight()
	if !last.IsZero() {
		since = last.Add(-paidMargin)
	}
	if oldest := asked.Add(-paidLongest); since.Before(oldest) {
		since = oldest
	}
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
	if now == p.kept[organization] {
		return nil
	}
	p.kept[organization] = now
	return b.o.Main.KeepPaidCheck(organization, now)
}

// askedAbout notes that one was asked about in full, up to its payment of newest.
func (b *Background) askedAbout(p *paidNight, organization string, newest time.Time) error {
	// What this very look has noted as due is over too, which was not read at the start.
	now := p.kept[organization]
	if newest.After(now.Looked) {
		now.Looked = newest
	}
	now.Due = false
	p.kept[organization] = now
	return b.o.Main.KeepPaidCheck(organization, now)
}

// lookAndJudge looks at one, with patience, and holds what was paid beside what is there. That
// is done too where a later step of the look fails, as closing what waits for the bank: how it
// stands is known then. What differs, and isn't what was found before, is read once more first:
// something may have been paid between one request of the look and the next. again is called
// before each try. The error is the look's, or that of the judging.
func (b *Background) lookAndJudge(ctx context.Context, begun time.Time, p *paidNight, organization string, reason why, again func()) error {
	// A suspended one, and one whose restore is under way, is not named.
	before, err := b.deedsOf(organization)
	if err != nil {
		return err
	}
	var first, second []pay.Subscription
	reason.found = &first
	looked := b.patiently(ctx, begun, func() error {
		again()
		return b.look(ctx, organization, reason)
	})
	if first == nil {
		return looked
	}
	if _, is := before.suspended(); is || before.owes != "" {
		return errors.Join(looked, b.judged(p, organization, verdict{aside: true}))
	}
	says, err := b.heldBeside(organization, first, pay.Subscription{})
	if err != nil {
		return errors.Join(looked, err)
	}
	if says.line != "" && says.line != p.kept[organization].Differs {
		looked = b.patiently(ctx, begun, func() error { return b.look(ctx, organization, why{found: &second}) })
		if second == nil {
			return looked
		}
		kept, err := b.o.Main.Standing(organization)
		if err != nil {
			return errors.Join(looked, err)
		}
		earlier, _ := byID(first, kept.Subscription)
		if says, err = b.heldBeside(organization, second, earlier); err != nil {
			return errors.Join(looked, err)
		}
	}
	return errors.Join(looked, b.judged(p, organization, says))
}

func byID(all []pay.Subscription, id string) (pay.Subscription, bool) {
	i := slices.IndexFunc(all, func(s pay.Subscription) bool { return s.ID == id })
	if i < 0 {
		return pay.Subscription{}, false
	}
	return all[i], true
}

// heldBeside is what differs after a look that found these. earlier is the subscription as an
// earlier look of the same night found it, the zero one where there was none: a pause of ours
// that such a look has lifted was there all the same.
func (b *Background) heldBeside(organization string, found []pay.Subscription, earlier pay.Subscription) (verdict, error) {
	d, err := b.deedsOf(organization)
	if err != nil {
		return verdict{}, err
	}
	if _, is := d.suspended(); is || d.owes != "" {
		return verdict{aside: true}, nil
	}
	kept, err := b.o.Main.Standing(organization)
	if err != nil {
		return verdict{}, err
	}
	sub, is := byID(found, kept.Subscription)
	switch {
	case !is && kept.State == pay.Ended || is && sub.State == pay.Ended:
		return verdict{known: true}, nil
	// What is failing or disputed is told of elsewhere, and is not settled. Nor is a change that
	// was won after it had lapsed. Here it may have ended with the month, while Stripe has not
	// turned it yet: that is judged below.
	case !is || sub.State != pay.Active || kept.State == pay.Late || kept.Disputed ||
		slices.ContainsFunc(sub.Payments, func(p pay.Payment) bool {
			return p.Disputed || p.Until.Equal(sub.PaidUntil) && !p.WonBack.IsZero() && p.WonBack.After(pay.EndsUnpaid(p.WonTaken))
		}):
		return verdict{}, nil
	}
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
	paused := sub.Paused || earlier.Paused && !earlier.PausedByHand
	paid, ok := pay.PaidFor(sub, sub.PaidUntil, last)
	if !ok && paused { // nothing is charged while it is paused: what was paid last
		paid, ok = pay.PaidFor(sub, time.Time{}, last)
	}
	if has.State == pay.Ended {
		return verdict{known: true}, nil
	}
	if !ok || has.State != pay.Active {
		return verdict{}, nil
	}
	sold, err := b.soldNames()
	if err != nil {
		return verdict{}, err
	}
	// What holds after this month, here and at Stripe.
	here := kept.At(kept.PaidUntil).Prices
	there := pay.Standing{Prices: sub.Prices, Next: sub.Next, NextAt: sub.NextAt}.At(sub.PaidUntil).Prices
	if !sub.EndsAt.IsZero() && !sub.EndsAt.After(sub.PaidUntil) {
		there = nil
	}
	out := verdict{month: sub.PaidUntil, known: true}
	// What Stripe goes on with is no difference yet while what was chosen is still being asked of
	// it: that is tried again, and whoever runs the service is told where Stripe doesn't take it.
	asking := pending(current(change, sub.ID))
	differsPaid, differsOn := !sameProducts(paid, has.Prices), !asking && !sameProducts(there, here)
	if !differsPaid && !differsOn && !paused {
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
	if paused {
		out.line += ", paused at Stripe"
	}
	return out, nil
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
		case !says.known:
		case says.line != "":
			c.Told = c.Told && c.Differs == says.line
			c.Differs, c.Month = says.line, says.month
		case c.Told || says.month.Equal(c.Month):
			forget(c)
		}
	})
}

// tellDiffering writes to whoever runs the service, in one email, what differs and wasn't told.
func (b *Background) tellDiffering(p *paidNight, organizations []service.Organization) error {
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
