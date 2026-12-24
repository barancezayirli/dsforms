package underway_test

import (
	"sync/atomic"
	"testing"

	"github.com/barancezayirli/formward/internal/underway"
)

// TestWhatAWriteLeavesAsAStopRunsIsTriedOnceMore: the stop has begun before the write ends, so
// there is no next one to go with. It is tried once more and no further, also where that fails
// too, or the stop would never end.
func TestWhatAWriteLeavesAsAStopRunsIsTriedOnceMore(t *testing.T) { // ORG-AC30, E13
	t.Parallel()
	for what, fails := range map[string]int32{"the second try writes it": 1, "no try writes it": 100} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			var work underway.Work
			var all underway.Gathered[string, int]
			var tries atomic.Int32
			turn := make(chan struct{})
			all.Later(&work, "count", "a", 1, func(take func() map[string]int) {
				<-turn
				got := take()
				n := tries.Add(1)
				if got["a"] != 1 {
					t.Errorf("try %d has %v, want the value", n, got)
				}
				if n > fails {
					clear(got)
				}
			})
			work.Stop()
			close(turn)
			done(t, &work)
			if n := tries.Load(); n != 2 {
				t.Errorf("E13 there were %d tries, want the write and one more", n)
			}
		})
	}
}
