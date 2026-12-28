package underway

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// F7, decided 6: one small part knows what is under way. Every wait here is for a
// thing that happens; the time in soon only ends a test that would never end.

const soon = 20 * time.Second

func happens(t *testing.T, what string, is <-chan struct{}) {
	t.Helper()
	select {
	case <-is:
	case <-time.After(soon):
		t.Fatalf("F7 waited %s for %s", soon, what)
	}
}

// waited is Wait without a limit, which must come back.
func waited(t *testing.T, w *Work) map[string]int {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), soon)
	defer cancel()
	left := w.Wait(ctx)
	if ctx.Err() != nil {
		t.Fatalf("F7 waited %s for all to be done, left: %v", soon, left)
	}
	return left
}

// given is Wait when its time is up already.
func given(w *Work) map[string]int {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	return w.Wait(ctx)
}

func TestWithNothingUnderWayAStopHasNothingToWaitFor(t *testing.T) {
	t.Parallel()
	var w Work
	select {
	case <-w.Stopping():
		t.Error("F7 it says that it stops, and nobody asked it to")
	default:
	}
	w.Stop()
	w.Stop() // a second one changes nothing
	happens(t, "Stopping to be closed", w.Stopping())
	if left := waited(t, &w); len(left) != 0 {
		t.Errorf("F7 nothing was begun, and it says %v is left", left)
	}
}

func TestAStopWaitsForWhatWasBegun(t *testing.T) {
	t.Parallel()
	var w Work
	letGo, begun := make(chan struct{}), make(chan struct{})
	var done atomic.Bool
	w.Go("email", func() { close(begun); <-letGo; done.Store(true) })
	happens(t, "the email to begin", begun)
	w.Stop()
	if left := given(&w); !maps.Equal(left, map[string]int{"email": 1}) {
		t.Errorf("F7 one email is under way, and it says %v", left)
	}
	close(letGo)
	if left := waited(t, &w); len(left) != 0 || !done.Load() {
		t.Errorf("F7 it no longer waits; the email is done: %v, left: %v", done.Load(), left)
	}
}

// A request that is answered during the stop begins an email, and that may begin
// something too.
func TestAStopWaitsForWhatBeginsDuringIt(t *testing.T) {
	t.Parallel()
	var w Work
	letGo, first := make(chan struct{}), make(chan struct{})
	var done atomic.Int32
	w.Stop()
	w.Go("email", func() {
		close(first)
		<-letGo
		w.Go("webhook", func() { done.Add(1) })
		done.Add(1)
	})
	happens(t, "what began during the stop", first)
	close(letGo)
	if left := waited(t, &w); len(left) != 0 || done.Load() != 2 {
		t.Errorf("F7 of the two that began during the stop %d are done, left: %v", done.Load(), left)
	}
}

func TestWhatIsLeftIsCountedByKind(t *testing.T) {
	t.Parallel()
	var w Work
	letGo, done := make(chan struct{}), make(chan struct{})
	for _, kind := range []string{"email", "webhook", "email"} {
		w.Go(kind, func() { <-letGo })
	}
	w.Go("last use", func() { close(done) })
	happens(t, "the last use to be written down", done)
	w.Stop()

	// It is done, and a moment later it is counted as done.
	want := map[string]int{"email": 2, "webhook": 1}
	support.Comes(t, fmt.Sprintf("%v to be left (F7)", want), func() (any, bool) { left := given(&w); return left, maps.Equal(left, want) })
	close(letGo) // nobody waits any more, and it breaks nothing
	if left := waited(t, &w); len(left) != 0 {
		t.Errorf("F7 all is done, and it says %v is left", left)
	}
}

func TestWhatBreaksIsNotWaitedFor(t *testing.T) {
	t.Parallel()
	var w Work
	w.Go("email", func() { panic("zz-broken") })
	w.Stop()
	if left := waited(t, &w); len(left) != 0 {
		t.Errorf("F7 it broke, and it says %v is left", left)
	}
}

func TestARoundThatBeganIsFinishedAndIsTheLast(t *testing.T) {
	t.Parallel()
	var w Work
	letGo, second := make(chan struct{}), make(chan struct{})
	var begun, done atomic.Int32
	w.Every("sweep", time.Millisecond, func() {
		switch begun.Add(1) {
		case 1:
			panic("zz-broken") // costs this round alone
		case 2:
			close(second)
			<-letGo
		}
		done.Add(1)
	})
	happens(t, "the second round", second)
	w.Stop()
	if left := given(&w); !maps.Equal(left, map[string]int{"sweep": 1}) {
		t.Errorf("F7 a round is under way, and it says %v", left)
	}
	close(letGo)
	if left := waited(t, &w); len(left) != 0 {
		t.Errorf("F7 the round is done, and it says %v is left", left)
	}
	if begun.Load() != 2 || done.Load() != 1 {
		t.Errorf("F7 %d rounds began and %d were finished, want 2 and 1: none begins during a stop", begun.Load(), done.Load())
	}
}

func TestAPauseBetweenRoundsHoldsUpNoStop(t *testing.T) {
	t.Parallel()
	var w Work
	w.Every("digest", 24*time.Hour, func() { t.Error("F7 a round began a day early") })
	if left := given(&w); len(left) != 0 {
		t.Errorf("F7 no round is under way, and it says %v is left", left)
	}
	w.Stop()
	if left := waited(t, &w); len(left) != 0 {
		t.Errorf("F7 no round is under way, and it says %v is left", left)
	}
}

// Many begin and end while somebody waits, as in a rush.
func TestManyAtOnceAreAllWaitedFor(t *testing.T) {
	t.Parallel()
	const many = 200
	var w Work
	var done atomic.Int32
	letGo := make(chan struct{})
	w.Go("request", func() {
		<-letGo
		for range many {
			w.Go("email", func() { done.Add(1) })
		}
	})
	w.Stop()
	close(letGo)
	if left := waited(t, &w); len(left) != 0 || done.Load() != many {
		t.Errorf("F7 %d of %d are done, left: %v", done.Load(), many, left)
	}
}

// Whenever is for a worker: due at once, then each time it is woken and else after a
// while. The clock is synctest's, so an hour takes no time.
func TestAWorkerIsDueAtOnceWhenWokenAndAfterAWhile(t *testing.T) { // F7, T15-AC2
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		var w Work
		start, wake := time.Now(), make(chan struct{})
		var at []time.Duration
		w.Whenever("mail", time.Hour, wake, func() {
			at = append(at, time.Since(start))
			if len(at) == 2 {
				panic("zz-broken") // costs this round alone
			}
		})
		time.Sleep(10 * time.Minute)
		wake <- struct{}{}
		time.Sleep(2*time.Hour + time.Minute)
		synctest.Wait()
		w.Stop()
		synctest.Wait()
		time.Sleep(5 * time.Hour)
		if want := []time.Duration{0, 10 * time.Minute, 70 * time.Minute, 130 * time.Minute}; !slices.Equal(at, want) {
			t.Errorf("F7 the rounds were after %v, want %v: none after the stop", at, want)
		}
	})
}

// What a stop cut off is counted by kind, beside what is only left. Whoever asks gets a
// copy.
func TestWhatIsCutOffIsCountedByKind(t *testing.T) { // F7, S3
	t.Parallel()
	var w Work
	if got := w.GivenUp(); len(got) != 0 {
		t.Errorf("F7 nothing was cut off, and it says %v", got)
	}
	for _, kind := range []string{"email", "webhook", "email"} {
		w.GiveUp(kind)
	}
	want := map[string]int{"email": 2, "webhook": 1}
	got := w.GivenUp()
	if !maps.Equal(got, want) || len(given(&w)) != 0 {
		t.Errorf("F7 it says %v was cut off and %v is left, want %v and nothing", got, given(&w), want)
	}
	got["email"] = 9
	if again := w.GivenUp(); !maps.Equal(again, want) {
		t.Errorf("F7 whoever asked changed what it says to %v", again)
	}
}

// Without a *Work everything is done as ever, and nothing is counted: so do the tests
// and the parts of the program that nobody stops.
func TestWithoutAWorkAllIsDoneAndNothingCounted(t *testing.T) { // F7, decided 6
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		var w *Work
		var did []string
		w.Begin("a")()
		if done, ok := w.Round("b"); !ok {
			t.Error("F7 it says that a stop has begun")
		} else {
			done()
		}
		w.GiveUp("c")
		w.InTurn("d", func() { did = append(did, "one") }, func() { did = append(did, "two") })
		synctest.Wait()
		if !slices.Equal(did, []string{"one", "two"}) || w.Stopped() {
			t.Errorf("F7 it did %q, and has it stopped: %v; want both, and no", did, w.Stopped())
		}
	})
}

// During a stop no round begins, and what is begun by itself still does.
func TestAStopTakesNoNewRound(t *testing.T) { // F7, decided 1
	t.Parallel()
	var w Work
	done, ok := w.Round("email")
	if !ok || w.Stopped() {
		t.Fatalf("F7 before the stop a round may begin: %v, and it has stopped: %v", ok, w.Stopped())
	}
	w.Stop()
	if _, again := w.Round("email"); again || !w.Stopped() {
		t.Errorf("F7 after it another may: %v, and it has stopped: %v", again, w.Stopped())
	}
	if left := given(&w); !maps.Equal(left, map[string]int{"email": 1}) {
		t.Errorf("F7 one is under way, and it says %v", left)
	}
	done()
	if left := given(&w); len(left) != 0 {
		t.Errorf("F7 it is done, and it says %v is left", left)
	}
}

// A clock that is set back while something is done gives it no second time that day, and
// the days go on by the clock as it is then.
func TestAClockSetBackMeanwhileGivesNoSecondOneThatDay(t *testing.T) { // M6, C4
	t.Parallel()
	atEight := func(after time.Time) time.Time {
		at := time.Date(after.Year(), after.Month(), after.Day(), 8, 0, 0, 0, time.UTC)
		if !at.After(after) {
			at = at.AddDate(0, 0, 1)
		}
		return at
	}
	for what, tt := range map[string]struct {
		back time.Duration // during the first one, on the 10th
		want []string
	}{
		"by a second":        {time.Second, []string{"10 08:00", "11 08:00", "12 08:00"}},
		"by an hour":         {time.Hour, []string{"10 08:00", "11 08:00", "12 08:00"}},
		"by a week and more": {7*24*time.Hour + time.Hour, []string{"10 08:00", "03 08:00", "04 08:00", "05 08:00"}},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				time.Sleep(time.Until(time.Date(2000, 1, 10, 7, 0, 0, 0, time.UTC)))
				var back time.Duration
				var did []string
				w := &Work{clock: func() time.Time { return time.Now().UTC().Add(-back) }}
				w.At("email", atEight, func() {
					did = append(did, w.now().Format("02 15:04"))
					back = tt.back
				})
				time.Sleep(58 * time.Hour) // to 17:00 on the 12th, less what it was set back
				w.Stop()
				synctest.Wait()
				if !slices.Equal(did, tt.want) {
					t.Errorf("C4 it is done at %q, want %q", did, tt.want)
				}
			})
		})
	}
}

// TestWhatIsCarriedIsNotCountedAgain: it runs under safety, and a stop waits for the count that
// its caller made, which it gives up itself.
func TestWhatIsCarriedIsNotCountedAgain(t *testing.T) { // T32
	t.Parallel()
	w := new(Work)
	done := w.Begin("email")
	goOn := make(chan struct{})
	w.Carry(func() {
		defer done()
		<-goOn
		panic("zz")
	})
	over, cancel := context.WithCancel(context.Background())
	cancel()
	if left := w.Wait(over); len(left) != 1 || left["email"] != 1 {
		t.Errorf("under way is %v, want the one email", left)
	}
	close(goOn)
	ctx, stop := context.WithTimeout(context.Background(), soon)
	defer stop()
	if left := w.Wait(ctx); len(left) != 0 {
		t.Errorf("after it there is %v left", left)
	}
}
