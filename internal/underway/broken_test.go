package underway

import (
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// TestWhatNamesATimeAndBreaksCostsItselfAlone: At asks for the next time beside every request,
// so a panic there is caught, said in the log, and nothing else ends.
func TestWhatNamesATimeAndBreaksCostsItselfAlone(t *testing.T) { // ORG-AC15
	t.Parallel()
	for what, breaksAt := range map[string]int{"the first time": 1, "after a round": 2} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			if !ownprocess.Is(t) { // where it is not caught, it ends the process
				return
			}
			said := ownprocess.LogOf(t)
			w, asked := new(Work), 0
			w.At("zz-digest", func(after time.Time) time.Time {
				if asked++; asked == breaksAt {
					panic("zz-broken")
				}
				return after.Add(time.Millisecond)
			}, func() {})
			if err := support.Until("the log to name what broke", func() (bool, string, error) {
				return strings.Contains(said.String(), "zz-digest"), said.String(), nil
			}); err != nil {
				t.Fatal(err)
			}
			done := make(chan struct{})
			w.Go("email", func() { close(done) })
			happens(t, "something else, after it broke", done)
			w.Stop()
			if left := waited(t, w); len(left) > 0 {
				t.Errorf("ORG-AC15 after it broke %v is under way for good", left)
			}
		})
	}
}
