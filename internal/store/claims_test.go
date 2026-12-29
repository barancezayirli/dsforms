package store

import (
	"slices"
	"testing"
	"time"
)

// Whoever sends the confirmation of a sign-up claims it first, so that no two send it, and one
// that failed is given up in the end (ORG-AC20, ORG-R13, E4).

// claimed is one thing that is still to be sent.
type claimed struct {
	claim   func(at time.Time, tried int) (string, bool, error)
	unclaim func() error
	fails   func() (int, error)
	sent    func() error
}

// owing is a database in which a sign-up was let in, and the confirmations that are owed.
func owing(t *testing.T) (b *box, all map[string]claimed) {
	t.Helper()
	b = inMemoryBox(t)
	b.joins("s1", 0)
	b.joins("s2", 0)
	b.letIn(9)
	confirmation := func(id string) claimed {
		return claimed{
			claim: func(at time.Time, tried int) (string, bool, error) {
				e, mine, err := b.ClaimEntry(id, at, tried)
				return e.ID, mine, err
			},
			unclaim: func() error { return b.UnclaimEntry(id) },
			fails:   func() (int, error) { return b.EntryFailed(id) },
			sent:    func() error { return b.EntrySent(id) },
		}
	}
	return b, map[string]claimed{"s1": confirmation("s1"), "s2": confirmation("s2")}
}

// eachOwed runs a test for each of them, and says after it that the others are as they were:
// nobody has claimed them, and they were never tried.
func eachOwed(t *testing.T, do func(t *testing.T, b *box, at time.Time, one claimed, is func(when string, at time.Time, tried int, want bool))) {
	for _, what := range []string{"s1", "s2"} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			b, all := owing(t)
			is := func(of string) func(when string, at time.Time, tried int, want bool) {
				return func(when string, at time.Time, tried int, want bool) {
					t.Helper()
					id, mine, err := all[of].claim(at, tried)
					b.must(err)
					if mine != want || mine && id != of || !mine && id != "" {
						t.Errorf("ORG-AC20 %s, %s: it is claimed: %v, as %q; want %v", of, when, mine, id, want)
					}
				}
			}
			at := b.now.Truncate(time.Second)
			do(t, b, at, all[what], is(what))
			for other := range all {
				if other != what {
					is(other)("after all that was done with "+what, at, 0, true)
				}
			}
		})
	}
}

func TestAClaimKeepsOthersAwayForAWhile(t *testing.T) { // ORG-AC20, ORG-R13, E4
	t.Parallel()
	eachOwed(t, func(t *testing.T, b *box, at time.Time, one claimed, is func(string, time.Time, int, bool)) {
		anybody := func(when string, at time.Time, want bool) {
			t.Helper()
			got, err := b.Claimed(at)
			b.must(err)
			b.want("whether anybody is at it, "+when, got, want)
		}
		const lasts = 10 * time.Minute
		anybody("before", at, false)
		is("the first", at, 0, true)
		is("at the same moment", at, 0, false)
		is("at its last moment", at.Add(lasts), 0, false)
		anybody("at its last moment", at.Add(lasts), true)
		anybody("once it is over", at.Add(lasts+time.Second), false)
		is("once it is over", at.Add(lasts+time.Second), 0, true)
		b.must(one.unclaim())
		anybody("given back", at, false)
		is("given back, it was never tried", at, 0, true)
		b.must(one.sent())
		anybody("sent", at, false)
		is("sent", at.Add(time.Hour), 9, false)
	})
}

func TestWhatFailsIsTriedThreeTimes(t *testing.T) { // ORG-AC20
	t.Parallel()
	eachOwed(t, func(t *testing.T, b *box, at time.Time, one claimed, is func(string, time.Time, int, bool)) {
		for tries := 1; tries <= 3; tries++ {
			is("by whoever tries again", at, tries-1, true)
			gone, err := one.fails()
			b.must(err)
			want := 0
			if tries == 3 {
				want = 1
			}
			b.want("given up", gone, want)
			is("by whoever tries less often", at, tries-1, false)
		}
		is("after the last", at, 9, false)
		gone, err := one.fails()
		b.must(err)
		b.want("given up once more", gone, 0)
	})
}

// TestNobodyClaimsWhatIsNotToBeTold: one that waits, one that nobody waited to be told of, and
// one that is not there.
func TestNobodyClaimsWhatIsNotToBeTold(t *testing.T) { // ORG-AC20, ORG-AC19
	t.Parallel()
	b, _ := owing(t)
	b.joins("s-waits", 0)
	b.joins("s-in", 9)
	for _, id := range []string{"s-waits", "s-in", "zz"} {
		if e, mine, err := b.ClaimEntry(id, b.now, 9); err != nil || mine || e.ID != "" {
			t.Errorf("ORG-AC20 %s is claimed: %v, %v", id, mine, err)
		}
	}
	entries, _, err := b.OwedEntries(0)
	b.must(err)
	if !slices.Equal(entries, []string{"s1", "s2"}) {
		t.Errorf("ORG-AC20 still to be told of are %q, want s1 and s2", entries)
	}
}

// TestWhatIsOwedAfterAll: of one that was stored as told of nothing went out, as nobody could say
// whether it may. Its confirmation is owed from then on, untried.
func TestWhatIsOwedAfterAll(t *testing.T) { // ORG-AC25, ORG-R16, E15
	t.Parallel()
	b := inMemoryBox(t)
	for _, id := range []string{"s1", "s2"} {
		b.joins(id, 9)
	}
	b.joins("s-waits", 0)
	owed := func(when string, entries []string) {
		t.Helper()
		s, _, err := b.OwedEntries(0)
		b.must(err)
		if !slices.Equal(s, entries) {
			t.Errorf("ORG-AC25 %s there are still to be told of %q, want %q", when, s, entries)
		}
	}
	claims := func(when string, at time.Time, want bool) {
		t.Helper()
		_, entry, err := b.ClaimEntry("s1", at, 0)
		b.must(err)
		if entry != want {
			t.Errorf("ORG-AC25 %s the confirmation is claimed: %v, want %v", when, entry, want)
		}
	}
	owed("before", nil)
	for _, none := range []string{"s-waits", "s-zz"} {
		b.must(b.OweConfirmation(none))
		owed("after "+none, nil)
	}
	b.must(b.OweConfirmation("s1"))
	owed("after s1", []string{"s1"})
	claims("the first time", b.now, true)
	b.must(b.OweConfirmation("s1")) // which takes it from nobody who sends it now
	claims("while somebody sends it", b.now, false)
	b.must(b.EntrySent("s1"))
	owed("once it is sent", nil)
	claims("once it is sent", b.now.Add(time.Hour), false)
}

// TestAClaimOfAClockThatWasWrongHoldsNoConfirmation: the clock was ahead as somebody claimed it, and ended
// before anything was written. No claim lasts longer than some minutes, so one that ends hours from now is
// of a clock that was wrong. By up to an hour it is waited for. As with the steps (turn_test.go).
func TestAClaimOfAClockThatWasWrongHoldsNoConfirmation(t *testing.T) { // ACT-AC12, E4, E30
	t.Parallel()
	for ahead, mine := range map[time.Duration]bool{0: false, time.Minute: false, time.Hour: false, 8 * time.Hour: true, 400 * 24 * time.Hour: true} {
		t.Run(ahead.String(), func(t *testing.T) {
			t.Parallel()
			eachOwed(t, func(t *testing.T, _ *box, at time.Time, _ claimed, is func(string, time.Time, int, bool)) {
				is("by the clock that was wrong", at.Add(ahead), 0, true)
				is("once it is right again", at, 9, mine)
			})
		})
	}
}
