package service_test

import (
	"slices"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/ownprocess"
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

// notedAre are those of these that have a note of steps.
func (w *world) notedAre(ids []string) (noted []string) {
	w.t.Helper()
	for _, id := range ids {
		_, found, err := w.StepsNote(id)
		w.must(err)
		if found {
			noted = append(noted, id)
		}
	}
	return noted
}

// TestOfManyNotesOneThatIsRefusedKeepsNoOtherOut, and it alone is named, so that whoever lets in
// knows of whom nobody could know.
func TestOfManyNotesOneThatIsRefusedKeepsNoOtherOut(t *testing.T) { // T32, ACT-AC14, ORG-AC27
	t.Parallel()
	for n, where := range []string{"first", "between", "last"} {
		t.Run(where, func(t *testing.T) {
			t.Parallel()
			w, ids := several(t)
			_, err := w.DB().Exec("CREATE TRIGGER zz BEFORE INSERT ON steps_due WHEN NEW.organization_id = '" + ids[n] + "' BEGIN SELECT RAISE(ABORT, 'no room'); END")
			w.must(err)
			all := slices.Insert(slices.Clone(ids), n, "nobody") // who isn't there, right before
			failed := w.StepsDueOfMany(all, noon)
			if len(failed) != 2 || failed[ids[n]] == nil || failed["nobody"] == nil {
				t.Errorf("ACT-AC14 not noted are said to be %v, want %s and nobody", failed, ids[n])
			}
			same(t, "ORG-AC27 noted are", w.notedAre(ids), slices.Delete(slices.Clone(ids), n, n+1))
		})
	}
}

// TestOfManyNotesEachThatIsNotThereIsNamed, whichever query is refused, the last of the write too.
func TestOfManyNotesEachThatIsNotThereIsNamed(t *testing.T) { // T32, ACT-AC14, E15
	t.Parallel()
	if !ownprocess.Is(t) {
		return
	}
	w, ids := several(t)
	was := dbfail.Keep(t, w.DB())
	q := dbfail.Watch(t, w.DB())
	var failed map[string]error
	none := 0
	q.Each(t, func() { failed = w.StepsDueOfMany(ids, noon) }, func(refused string) {
		q.Unwatched(func() {
			noted := w.notedAre(ids)
			for _, id := range ids {
				if there := slices.Contains(noted, id); there != (failed[id] == nil) {
					t.Errorf("ACT-AC14 %s one is noted: %v, and what is said of it is %v", refused, there, failed[id])
				}
			}
			if len(noted) == 0 {
				none++
			}
			was.Back()
		})
	})
	if none == 0 {
		t.Error("no write failed as a whole, so this tests little")
	}
	q.Unwatched(func() { same(t, "ACT-AC14 when all is well there are", w.notedAre(ids), ids) })
}
