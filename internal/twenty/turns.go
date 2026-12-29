package twenty

// What all who call Twenty share: one run at a time for a connection, which is an address and a
// key, and 60 calls a minute (design E17). Whoever shares a connection shares both, also two
// organizations.

import (
	"context"
	"crypto/sha256"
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
	of map[connection]*line // those that somebody is at, or that still count
}

// connection is an address and a key, of which only a hash is kept.
type connection [sha256.Size]byte

func named(address, key string) connection {
	return sha256.Sum256([]byte(address + "\x00" + strings.TrimSpace(key)))
}

// line is where those of one connection wait.
type line struct {
	one chan struct{} // held by the run that is under way

	users int // who has taken it and is not done, by the lock of Turns

	mu    sync.Mutex
	next  time.Time // when the next call would go out, were they all apart
	until time.Time // Twenty asked that nothing comes before it
	kept  time.Time // until, by the clock that next is counted by
}

// take gives the line of a connection, which is kept until done is called for it. Those that
// nobody is at and that count nothing any more are dropped: a new one is the same.
func (t *Turns) take(at connection) *line {
	t.mu.Lock()
	defer t.mu.Unlock()
	now := time.Now()
	for other, l := range t.of {
		if other != at && l.users == 0 && l.idle(now) {
			delete(t.of, other)
		}
	}
	l := t.of[at]
	if l == nil {
		l = &line{one: make(chan struct{}, 1)}
		if t.of == nil {
			t.of = map[connection]*line{}
		}
		t.of[at] = l
	}
	l.users++
	return l
}

func (t *Turns) done(l *line) {
	t.mu.Lock()
	defer t.mu.Unlock()
	l.users--
}

func (l *line) idle(now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return !l.next.After(now) && !l.kept.After(now)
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

// hold has nothing asked before until, which is told by the clock that says now. A pause that
// lasts longer stands.
func (l *line) hold(until, now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if until.After(l.until) {
		l.until, l.kept = until, time.Now().Add(until.Sub(now))
	}
}

func (l *line) heldUntil() time.Time {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.until
}

// Client is New behind the guard of the program, whose calls are counted with all the others of
// this address and key, and which asks nothing while Twenty wants a pause from any of them: it
// says SlowDown at once. now is the clock.
func (t *Turns) Client(address, key string, now func() time.Time) *Client {
	return t.client(address, key, now, nil)
}

func (t *Turns) client(address, key string, now func() time.Time, stopping <-chan struct{}) *Client {
	c := New(t.Guard, address, key, now)
	at := named(address, key)
	c.before = func(ctx context.Context) error {
		l := t.take(at)
		defer t.done(l)
		if until := l.heldUntil(); now().Before(until) {
			return SlowDown{Until: until}
		}
		return l.pace(ctx, stopping)
	}
	c.slowed = func(slow SlowDown) {
		l := t.take(at)
		defer t.done(l)
		until := slow.Until
		if least := now().Add(backOff); until.Before(least) {
			until = least
		}
		l.hold(until, now())
	}
	return c
}
