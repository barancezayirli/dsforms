package service_test

import (
	"testing"
	"time"
)

// TestWhatAnOwnerDeletedIsKnownAsDeleted, and nothing else is: neither one that is there, nor one
// that went without a note, nor one that never was here (review C1 of T21). Since when is known to the
// second, also where it is noted once more: what was taken since then goes back.
func TestWhatAnOwnerDeletedIsKnownAsDeleted(t *testing.T) { // PAY-AC30, PAY-AC36, design E23, T31 M7
	t.Parallel()
	w := bare(t)
	var never time.Time
	is := func(when, id string, want time.Time) {
		t.Helper()
		if got, err := w.DeletedAt(id); err != nil || !got.Equal(want) {
			t.Errorf("design E23 %s, %q was deleted at %v, %v, want %v", when, id, got, err, want)
		}
	}
	for _, id := range []string{"", "org-1", "zz-acme"} {
		is("at first", id, never)
	}
	first := w.now.Truncate(time.Second)
	for range 2 { // also where it is noted once more
		w.must(w.NoteDeleted("org-1"))
		w.now = w.now.Add(time.Hour)
	}
	w.must(w.NoteDeleted("org-2"))
	is("noted", "org-1", first)
	is("noted after another", "org-2", first.Add(2*time.Hour))
	is("with others noted", "org-3", never)
	is("with others noted", "org", never)
	is("with others noted", "ORG-1", never)
	if err := w.NoteDeleted(""); err == nil {
		t.Error("design E23 nothing at all can be noted as deleted")
	}
}
