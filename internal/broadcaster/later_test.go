package broadcaster

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/textproto"
	"slices"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/underway"
)

// An email to a list that the mail server does not take for now, or that finds no mail server, waits before each
// further try (T71 of phase 6, LCH-R3): about a minute, then 10 minutes, then 30. What is expected comes from the
// decision to T71 and from RFC 5321, 4.2.1: a 4yz answer asks to try again, and a 5yz one says not to. The hosted
// service, where nobody holds a place meanwhile, is in internal/hosted/lists_later_test.go.

// looks is how often a worker that was given no other number looks for work.
const looks = 5 * time.Second

var noSuchMailbox = fmt.Errorf("the mail server said: %w", &textproto.Error{Code: 550, Msg: "no such mailbox"})

// aboutUs is an answer before the server knew whom it was for, as internal/mail has it.
type aboutUs struct{ error }

func (aboutUs) BeforeTheAddress() string { return "" }

// unanswered is a send of which nobody knows whether it arrived.
type unanswered struct{}

func (unanswered) Error() string { return "no answer" }
func (unanswered) Unconfirmed() string {
	return "The mail server did not confirm this email, so it may have arrived."
}

var notForNow = map[string]error{
	"it says to try later":    fmt.Errorf("the mail server said: %w", &textproto.Error{Code: 451, Msg: "try again later"}),
	"its mailbox is full":     fmt.Errorf("the mail server said: %w", &textproto.Error{Code: 452, Msg: "too much mail"}),
	"it is away":              &net.OpError{Op: "dial", Net: "tcp", Err: syscall.ECONNREFUSED},
	"it takes nobody's email": aboutUs{&textproto.Error{Code: 554, Msg: "no service here"}},
}

// tried keeps when the mail server was asked for somebody, and answers with no for as often as it is told.
type tried struct {
	mu    sync.Mutex
	at    map[string][]time.Duration // since began, by person
	began time.Time
}

func (r *tried) of(who string) []time.Duration {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.at[who])
}

// refusing has the box refuse somebody for so many tries, with this answer.
func refusing(box *post, who string, tries int, no error) *tried {
	r := &tried{at: map[string][]time.Duration{}, began: time.Now()}
	box.mu.Lock()
	defer box.mu.Unlock()
	box.says = func(to string) error {
		r.mu.Lock()
		defer r.mu.Unlock()
		r.at[to] = append(r.at[to], time.Since(r.began))
		if to == who && len(r.at[to]) <= tries {
			return no
		}
		return nil
	}
	return r
}

// spread fails unless somebody was tried at these moments, each up to half a minute later.
func (r *tried) spread(t *testing.T, when, who string, want ...time.Duration) {
	t.Helper()
	got := r.of(who)
	ok := len(got) == len(want)
	for i := 0; ok && i < len(want); i++ {
		ok = got[i] >= want[i] && got[i] <= want[i]+30*time.Second
	}
	if !ok {
		t.Errorf("LCH-R3 %s: %s was tried after %v, want after %v", when, who, got, want)
	}
}

const never = 1 << 30

// howIt is how an email stands, as its page has it: "sending: of 2: 1 sent, 0 failed, 1 waiting".
func howIt(t *testing.T, s *troubled, id string) string {
	t.Helper()
	sum, err := s.GetBroadcastSummary(id)
	if err != nil {
		t.Fatal(err)
	}
	return fmt.Sprintf("%s: of %d: %d sent, %d failed, %d waiting", sum.Status, sum.Total, sum.Sent, sum.Failed, sum.Pending)
}

func stands(t *testing.T, when string, s *troubled, id, want string) {
	t.Helper()
	synctest.Wait()
	if got := howIt(t, s, id); got != want {
		t.Errorf("LCH-R3 %s the email to all is %q, want %q", when, got, want)
	}
}

func TestTheTriesOfAnEmailThatIsNotTakenForNowAreSpread(t *testing.T) { // LCH-R3
	t.Parallel()
	for why, no := range notForNow {
		for most, after := range map[int][]time.Duration{
			1: {0},
			3: {0, time.Minute, 11 * time.Minute},
			4: {0, time.Minute, 11 * time.Minute, 41 * time.Minute},
			6: {0, time.Minute, 11 * time.Minute, 41 * time.Minute, 71 * time.Minute, 101 * time.Minute}, // half an hour from then on
		} {
			t.Run(fmt.Sprintf("%s, %d tries", why, most), func(t *testing.T) {
				t.Parallel()
				synctest.Test(t, func(t *testing.T) {
					w, s, box := atWork(t, 2)
					w.Idle, w.MaxAttempts = looks, most
					r := refusing(box, "p1@example.com", never, no)
					writes(t, s, "b1")
					w.Start()
					if most > 1 {
						time.Sleep(after[most-1] - 5*time.Second)
						stands(t, "before the last try", s, "b1", "sending: of 2: 1 sent, 0 failed, 1 waiting")
					}
					time.Sleep(3 * time.Hour)
					r.spread(t, "hours later", "p1@example.com", after...)
					r.spread(t, "hours later", "p2@example.com", 0)
					stands(t, "hours later", s, "b1", "done: of 2: 1 sent, 1 failed, 0 waiting")
					if n, err := s.FailedTries("b1"); err != nil || n != most {
						t.Errorf("LCH-R3 the page says that it was given up after %d tries (%v), want %d", n, err, most)
					}
				})
			})
		}
	}
}

func TestAnEmailThatIsTakenLaterIsSentOnce(t *testing.T) { // LCH-R3
	t.Parallel()
	for refused, after := range map[int]time.Duration{1: time.Minute, 2: 11 * time.Minute, 3: 41 * time.Minute} {
		synctest.Test(t, func(t *testing.T) {
			w, s, box := atWork(t, 2)
			w.Idle, w.MaxAttempts = looks, 4
			r := refusing(box, "p1@example.com", refused, notForNow["it is away"])
			writes(t, s, "b1")
			w.Start()
			time.Sleep(after + time.Minute)
			stands(t, "once it was taken", s, "b1", "done: of 2: 2 sent, 0 failed, 0 waiting")
			time.Sleep(3 * time.Hour)
			synctest.Wait()
			box.each(t, "LCH-R3 hours later", "p1@example.com", "p2@example.com")
			if n := len(r.of("p1@example.com")); n != refused+1 {
				t.Errorf("LCH-R3 it was tried %d times, want %d", n, refused+1)
			}
		})
	}
}

// TestTheOthersGoOnWhileOneWaits: the rest of the list, and a later email to it, which are not kept until the first is
// done. One person who waits in two emails waits in each by itself.
func TestTheOthersGoOnWhileOneWaits(t *testing.T) { // LCH-R3, E13
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		const people = 120 // more than are read at once, twice
		w, s, box := atWork(t, people)
		w.Idle, w.MaxAttempts, w.Throttle = looks, 4, time.Second
		// The mail server refuses all of the first sixty, and the rest not.
		began := time.Now()
		var mu sync.Mutex
		asked := map[string][]time.Duration{}
		n := 0
		box.says = func(to string) error {
			mu.Lock()
			defer mu.Unlock()
			asked[to] = append(asked[to], time.Since(began))
			if n++; n <= 60 {
				return notForNow["it says to try later"]
			}
			return nil
		}
		writes(t, s, "b1")
		w.Start()
		time.Sleep(4 * time.Minute)
		stands(t, "after four minutes", s, "b1", fmt.Sprintf("done: of %d: %d sent, 0 failed, 0 waiting", people, people))
		mu.Lock()
		for who, at := range asked {
			if len(at) > 2 || len(at) == 2 && at[1]-at[0] < time.Minute {
				t.Errorf("LCH-R3 %s was tried after %v, want a minute between", who, at)
			}
		}
		mu.Unlock()

		r := refusing(box, "p1@example.com", 5, notForNow["it is away"])
		writes(t, s, "b2")
		w.Notify()
		time.Sleep(5 * time.Minute) // two tries are over, and the third is far
		stands(t, "with one that waits", s, "b2", fmt.Sprintf("sending: of %d: %d sent, 0 failed, 1 waiting", people, people-1))
		writes(t, s, "b3")
		w.Notify()
		time.Sleep(3 * time.Minute)
		if got := len(r.of("p2@example.com")); got != 2 {
			t.Errorf("LCH-R3 while one waits, somebody else has %d of the two emails", got)
		}
		stands(t, "the later one", s, "b3", fmt.Sprintf("sending: of %d: %d sent, 0 failed, 1 waiting", people, people-1))
		time.Sleep(time.Hour)
		stands(t, "an hour later", s, "b2", fmt.Sprintf("done: of %d: %d sent, 0 failed, 0 waiting", people, people))
		stands(t, "an hour later", s, "b3", fmt.Sprintf("done: of %d: %d sent, 0 failed, 0 waiting", people, people))
	})
}

// restarted ends a worker, and gives another on the same data that starts after a while.
func restarted(t *testing.T, w *Worker, off time.Duration) *Worker {
	t.Helper()
	w.Work.Stop()
	if left := w.Work.Wait(t.Context()); len(left) != 0 {
		t.Fatalf("after the stop these are under way: %v", left)
	}
	time.Sleep(off)
	next := &Worker{Store: w.Store, Mailer: w.Mailer, Work: new(underway.Work), Idle: w.Idle, MaxAttempts: w.MaxAttempts}
	t.Cleanup(func() {
		next.Work.Stop()
		next.Work.Wait(context.Background())
	})
	next.Start()
	return next
}

func TestARestartLosesNeitherTheWaitNorTheCount(t *testing.T) { // LCH-R3
	t.Parallel()
	for name, tc := range map[string]struct {
		off  time.Duration
		want []time.Duration
	}{
		"a short one":  {10 * time.Second, []time.Duration{0, time.Minute, 11 * time.Minute, 41 * time.Minute}},
		"of two hours": {2 * time.Hour, []time.Duration{0, time.Minute, 2*time.Hour + 3*time.Minute, 2*time.Hour + 33*time.Minute}}, // its time is long over: at once
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				w, s, box := atWork(t, 2)
				w.Idle, w.MaxAttempts = looks, 4
				r := refusing(box, "p1@example.com", never, notForNow["it says to try later"])
				writes(t, s, "b1")
				w.Start()
				time.Sleep(3 * time.Minute) // two tries are over
				restarted(t, w, tc.off)
				time.Sleep(time.Minute)
				stands(t, "after the start", s, "b1", "sending: of 2: 1 sent, 0 failed, 1 waiting")
				time.Sleep(3 * time.Hour)
				r.spread(t, "hours after the restart", "p1@example.com", tc.want...)
				stands(t, "hours after the restart", s, "b1", "done: of 2: 1 sent, 1 failed, 0 waiting")
			})
		})
	}
}

// TestAStopThatCutsOffALaterTryCountsNone: it is no answer of the mail server, so it goes as soon as the program runs again.
func TestAStopThatCutsOffALaterTryCountsNone(t *testing.T) { // LCH-R3, F7
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		w, s, box := atWork(t, 1)
		w.Idle, w.MaxAttempts = looks, 3
		var at []time.Duration
		began := time.Now()
		box.says = func(string) error { // one after another
			at = append(at, time.Since(began))
			switch len(at) {
			case 2:
				w.Work.Stop()
				return fmt.Errorf("sending: %w", context.Canceled)
			default:
				return notForNow["it says to try later"]
			}
		}
		writes(t, s, "b1")
		w.Start()
		time.Sleep(2 * time.Minute)
		restarted(t, w, 0)
		time.Sleep(3 * time.Hour)
		synctest.Wait()
		r := &tried{at: map[string][]time.Duration{"p1@example.com": at}}
		// The third is the second once more, so 10 minutes after it is the last.
		r.spread(t, "with the second try cut off", "p1@example.com", 0, time.Minute, 2*time.Minute, 12*time.Minute)
		stands(t, "hours later", s, "b1", "done: of 1: 0 sent, 1 failed, 0 waiting")
	})
}

// TestWhoGoesWhileTheyWaitIsNotTriedAgain: they are removed or leave between two tries, and the email to all is over then.
func TestWhoGoesWhileTheyWaitIsNotTriedAgain(t *testing.T) { // LCH-R3, GRD-AC27, ACT-R21
	t.Parallel()
	for how, goes := range map[string]func(s *troubled) error{
		"removed": func(s *troubled) error { return s.DeleteEntry("wl", "e0") },
		"left": func(s *troubled) error {
			key, err := s.Store.LeaveKey("wl", "p1@example.com")
			return errors.Join(err, s.Leave("wl", key, time.Now()))
		},
	} {
		synctest.Test(t, func(t *testing.T) {
			w, s, box := atWork(t, 2)
			w.Idle, w.MaxAttempts = looks, 4
			r := refusing(box, "p1@example.com", never, notForNow["it is away"])
			writes(t, s, "b1")
			w.Start()
			time.Sleep(3 * time.Minute)
			if err := goes(s); err != nil {
				t.Fatal(err)
			}
			time.Sleep(time.Minute)
			stands(t, how+" while they wait,", s, "b1", "done: of 1: 1 sent, 0 failed, 0 waiting")
			time.Sleep(3 * time.Hour)
			r.spread(t, how+" while they wait", "p1@example.com", 0, time.Minute)
		})
	}
}

// TestWhatMayHaveArrivedAndAClearNoDoNotWait: the first is never sent again, and of the second no wait changes anything.
func TestWhatMayHaveArrivedAndAClearNoDoNotWait(t *testing.T) { // LCH-R3, T15-AC2
	t.Parallel()
	for why, no := range map[string]error{"nobody knows whether it arrived": unanswered{}, "a clear no": noSuchMailbox} {
		synctest.Test(t, func(t *testing.T) {
			w, s, box := atWork(t, 2)
			w.Idle, w.MaxAttempts = looks, 4
			refusing(box, "p1@example.com", never, no)
			writes(t, s, "b1")
			w.Start()
			time.Sleep(30 * time.Second)
			stands(t, why+": half a minute later", s, "b1", "done: of 2: 1 sent, 1 failed, 0 waiting")
		})
	}
}

// TestAWaitIsOfTheEmailAlone: the database keeps when it goes on, and nobody else's email is held for it.
func TestAWaitIsOfTheEmailAlone(t *testing.T) { // LCH-R3
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		w, s, box := atWork(t, 1)
		w.Idle, w.MaxAttempts = looks, 4
		if err := s.CreateWaitlist(store.Waitlist{ID: "w2", Name: "Another"}); err != nil {
			t.Fatal(err)
		}
		if _, err := s.TakeEntry(store.WaitlistEntry{ID: "zz", WaitlistID: "w2", Email: "zz@example.com", RawData: "{}"}, store.NoLimit()); err != nil {
			t.Fatal(err)
		}
		refusing(box, "p1@example.com", never, notForNow["it is away"])
		writes(t, s, "b1")
		w.Start()
		time.Sleep(3 * time.Minute)
		if _, err := s.BroadcastToWaitlist(store.Broadcast{ID: "other", WaitlistID: "w2", Subject: "Hi", Body: "Body"}, nil); err != nil {
			t.Fatal(err)
		}
		w.Notify()
		stands(t, "of another list", s, "other", "done: of 1: 1 sent, 0 failed, 0 waiting")
		stands(t, "the one that waits", s, "b1", "sending: of 1: 0 sent, 0 failed, 1 waiting")
	})
}

// TestAClockThatWasWrongPutsNoEmailOff: by more than the seven hours that dbconn.FarAhead allows, once it is right again. An
// email that waits until a moment that no right clock named is due, whoever else rightly waits; one that is a little ahead is
// not told from a right one. The same for a step is in internal/steps, and the hosted service in internal/hosted.
func TestAClockThatWasWrongPutsNoEmailOff(t *testing.T) { // LCH-R3, ACT-AC12
	t.Parallel()
	for _, wrong := range []time.Duration{400 * 24 * time.Hour, 8 * time.Hour, -400 * 24 * time.Hour} {
		for _, starts := range []bool{false, true} {
			t.Run(fmt.Sprintf("by %v, started again %v", wrong, starts), func(t *testing.T) {
				t.Parallel()
				synctest.Test(t, func(t *testing.T) {
					w, s, box := atWork(t, 2)
					var off atomic.Int64
					off.Store(int64(wrong))
					clock := func() time.Time { return time.Now().Add(time.Duration(off.Load())) }
					w.Idle, w.MaxAttempts, w.Now = looks, 4, clock
					r := refusing(box, "p1@example.com", never, notForNow["it says to try later"])
					writes(t, s, "b1")
					w.Start()
					time.Sleep(30 * time.Second)
					stands(t, "by the wrong clock", s, "b1", "sending: of 2: 1 sent, 0 failed, 1 waiting")
					off.Store(0)
					if starts {
						restarted(t, w, 0)
					}
					time.Sleep(5 * time.Minute)
					stands(t, "five minutes after the clock was put right", s, "b1", "sending: of 2: 1 sent, 0 failed, 1 waiting")
					if n := len(r.of("p1@example.com")); n != 2 {
						t.Errorf("LCH-R3 five minutes after the clock was put right it was tried %d times, want 2", n)
					}
					time.Sleep(3 * time.Hour)
					r.spread(t, "once the clock was put right", "p1@example.com", 0, 30*time.Second, 10*time.Minute+30*time.Second, 40*time.Minute+30*time.Second)
					stands(t, "hours later", s, "b1", "done: of 2: 1 sent, 1 failed, 0 waiting")
				})
			})
		}
	}
}

// TestWhatAWrongClockPutOffIsFoundBehindThoseThatWait: more of them than are read at once, each rightly.
func TestWhatAWrongClockPutOffIsFoundBehindThoseThatWait(t *testing.T) { // LCH-R3
	t.Parallel()
	for far, tried := range map[time.Duration]bool{7*time.Hour + time.Minute: true, 10 * 365 * 24 * time.Hour: true, 7*time.Hour - time.Minute: false} {
		synctest.Test(t, func(t *testing.T) {
			const people = 120
			w, s, box := atWork(t, people)
			w.Idle, w.MaxAttempts = looks, 4
			r := refusing(box, "nobody", never, nil)
			writes(t, s, "b1")
			at := func(in time.Duration) string { return time.Now().UTC().Add(in).Format(time.DateTime) }
			if _, err := s.DB().Exec("UPDATE deliveries SET attempts = 1, error = 'send mail: RCPT: 451 later', waits_until = CASE email WHEN 'p1@example.com' THEN ? ELSE ? END",
				at(far), at(20*time.Minute)); err != nil {
				t.Fatal(err)
			}
			w.Start()
			time.Sleep(time.Minute)
			synctest.Wait()
			if got := len(r.of("p1@example.com")) == 1; got != tried {
				t.Errorf("LCH-R3 of one that waits for %v more, while all others rightly wait: it was tried is %v, want %v", far, got, tried)
			}
			if n := len(r.of("p2@example.com")); n != 0 {
				t.Errorf("LCH-R3 one that rightly waits for 20 minutes was tried %d times in the first", n)
			}
			time.Sleep(20 * time.Minute)
			synctest.Wait()
			if n := len(r.of("p2@example.com")); n != 1 {
				t.Errorf("LCH-R3 one that waited for 20 minutes was tried %d times by then, want 1", n)
			}
		})
	}
}

// TestATryAndItsWaitAreWrittenTogether: whatever ends the program, or refuses the next write, no email waits for a try that is not
// counted, or was tried and does not wait.
func TestATryAndItsWaitAreWrittenTogether(t *testing.T) { // LCH-R3, F7
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		w, s, box := atWork(t, 1)
		w.MaxAttempts = 4
		refusing(box, "p1@example.com", never, notForNow["it says to try later"])
		writes(t, s, "b1")
		if _, err := s.DB().Exec("CREATE TRIGGER apart BEFORE UPDATE ON deliveries WHEN NEW.waits_until <> OLD.waits_until AND NEW.status = OLD.status AND NEW.error = OLD.error " +
			"BEGIN SELECT RAISE(ABORT, 'zz: the wait is written apart from the try'); END"); err != nil {
			t.Fatal(err)
		}
		if _, err := w.RunOnce(); err != nil {
			t.Errorf("LCH-R3 what became of a try is not one write: %v", err)
		}
		ds, err := s.NextPendingDeliveries(9)
		if err != nil || len(ds) != 1 {
			t.Fatalf("LCH-R3 after one try %d wait, %v; want 1", len(ds), err)
		}
		if in := ds[0].WaitsUntil.Sub(time.Now()); ds[0].Attempts != 1 || in < 59*time.Second || in > 62*time.Second {
			t.Errorf("LCH-R3 after one try it has %d of them and waits %v more, want 1 and a minute", ds[0].Attempts, in)
		}
	})
}
