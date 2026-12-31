package ratelimit

import (
	"context"
	"sync"
	"time"
)

// Pace has at most so many begin within any second. The others here refuse; this one waits, for
// whoever has much to ask of a service that answers only so much.
type Pace struct {
	mu   sync.Mutex
	most int
	sent []time.Time // of the last most, the oldest first
}

// NewPace is a Pace of most in a second.
func NewPace(most int) *Pace { return &Pace{most: most} }

// Await waits for a place. It gives up where ctx ends first.
func (p *Pace) Await(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.sent) >= p.most {
		if wait := time.Until(p.sent[0].Add(time.Second)); wait > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(wait):
			}
		}
		p.sent = p.sent[1:]
	}
	p.sent = append(p.sent, time.Now())
	return nil
}
