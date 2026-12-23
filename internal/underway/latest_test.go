package underway_test

import (
	"context"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/underway"
)

func done(t *testing.T, w *underway.Work) {
	t.Helper()
	ctx, over := context.WithTimeout(context.Background(), 20*time.Second)
	defer over()
	if left := w.Wait(ctx); len(left) > 0 {
		t.Fatalf("after 20 seconds these are not done: %v", left)
	}
}

// TestTheNewestIsWritten: one write waits for each key, takes the newest there is when it
// asks, and whether it is needless is asked only while none is under way.
func TestTheNewestIsWritten(t *testing.T) { // ORG-R2, E16
	t.Parallel()
	var work underway.Work
	var latest underway.Latest[int]
	var asked atomic.Int32
	needless := func() bool { asked.Add(1); return false }
	turn, wrote := make(chan struct{}), make(chan int, 10)
	write := func(take func() int) {
		<-turn
		wrote <- take()
	}
	for _, value := range []int{1, 2, 3} {
		latest.Later(&work, "use", "mia", value, needless, write)
	}
	latest.Later(&work, "use", "ben", 7, nil, write)
	if n := asked.Load(); n != 1 {
		t.Errorf("asked %d times whether it is needless, want once: the others came while one was under way", n)
	}
	close(turn)
	done(t, &work)
	got := []int{<-wrote, <-wrote}
	slices.Sort(got)
	if !slices.Equal(got, []int{3, 7}) || len(wrote) != 0 {
		t.Errorf("written are %v and %d more, want the newest of each", got, len(wrote))
	}

	latest.Later(&work, "use", "mia", 4, func() bool { return true }, write)
	done(t, &work)
	if len(wrote) != 0 {
		t.Error("a needless one was written")
	}
}

// TestAWriteThatTakesNothingKeepsNoLaterOne: it got no turn, or broke before it asked.
func TestAWriteThatTakesNothingKeepsNoLaterOne(t *testing.T) { // ORG-R2, E15
	t.Parallel()
	for what, fails := range map[string]func(func() int){
		"it gives up": func(func() int) {},
		"it breaks":   func(func() int) { panic("broken") },
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			var work underway.Work
			var latest underway.Latest[int]
			latest.Later(&work, "use", "mia", 1, nil, fails)
			done(t, &work)
			var wrote, asked atomic.Int32
			latest.Later(&work, "use", "mia", 2, func() bool { asked.Add(1); return false },
				func(take func() int) { wrote.Store(int32(take())) })
			done(t, &work)
			if wrote.Load() != 2 || asked.Load() != 1 {
				t.Errorf("the next one wrote %d, asked %d times", wrote.Load(), asked.Load())
			}
		})
	}
}
