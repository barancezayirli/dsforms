package underway

import (
	"context"
	"maps"
	"sync/atomic"
	"testing"
	"time"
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
	var left map[string]int
	for deadline := time.Now().Add(soon); time.Now().Before(deadline); {
		if left = given(&w); maps.Equal(left, want) {
			break
		}
	}
	if !maps.Equal(left, want) {
		t.Errorf("F7 it says %v is left, want %v", left, want)
	}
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
