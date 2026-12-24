package store

import (
	"slices"
	"testing"
	"time"
)

// Whoever sends what is still to be told of claims it first, so that no two send it, and what
// failed is given up in the end. An email, a chat and the confirmation of a sign-up are each
// claimed by themselves (ORG-AC20, ORG-R13, E4).

// claimed is one thing that is still to be sent.
type claimed struct {
	claim   func(at time.Time, tried int) (string, bool, error)
	unclaim func() error
	fails   func() (int, error)
	sent    func() error
}

// owing is a database in which a message was let in and a sign-up, and what they are owed.
func owing(t *testing.T) (b *box, all map[string]claimed) {
	t.Helper()
	b = inMemoryBox(t)
	b.want("m1 comes with no room", b.comes("m1", 0), Waits)
	b.joins("s1", 0)
	b.letIn(9)
	message := func(way Way, sent func(string) error) claimed {
		return claimed{
			claim: func(at time.Time, tried int) (string, bool, error) {
				sub, mine, err := b.ClaimMessage("m1", way, at, tried)
				return sub.ID, mine, err
			},
			unclaim: func() error { return b.Unclaim("m1", way) },
			fails:   func() (int, error) { return b.SendFailed("m1", way) },
			sent:    func() error { return sent("m1") },
		}
	}
	return b, map[string]claimed{
		"m1 by email": message(ByEmail, b.MarkNotified),
		"m1 by chat":  message(ByChat, b.MarkChatTold),
		"s1": {
			claim: func(at time.Time, tried int) (string, bool, error) {
				e, mine, err := b.ClaimEntry("s1", at, tried)
				return e.ID, mine, err
			},
			unclaim: func() error { return b.UnclaimEntry("s1") },
			fails:   func() (int, error) { return b.EntryFailed("s1") },
			sent:    func() error { return b.EntrySent("s1") },
		},
	}
}

// eachOwed runs a test for each of them, and says after it that the others are as they were:
// nobody has claimed them, and they were never tried.
func eachOwed(t *testing.T, do func(t *testing.T, b *box, at time.Time, one claimed, is func(when string, at time.Time, tried int, want bool))) {
	for _, what := range []string{"m1 by email", "m1 by chat", "s1"} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			b, all := owing(t)
			is := func(of string) func(when string, at time.Time, tried int, want bool) {
				return func(when string, at time.Time, tried int, want bool) {
					t.Helper()
					id, mine, err := all[of].claim(at, tried)
					b.must(err)
					if mine != want || mine && id != of[:2] || !mine && id != "" {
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
		for tries := 1; tries <= SendTries; tries++ {
			is("by whoever tries again", at, tries-1, true)
			gone, err := one.fails()
			b.must(err)
			want := 0
			if tries == SendTries {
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
	if SendTries != 3 {
		t.Errorf("it is tried %d times, want 3", SendTries)
	}
}

// TestNobodyClaimsWhatIsNotToBeTold: one that waits, one that is held, one that nobody waited
// to be told of, and one that is not there.
func TestNobodyClaimsWhatIsNotToBeTold(t *testing.T) { // ORG-AC20, ORG-AC19
	t.Parallel()
	b, _ := owing(t)
	b.comes("m-waits", 0)
	b.joins("s-waits", 0)
	b.comes("m-in", 9)
	b.joins("s-in", 9)
	b.spam("m-held", 9)
	for _, id := range []string{"m-waits", "m-in", "m-held", "zz"} {
		for _, way := range []Way{ByEmail, ByChat} {
			sub, mine, err := b.ClaimMessage(id, way, b.now, 9)
			if err != nil || mine || sub.ID != "" {
				t.Errorf("ORG-AC20 %s is claimed, way %d: %v, %v", id, way, mine, err)
			}
		}
	}
	for _, id := range []string{"s-waits", "s-in", "zz"} {
		if e, mine, err := b.ClaimEntry(id, b.now, 9); err != nil || mine || e.ID != "" {
			t.Errorf("ORG-AC20 %s is claimed: %v, %v", id, mine, err)
		}
	}
	messages, _, err := b.OwedMessages(0)
	b.must(err)
	entries, _, err := b.OwedEntries(0)
	b.must(err)
	if !slices.Equal(messages, []string{"m1"}) || !slices.Equal(entries, []string{"s1"}) {
		t.Errorf("ORG-AC20 still to be told of are %q and %q, want m1 and s1", messages, entries)
	}
}
