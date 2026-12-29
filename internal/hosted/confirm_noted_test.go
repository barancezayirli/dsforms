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

// aNightThatCanNotNote is a night in which s1 has been handed over and that can't be written. end is the
// end of a stop.
func aNightThatCanNotNote(t *testing.T, f *folder, end context.Context) (r *running, over chan struct{}) {
	t.Helper()
	f.comes(0, 9, f.now(), "s1", "s2")
	f.sql(0, "UPDATE waitlist_entries SET confirm_owed = 1", notWritten)
	r, over = f.starts(setup{clock: time.Now, still: true, until: end}), make(chan struct{})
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
		r, over := aNightThatCanNotNote(t, f, nil)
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

// TestTheEndOfAStopEndsTheNoteOfWhatWasSent: where it still can't be written then, the program ends.
func TestTheEndOfAStopEndsTheNoteOfWhatWasSent(t *testing.T) { // E1 of the review; E5
	t.Parallel()
	byTheClock(t, 1, func(t *testing.T, f *folder) {
		end, cut := context.WithCancel(context.Background())
		defer cut()
		r, over := aNightThatCanNotNote(t, f, end)
		r.work.Stop()
		support.Passes(5 * time.Second)
		cut()
		support.Passes(time.Second)
		select {
		case <-over:
		default:
			t.Error("E1 a second after the end of a stop the night is not over")
		}
		support.Passes(store.SendingFor)
		<-over
		r.stops()
	})
}

// TestADeletionDoesNotWaitForTheNoteOfWhatWasSent: nobody is told anything of an organization that goes.
func TestADeletionDoesNotWaitForTheNoteOfWhatWasSent(t *testing.T) { // E1 of the review; as the steps (steps_cut_test.go)
	t.Parallel()
	byTheClock(t, 1, func(t *testing.T, f *folder) {
		r, over := aNightThatCanNotNote(t, f, nil)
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

// TestAfterItFailedAConfirmationOnHostedGoesOnlyWhereItMayBeTaken: one that has just come, and one that is owed since
// before. The nights try again what may be taken later, three times in all; what no try will change,
// or what may have arrived, is handed over once. A kill between two tries changes nothing of that.
func TestAfterItFailedAConfirmationOnHostedGoesOnlyWhereItMayBeTaken(t *testing.T) { // F1; ACT-R20, ORG-AC20, E4
	t.Parallel()
	for what, tc := range map[string]struct {
		err         error
		stays, back int // how often, where the answer stays and where the next try is taken
	}{
		"451":                           {fmt.Errorf("refused: %w", &textproto.Error{Code: 451, Msg: "zz-later"}), mailedAtMost, 2},
		"550":                           {fmt.Errorf("refused: %w", &textproto.Error{Code: 550, Msg: "zz-nobody"}), 1, 1},
		"no connection":                 {fmt.Errorf("connect: %w", syscall.ECONNREFUSED), mailedAtMost, 2},
		"cut off after the whole email": {noAnswer{}, 1, 1},
	} {
		for _, owed := range []bool{false, true} {
			for _, stays := range []bool{true, false} {
				for _, killed := range []bool{false, true} {
					name, want := "a first one, "+what, tc.back
					if owed {
						name = "one that is owed, " + what
					}
					if stays {
						name, want = name+" each time", tc.stays
					}
					if killed {
						name += ", and it is killed between"
					}
					t.Run(name, func(t *testing.T) {
						t.Parallel()
						byTheClock(t, 1, func(t *testing.T, f *folder) {
							var n atomic.Int32
							says := func(string) error {
								if n.Add(1) == 1 || stays {
									return tc.err
								}
								return nil
							}
							f.answers(says)
							if owed {
								f.comes(0, 9, f.now(), "s1")
								f.sql(0, "UPDATE waitlist_entries SET confirm_owed = 1")
							}
							r := f.starts(setup{clock: time.Now, still: true})
							r.Start()
							if owed {
								support.Passes(day) // with its night
							} else {
								r.signsUp(0, "zz-ada")
								support.Passes(time.Second)
							}
							if got := n.Load(); got != 1 {
								t.Errorf("F1 at first it was handed over %d times, want once", got)
							}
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
							f.is("F1 five more days later it was handed over", fmt.Sprint(n.Load()), fmt.Sprint(want))
							f.is("F1 five more days later there are owed", f.list(0, "SELECT count(*) FROM waitlist_entries WHERE confirm_owed = 1"), "0")
						})
					})
				}
			}
		}
	}
}

type noAnswer struct{}

func (noAnswer) Error() string       { return "zz-no answer" }
func (noAnswer) Unconfirmed() string { return "zz-no answer" }
