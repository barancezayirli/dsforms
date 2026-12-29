package twenty

// What all who call Twenty share: one run at a time for a connection, which is an address and a
// key, and 60 calls a minute (design E17). Whoever shares a connection shares both, also two
// organizations.

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/barancezayirli/formward/internal/reach"
)

// Of one connection burst calls go out at once, and the others apart enough that no minute has
// more than perMinute. A program that was just started is so no more than burst ahead.
const (
	perMinute = 60
	burst     = 10
	between   = time.Minute / (perMinute - burst)
)

// Turns is how the program calls Twenty. One is made where the program starts, and handed to
// all who call. Its zero value calls nothing that the zero reach.Guard does not let through.
type Turns struct {
	Guard reach.Guard

	mu sync.Mutex
	of map[connection]*line
}

type connection struct{ address, key string }

// line is where those of one connection wait.
type line struct {
	one chan struct{} // held by the run that is under way

	mu    sync.Mutex
	next  time.Time // when the next call would go out, were they all apart
	until time.Time // Twenty asked that nothing comes before it
}

func (t *Turns) line(address, key string) *line {
	at := connection{address, strings.TrimSpace(key)}
	t.mu.Lock()
	defer t.mu.Unlock()
	l := t.of[at]
	if l == nil {
		l = &line{one: make(chan struct{}, 1)}
		if t.of == nil {
			t.of = map[connection]*line{}
		}
		t.of[at] = l
	}
	return l
}

// errWaiting is a call that was not made, because its time was not yet.
var errWaiting = errors.New("the turn to call Twenty has not come")

// pace returns when the next call may go out, or with errWaiting when ctx ends first, or when a
// stop begins while it would have to wait. A nil stopping never begins.
func (l *line) pace(ctx context.Context, stopping <-chan struct{}) error {
	for {
		l.mu.Lock()
		now := time.Now()
		next := l.next
		if next.Before(now) {
			next = now
		}
		wait := next.Sub(now) - (burst-1)*between
		if wait <= 0 {
			l.next = next.Add(between)
			l.mu.Unlock()
			return nil
		}
		l.mu.Unlock()
		select {
		case <-ctx.Done():
			return fmt.Errorf("%w: %w", errWaiting, ctx.Err())
		case <-stopping:
			return errWaiting
		case <-time.After(wait):
		}
	}
}

func (l *line) hold(until time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.until = until
}

func (l *line) heldUntil() time.Time {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.until
}

// Client is New behind the guard of the program, whose calls are counted with all the others of
// this address and key. now is the clock.
func (t *Turns) Client(address, key string, now func() time.Time) *Client {
	return t.client(t.line(address, key), address, key, now, nil)
}

func (t *Turns) client(l *line, address, key string, now func() time.Time, stopping <-chan struct{}) *Client {
	c := New(t.Guard, address, key, now)
	c.before = func(ctx context.Context) error { return l.pace(ctx, stopping) }
	return c
}
