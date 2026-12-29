package hosted_test

import (
	"context"
	"fmt"
	"net/textproto"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// A confirmation went out in a night, and that can't be written (T40 of phase 4, the second look: D1).
// An install's are in leave_sent_test.go at the root.

// notWritten keeps anything from saying that s1 is owed nothing more.
const notWritten = "CREATE TRIGGER zz BEFORE UPDATE OF confirm_owed ON waitlist_entries WHEN OLD.id = 's1' AND NEW.confirm_owed = 0 BEGIN SELECT RAISE(ABORT, 'zz-full'); END"

// TestANightSendsAConfirmationOnceHoweverItsNoteFails: it is written as long as the claim lasts, as
// what came of a step is. Where it never can be, each of the few tries there are was one.
func TestANightSendsAConfirmationOnceHoweverItsNoteFails(t *testing.T) { // D1; ACT-R20, ACT-AC14, ORG-AC20, E5
	t.Parallel()
	const forGood = 1000 * time.Hour
	for _, held := range []time.Duration{time.Millisecond, 5 * time.Second, 9 * time.Minute, forGood} {
		name := fmt.Sprintf("it fails for %v", held)
		if held == forGood {
			name = "it fails for good"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			byTheClock(t, 1, func(t *testing.T, f *folder) {
				f.comes(0, 9, f.now(), "s1", "s2")
				f.sql(0, "UPDATE waitlist_entries SET confirm_owed = 1", notWritten)
				r := f.starts(setup{clock: time.Now, still: true})
				over := make(chan struct{})
				go func() { defer close(over); r.Round(context.Background()) }()
				for n := 0; len(f.emailsOut()) == 0; n++ {
					if n == 600 {
						t.Fatal("a minute after the night began no confirmation was handed over")
					}
					support.Passes(100 * time.Millisecond)
				}
				if held != forGood {
					support.Passes(held)
					f.sql(0, "DROP TRIGGER zz")
				}
				support.Passes(store.SendingFor + time.Minute)
				select {
				case <-over:
				default:
					t.Fatal("D1 the night is not over as the claim is")
				}
				f.hasTold("D1 after the night", welcomed("s1", "s2")...)
				if held != forGood {
					f.is("D1 after the night there are owed", f.list(0, "SELECT count(*) FROM waitlist_entries WHERE confirm_owed = 1"), "0")
				}
				for range 5 {
					support.Passes(day)
					r.Round(context.Background())
				}
				support.Passes(time.Hour)
				if held != forGood {
					f.hasTold("D1 five nights later", welcomed("s1", "s2")...)
				} else if n := len(f.emailsOut()) - 1; n > mailedAtMost {
					t.Errorf("D1 in six nights it was handed over %d times, want no more than the %d tries there are", n, mailedAtMost)
				}
				r.stops()
			})
		})
	}
}

// aNightThatCanNotNote is a night in which s1 has been handed over and that can't be written.
func aNightThatCanNotNote(t *testing.T, f *folder) (r *running, over chan struct{}) {
	t.Helper()
	f.comes(0, 9, f.now(), "s1", "s2")
	f.sql(0, "UPDATE waitlist_entries SET confirm_owed = 1", notWritten)
	r, over = f.starts(setup{clock: time.Now, still: true}), make(chan struct{})
	go func() { defer close(over); r.Round(context.Background()) }()
	for n := 0; len(f.emailsOut()) == 0; n++ {
		if n == 600 {
			t.Fatal("a minute after the night began no confirmation was handed over")
		}
		support.Passes(100 * time.Millisecond)
	}
	return r, over
}

// TestAStopDoesNotEndTheNoteOfWhatWasSent: it has until the stop has to end, as a step has. The next start
// can't settle it here as an install does, and its night would send it again.
func TestAStopDoesNotEndTheNoteOfWhatWasSent(t *testing.T) { // E1 of the review; ACT-R20, ACT-AC14, E5
	t.Parallel()
	byTheClock(t, 1, func(t *testing.T, f *folder) {
		r, over := aNightThatCanNotNote(t, f)
		support.Passes(2 * time.Second)
		r.work.Stop()
		support.Passes(5 * time.Second)
		f.sql(0, "DROP TRIGGER zz")
		support.Passes(time.Minute)
		select {
		case <-over:
		default:
			t.Error("a minute after it could be written the night is not over")
		}
		r.stops()
		f.is("E1 after the stop it is owed", f.list(0, "SELECT confirm_owed FROM waitlist_entries WHERE id = 's1'"), "0")
		r = f.starts(setup{clock: time.Now, still: true})
		for range 3 {
			support.Passes(day)
			r.Round(context.Background())
		}
		f.hasTold("E1 three nights after the next start", welcomed("s1", "s2")...)
		r.stops()
	})
}

// TestADeletionDoesNotWaitForTheNoteOfWhatWasSent: nobody is told anything of an organization that goes.
func TestADeletionDoesNotWaitForTheNoteOfWhatWasSent(t *testing.T) { // E1 of the review; as the steps (steps_cut_test.go)
	t.Parallel()
	byTheClock(t, 1, func(t *testing.T, f *folder) {
		r, over := aNightThatCanNotNote(t, f)
		gone := make(chan error, 1)
		go func() { gone <- r.orgs.Remove(r.ids[0]) }()
		support.Passes(2 * time.Minute)
		select {
		case err := <-gone:
			f.must(err)
		default:
			t.Error("E1 two minutes later the organization is still there")
		}
		support.Passes(store.SendingFor)
		<-over
		r.stops()
	})
}

// TestAFirstConfirmationOnHostedGoesNoMoreOftenThanItMay: what no try will change, or what may have arrived, is
// handed over once, and nothing more than three times in all. Whether what may be taken later goes again
// here, as on an install (leave_sent_test.go at the root), is not decided by this test.
func TestAFirstConfirmationOnHostedGoesNoMoreOftenThanItMay(t *testing.T) { // F1; ACT-R20, ORG-AC20
	t.Parallel()
	for what, tc := range map[string]struct {
		err         error
		stays, back int // the most it is handed over, where the answer stays and where it is taken an hour later
	}{
		"451":                           {fmt.Errorf("refused: %w", &textproto.Error{Code: 451, Msg: "zz-later"}), mailedAtMost, 2},
		"550":                           {fmt.Errorf("refused: %w", &textproto.Error{Code: 550, Msg: "zz-nobody"}), 1, 1},
		"no connection":                 {fmt.Errorf("connect: %w", syscall.ECONNREFUSED), mailedAtMost, 2},
		"cut off after the whole email": {noAnswer{}, 1, 1},
	} {
		for _, stays := range []bool{true, false} {
			for _, killed := range []bool{false, true} {
				name, most := what+", then it is taken", tc.back
				if stays {
					name, most = what+", each time", tc.stays
				}
				if killed {
					name += ", and it is killed between"
				}
				t.Run(name, func(t *testing.T) {
					t.Parallel()
					byTheClock(t, 1, func(t *testing.T, f *folder) {
						began := time.Now()
						var n atomic.Int32
						says := func(string) error {
							n.Add(1)
							if stays || time.Since(began) < time.Hour {
								return tc.err
							}
							return nil
						}
						f.answers(says)
						r := f.starts(setup{clock: time.Now, still: true})
						r.Start()
						r.signsUp(0, "zz-ada")
						support.Passes(time.Second)
						if killed { // the files as they are now are what a kill leaves
							left := f.copied(t)
							r.stops()
							left.goesOn = true
							left.answers(says)
							f, r = left, left.starts(setup{clock: time.Now, still: true})
							r.Start()
						}
						support.Passes(5 * day)
						r.stops()
						if got := int(n.Load()); got < 1 || got > most {
							t.Errorf("F1 in five days it was handed over %d times, want once and at most %d times", got, most)
						}
						f.is("F1 five days later there are owed", f.list(0, "SELECT count(*) FROM waitlist_entries WHERE confirm_owed = 1"), "0")
					})
				})
			}
		}
	}
}

type noAnswer struct{}

func (noAnswer) Error() string       { return "zz-no answer" }
func (noAnswer) Unconfirmed() string { return "zz-no answer" }
