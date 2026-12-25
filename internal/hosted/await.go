package hosted

import (
	"context"
	"time"
)

const (
	// awaitEvery and awaitLooks make the minute for which somebody who is back is looked for.
	awaitEvery = 4 * time.Second
	awaitLooks = 15
)

// AwaitPayment is for somebody who is back from the payment page before Stripe told of it. It
// looks at the organization at once and then every few seconds for a minute, beside the answer,
// until what was paid counts. Asked again meanwhile it goes on as it was. A stop ends it, and so
// does the minute: news or the round of the night has the rest. It does nothing without Stripe.
func (b *Background) AwaitPayment(organization string) {
	if b.o.Till == nil {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.paying.awaited[organization] {
		return
	}
	b.paying.awaited[organization] = true
	b.o.Work.Go("", func() {
		defer func() {
			b.mu.Lock()
			defer b.mu.Unlock()
			delete(b.paying.awaited, organization)
		}()
		for range awaitLooks {
			// A failure is said by the look, and the next one tries again.
			_ = b.Look(context.Background(), organization)
			if kept, err := b.o.Main.Standing(organization); err == nil && paid(kept) {
				if change, err := b.o.Main.PaidChange(organization); err == nil && !pending(change) {
					return
				}
			}
			select {
			case <-b.o.Work.Stopping():
				return
			case <-time.After(awaitEvery):
			}
		}
	})
}
