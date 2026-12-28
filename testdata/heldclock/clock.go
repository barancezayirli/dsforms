// Package heldclock is the clock of a program that a test built with -overlay (program_clock_test.go):
// the time of this computer, moved on by as much as a file says. Whatever waits for a moment is
// called as the clock passes it. The program itself has no such package.
package heldclock

import (
	"os"
	"sync"
	"time"
)

// File is the setting that names the file. Beside it, in the same name with .done, stands how far
// the clock is, once all that was due by then was called.
const File = "FORMWARD_TEST_CLOCK"

var (
	mu    sync.Mutex
	ahead time.Duration
	waits = map[*wait]bool{}
)

type wait struct {
	due   time.Time
	every time.Duration // 0 for once
	c     chan time.Time
}

func init() {
	path := os.Getenv(File)
	if path == "" {
		return
	}
	said := moveOn(path, "")
	go func() {
		for {
			time.Sleep(5 * time.Millisecond)
			said = moveOn(path, said)
		}
	}()
}

// moveOn does what the file says, and calls what is due.
func moveOn(path, before string) string {
	text, err := os.ReadFile(path)
	if err != nil {
		panic(err)
	}
	by, err := time.ParseDuration(string(text))
	if err != nil {
		panic(err)
	}
	mu.Lock()
	ahead = by
	now := time.Now().Add(ahead)
	for w := range waits {
		if w.due.After(now) {
			continue
		}
		select {
		case w.c <- now:
		default: // as a ticker does with whoever is slow
		}
		if w.every == 0 {
			delete(waits, w)
		}
		for w.every > 0 && !w.due.After(now) {
			w.due = w.due.Add(w.every)
		}
	}
	mu.Unlock()
	if string(text) != before {
		if err := os.WriteFile(path+".done", text, 0o600); err != nil {
			panic(err)
		}
	}
	return string(text)
}

// Now is time.Now.
func Now() time.Time {
	mu.Lock()
	defer mu.Unlock()
	return time.Now().Add(ahead)
}

// Since is time.Since.
func Since(t time.Time) time.Duration { return Now().Sub(t) }

// Until is time.Until.
func Until(t time.Time) time.Duration { return t.Sub(Now()) }

func begin(d, every time.Duration) *wait {
	w := &wait{due: Now().Add(d), every: every, c: make(chan time.Time, 1)}
	mu.Lock()
	defer mu.Unlock()
	waits[w] = true
	return w
}

// After is time.After.
func After(d time.Duration) <-chan time.Time { return begin(d, 0).c }

// Ticker is time.Ticker.
type Ticker struct {
	C <-chan time.Time
	w *wait
}

// NewTicker is time.NewTicker.
func NewTicker(d time.Duration) *Ticker {
	w := begin(d, d)
	return &Ticker{C: w.c, w: w}
}

// Stop is that of time.Ticker.
func (t *Ticker) Stop() {
	mu.Lock()
	defer mu.Unlock()
	delete(waits, t.w)
}
