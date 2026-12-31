package broadcaster

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/barancezayirli/formward/internal/letter"
	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/underway"
)

// The worker as it runs, on a real store. The clock is synctest's: it goes on only when
// everybody waits, so an hour takes no time, and "at once" is a time that can be read.

// troubled is a real store that breaks where a test wants it to.
type troubled struct {
	*store.Store
	mu     sync.Mutex
	asked  map[string]int
	breaks func(what string, n int) error // what is asked, and for the how many-th time
}

func (s *troubled) ask(what string) error {
	s.mu.Lock()
	s.asked[what]++
	n, breaks := s.asked[what], s.breaks
	s.mu.Unlock()
	if breaks == nil {
		return nil
	}
	return breaks(what, n)
}

func (s *troubled) times(what string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.asked[what]
}

func (s *troubled) breaksWhen(breaks func(what string, n int) error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.breaks = breaks
}

func (s *troubled) NextPendingDeliveries(limit int) ([]store.Delivery, error) {
	if err := s.ask("next"); err != nil {
		return nil, err
	}
	return s.Store.NextPendingDeliveries(limit)
}

func (s *troubled) ListSendingBroadcasts() ([]string, error) {
	if err := s.ask("list"); err != nil {
		return nil, err
	}
	return s.Store.ListSendingBroadcasts()
}

func (s *troubled) HasPendingDeliveries(id string) (bool, error) {
	if err := s.ask("left of " + id); err != nil {
		return false, err
	}
	return s.Store.HasPendingDeliveries(id)
}

func (s *troubled) MarkBroadcastDone(id string) error {
	if err := s.ask("done " + id); err != nil {
		return err
	}
	return s.Store.MarkBroadcastDone(id)
}

func (s *troubled) MarkDeliverySent(id string) error {
	if err := s.ask("answer"); err != nil {
		return err
	}
	return s.Store.MarkDeliverySent(id)
}

func (s *troubled) MarkDeliveryFailed(id, why string, most int, next time.Time) error {
	if err := s.ask("answer"); err != nil {
		return err
	}
	return s.Store.MarkDeliveryFailed(id, why, most, next)
}

func (s *troubled) ReturnDelivery(id string) error {
	if err := s.ask("answer"); err != nil {
		return err
	}
	return s.Store.ReturnDelivery(id)
}

// post is a mail server that keeps who got an email and when.
type post struct {
	mu   sync.Mutex
	to   []string
	at   []time.Time
	says func(to string) error // before it has the email
}

func (p *post) SendLetter(to, _ string, _ letter.Letter) error {
	p.mu.Lock()
	says := p.says
	p.mu.Unlock()
	if says != nil {
		if err := says(to); err != nil {
			return err
		}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.to, p.at = append(p.to, to), append(p.at, time.Now())
	return nil
}

func (p *post) got() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.to)
}

const idle = time.Hour

var errFull = errors.New("the disk is full")

// atWork is a worker for a waitlist of so many people, p1@example.com and on. It is not
// started, and ends with the test.
func atWork(t *testing.T, people int) (*Worker, *troubled, *post) {
	t.Helper()
	made, err := store.New(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { made.Close() })
	if err := made.CreateWaitlist(store.Waitlist{ID: "wl", Name: "Launch"}); err != nil {
		t.Fatal(err)
	}
	for i := range people {
		if _, err := made.TakeEntry(store.WaitlistEntry{ID: fmt.Sprint("e", i), WaitlistID: "wl", Email: fmt.Sprintf("p%d@example.com", i+1), RawData: "{}"}, store.NoLimit()); err != nil {
			t.Fatal(err)
		}
	}
	s, box := &troubled{Store: made, asked: map[string]int{}}, &post{}
	w := &Worker{Store: s, Mailer: box, Work: new(underway.Work), Idle: idle, MaxAttempts: 3}
	t.Cleanup(func() {
		w.Work.Stop()
		w.Work.Wait(context.Background())
	})
	return w, s, box
}

// writes orders an email to all of them.
func writes(t *testing.T, s *troubled, id string) {
	t.Helper()
	if _, err := s.BroadcastToWaitlist(store.Broadcast{ID: id, WaitlistID: "wl", Subject: "Hi", Body: "Body"}, nil); err != nil {
		t.Fatal(err)
	}
}

func statusOf(t *testing.T, s *troubled, id string) string {
	t.Helper()
	b, err := s.GetBroadcast(id)
	if err != nil {
		t.Fatal(err)
	}
	return b.Status
}

// each fails unless these people have the email, each once.
func (p *post) each(t *testing.T, when string, want ...string) {
	t.Helper()
	if got := slices.Sorted(slices.Values(p.got())); !slices.Equal(got, want) {
		t.Errorf("%s the email went to %q, want %q, each once", when, got, want)
	}
}

func TestAnEmailOrderedWhileTheWorkerIsIdleGoesOutAtOnce(t *testing.T) { // T15-AC2
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		w, s, box := atWork(t, 2)
		w.Start()
		time.Sleep(idle / 4)
		synctest.Wait()
		writes(t, s, "b1")
		ordered := time.Now()
		w.Notify()
		synctest.Wait()
		box.each(t, "T15-AC2 with no time gone by", "p1@example.com", "p2@example.com")
		if now := time.Since(ordered); now != 0 || statusOf(t, s, "b1") != "done" {
			t.Errorf("T15-AC2 %s later it is %q, want done at once", now, statusOf(t, s, "b1"))
		}
	})
}

// One that nobody told the worker of, such as those a last run left, goes at the next look.
func TestAnEmailThatNobodyToldOfGoesOutAtTheNextLook(t *testing.T) { // T15-AC2
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		w, s, box := atWork(t, 1)
		w.Start()
		synctest.Wait()
		writes(t, s, "b1")
		time.Sleep(idle - time.Second)
		synctest.Wait()
		box.each(t, "T15-AC2 a second before the look")
		time.Sleep(2 * time.Second)
		synctest.Wait()
		box.each(t, "T15-AC2 after the look", "p1@example.com")
	})
}

func TestAWorkerThatIsStartedTwiceIsOne(t *testing.T) { // T15-AC2
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		w, s, box := atWork(t, 3)
		writes(t, s, "b1")
		var begun int
		letGo := make(chan struct{})
		box.says = func(string) error {
			box.mu.Lock()
			begun++
			box.mu.Unlock()
			<-letGo
			return nil
		}
		w.Start()
		w.Start()
		w.Notify()
		synctest.Wait()
		if box.mu.Lock(); begun != 1 {
			t.Errorf("T15-AC2 %d emails are sent at the same time, want 1", begun)
		}
		box.mu.Unlock()
		close(letGo)
		synctest.Wait()
		box.each(t, "T15-AC2 in the end", "p1@example.com", "p2@example.com", "p3@example.com")
		looks := s.times("next")
		time.Sleep(idle + time.Second)
		synctest.Wait()
		if now := s.times("next"); now != looks+1 {
			t.Errorf("T15-AC2 in the next hour it looks %d times for emails, want once", now-looks)
		}
	})
}

// A round that breaks costs itself alone. It is logged, and the next look comes when it
// always does, not at once: what broke one breaks the next too.
func TestARoundThatBreaksIsLoggedAndTheNextIsDone(t *testing.T) { // T15-AC2
	said := ownprocess.Logged(func() {
		synctest.Test(t, func(t *testing.T) {
			w, s, box := atWork(t, 1)
			writes(t, s, "b1")
			s.breaksWhen(func(what string, n int) error {
				if what == "next" && n == 1 {
					panic("zz-broken")
				}
				return nil
			})
			w.Start()
			time.Sleep(idle / 2)
			synctest.Wait()
			box.each(t, "T15-AC2 after the round that broke")
			if n := s.times("next"); n != 1 {
				t.Errorf("T15-AC2 in half an hour there were %d rounds, want the one that broke", n)
			}
			time.Sleep(idle)
			synctest.Wait()
			box.each(t, "T15-AC2 after the next round", "p1@example.com")
		})
	})
	if !strings.Contains(said, "zz-broken") || !strings.Contains(said, "broadcaster") {
		t.Errorf("T15-AC2 the log does not say what broke, and where: %q", said)
	}
}

// Whether an email to all has people left can't be read, or that it is done can't be
// written: that one goes on, and the one beside it is done. Nobody gets it twice.
func TestOnlyWhatIsKnownToBeDoneIsMarkedAsDone(t *testing.T) { // T15-AC2
	t.Parallel()
	for name, tc := range map[string]struct {
		breaks string
		other  string // of the email beside it, after the first round
	}{
		"who is left can't be read":     {"left of b1", "done"},
		"that it is done isn't written": {"done b1", "done"},
		"which are going on isn't read": {"list", "sending"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w, s, box := atWork(t, 1)
			writes(t, s, "b1")
			writes(t, s, "b2")
			w.BatchSize = 10
			s.breaksWhen(func(what string, _ int) error {
				if what == tc.breaks {
					return errFull
				}
				return nil
			})
			if n, err := w.RunOnce(); n != 2 || err != nil {
				t.Errorf("T15-AC2 a round says %d sent, %v; want 2", n, err)
			}
			if one, two := statusOf(t, s, "b1"), statusOf(t, s, "b2"); one != "sending" || two != tc.other {
				t.Errorf("T15-AC2 b1 is %q and b2 %q, want sending and %s", one, two, tc.other)
			}
			s.breaksWhen(nil)
			if _, err := w.RunOnce(); err != nil {
				t.Error(err)
			}
			if one, two := statusOf(t, s, "b1"), statusOf(t, s, "b2"); one != "done" || two != "done" {
				t.Errorf("T15-AC2 once it can be read b1 is %q and b2 %q, want both done", one, two)
			}
			box.each(t, "T15-AC2 of two emails to one person,", "p1@example.com", "p1@example.com")
		})
	}
}

// Between two emails the worker waits, and a stop doesn't wait for that.
func TestAStopEndsThePauseBetweenTwoEmails(t *testing.T) { // T15-AC2, F7
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		w, s, box := atWork(t, 3)
		w.Throttle = time.Minute
		writes(t, s, "b1")
		w.Start()
		time.Sleep(90 * time.Second)
		synctest.Wait()
		if len(box.at) != 2 || box.at[1].Sub(box.at[0]) != time.Minute {
			t.Fatalf("T15-AC2 in 90 seconds emails went out at %v, want two with a minute between them", box.at)
		}
		asked := time.Now()
		w.Work.Stop()
		if left := w.Work.Wait(t.Context()); len(left) != 0 || time.Since(asked) != 0 {
			t.Errorf("F7 the stop took %s, and %v is left", time.Since(asked), left)
		}
		if len(box.got()) != 2 || len(w.Work.GivenUp()) != 0 {
			t.Errorf("F7 after it %q have the email, and %v was cut off; want two and none", box.got(), w.Work.GivenUp())
		}
		if waits, err := s.Store.NextPendingDeliveries(9); err != nil || len(waits) != 1 || waits[0].Attempts != 0 {
			t.Errorf("F7 to come are %+v (%v), want the third, not tried yet", waits, err)
		}
	})
}

// Whoever starts the program sets none of this but the tries, and 0 is how the default
// is asked for: as many as there are waits between them, a minute, 10 and 30 (later_test.go), and one.
func TestAWorkerWithoutSettingsTriesFourTimesAndLooksEveryFiveSeconds(t *testing.T) { // T15-AC2, LCH-R3
	t.Parallel()
	for _, set := range []int{0, -1} {
		synctest.Test(t, func(t *testing.T) {
			w, s, box := atWork(t, 1)
			w.Idle, w.MaxAttempts = 0, set
			box.says = func(string) error { return noSuchMailbox }
			w.Start()
			synctest.Wait()
			writes(t, s, "b1")
			time.Sleep(4900 * time.Millisecond)
			synctest.Wait()
			if n := s.times("answer"); n != 0 {
				t.Errorf("T15-AC2 with %d after less than five seconds it was tried %d times", set, n)
			}
			time.Sleep(200 * time.Millisecond)
			synctest.Wait()
			if failed, err := s.ListFailedDeliveries("b1", 9); err != nil || len(failed) != 1 || failed[0].Attempts != 4 {
				t.Errorf("T15-AC2 with %d after five seconds these are given up: %+v (%v), want one after 4 tries", set, failed, err)
			}
		})
	}
}

// F7: the stop ends an email that can't have arrived. It is no try, and it is counted
// as cut off, once.
func TestAnEmailThatTheStopCutsOffIsNoTry(t *testing.T) { // F7, T15-AC2
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		w, s, box := atWork(t, 2)
		writes(t, s, "b1")
		box.says = func(string) error {
			w.Work.Stop()
			return fmt.Errorf("sending: %w", context.Canceled)
		}
		w.Start()
		synctest.Wait()
		if left := w.Work.Wait(gone()); len(left) != 0 {
			t.Errorf("F7 %v is left", left)
		}
		if got := w.Work.GivenUp(); !maps.Equal(got, map[string]int{"email": 1}) {
			t.Errorf("F7 it says %v was cut off, want 1 email", got)
		}
		waits, err := s.Store.NextPendingDeliveries(9)
		if err != nil || len(waits) != 2 || waits[0].Attempts+waits[1].Attempts != 0 {
			t.Errorf("F7 to come are %+v (%v), want both, and no try", waits, err)
		}
	})
}
