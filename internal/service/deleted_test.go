package service_test

import (
	"testing"
	"time"
)

// TestWhatAnOwnerDeletedIsKnownAsDeleted, and nothing else is: neither one that is there, nor one
// that went without a note, nor one that never was here (review C1 of T21).
func TestWhatAnOwnerDeletedIsKnownAsDeleted(t *testing.T) { // PAY-AC30, PAY-AC36, design E23
	t.Parallel()
	w := bare(t)
	is := func(when, id string, want bool) {
		t.Helper()
		if got, err := w.WasDeleted(id); err != nil || got != want {
			t.Errorf("design E23 %s, that %q was deleted is %v, %v, want %v", when, id, got, err, want)
		}
	}
	for _, id := range []string{"", "org-1", "zz-acme"} {
		is("at first", id, false)
	}
	for range 2 { // also where it is noted once more
		w.must(w.NoteDeleted("org-1"))
		w.now = w.now.Add(time.Hour)
	}
	w.must(w.NoteDeleted("org-2"))
	is("noted", "org-1", true)
	is("noted after another", "org-2", true)
	is("with others noted", "org-3", false)
	is("with others noted", "org", false)
	is("with others noted", "ORG-1", false)
	if err := w.NoteDeleted(""); err == nil {
		t.Error("design E23 nothing at all can be noted as deleted")
	}
}
