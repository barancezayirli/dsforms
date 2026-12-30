package hosted

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/service"
)

// A month that is over is held beside what there was at its last moment, and never beside what there is
// now. That is kept with each answer of Stripe (service.PaidCheck, Had). An answer can be older than the
// last thing that happened in the month, since no news of it came: then what Stripe itself went on with
// says what there was. So what was kept holds where Stripe turned to what was to come by it, and else
// that with which the next month began, or the subscription ended.

// unjudged is said of something that was bought in a month that is over, where nothing was kept of what
// there was in it, as after a copy was put back, and the next month began without it. It may have been
// there until then, so it is not guessed.
const unjudged = "paid in a month that is over, which couldn't be judged in time"

// monthsPaid is what is said of the months that are over.
type monthsPaid struct {
	lines []string
	upTo  time.Time // the last payment of them that is judged
	waits bool      // the bill of the month after one of them is still to come, and with it all from there on
}

// monthsOver judges each month of sub that is over and in which something was paid that no night has
// judged.
func (b *Background) monthsOver(p *paidNight, c service.PaidCheck, sub pay.Subscription, sold soldNames) (out monthsPaid, err error) {
	had, err := c.Had()
	if err != nil {
		return out, err
	}
	after := c.Looked
	if after.IsZero() {
		after = p.since
	}
	last := map[time.Time]time.Time{} // of each such month, when the last payment was
	var months []time.Time            // the end of each, the oldest first
	for _, one := range slices.Backward(sub.Payments) {
		if !one.At.After(after) || pay.WentBack(one) || pay.WonTooLate(one) || !one.Until.Before(sub.PaidUntil) && sub.State != pay.Ended {
			continue
		}
		until := one.Until.UTC()
		if _, is := last[until]; !is {
			months = append(months, until)
		}
		if one.At.After(last[until]) {
			last[until] = one.At
		}
	}
	slices.SortFunc(months, time.Time.Compare)
	for _, until := range months {
		line, known := b.monthOver(had, sub, until, sold)
		if !known {
			out.waits = true
			return out, nil
		}
		if line != "" {
			out.lines = append(out.lines, line)
		}
		if last[until].After(out.upTo) {
			out.upTo = last[until]
		}
	}
	return out, nil
}

// monthOver is what differs in the month of sub that ended at until, "" for nothing. known is false
// while the bill of the next one is still to come.
func (b *Background) monthOver(had []service.MonthHad, sub pay.Subscription, until time.Time, sold soldNames) (line string, known bool) {
	i := slices.IndexFunc(had, func(m service.MonthHad) bool { return m.Of == sub.ID && m.Until.Equal(until) })
	var has []pay.Price
	went, billed := pay.BeganWith(sub, until, b.now())
	switch {
	case sub.State == pay.Ended && !until.Before(sub.PaidUntil):
		// What it ended with stays with it. Where the month itself went back there is nothing, and what is
		// left of what was paid beside it is told elsewhere.
		if has, billed = pay.Due(sub, pay.LastMoment(until)), true; len(has) == 0 {
			return "", true
		}
	case !billed && b.now().Sub(until) <= unpaid:
		return "", false
	default:
		if !billed {
			went = pay.Before(sub.Prices, sub, until)
		}
		if i < 0 {
			if differsFrom(sold.bought(sub, until), went, false) {
				return unjudged, true
			}
			return "", true
		}
		if has = had[i].Prices; billed && !sameProducts(went, had[i].Then) {
			has = went
		}
	}
	paid, whole, ok := sold.paidIn(sub, until, has)
	// Without a bill of the next month what Stripe has now can say that nothing was lost.
	if !ok || !differsFrom(paid, has, whole) || !billed && !differsFrom(paid, went, whole) {
		return "", true
	}
	return "paid " + sold.of(paid) + ", has " + sold.of(has), true
}

// judgeEnded judges one whose subscription has ended, and that has no other. That is read and nothing
// more: a look would do all that is left to do with it at Stripe once more.
func (b *Background) judgeEnded(ctx context.Context, begun time.Time, p *paidNight, organization, subscription string, newest time.Time) error {
	var sub pay.Subscription
	err := b.patiently(ctx, begun, func() (err error) {
		sub, err = b.o.Till.Subscription(ctx, subscription)
		return err
	})
	if err != nil && !errors.Is(err, pay.ErrMissing) {
		return err
	}
	says := verdict{known: true} // of one that Stripe doesn't have nothing will ever be told
	if err == nil && sub.Organization == organization {
		if says, err = b.heldBeside(ctx, p, organization, newest, []pay.Subscription{sub}); err != nil {
			return err
		}
	}
	return b.judged(ctx, p, organization, says, newest)
}

// before judges so the subscriptions that an organization had before sub, as where one was ended by hand
// and another one bought on the same day. It waits while nothing can be told of one.
func (b *Background) before(ctx context.Context, p *paidNight, organization string, c service.PaidCheck, sub pay.Subscription, sold soldNames) (out monthsPaid, err error) {
	had, err := c.Had()
	if err != nil {
		return out, err
	}
	done := []string{sub.ID}
	for _, one := range had {
		if slices.Contains(done, one.Of) {
			continue
		}
		done = append(done, one.Of)
		is, err := b.o.Till.Subscription(ctx, one.Of)
		if errors.Is(err, pay.ErrMissing) || err == nil && is.Organization != organization {
			continue
		}
		if err != nil {
			return out, err
		}
		over, err := b.monthsOver(p, c, is, sold)
		if err != nil {
			return out, err
		}
		if over.waits || is.State != pay.Ended || !settled(is) {
			return monthsPaid{waits: true}, nil
		}
		out.lines = append(out.lines, over.lines...)
		if over.upTo.After(out.upTo) {
			out.upTo = over.upTo
		}
	}
	return out, nil
}
