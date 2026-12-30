package hosted_test

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/barancezayirli/formward/internal/orgs"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// The program is killed at each of its steps, one after the other: at each thing it asks of a
// database and at each notice it hands over. A killed program leaves the files as they are at
// that moment, so they are copied there. The one that is started next puts all of it right
// (ORG-AC20, ORG-AC27, design E4). The driver is in background_test.go.

// lost is how many steps after a notice was handed over a program may be killed before it is
// noted. Whether that one arrived nobody knows, so it goes out once more rather than never.
// Every other notice goes out once.
const lost = 3

// left is what a killed program leaves: the folder, and what was told until then.
type left struct {
	*folder
	at, sent int    // the step it was killed at, and the one of the last notice
	last     string // that notice
}

// killedAtEach does something once, and has after go on with what a program leaves that is
// killed at one of its steps: each before which something was written or sent, and the end. At
// another it would leave the same as at the one before. The clock stands while it does, or the
// second that the program waits for a note (Limits.StepsDue) would be over while a folder is copied.
func killedAtEach(t *testing.T, f *folder, do func(r *running), after func(t *testing.T, f *left)) {
	t.Helper()
	var all []*left
	steps, outlasts := 0, t
	synctest.Test(t, func(t *testing.T) {
		r := f.copied(t).starts(setup{ends: -1})
		leaves := func() {
			c := r.copied(outlasts)
			c.told = r.asTold()
			all = append(all, &left{c, r.life.at, r.life.sent, r.life.last})
		}
		r.life.each = func() {
			if r.written() || r.life.sent == r.life.at-1 {
				leaves()
			}
		}
		steps = r.lives(func() { do(r) })
		leaves()
	})
	t.Logf("of %d steps it is killed at %d", steps, len(all))
	if len(all) < 5 {
		t.Fatal("this tests little")
	}
	for _, f := range all {
		t.Run(fmt.Sprint("at step ", f.at), func(t *testing.T) {
			t.Parallel()
			f.t = t
			after(t, f)
		})
	}
}

// onceEach fails unless each of these was told once. One whose program was killed right
// after it was handed over may have been told twice.
func (f *left) onceEach(want ...string) {
	f.t.Helper()
	times := map[string]int{}
	for _, line := range f.asTold() {
		times[line]++
	}
	for _, line := range want {
		n := times[line]
		delete(times, line)
		unsure := f.last == line && f.at-f.sent <= lost
		if n != 1 && !(unsure && n == 2) {
			f.t.Errorf("ORG-AC20 %q was told %d times, want once", line, n)
		}
	}
	if len(times) > 0 {
		f.t.Errorf("ORG-AC20 these were told too: %v", times)
	}
}

// lettingInKilled kills what lets in at each step. without makes that one notice at a time is
// under way, so that it is known which.
func lettingInKilled(t *testing.T, without string, do func(r *running), told ...string) {
	t.Helper()
	f := newFolder(t, 1)
	came := night.Add(-day)
	f.sql(0, without)
	f.holds(0, came, store.Allow(came, 9, 9, theirDays), "h1")
	f.holds(0, came.AddDate(0, -1, 0), store.Allow(came.AddDate(0, -1, 0), 9, 9, theirDays), "h-over")
	f.fills(0, func(s *store.Store) error { // given back, and nobody was told
		_, err := s.ReleaseHeld([]string{"h1"}, store.Allow(night, 1, 9, theirDays))
		return err
	})
	for i, id := range []string{"m1", "s1", "m2"} {
		f.comes(0, 1, came.Add(time.Duration(i)*time.Hour), id)
	}
	f.allows(0, 3)
	killedAtEach(t, f, do, func(t *testing.T, f *left) {
		f.later(night.Add(day))
		r := f.starts(setup{})
		r.round()
		f.is("ORG-AC20 after the next round there is", f.where(0), "h1 in, m1 in, m2 waits, s1 in")
		own, main := f.counted(0)
		f.is("ORG-AC27 it counted", own, "2027-02: 0 and 1, 2027-03: 3 and 1")
		f.is("ORG-AC27 the service has", main, own)
		f.onceEach(told...)
		if last, err := r.base.LastRound(); err != nil || !last.Equal(night.Add(day)) {
			t.Errorf("ORG-AC27 the last round is said to be of %v (%v), want %v", last, err, night.Add(day))
		}
	})
}

func TestKilledAtEachStepOfTheRound(t *testing.T) { // ORG-AC20, ORG-AC27, ORG-AC23, E4
	t.Parallel()
	lettingInKilled(t, support.NoChat, func(r *running) { r.Round(context.Background()) },
		append(byEmail(0, "h1", "m1"), welcomed("s1")...)...)
}

func TestKilledAtEachStepAfterAChange(t *testing.T) { // ORG-AC20, ORG-AC23, E4
	t.Parallel()
	lettingInKilled(t, support.NoEmail+"; UPDATE waitlists SET confirm_subject = ''",
		func(r *running) { r.LookAtChanges(context.Background()) }, byChat(0, "h1", "m1")...)
}

// TestKilledAtEachStepOfAnEmailToAWaitlist: as somebody writes it, and as it is sent. After the
// next start nobody opens the organization. Who may have it is not sent it again, as ever.
func TestKilledAtEachStepOfAnEmailToAWaitlist(t *testing.T) { // ORG-AC30, ORG-AC20, E4
	t.Parallel()
	const people = 3
	f := newFolder(t, 2)
	f.fills(0, func(s *store.Store) error {
		for i := range people {
			if _, err := s.TakeEntry(store.WaitlistEntry{ID: fmt.Sprint("p", i+1), WaitlistID: "w0", Email: person(0, i+1), RawData: "{}"}, store.NoLimit()); err != nil {
				return err
			}
		}
		return nil
	})
	killedAtEach(t, f, func(r *running) {
		err := r.orgs.Use(context.Background(), r.ids[0], func(o *orgs.Org) error {
			return r.Queue(o.ID, func() error { _, err := o.Store.BroadcastToWaitlist(news(0), nil); return err })
		})
		if err == nil {
			r.SendMail(context.Background())
			if err := support.Until("all emails", func() (bool, string, error) {
				got := len(r.asTold())
				return got >= people, fmt.Sprint(got), nil
			}); err != nil {
				r.t.Error(err)
			}
		}
	}, func(t *testing.T, f *left) {
		queued := f.list(0, "SELECT count(*) FROM deliveries") != "0"
		r := f.starts(setup{})
		r.sends(0)
		r.forgets("ORG-AC30 after the next start", "")
		r.settled()
		f.is("ORG-AC30 still to be sent are", f.list(0, "SELECT count(*) FROM deliveries WHERE status = 'pending'"), "0")
		times := map[string]int{}
		for _, line := range f.asTold() {
			times[line]++
		}
		unsure := f.list(0, "SELECT count(*) FROM deliveries WHERE status = 'failed'")
		missing := 0
		for _, line := range newsOf(0, people) {
			if times[line] > 1 {
				t.Errorf("ORG-AC20 %q was told %d times", line, times[line])
			}
			if times[line] == 0 {
				missing++
			}
		}
		if queued && (unsure != "0" && unsure != "1" || missing > 1) {
			t.Errorf("ORG-AC30 %d of %d have no email, and %s are said to be unsure; want one at most", missing, people, unsure)
		}
		if !queued && len(times) > 0 {
			t.Errorf("nothing was queued, and told were %v", times)
		}
		if got := r.opened(); strings.Contains(got, "1x") {
			t.Errorf("ORG-AC30 opened were %q, and the other one has nothing to send", got)
		}
	})
}

// TestTheRoundIsDoneAfterAKill: also when the program is started anew each evening, and never
// runs at night.
func TestTheRoundIsDoneAfterAKill(t *testing.T) { // ORG-AC27
	t.Parallel()
	f := newFolder(t, 2)
	f.comes(0, 9, night, "m1")
	f.comes(1, 9, night, "m1")
	r := f.starts(setup{ends: -1})
	half := r.lives(func() { r.Round(context.Background()) }) / 2
	f.sql(-1, "DELETE FROM usage")
	was := f.lastRound()
	f.later(night.Add(2 * day))
	r = f.starts(setup{ends: half})
	r.lives(func() { r.Round(context.Background()) })
	f.roundWas("ORG-AC27 the round that was killed is none:", was)
	r = f.starts(setup{})
	r.round()
	f.roundWas("ORG-AC27 the next one:", night.Add(2*day))
	for n := range 2 {
		own, main := f.counted(n)
		f.is("ORG-AC27 the service has", main, own)
	}
}

// TestTheClockGoesOnWhileATestLooksAtAStep: what a test looks at before a step of a program is a database, and
// SQLite sleeps by itself where another has its log. A query and a notice come at the same moment, and none
// of them may wait for the other so that synctest's clock stands still.
func TestTheClockGoesOnWhileATestLooksAtAStep(t *testing.T) { // T56, PAY-AC32
	t.Parallel()
	still := time.AfterFunc(20*time.Second, func() { panic("T56 the clock stands still while a test looks at a step") })
	defer still.Stop()
	synctest.Test(t, func(t *testing.T) {
		l, o := &life{ends: 4, over: func() {}}, newOutside()
		l.each = func() { time.Sleep(time.Second) }
		o.life = l
		o.answersInTurn(func(string) error { time.Sleep(time.Second); return nil })
		var all sync.WaitGroup
		var went atomic.Int64
		for range 3 {
			all.Go(func() {
				if l.step("") {
					went.Add(1)
				}
			})
			all.Go(func() {
				if o.take("email", "zz") == nil {
					went.Add(1)
				}
			})
		}
		all.Wait()
		if went.Load() != 3 || l.at != 4 || !l.ended {
			t.Errorf("%d steps are done, the last is %d, and it is killed: %v; want three, and killed at the fourth", went.Load(), l.at, l.ended)
		}
	})
}
