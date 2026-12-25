package ratelimit

import (
	"fmt"
	"maps"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/barancezayirli/formward/internal/underway"
)

func TestLimiterFirstBurstSucceeds(t *testing.T) {
	t.Parallel()
	now := time.Now()
	l := NewLimiter(5, 6, func() time.Time { return now })
	for i := 0; i < 5; i++ {
		if !l.Allow("1.2.3.4") {
			t.Fatalf("request %d rejected, expected allowed", i+1)
		}
	}
}

func TestLimiterBurstExhausted(t *testing.T) {
	t.Parallel()
	now := time.Now()
	l := NewLimiter(5, 6, func() time.Time { return now })
	for i := 0; i < 5; i++ {
		l.Allow("1.2.3.4")
	}
	if l.Allow("1.2.3.4") {
		t.Fatal("6th request allowed, expected rejected")
	}
}

func TestLimiterTokensRefill(t *testing.T) {
	t.Parallel()
	now := time.Now()
	l := NewLimiter(5, 6, func() time.Time { return now })
	for i := 0; i < 5; i++ {
		l.Allow("1.2.3.4")
	}
	// Advance 10 seconds: 6/min = 0.1/sec, 10s = 1 token refilled
	now = now.Add(10 * time.Second)
	if !l.Allow("1.2.3.4") {
		t.Fatal("request rejected after 10s refill, expected allowed")
	}
}

func TestLimiterIndependentIPs(t *testing.T) {
	t.Parallel()
	now := time.Now()
	l := NewLimiter(2, 6, func() time.Time { return now })
	l.Allow("1.1.1.1")
	l.Allow("1.1.1.1")
	if l.Allow("1.1.1.1") {
		t.Fatal("IP 1 should be exhausted")
	}
	if !l.Allow("2.2.2.2") {
		t.Fatal("IP 2 should be allowed")
	}
}

func TestLimiterCleanup(t *testing.T) {
	t.Parallel()
	now := time.Now()
	l := NewLimiter(5, 6, func() time.Time { return now })
	l.Allow("1.2.3.4")
	now = now.Add(31 * time.Minute)
	l.cleanup(30 * time.Minute)
	// After cleanup, bucket is gone. Fresh bucket has full tokens.
	for i := 0; i < 5; i++ {
		l.Allow("1.2.3.4")
	}
	if l.Allow("1.2.3.4") {
		t.Fatal("expected rejection after cleanup and re-exhaust")
	}
}

func TestNewLimiterPanicsOnInvalidBurst(t *testing.T) {
	t.Parallel()
	defer func() {
		if r := recover(); r == nil {
			t.Fatal("expected panic for burst=0")
		}
	}()
	NewLimiter(0, 6, time.Now)
}

func TestNewLimiterPanicsOnInvalidRate(t *testing.T) {
	t.Parallel()
	defer func() {
		if r := recover(); r == nil {
			t.Fatal("expected panic for perMinute=0")
		}
	}()
	NewLimiter(5, 0, time.Now)
}

func TestLoginGuardFirstFailsDoNotLock(t *testing.T) {
	t.Parallel()
	now := time.Now()
	g := NewLoginGuard(5, 15*time.Minute, func() time.Time { return now })
	for i := 0; i < 4; i++ {
		g.RecordFailure("1.2.3.4")
	}
	if g.IsLocked("1.2.3.4") {
		t.Fatal("locked after 4 failures, expected unlocked")
	}
}

func TestLoginGuardFifthFailureLocks(t *testing.T) {
	t.Parallel()
	now := time.Now()
	g := NewLoginGuard(5, 15*time.Minute, func() time.Time { return now })
	for i := 0; i < 5; i++ {
		g.RecordFailure("1.2.3.4")
	}
	if !g.IsLocked("1.2.3.4") {
		t.Fatal("not locked after 5 failures, expected locked")
	}
}

func TestNewLoginGuardPanicsOnInvalidMaxFails(t *testing.T) {
	t.Parallel()
	defer func() {
		if r := recover(); r == nil {
			t.Fatal("expected panic for maxFails=0")
		}
	}()
	NewLoginGuard(0, 15*time.Minute, time.Now)
}

func TestLoginGuardLockoutExpires(t *testing.T) {
	t.Parallel()
	now := time.Now()
	g := NewLoginGuard(5, 15*time.Minute, func() time.Time { return now })
	for i := 0; i < 5; i++ {
		g.RecordFailure("1.2.3.4")
	}
	now = now.Add(16 * time.Minute)
	if g.IsLocked("1.2.3.4") {
		t.Fatal("still locked after lockout expired")
	}
}

// TestALockThatHasEndedBeginsAnew: after it there may be as many wrong tries as at first.
func TestALockThatHasEndedBeginsAnew(t *testing.T) { // ORG-AC7
	t.Parallel()
	now := time.Now()
	g := NewLoginGuard(5, 15*time.Minute, func() time.Time { return now })
	for round := range 3 {
		for n := range 5 {
			if g.IsLocked("1.2.3.4") {
				t.Fatalf("ORG-AC7 round %d is locked after %d wrong tries, want 5", round, n)
			}
			g.RecordFailure("1.2.3.4")
		}
		now = now.Add(15*time.Minute - time.Second)
		if !g.IsLocked("1.2.3.4") {
			t.Fatalf("ORG-AC7 round %d is open before its time is over", round)
		}
		now = now.Add(time.Second)
	}
}

func TestLoginGuardSuccessResets(t *testing.T) {
	t.Parallel()
	now := time.Now()
	g := NewLoginGuard(5, 15*time.Minute, func() time.Time { return now })
	for i := 0; i < 4; i++ {
		g.RecordFailure("1.2.3.4")
	}
	g.RecordSuccess("1.2.3.4")
	for i := 0; i < 4; i++ {
		g.RecordFailure("1.2.3.4")
	}
	if g.IsLocked("1.2.3.4") {
		t.Fatal("locked after reset + 4 failures, expected unlocked")
	}
}

func TestLoginGuardCleanup(t *testing.T) {
	t.Parallel()
	now := time.Now()
	g := NewLoginGuard(5, 15*time.Minute, func() time.Time { return now })
	g.RecordFailure("1.2.3.4")
	now = now.Add(31 * time.Minute)
	g.cleanup(30 * time.Minute)
	for i := 0; i < 4; i++ {
		g.RecordFailure("1.2.3.4")
	}
	if g.IsLocked("1.2.3.4") {
		t.Fatal("locked after cleanup + 4 failures, expected unlocked")
	}
}

func TestLoginGuardIndependentIPs(t *testing.T) {
	t.Parallel()
	now := time.Now()
	g := NewLoginGuard(5, 15*time.Minute, func() time.Time { return now })
	for i := 0; i < 5; i++ {
		g.RecordFailure("1.1.1.1")
	}
	if g.IsLocked("2.2.2.2") {
		t.Fatal("different IP should not be locked")
	}
}

func TestNewLimiterPanicsOnNilNow(t *testing.T) {
	t.Parallel()
	defer func() {
		if r := recover(); r == nil {
			t.Fatal("expected panic for nil now")
		}
	}()
	NewLimiter(5, 6, nil)
}

func TestNewLoginGuardPanicsOnNilNow(t *testing.T) {
	t.Parallel()
	defer func() {
		if r := recover(); r == nil {
			t.Fatal("expected panic for nil now")
		}
	}()
	NewLoginGuard(5, 15*time.Minute, nil)
}

// TestSnapshot covers the read-only view the admin overview renders. It is
// deliberately not persisted: writing a row per request would put a SQLite
// write on the hot path this limiter exists to avoid, so the panel shows
// activity since the last restart and the UI says so.
func TestSnapshot(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 9, 9, 12, 0, 0, 0, time.UTC)
	l := NewLimiter(3, 6, func() time.Time { return now })

	// Two IPs under the limit, one over it.
	l.Allow("198.51.100.1")
	for i := 0; i < 2; i++ {
		l.Allow("198.51.100.2")
	}
	blocked := false
	for i := 0; i < 6; i++ {
		if !l.Allow("203.0.113.9") {
			blocked = true
		}
	}
	if !blocked {
		t.Fatal("fixture is wrong: the third IP should have been throttled")
	}

	snap := l.Snapshot(10)
	if len(snap) != 3 {
		t.Fatalf("got %d entries, want 3: %+v", len(snap), snap)
	}

	// Busiest first — the panel is for spotting an offender.
	if snap[0].IP != "203.0.113.9" {
		t.Errorf("first entry = %s, want the busiest IP", snap[0].IP)
	}
	if snap[0].Requests != 6 {
		t.Errorf("requests = %d, want 6", snap[0].Requests)
	}
	if snap[0].Throttled != 3 {
		t.Errorf("throttled = %d, want 3 (6 requests against a burst of 3)", snap[0].Throttled)
	}
	if snap[0].State != "throttled" {
		t.Errorf("state = %q, want %q", snap[0].State, "throttled")
	}
	for _, e := range snap[1:] {
		if e.State != "ok" {
			t.Errorf("%s state = %q, want ok", e.IP, e.State)
		}
		if e.Throttled != 0 {
			t.Errorf("%s throttled = %d, want 0", e.IP, e.Throttled)
		}
	}
}

func TestSnapshotLimit(t *testing.T) {
	t.Parallel()
	now := time.Now()
	l := NewLimiter(5, 6, func() time.Time { return now })
	for i := 0; i < 10; i++ {
		l.Allow(fmt.Sprintf("198.51.100.%d", i))
	}
	if got := len(l.Snapshot(4)); got != 4 {
		t.Errorf("Snapshot(4) returned %d entries, want 4", got)
	}
	if got := len(l.Snapshot(0)); got != 0 {
		t.Errorf("Snapshot(0) returned %d entries, want 0", got)
	}
}

// Snapshot must not disturb the limiter it reads. Allow refills lazily on every
// call, so a Snapshot implemented in terms of Allow would hand out tokens.
func TestSnapshotDoesNotConsumeTokens(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 9, 9, 12, 0, 0, 0, time.UTC)
	l := NewLimiter(2, 6, func() time.Time { return now })

	l.Allow("198.51.100.1")
	for i := 0; i < 5; i++ {
		l.Snapshot(10)
	}
	if !l.Allow("198.51.100.1") {
		t.Error("Snapshot consumed a token: the second request should still be allowed")
	}
	if l.Allow("198.51.100.1") {
		t.Error("fixture is wrong: the third request should exceed the burst of 2")
	}
}

func TestSnapshotEmpty(t *testing.T) {
	t.Parallel()
	l := NewLimiter(5, 6, time.Now)
	if got := l.Snapshot(10); len(got) != 0 {
		t.Errorf("Snapshot on an unused limiter = %+v, want empty", got)
	}
}

// Whoever comes back after a long time has as many tries as somebody new, and not all
// that would have been saved up meanwhile.
func TestAfterALongWaitThereIsOneBurst(t *testing.T) { // T15-AC1
	t.Parallel()
	now := time.Now()
	l := NewLimiter(5, 6, func() time.Time { return now })
	l.Allow("1.2.3.4")
	now = now.Add(24 * time.Hour)
	allowed := 0
	for range 20 {
		if l.Allow("1.2.3.4") {
			allowed++
		}
	}
	if allowed != 5 {
		t.Errorf("T15-AC1 a day later %d are allowed at once, want 5", allowed)
	}
}

// The sweep forgets who has not been here for long, and nobody else: a visitor who used
// up the tries, or is locked out, would get new ones by it.
func TestTheSweepFreesNobody(t *testing.T) { // T15-AC1
	t.Parallel()
	now := time.Now()
	clock := func() time.Time { return now }
	l := NewLimiter(2, 1, clock)
	for range 2 {
		l.Allow("1.2.3.4")
	}
	now = now.Add(30 * time.Second) // half of a try has come back
	l.cleanup(30 * time.Second)
	if l.Allow("1.2.3.4") {
		t.Error("T15-AC1 who used up the tries has new ones after the sweep")
	}

	g := NewLoginGuard(3, time.Hour, clock)
	for range 3 {
		g.RecordFailure("1.2.3.4")
	}
	for range 2 {
		g.RecordFailure("5.6.7.8")
	}
	now = now.Add(20 * time.Minute)
	g.cleanup(10 * time.Minute)
	if !g.IsLocked("1.2.3.4") {
		t.Error("T15-AC1 the sweep opens the door before the hour is over")
	}
	if g.RecordFailure("5.6.7.8"); g.IsLocked("5.6.7.8") {
		t.Error("T15-AC1 two wrong tries from before the sweep still count")
	}
}

// The two lists of addresses would grow for ever. Each is swept every interval, as long as
// no stop has begun, and only of who has been silent for long. The clock is synctest's.
func TestTheListsOfAddressesAreSweptUntilAStop(t *testing.T) { // T15-AC2
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		const interval, silent = 10 * time.Minute, time.Hour
		work := new(underway.Work)
		l, g := NewLimiter(5, 1, time.Now), NewLoginGuard(2, 3*time.Hour, time.Now)
		l.StartCleanup(work, interval, silent)
		g.StartCleanup(work, interval, silent)
		known := func() string { // the addresses of each
			synctest.Wait()
			l.mu.Lock()
			defer l.mu.Unlock()
			g.mu.Lock()
			defer g.mu.Unlock()
			return fmt.Sprint(slices.Sorted(maps.Keys(l.buckets)), slices.Sorted(maps.Keys(g.attempts)))
		}
		is := func(when, want string) {
			t.Helper()
			if got := known(); got != want {
				t.Errorf("T15-AC2 %s it knows %s, want %s", when, got, want)
			}
		}
		l.Allow("early")
		g.RecordFailure("early")
		g.RecordFailure("locked") // twice, so it is locked for three hours
		g.RecordFailure("locked")
		time.Sleep(30*time.Minute + time.Second)
		l.Allow("late")
		g.RecordFailure("late")
		is("after half an hour", "[early late] [early late locked]")
		time.Sleep(40 * time.Minute)
		is("after 70 minutes", "[late] [late locked]")
		if !g.IsLocked("locked") {
			t.Error("T15-AC2 a sweep let somebody in who is locked out")
		}
		work.Stop()
		time.Sleep(24 * time.Hour)
		is("a day after the stop", "[late] [late locked]")
	})
}

// TestATokenThatIsTakenBackIsThereAgain, for whoever asks several limits and is refused by
// one: nothing is used up then, and never more than the burst is kept.
func TestATokenThatIsTakenBackIsThereAgain(t *testing.T) { // ORG-AC11
	t.Parallel()
	now := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	l := NewSlowLimiter(2, time.Hour, func() time.Time { return now })
	for range 5 {
		back, ok := l.Try("a")
		if !ok {
			t.Fatal("what was taken back is gone")
		}
		back()
	}
	first, _ := l.Try("a")
	l.Try("a")
	if back, ok := l.Try("a"); ok || back != nil {
		t.Fatal("a third of two is let through")
	}
	first()
	if _, ok := l.Try("a"); !ok {
		t.Error("the one that was taken back is gone")
	}
	now = now.Add(24 * time.Hour)
	l.Try("a") // full again, less this one
	first()
	first()
	for i, want := range []bool{true, true, false} {
		if _, ok := l.Try("a"); ok != want {
			t.Errorf("after it was full, ask %d is let through: %v", i+1, ok)
		}
	}
}
