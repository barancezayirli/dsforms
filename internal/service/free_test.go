package service_test

import "testing"

// TestWhoeverHasAFreeOneIsKnownBefore: a page says so in place of its form, by the same rule
// that refuses the second.
func TestWhoeverHasAFreeOneIsKnownBefore(t *testing.T) { // ORG-AC35
	t.Parallel()
	w := newWorld(t)
	ada, omar := w.account("ada"), w.account("omar")
	has := func(what string, who string, want bool) {
		t.Helper()
		got, err := w.HasFreeOne(who)
		if err != nil || got != want {
			t.Errorf("ORG-AC35 %s: it says %v, %v; want %v", what, got, err, want)
		}
	}
	has("before the first", ada.ID, false)
	one := w.organization("First", ada)
	has("with the first there", ada.ID, true)
	has("somebody else", omar.ID, false)
	w.must(w.PutOnPlan(one, big))
	has("once it has another plan", ada.ID, false)
}
