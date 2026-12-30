package dbfail

import "sync"

// Turn is had by one at a time, in the order in which it was asked for, for as long as they like: a
// test may look at a database meanwhile, or sleep. A sync.Mutex would not do for that. On synctest's
// clock time goes on only while everybody waits for something that the clock knows of, and a mutex is
// not: SQLite sleeps for a microsecond where another has its log, and whoever waited for the mutex
// had that sleep last for good.
//
// Those who ask for one at the same moment are all of one bubble, or of none.
type Turn struct {
	mu        sync.Mutex // held for a moment only, and never while somebody has the turn
	free      *sync.Cond // the clock knows of its Wait
	next, now int        // the number for who asks next, and of whoever has the turn
}

// Take waits for the turn, which lasts until done is called.
func (t *Turn) Take() (done func()) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.free == nil {
		t.free = sync.NewCond(&t.mu)
	}
	mine := t.next
	t.next++
	for t.now != mine {
		t.free.Wait()
	}
	return func() {
		t.mu.Lock()
		defer t.mu.Unlock()
		t.now++
		t.free.Broadcast()
	}
}
