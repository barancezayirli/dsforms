package ratelimit

import (
	"testing"
	"testing/synctest"
	"time"

	"github.com/barancezayirli/formward/internal/underway"
)

const lockedFor = 15 * time.Minute

// guardAt locks after so many wrong tries, on a clock that stands still.
func guardAt(fails int) *LoginGuard {
	at := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	return NewLoginGuard(fails, lockedFor, func() time.Time { return at })
}

// tries is one of the tries of a test, which fails unless it is let through as wanted.
func tries(t *testing.T, g *LoginGuard, when string, want bool) (back func()) {
	t.Helper()
	back, ok := g.Try("ada")
	if ok != want || ok != (back != nil) {
		t.Fatalf("ORG-AC7 %s a try is let through: %v, want %v, and can be taken back: %v", when, ok, want, back != nil)
	}
	return back
}

// TestATryCountsUntilItIsTakenBack: a right password takes its try off again, and the lock that
// this try made.
func TestATryCountsUntilItIsTakenBack(t *testing.T) { // ORG-AC7
	t.Parallel()
	g := guardAt(3)
	for range 10 { // right each time
		tries(t, g, "after right ones alone", true)()
	}
	tries(t, g, "at first", true)
	tries(t, g, "after a wrong one", true)
	third := tries(t, g, "after two wrong ones", true)
	if !g.IsLocked("ada") {
		t.Error("ORG-AC7 three tries whose end nobody knows lock nothing")
	}
	tries(t, g, "with three on their way", false)
	third()
	if g.IsLocked("ada") {
		t.Error("ORG-AC7 the third was right, and the lock it made stays")
	}
	tries(t, g, "after the third was right", true)
	tries(t, g, "after three wrong ones", false)
}

// TestATryOfBeforeChangesNoNewCount: it ends after its lock did, or after a success had cleared
// all, and what was counted since stays counted.
func TestATryOfBeforeChangesNoNewCount(t *testing.T) { // ORG-AC7
	t.Parallel()
	for what, ends := range map[string]func(g *LoginGuard, now *time.Time){
		"its lock is over":     func(_ *LoginGuard, now *time.Time) { *now = now.Add(lockedFor) },
		"a success cleared it": func(g *LoginGuard, _ *time.Time) { g.RecordSuccess("ada") },
	} {
		now := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
		g := NewLoginGuard(2, lockedFor, func() time.Time { return now })
		slow := tries(t, g, "at first", true)
		tries(t, g, "after one", true)
		ends(g, &now)
		tries(t, g, what+", and", true)
		tries(t, g, what+", and after one", true)
		slow()
		if !g.IsLocked("ada") {
			t.Errorf("ORG-AC7 %s: a try of before opens the lock of now", what)
		}
	}
}

// TestARefusedTryMakesNoLockLonger: whoever goes on trying is let in when the time is over.
func TestARefusedTryMakesNoLockLonger(t *testing.T) { // ORG-AC7
	t.Parallel()
	now := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	g := NewLoginGuard(1, lockedFor, func() time.Time { return now })
	tries(t, g, "at first", true)
	for range 14 {
		now = now.Add(time.Minute)
		tries(t, g, "while it is locked", false)
	}
	now = now.Add(time.Minute)
	tries(t, g, "after a quarter of an hour", true)
}

// TestALimitThatRunsForgetsWhoIsGone: half an hour after somebody came last, at the next sweep,
// and nobody before. The clock is synctest's.
func TestALimitThatRunsForgetsWhoIsGone(t *testing.T) { // ORG-AC7
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		work := new(underway.Work)
		defer work.Stop()
		l := Running(1, 1, time.Now, work)
		knows := func(when string, want int) {
			t.Helper()
			synctest.Wait()
			if got := len(l.Snapshot(9)); got != want {
				t.Errorf("ORG-AC7 %s it knows %d addresses, want %d", when, got, want)
			}
		}
		l.Allow("a")
		time.Sleep(29 * time.Minute)
		knows("after 29 minutes", 1)
		l.Allow("b")
		time.Sleep(12 * time.Minute) // a sweep each ten
		knows("after 41 minutes", 1)
		time.Sleep(30 * time.Minute)
		knows("when both are long gone", 0)
	})
}

// TestALimitOfADayForgetsWhoIsGone: a day after somebody had one last, at the next sweep, and nobody before.
func TestALimitOfADayForgetsWhoIsGone(t *testing.T) { // ORG-AC7, ACT-AC46
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		work := new(underway.Work)
		defer work.Stop()
		d := NewDaily(1, time.Now, work)
		knows := func(when string, want int) {
			t.Helper()
			synctest.Wait()
			d.mu.Lock()
			defer d.mu.Unlock()
			if got := len(d.went); got != want {
				t.Errorf("ORG-AC7 %s it knows %d addresses, want %d", when, got, want)
			}
		}
		d.Try("a")
		time.Sleep(12 * time.Hour)
		d.Try("b")
		time.Sleep(11*time.Hour + 59*time.Minute)
		knows("a minute before a day", 2)
		time.Sleep(12 * time.Minute) // a sweep each ten
		knows("a day after the first", 1)
		time.Sleep(12 * time.Hour)
		knows("when both are long gone", 0)
	})
}
