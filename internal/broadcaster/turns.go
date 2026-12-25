package broadcaster

import (
	"slices"
	"sync"
)

// Turns is how many emails several workers have under way at one moment. Whoever waits for a
// turn gets it in the order in which they asked, so that a worker with thousands to send
// holds up no other for longer than one email of each.
type Turns struct {
	mu      sync.Mutex
	free    int
	waiting []chan struct{} // the longest first; closed when it is its turn
}

// NewTurns lets so many go on at once.
func NewTurns(atOnce int) *Turns { return &Turns{free: max(atOnce, 1)} }

// Try takes a turn that is free now, and is false where there is none. Give ends it.
func (t *Turns) Try() bool {
	if t == nil {
		return true
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.free == 0 {
		return false
	}
	t.free--
	return true
}

// take waits for a turn, and is false when stopping is closed first. A nil Turns has no
// end of them.
func (t *Turns) take(stopping <-chan struct{}) bool {
	if t == nil {
		return true
	}
	t.mu.Lock()
	if t.free > 0 {
		t.free--
		t.mu.Unlock()
		return true
	}
	mine := make(chan struct{})
	t.waiting = append(t.waiting, mine)
	t.mu.Unlock()
	select {
	case <-mine:
		return true
	case <-stopping:
	}
	t.mu.Lock()
	at := slices.Index(t.waiting, mine)
	if at >= 0 {
		t.waiting = slices.Delete(t.waiting, at, at+1)
	}
	t.mu.Unlock()
	if at < 0 { // it was given as the stop came
		t.give()
	}
	return false
}

// Take waits for a turn, and is false when stopping is closed first. Give ends it.
func (t *Turns) Take(stopping <-chan struct{}) bool { return t.take(stopping) }

// Give ends a turn that Take gave.
func (t *Turns) Give() { t.give() }

// give ends a turn.
func (t *Turns) give() {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if len(t.waiting) == 0 {
		t.free++
		return
	}
	close(t.waiting[0])
	t.waiting = t.waiting[1:]
}
