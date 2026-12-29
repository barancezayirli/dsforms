package steps_test

import (
	"testing"

	"github.com/barancezayirli/formward/internal/steps"
	"github.com/barancezayirli/formward/internal/store"
)

// TestAnAddressWithoutEmailsLeftTodayIsSaidSo. Some addresses share one count, so it says what
// holds for each of them: that no more go there.
func TestAnAddressWithoutEmailsLeftTodayIsSaidSo(t *testing.T) { // ACT-R17, ACT-AC38
	t.Parallel()
	for _, hosted := range []bool{false, true} {
		run := store.Run{State: store.RunIsOut, Why: store.WhyDay}
		if got, want := steps.Reason(run, hosted), "No more emails to this address today"; got != want {
			t.Errorf("ACT-R17 hosted %v: it says %q, want %q", hosted, got, want)
		}
	}
}
