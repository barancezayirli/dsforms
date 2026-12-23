package store

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/underway"
)

// What the night deletes goes a piece at a time. It says how many went, also when it could
// not go on, and it goes no further once the program is to stop.

// dropped is each thing that is deleted at night, with how to make many that are over.
func dropped() map[string]struct {
	comes func(b *box, id string) error
	drop  func(b *box) (int, error)
} {
	return map[string]struct {
		comes func(b *box, id string) error
		drop  func(b *box) (int, error)
	}{
		"what waits": {
			func(b *box, id string) error { return second(b.TakeSubmission(b.typed(id, "f1"), b.limits(0, 0))) },
			func(b *box) (int, error) { return b.DropWaiting(b.now) },
		},
		"what is held, with days of its own": {
			func(b *box, id string) error {
				return second(b.TakeHeldSubmission(b.typed(id, "f1"), 9, 5, nil, b.limits(9, 9)))
			},
			func(b *box) (int, error) { return b.DropHeld(b.now) },
		},
		"what is held, without": {
			func(b *box, id string) error {
				return second(b.TakeHeldSubmission(b.typed(id, "f1"), 9, 5, nil, NoLimit()))
			},
			func(b *box) (int, error) { return b.PurgeHeldOlderThan(b.now.Add(-HeldWithoutDays)) },
		},
	}
}

// over has 250 of them, all over.
func over(t *testing.T, comes func(b *box, id string) error) *box {
	t.Helper()
	b := inMemoryBox(t)
	b.must(comes(b, "m"))
	b.clones("submissions", "m", 249, "")
	b.now = b.now.AddDate(0, 3, 0)
	return b
}

func (b *box) left() (n int) {
	b.t.Helper()
	b.must(b.DB().QueryRow("SELECT count(*) FROM submissions").Scan(&n))
	return n
}

// TestWhatWentBeforeItFailedIsSaid: the second piece can't be deleted.
func TestWhatWentBeforeItFailedIsSaid(t *testing.T) { // ORG-AC23, E14
	t.Parallel()
	for name, tc := range dropped() {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			b := over(t, tc.comes)
			if _, err := b.DB().Exec(fmt.Sprintf(`CREATE TRIGGER zz BEFORE DELETE ON submissions
				WHEN (SELECT count(*) FROM submissions) <= %d BEGIN SELECT RAISE(ABORT, 'zz-full'); END`, 250-Piece)); err != nil {
				t.Fatal(err)
			}
			n, err := tc.drop(b)
			if err == nil || !strings.Contains(err.Error(), "zz-full") {
				t.Errorf("E14 the second piece could not be deleted, and it says %v", err)
			}
			if n != Piece || b.left() != 250-Piece {
				t.Errorf("E14 it says that %d went, and of 250 there are %d left; want %d gone", n, b.left(), Piece)
			}
		})
	}
}

// TestAStopEndsTheDeletingAfterItsPiece, and the next start goes on.
func TestAStopEndsTheDeletingAfterItsPiece(t *testing.T) { // ORG-AC23, E13
	t.Parallel()
	for name, tc := range dropped() {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			b := over(t, tc.comes)
			b.Work = new(underway.Work)
			b.Work.Stop()
			if n, err := tc.drop(b); n != Piece || err != nil || b.left() != 250-Piece {
				t.Errorf("E13 with a stop begun %d went (%v), and %d are left; want one piece of %d gone", n, err, b.left(), Piece)
			}
			b.Work = new(underway.Work)
			if n, err := tc.drop(b); n != 250-Piece || err != nil || b.left() != 0 {
				t.Errorf("ORG-AC23 after the next start %d went (%v), and %d are left; want all", n, err, b.left())
			}
		})
	}
}

// TestAskedWhoIsOwedItReadsNoMessage: there can be thousands, and a message is as long as a
// visitor made it. One that can't be read keeps no other from being told of.
func TestAskedWhoIsOwedItReadsNoMessage(t *testing.T) { // ORG-AC20, E15
	t.Parallel()
	b, path := inFile(t)
	for _, id := range []string{"m1", "m2", "m3"} {
		b.later()
		b.must(second(b.TakeSubmission(b.typed(id, "f1"), b.limits(0, 0))))
	}
	b.must(second(b.ReleaseWaiting(b.limits(9, 9))))
	if _, err := b.DB().Exec("UPDATE submissions SET created_at = 'zz', data = 'zz' WHERE id = 'm2'"); err != nil {
		t.Fatal(err)
	}
	w, asks := b.working(path)
	ids, _, err := w.OwedMessages(0)
	if err != nil || strings.Join(ids, " ") != "m1 m2 m3" {
		t.Errorf("E15 with one that can't be read these are owed: %q, %v; want all three", ids, err)
	}
	for _, q := range asks.asked {
		if regexp.MustCompile(`\bdata\b|\*`).MatchString(q.text) {
			t.Errorf("asked who is owed it reads the messages: %s", q.text)
		}
	}
}
