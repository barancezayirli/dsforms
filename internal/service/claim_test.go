package service_test

import (
	"sync"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/dbconn"
)

// Two programs on one file, one ending and one starting, claim the same email: it goes out from one.
func TestOfTwoProgramsThatClaimAtOnceOneHasTheClaim(t *testing.T) {
	t.Parallel()
	w := bare(t)
	other := w.opened()
	both := func(when, name string, staleBefore time.Time, want int) {
		t.Helper()
		var won [2]bool
		var errs [2]error
		start := make(chan struct{})
		var done sync.WaitGroup
		for n, claim := range []func(string, time.Time) (bool, error){w.ClaimNote, other.ClaimNote} {
			done.Go(func() {
				<-start
				won[n], errs[n] = claim(name, staleBefore)
			})
		}
		close(start)
		done.Wait()
		got := 0
		for n := range won {
			w.must(errs[n])
			if won[n] {
				got++
			}
		}
		if got != want {
			t.Fatalf("%s: %d of two have the claim %q, want %d", when, got, name, want)
		}
	}
	for n := range 100 {
		name := "zz-claim-" + string(rune('a'+n%26)) + string(rune('a'+n/26))
		w.now = noon
		both("nobody has it", name, w.now.Add(-time.Minute), 1)
		both("it is held", name, w.now.Add(-time.Minute), 0)
		w.now = noon.Add(time.Hour)
		both("it is stale", name, w.now.Add(-time.Minute), 1)
	}
}

// A claim that a clock which was set back since has noted holds nothing, as with dbconn.Unclaimed.
func TestAClaimFromFarAheadHoldsNothing(t *testing.T) {
	t.Parallel()
	w := bare(t)
	for name, c := range map[string]struct {
		ahead time.Duration
		want  bool
	}{"nearly": {dbconn.FarAhead - time.Minute, false}, "beyond": {dbconn.FarAhead + time.Minute, true}} {
		w.now = noon.Add(c.ahead)
		w.must(w.NoteWarned(name))
		w.now = noon
		if won, err := w.ClaimNote(name, w.now.Add(-time.Minute)); err != nil || won != c.want {
			t.Errorf("a claim noted %s the far end is had again: %v, %v, want %v", name, won, err, c.want)
		}
	}
}

// A claim is looked for by its name, however many notes there are.
func TestAClaimIsSeenPastAllTheNotesThatAreListed(t *testing.T) {
	t.Parallel()
	w := bare(t)
	_, err := w.DB().Exec(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 10000)
		INSERT INTO stripe_warnings (trouble, told_at) SELECT 'a-' || i, ? FROM n`, dbconn.Timestamp(noon))
	w.must(err)
	for _, want := range []bool{true, false} {
		if won, err := w.ClaimNote("zz-last", noon.Add(-time.Minute)); err != nil || won != want {
			t.Fatalf("a claim behind 10000 notes: %v, %v, want %v", won, err, want)
		}
	}
}
