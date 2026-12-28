package hosted

import (
	"context"
	"errors"
	"log"
	"time"

	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/service"
)

// What is waited for once somebody is back from the payment page: what is kept of it in
// memory, and the one thing that goes on asking Stripe.

// awaitLooks make the minute for which a change is looked for.
const awaitLooks = 15

// awaitAfter is after how long Stripe is asked again, when it has been asked for so long:
// often in the first minute, and then more and more seldom.
func awaitAfter(waited time.Duration) time.Duration {
	switch {
	case waited < time.Minute:
		return 4 * time.Second
	case waited < time.Hour:
		return 2 * time.Minute
	case waited < 3*time.Hour:
		return 5 * time.Minute
	}
	return 30 * time.Minute
}

// notedWay is what is kept in memory of the way that an organization pays by, beside what is
// written of it: the way is forgotten once Stripe says that it is paid, and what is said of
// it is said after that.
type notedWay struct {
	key   string
	since time.Time // when its page was opened
	// back says that somebody is back from it, and unheard that Stripe has said nothing of
	// its page: that isn't written down, for nothing is known of it.
	back, unheard bool
	waits         time.Time // since when a page says that it is being confirmed
}

// wayKept is how long what is in memory of a way is kept, from the opening of its page.
const wayKept = 48 * time.Hour

// paysBy notes the way that an organization pays by. What was noted of another one is gone.
func (b *Background) paysBy(organization string, kept service.Checkout) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.paying.ways == nil {
		b.paying.ways = map[string]notedWay{}
	}
	if b.paying.ways[organization].key != kept.Key {
		b.paying.ways[organization] = notedWay{key: kept.Key, since: kept.Since}
	}
}

// wayOf is what is noted of the way of an organization, the zero one where nothing is.
func (b *Background) wayOf(organization string) notedWay {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.paying.ways[organization]
}

// ofWay changes what is noted of the way with this key, where that is still the one.
func (b *Background) ofWay(organization, key string, change func(*notedWay)) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if way, is := b.paying.ways[organization]; is && way.key == key {
		change(&way)
		b.paying.ways[organization] = way
	}
}

// forgetWay forgets the way with this key.
func (b *Background) forgetWay(organization, key string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.paying.ways[organization].key == key {
		delete(b.paying.ways, organization)
	}
}

// waitedFor is for how long a page has said of this way that it is being confirmed.
func (b *Background) waitedFor(organization, key string) (waited time.Duration) {
	now := b.now()
	b.ofWay(organization, key, func(way *notedWay) {
		if way.waits.IsZero() {
			way.waits = now
		}
		waited = now.Sub(way.waits)
	})
	return waited
}

// dropPast forgets, of what is kept in memory of those who choose a plan, what is over: the
// prices that were named for a day that has come, and the ways of long ago.
func (b *Background) dropPast() {
	now := b.now()
	b.mu.Lock()
	defer b.mu.Unlock()
	for who, named := range b.paying.named {
		for price, day := range named {
			if !day.After(now) {
				delete(named, price)
			}
		}
		if len(named) == 0 {
			delete(b.paying.named, who)
		}
	}
	for organization, way := range b.paying.ways {
		if now.Sub(way.since) > wayKept {
			delete(b.paying.ways, organization)
		}
	}
}

// standsAt reads how the page of a way stands. A way whose page has ended unpaid, or is not at
// Stripe, is forgotten.
func (b *Background) standsAt(ctx context.Context, organization string, kept service.Checkout) (pay.PageEnd, error) {
	end, err := b.o.Till.ReadCheckout(ctx, kept.Page)
	if errors.Is(err, pay.ErrMissing) {
		end, err = pay.PageEnd{State: pay.PageEnded}, nil
	}
	if err == nil && end.State == pay.PageEnded {
		b.forgetWay(organization, kept.Key)
		if err := b.o.Main.CheckoutOver(organization, kept.Key); err != nil {
			log.Printf("organization %s: %v", organization, err)
		}
	}
	return end, err
}

// AwaitPayment is for somebody who waits for Stripe: back from the payment page before Stripe
// told of it, or with a change that isn't finished. It asks at once and then beside every
// answer. Of a payment page more and more seldom, until what was paid counts, the way is over,
// or the page has had its time; of a change every few seconds for a minute, after which news
// and the round of the night have the rest. Asked again meanwhile it goes on as it was. A stop
// ends it. It does nothing without Stripe.
func (b *Background) AwaitPayment(organization string) {
	if b.o.Till == nil {
		return
	}
	change, err := b.o.Main.PaidChange(organization)
	if err != nil {
		log.Printf("organization %s: %v", organization, err)
		return
	}
	kept, err := b.o.Main.Checkout(organization)
	if err != nil {
		log.Printf("organization %s: %v", organization, err)
		return
	}
	stands, err := b.o.Main.Standing(organization)
	if err != nil && !errors.Is(err, service.ErrNotFound) {
		log.Printf("organization %s: %v", organization, err)
		return
	}
	var key string
	var more func() bool
	every := awaitAfter
	switch {
	case pending(change) && stands.State != pay.Ended: // whoever has one pays already, so no page is waited for
		looks := 0
		every = func(time.Duration) time.Duration { return awaitAfter(0) }
		key, more = change.Key, func() bool {
			looks++
			return b.asksOfChange(organization) && looks < awaitLooks
		}
	case kept.Page != "" && b.now().Before(kept.Until):
		key, more = kept.Key, func() bool {
			return b.now().Before(kept.Until) && b.asksAbout(organization, kept.Key)
		}
	default:
		return
	}
	of := organization + "/" + key
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.paying.awaited[of] {
		return
	}
	b.paying.awaited[of] = true
	b.o.Work.Go("", func() {
		defer func() {
			b.mu.Lock()
			defer b.mu.Unlock()
			delete(b.paying.awaited, of)
		}()
		began := b.now()
		for more() {
			select {
			case <-b.o.Work.Stopping():
				return
			case <-time.After(every(b.now().Sub(began))):
			}
		}
	})
}

// forOneAsk is the time of what AwaitPayment asks at once.
func (b *Background) forOneAsk() (context.Context, func()) {
	ctx, cancel := context.WithTimeout(context.Background(), payTime)
	ctx, done := b.endedByStop(ctx)
	return ctx, func() { done(); cancel() }
}

// asksOfChange looks once, and says whether a change is still to be finished. A failure is said
// by the look, and the next one tries again.
func (b *Background) asksOfChange(organization string) (more bool) {
	ctx, done := b.forOneAsk()
	defer done()
	_ = b.Look(ctx, organization)
	change, err := b.o.Main.PaidChange(organization)
	return err != nil || pending(change)
}

// asksAbout asks Stripe once about the way with this key, and says whether there is more to
// ask. A failure is said by the look, and the next one tries again.
func (b *Background) asksAbout(organization, key string) (more bool) {
	kept, err := b.o.Main.Checkout(organization)
	if err != nil {
		log.Printf("organization %s: %v", organization, err)
		return true
	}
	if kept.Key != key {
		return false
	}
	ctx, done := b.forOneAsk()
	defer done()
	if kept.Back.IsZero() { // Stripe hasn't said yet that it was paid
		end, err := b.standsAt(ctx, organization, kept)
		if err != nil {
			return true
		}
		if end.State != pay.PagePaid {
			b.ofWay(organization, key, func(way *notedWay) { way.back, way.unheard = false, false })
			return false
		}
		b.ofWay(organization, key, func(way *notedWay) { way.unheard = false })
		if err := b.o.Main.CameBack(organization, key, b.now()); err != nil {
			log.Printf("organization %s: %v", organization, err)
		}
	}
	_ = b.Look(ctx, organization)
	standing, err := b.o.Main.Standing(organization)
	return err != nil || !paid(standing, b.now())
}
