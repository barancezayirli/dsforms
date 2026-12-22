package underway

import (
	"context"
	"testing"
	"testing/synctest"
)

// What is kept for a stop is not under way before it, is from the moment the stop
// begins, and is done once. What is taken back is never done.
func TestWhatIsKeptForAStopIsDoneThenAndOnce(t *testing.T) { // F7, last look
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		w := new(Work)
		over, cancel := context.WithCancel(t.Context())
		cancel()
		var kept, back, late int
		letGo := make(chan struct{})
		takeKept := w.AtStop("email", func() { <-letGo; kept++ })
		if !w.AtStop("email", func() { back++ })() {
			t.Error("F7 it can't be taken back before a stop")
		}
		if left := w.Wait(over); len(left) != 0 {
			t.Errorf("F7 before a stop %v is under way, want nothing", left)
		}
		w.Stop()
		w.Stop()
		if left := w.Wait(over); left["email"] != 1 {
			t.Errorf("F7 as the stop begins %v is under way, want 1 email", left)
		}
		if takeKept() {
			t.Error("F7 it was taken back from a stop that has it")
		}
		if w.AtStop("email", func() { late++ })() {
			t.Error("F7 what is kept during a stop was not begun at once")
		}
		close(letGo)
		if left := w.Wait(t.Context()); len(left) != 0 {
			t.Errorf("F7 %v is left, want nothing", left)
		}
		if kept != 1 || back != 0 || late != 1 {
			t.Errorf("F7 done %d, %d and %d times, want 1, 0 and 1", kept, back, late)
		}
		var none *Work
		if !none.AtStop("email", func() { t.Error("F7 a program that stops nothing did it") })() {
			t.Error("F7 a program that stops nothing keeps nothing from being taken back")
		}
	})
}
