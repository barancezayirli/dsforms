package screen

import (
	"fmt"
	"runtime"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/barancezayirli/formward/internal/ownprocess"
)

// clock is a time that the test moves.
type clock struct{ ns atomic.Int64 }

func (c *clock) now() time.Time         { return time.Unix(1_900_000_000, c.ns.Load()) }
func (c *clock) later(by time.Duration) { c.ns.Add(int64(by)) }

// known is whether a message to form from ip counts as one of somebody who sends again and
// again: the third and every later one does.
func known(s *Screener, form, ip string) bool {
	v := s.Decide(Input{FormID: form, IP: ip, Fields: map[string]string{"message": "hello"}, Threshold: DefaultThreshold})
	return slices.ContainsFunc(v.Signals, func(s Signal) bool { return s.Check == CheckRepeatIP })
}

// writes sends n messages and says which of them count so.
func writes(s *Screener, ip string, n int) (out []bool) {
	for range n {
		out = append(out, known(s, "contact", ip))
	}
	return out
}

func wantKnown(t *testing.T, what string, got []bool, want ...bool) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("ORG-AC19 %s: known as somebody who sends again and again: %v, want %v", what, got, want)
	}
}

// TestAFloodToOneOrganizationPushesOutNobodyElses: there is room for so many senders in each,
// and in each the oldest makes room, as on an install.
func TestAFloodToOneOrganizationPushesOutNobodyElses(t *testing.T) { // ORG-AC19, ORG-AC29
	t.Parallel()
	const room = 5
	r, install := NewRepeats(room, new(clock).now), New(room)
	for what, s := range map[string]*Screener{"acme": r.For("acme"), "box": r.For("box"), "an install": install} {
		wantKnown(t, "two messages to "+what, writes(s, "192.0.2.1", 2), false, false)
	}
	flood := func(s *Screener) {
		for i := range 40 * room {
			known(s, "contact", fmt.Sprint("2001:db8::", i))
		}
	}
	flood(r.For("box"))
	flood(install)
	wantKnown(t, "the third to acme, after a flood to box", writes(r.For("acme"), "192.0.2.1", 1), true)
	wantKnown(t, "the third to box, after the flood", writes(r.For("box"), "192.0.2.1", 1), false)
	wantKnown(t, "the third to an install, after a flood", writes(install, "192.0.2.1", 1), false)

	// Room for five is room for five, also beside another that is full.
	five := r.For("cube")
	for i := range room {
		wantKnown(t, "the first two to cube", writes(five, fmt.Sprint("192.0.2.", 10+i), 2), false, false)
	}
	for i := range room {
		wantKnown(t, fmt.Sprintf("the third to cube from number %d of %d", i, room), writes(r.For("cube"), fmt.Sprint("192.0.2.", 10+i), 1), true)
	}
}

// TestAnOrganizationIsForgottenAfterADayInWhichNobodyWroteToIt, and not before: whoever
// writes to it, also somebody else, keeps all that is known there. That a Screener was taken
// for it keeps nothing.
func TestAnOrganizationIsForgottenAfterADayInWhichNobodyWroteToIt(t *testing.T) { // ORG-AC19, E12
	t.Parallel()
	const almost, over = 24*time.Hour - time.Minute, 24*time.Hour + time.Minute
	for what, tc := range map[string]struct {
		meanwhile func(c *clock, r *Repeats)
		want      bool
	}{
		"almost a day later": {func(c *clock, _ *Repeats) { c.later(almost) }, true},
		"over a day later":   {func(c *clock, _ *Repeats) { c.later(over) }, false},
		"three days later, and somebody else wrote each day": {func(c *clock, r *Repeats) {
			for i := range 3 {
				c.later(almost)
				known(r.For("acme"), "contact", fmt.Sprint("192.0.2.", 10+i))
			}
		}, true},
		"over a day later, and it was only opened": {func(c *clock, r *Repeats) {
			c.later(over / 2)
			r.For("acme")
			c.later(over / 2)
		}, false},
		"over a day later, and only others were written to": {func(c *clock, r *Repeats) {
			for range 3 {
				c.later(over / 3)
				writes(r.For("box"), "192.0.2.1", 3)
			}
		}, false},
	} {
		// The database stays open all that time, or was closed and is opened again.
		for how, again := range map[string]bool{"open all the time": false, "opened again": true} {
			t.Run(what+", "+how, func(t *testing.T) {
				t.Parallel()
				c := new(clock)
				r := NewRepeats(100, c.now)
				s := r.For("acme")
				wantKnown(t, "the first two", writes(s, "192.0.2.1", 2), false, false)
				tc.meanwhile(c, r)
				if again {
					s = r.For("acme")
				}
				wantKnown(t, what, writes(s, "192.0.2.1", 1), tc.want)
			})
		}
	}
}

// TestWhatIsCountedAfterThatDayIsKept, by the Screener that was there before it and by the
// next one alike.
func TestWhatIsCountedAfterThatDayIsKept(t *testing.T) { // ORG-AC19, E12
	t.Parallel()
	c := new(clock)
	r := NewRepeats(100, c.now)
	s := r.For("acme")
	writes(s, "192.0.2.1", 2)
	c.later(25 * time.Hour)
	writes(r.For("box"), "192.0.2.1", 1) // while acme's database is open, others go on
	wantKnown(t, "the first two of a new day", writes(s, "192.0.2.1", 2), false, false)
	wantKnown(t, "the third, after the database was closed", writes(r.For("acme"), "192.0.2.1", 1), true)
}

// TestAnInstallNeverForgetsByTime.
func TestAnInstallNeverForgetsByTime(t *testing.T) { // ORG-AC29
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		s := New(100)
		wantKnown(t, "the first two", writes(s, "192.0.2.1", 2), false, false)
		<-time.After(400 * 24 * time.Hour)
		wantKnown(t, "the third, over a year later", writes(s, "192.0.2.1", 1), true)
	})
}

// TestAServiceThatRunsForMonthsDoesNotKeepAll: what was held for many organizations is free
// once a day has gone by, and one is written to.
func TestAServiceThatRunsForMonthsDoesNotKeepAll(t *testing.T) { // ORG-AC19, E12
	t.Parallel()
	if !ownprocess.Is(t) { // what is held is held for the whole process
		return
	}
	held := func() int {
		runtime.GC()
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		return int(m.HeapAlloc)
	}
	c := new(clock)
	r := NewRepeats(1000, c.now)
	before := held()
	for org := range 400 {
		s := r.For(fmt.Sprint("organization-", org))
		for i := range 200 {
			known(s, "contact", fmt.Sprint("2001:db8::", i))
		}
	}
	full := held() - before
	if full < 1<<20 {
		t.Fatalf("400 organizations with 200 senders each take %d bytes, so this tests nothing", full)
	}
	c.later(25 * time.Hour)
	writes(r.For("the next one"), "192.0.2.1", 1)
	if left := held() - before; left > full/10 {
		t.Errorf("E12 a day after the last message to 400 organizations %d of %d bytes are still held for them", left, full)
	}
	runtime.KeepAlive(r)
}

// TestManyOrganizationsAreWrittenToAtTheSameMoment, as others are forgotten: no message is
// lost in the count.
func TestManyOrganizationsAreWrittenToAtTheSameMoment(t *testing.T) { // ORG-AC19
	t.Parallel()
	const organizations, messages = 8, 40
	c := new(clock)
	r := NewRepeats(100, c.now)
	for i := range 100 {
		writes(r.For(fmt.Sprint("old-", i)), "192.0.2.1", 1)
	}
	c.later(25 * time.Hour)
	var again [organizations]atomic.Int32
	var all sync.WaitGroup
	for org := range organizations {
		for range messages {
			all.Go(func() {
				if known(r.For(fmt.Sprint("new-", org)), "contact", "192.0.2.1") {
					again[org].Add(1)
				}
			})
		}
	}
	all.Wait()
	for org := range organizations {
		if n := again[org].Load(); n != messages-2 {
			t.Errorf("ORG-AC19 of %d messages to organization %d %d count as sent again, want all but the first two", messages, org, n)
		}
	}
}
