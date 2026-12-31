package hosted_test

import (
	"context"
	"sync/atomic"
	"testing"

	"github.com/barancezayirli/formward/internal/hosted"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// TestAFirstMessageThatBrokeIsNotedByTheNext: a panic is of the one request in which it is (T69 of phase 6). What a note that failed
// leaves is in hosted_usage_noting_test.go.
func TestAFirstMessageThatBrokeIsNotedByTheNext(t *testing.T) { // LCH-R6, E15, E16
	t.Parallel()
	l := newLimited(t)
	var told atomic.Int32
	l.main.Stepped = func(step service.UseStep, _, _ string) {
		if step == service.StepFirstMessage {
			told.Add(1)
		}
	}
	broke := func() (broke bool) {
		defer func() { broke = recover() != nil }()
		hosted.NewLimits(l.main, l.id, nil, l.work, nil).Arrived("m1") // there is no database to look into for one before it
		return false
	}
	if !broke() {
		t.Fatal("nothing broke, so this tests nothing")
	}
	arrives := func(id string) int32 {
		l.limits.Arrived(id)
		ctx, done := context.WithTimeout(context.Background(), support.Hangs)
		defer done()
		if left := l.work.Wait(ctx); len(left) > 0 {
			t.Fatalf("still under way: %v", left)
		}
		return told.Load()
	}
	if n := arrives("m2"); n != 1 {
		t.Errorf("E15 after a message whose note broke, the next is told %d times as the first, want once", n)
	}
	if n := arrives("m3"); n != 1 {
		t.Errorf("LCH-R6 with one more it is told %d times", n)
	}
}
