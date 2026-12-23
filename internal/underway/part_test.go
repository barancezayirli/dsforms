package underway

import (
	"context"
	"maps"
	"testing"
)

// left is what is under way now.
func left(w *Work) map[string]int {
	over, cancel := context.WithCancel(context.Background())
	cancel()
	return w.Wait(over)
}

// A part is what the background of one organization is to that of the hosted service
// (design of phase 2, E12 and E13): it ends by itself, and counts in the whole.
func TestAPartCountsInTheWholeAndStopsByItself(t *testing.T) { // E12, E13
	t.Parallel()
	whole := new(Work)
	one, two := whole.Part(), whole.Part()
	done := one.Begin("email")
	if got := left(whole); !maps.Equal(got, map[string]int{"email": 1}) || one.Idle() || !two.Idle() || whole.Idle() {
		t.Errorf("E13 with an email under way in one part the whole has %v", got)
	}
	one.GiveUp("email")
	if got := whole.GivenUp(); !maps.Equal(got, map[string]int{"email": 1}) {
		t.Errorf("E13 the whole knows of %v that was cut off", got)
	}
	done()
	if !one.Idle() || !whole.Idle() {
		t.Errorf("E12 all is done, and %v is left", left(whole))
	}
	one.Stop()
	if !one.Stopped() || two.Stopped() || whole.Stopped() {
		t.Error("E12 the stop of a part is not its own alone")
	}
	if len(whole.parts) != 1 {
		t.Errorf("E12 %d parts are kept, want the one that goes on", len(whole.parts))
	}
}

func TestAStopOfTheWholeDoesWhatEachPartOwes(t *testing.T) { // E13
	t.Parallel()
	whole := new(Work)
	part := whole.Part()
	gate, came := make(chan struct{}), make(chan struct{})
	part.AtStop("webhook", func() { close(came); <-gate })
	whole.Stop()
	// Counted as the stop returns, so that the wait after it can't miss it.
	if got := left(whole); !maps.Equal(got, map[string]int{"webhook": 1}) || !part.Stopped() {
		t.Errorf("E13 as the stop returns the whole has %v", got)
	}
	happens(t, "what the part owed", came)
	close(gate)
	if got := waited(t, whole); got != nil {
		t.Errorf("E13 left: %v", got)
	}
	late := whole.Part()
	if _, ok := late.Round("sweep"); !late.Stopped() || ok {
		t.Error("E13 a part made during a stop does not know of it")
	}
	var none *Work
	if p := none.Part(); p == nil || p.Stopped() {
		t.Error("a part of nothing is no work of its own")
	}
}
