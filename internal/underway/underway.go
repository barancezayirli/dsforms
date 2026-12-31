// Package underway knows what the program does in the background, so that a stop
// can wait until it is done.
//
// A nil *Work does what it is asked and counts nothing, for a program or a test
// that stops nothing.
package underway

import (
	"context"
	"fmt"
	"maps"
	"runtime/debug"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/barancezayirli/formward/internal/safe"
	"github.com/barancezayirli/formward/internal/sender"
)

// Work is what was begun and is not done. Its zero value is ready to use.
type Work struct {
	mu    sync.Mutex
	left  map[string]int  // by kind, none of them 0
	none  chan struct{}   // closed when nothing is left; nil when nobody waits
	idle  chan<- struct{} // WhenIdle
	stop  chan struct{}   // closed when a stop begins
	stops bool
	ended map[string]int   // by kind, what a stop cut off
	owed  map[*owed]bool   // what a stop has to do
	clock func() time.Time // what At reads; nil for the computer's
	of    *Work            // what this is a part of, see Part
	parts map[*Work]bool   // that have not been stopped
	hides atomic.Bool      // see HideWords
}

// HideWords has the log say of a panic in this work, and in every part of it, its type and
// where it was, and none of its words: they can be what somebody typed.
func (w *Work) HideWords() { w.hides.Store(true) }

// Hides says whether HideWords was called of this work, or of what it is a part of.
func (w *Work) Hides() bool {
	for ; w != nil; w = w.of {
		if w.hides.Load() {
			return true
		}
	}
	return false
}

// Do is safe.Do, with what HideWords says of the words.
func (w *Work) Do(context string, fn func()) { safe.Do(context, fn, w.Hides()) }

// Cleaned is what a log says of why something was not sent: with HideWords without the addresses
// that the answer of another server may repeat.
func (w *Work) Cleaned(err error) string {
	if !w.Hides() {
		return fmt.Sprint(err)
	}
	return sender.WithoutAddresses(fmt.Sprint(err))
}

// Said is what a log says of a panic that was recovered by somebody else: its words, or
// with HideWords its type and below it where it was. It is called where it was recovered.
func (w *Work) Said(recovered any) string {
	if !w.Hides() {
		return fmt.Sprint(recovered)
	}
	return fmt.Sprintf("%T\n%s", recovered, debug.Stack())
}

// Part is a share of this work that can be stopped by itself. What is begun or cut off
// there counts here too, and a stop here stops it, with all that it owes. Its own stop
// and its own Wait leave the rest alone.
func (w *Work) Part() *Work {
	if w == nil {
		return new(Work)
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	part := &Work{of: w, clock: w.clock}
	if w.stops {
		part.stops = true
		close(part.stopping())
		return part
	}
	if w.parts == nil {
		w.parts = map[*Work]bool{}
	}
	w.parts[part] = true
	return part
}

// Idle says whether nothing is under way.
func (w *Work) Idle() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return len(w.left) == 0
}

// WhenIdle has wake sent to each time the last of what is under way is done, from now on.
// The send never waits: where wake holds one that nobody has taken yet, that one stands for
// both, so it is to have room for one.
func (w *Work) WhenIdle(wake chan<- struct{}) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.idle = wake
}

func (w *Work) now() time.Time {
	if w == nil || w.clock == nil {
		return time.Now()
	}
	return w.clock()
}

// owed is something that is done only when a stop begins.
type owed struct {
	kind string
	do   func()
}

// Begin counts something that the caller does itself, until done is called once.
func (w *Work) Begin(kind string) (done func()) {
	if w == nil {
		return func() {}
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.begin(kind)
}

// Round is Begin for one more of something that goes on and on: once a stop has
// begun there is none, and ok is false.
func (w *Work) Round(kind string) (done func(), ok bool) {
	if w == nil {
		return func() {}, true
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.stops {
		return nil, false
	}
	return w.begin(kind), true
}

// begin is Begin with the lock held. A part takes the lock of what it is a part of while
// it holds its own, so the whole never takes a part's lock while it holds its own.
func (w *Work) begin(kind string) (done func()) {
	whole := w.of.Begin(kind)
	if w.left == nil {
		w.left = map[string]int{}
	}
	w.left[kind]++
	return func() {
		defer whole() // after its own count, so that a part is never busier than the whole
		w.mu.Lock()
		defer w.mu.Unlock()
		if w.left[kind]--; w.left[kind] == 0 {
			delete(w.left, kind)
		}
		if len(w.left) != 0 {
			return
		}
		if w.none != nil {
			close(w.none)
			w.none = nil
		}
		select {
		case w.idle <- struct{}{}: // never where there is none to tell
		default:
		}
	}
}

// GiveUp counts something that the stop cut off. Whoever does it says so as the
// last thing before it is done, so that it is not counted as left too.
func (w *Work) GiveUp(kind string) {
	if w == nil {
		return
	}
	w.of.GiveUp(kind)
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.ended == nil {
		w.ended = map[string]int{}
	}
	w.ended[kind]++
}

// GivenUp is how much of each kind was cut off.
func (w *Work) GivenUp() map[string]int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return maps.Clone(w.ended)
}

// AtStop keeps do until a stop begins, and then does it, counted under kind from
// that moment on, so that no Wait returns before it. Until then it is not under
// way. During a stop it is done at once. takeBack keeps the stop from doing it,
// and is false when the stop has it already.
func (w *Work) AtStop(kind string, do func()) (takeBack func() bool) {
	if w == nil {
		return func() bool { return true }
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	one := &owed{kind, do}
	if w.stops {
		w.pay(one)
	} else {
		if w.owed == nil {
			w.owed = map[*owed]bool{}
		}
		w.owed[one] = true
	}
	return func() bool {
		w.mu.Lock()
		defer w.mu.Unlock()
		kept := w.owed[one]
		delete(w.owed, one)
		return kept
	}
}

// pay does what was owed to a stop, with the lock held.
func (w *Work) pay(one *owed) {
	done := w.begin(one.kind)
	go func() {
		defer done()
		safe.Do(one.kind, one.do, w.Hides())
	}()
}

// Go does something in the background. A panic in it costs only itself. kind is
// what the log calls it when the program ends before it is done, such as "email".
// It works during a stop too: a request that is answered then has emails to send.
func (w *Work) Go(kind string, do func()) { w.InTurn(kind, do) }

// InTurn is Go for several that are done one after another. Each is counted from
// now until it is done, and one that breaks does not stop the rest.
func (w *Work) InTurn(kind string, do ...func()) {
	done := make([]func(), len(do))
	for i := range do {
		done[i] = w.Begin(kind)
	}
	go func() {
		for i, one := range do {
			safe.Do(kind, one, w.Hides())
			done[i]()
		}
	}()
}

// Carry is Go for work that its caller has counted already (Begin), and that do says it has
// done: a stop waits for that count, and nothing is counted twice.
func (w *Work) Carry(do func()) { go safe.Do("in the background", do, w.Hides()) }

// Every does something again and again, with this long in between, until a stop
// begins. Only a round that has begun is under way.
func (w *Work) Every(kind string, interval time.Duration, do func()) {
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-w.Stopping():
				return
			case <-ticker.C:
				w.round(kind, do)
			}
		}
	}()
}

// At does something at each time that next names, once a day at most, until a
// stop begins. next gives the first such time after the one it is asked about.
func (w *Work) At(kind string, next func(after time.Time) time.Time, do func()) {
	// name is the time after this one, and none where next breaks: a panic of it costs
	// itself alone, and it is asked again.
	name := func(after time.Time) (due time.Time) {
		w.Do(kind, func() { due = next(after) })
		return due
	}
	go func() {
		for due := name(w.now()); ; {
			// No longer than an hour at a time: a timer does not follow the
			// clock when the clock is set, or the computer has slept.
			wait := time.Hour
			if !due.IsZero() {
				wait = min(due.Sub(w.now()), wait)
			}
			select {
			case <-w.Stopping():
				return
			case <-time.After(wait):
			}
			if due.IsZero() {
				due = name(w.now())
				continue
			}
			if w.now().Before(due) {
				continue
			}
			done := due
			if !w.round(kind, do) {
				return
			}
			// A clock that was set back meanwhile names the day that is done.
			if due = name(w.now()); !due.IsZero() && sameDay(due, done) {
				due = name(due)
			}
		}
	}()
}

func sameDay(a, b time.Time) bool {
	ay, am, ad := a.Date()
	by, bm, bd := b.Date()
	return ay == by && am == bm && ad == bd
}

// Whenever is Every for something that is also due at once, and each time it is
// woken.
func (w *Work) Whenever(kind string, interval time.Duration, wake <-chan struct{}, do func()) {
	go func() {
		for w.round(kind, do) {
			select {
			case <-w.Stopping():
				return
			case <-wake:
			case <-time.After(interval):
			}
		}
	}()
}

// round does one round, and says false when a stop has begun.
func (w *Work) round(kind string, do func()) bool {
	done, ok := w.Round(kind)
	if !ok {
		return false
	}
	defer done()
	w.Do(kind, do)
	return true
}

// Stopping is closed when a stop begins.
func (w *Work) Stopping() <-chan struct{} {
	if w == nil {
		return nil
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.stopping()
}

func (w *Work) stopping() chan struct{} {
	if w.stop == nil {
		w.stop = make(chan struct{})
	}
	return w.stop
}

// Stopped says whether a stop has begun.
func (w *Work) Stopped() bool {
	select {
	case <-w.Stopping():
		return true
	default:
		return false
	}
}

// Stop begins a stop. Again is the same as once.
func (w *Work) Stop() {
	w.mu.Lock()
	var parts []*Work
	if !w.stops {
		w.stops = true
		close(w.stopping())
		for one := range w.owed {
			w.pay(one)
		}
		w.owed = nil
		parts = slices.Collect(maps.Keys(w.parts))
		w.parts = nil
	}
	w.mu.Unlock()
	// Each is counted here before this returns, so that no Wait after a stop misses it.
	for _, part := range parts {
		part.Stop()
	}
	if w.of != nil {
		w.of.mu.Lock()
		defer w.of.mu.Unlock()
		delete(w.of.parts, w)
	}
}

// Wait returns when nothing is under way or ctx ends, and how much of each kind is
// not done.
func (w *Work) Wait(ctx context.Context) (left map[string]int) {
	for {
		w.mu.Lock()
		if len(w.left) == 0 {
			w.mu.Unlock()
			return nil
		}
		if w.none == nil {
			w.none = make(chan struct{})
		}
		none := w.none
		w.mu.Unlock()
		select {
		case <-none:
		case <-ctx.Done():
			w.mu.Lock()
			defer w.mu.Unlock()
			return maps.Clone(w.left)
		}
	}
}
