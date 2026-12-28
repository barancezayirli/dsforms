package service_test

import (
	"testing"
	"time"
)

// TestANoteOfStepsThatWasReadTakesNoLaterOne, also where the note was taken away in between:
// whoever read it may be slow to take it (T32 of phase 4).
func TestANoteOfStepsThatWasReadTakesNoLaterOne(t *testing.T) { // ACT-AC14
	t.Parallel()
	w, ids := several(t)
	read := func() (bool, int64) {
		d, found, err := w.StepsNote(ids[0])
		w.must(err)
		return found, d.Note
	}
	w.must(w.StepsDue(ids[0], noon))
	first, _, err := w.StepsNote(ids[0])
	w.must(err)
	w.must(w.StepsNext(first, time.Time{}))
	w.must(w.StepsDue(ids[0], noon))
	w.must(w.StepsNext(first, time.Time{}))
	if found, _ := read(); !found {
		t.Error("ACT-AC14 the note of a later message was taken away with the one that was read before")
	}
}
