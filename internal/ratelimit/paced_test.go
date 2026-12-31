package ratelimit_test

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/barancezayirli/formward/internal/ratelimit"
)

// TestNoMoreBeginWithinASecond than the pace allows, also where each follows the one before at
// once, and one whose context
// has ended is given no place.
func TestNoMoreBeginWithinASecond(t *testing.T) { // LCH-R15
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		const most = 25
		pace, ctx := ratelimit.NewPace(most), t.Context()
		var began []time.Time
		for range 4 * most {
			if err := pace.Await(ctx); err != nil {
				t.Fatal(err)
			}
			began = append(began, time.Now())
			time.Sleep(time.Millisecond)
		}
		for n := most; n < len(began); n++ {
			if apart := began[n].Sub(began[n-most]); apart < time.Second {
				t.Fatalf("number %d began %v after the one %d before it, want a second or more", n, apart, most)
			}
		}
		ended, end := context.WithCancel(ctx)
		end()
		if err := pace.Await(ended); !errors.Is(err, context.Canceled) {
			t.Errorf("with an ended context the wait ends with %v", err)
		}
	})
}
