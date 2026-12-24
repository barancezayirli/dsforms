package broadcaster

import (
	"context"
	"errors"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/underway"
)

// Several workers, each for an organization of its own, take turns (T13 of phase 2, design
// §3). An email takes a second of synctest's clock, which goes on only when everybody waits:
// so whoever wants a turn has asked for it before the next one is free.

// slowPost is the mail server of all of them.
type slowPost struct {
	post
	mu        sync.Mutex
	now, most int
}

func (p *slowPost) takes(second func(to string) error) {
	p.says = func(to string) error {
		p.mu.Lock()
		p.now++
		p.most = max(p.most, p.now)
		p.mu.Unlock()
		defer func() {
			p.mu.Lock()
			defer p.mu.Unlock()
			p.now--
		}()
		time.Sleep(time.Second)
		if second != nil {
			return second(to)
		}
		return nil
	}
}

// sharing is a worker for so many people of the organization named by a letter.
func sharing(t *testing.T, turns *Turns, box *slowPost, name string, people int) *Worker {
	t.Helper()
	var to []string
	for i := range people {
		to = append(to, name+string(rune('a'+i%26))+strings.Repeat("x", i/26)+"@example.com")
	}
	s := newFakeStore(store.Broadcast{ID: "b" + name, Subject: "Hi", Body: "Body"}, to)
	w := &Worker{Store: s, Mailer: box, Work: new(underway.Work), Idle: idle, MaxAttempts: 3, Turns: turns}
	t.Cleanup(func() {
		w.Work.Stop()
		w.Work.Wait(context.Background())
	})
	return w
}

func TestWorkersTakeTurns(t *testing.T) { // ORG-AC20, design §3
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		const many = 50
		turns, box := NewTurns(1), &slowPost{}
		box.takes(nil)
		sharing(t, turns, box, "A", many).Start()
		time.Sleep(10*time.Second + time.Second/2)
		for _, name := range []string{"B", "C"} {
			sharing(t, turns, box, name, 2).Start()
		}
		time.Sleep(time.Minute)
		synctest.Wait()
		got := box.got()
		if len(got) != many+4 || box.most != 1 {
			t.Fatalf("ORG-AC20 %d emails went out, %d at one moment; want all %d, one at a time", len(got), box.most, many+4)
		}
		for _, name := range []string{"B", "C"} {
			first := slices.IndexFunc(got, func(to string) bool { return strings.HasPrefix(to, name) })
			last := len(got) - 1
			for !strings.HasPrefix(got[last], name) {
				last--
			}
			// The eleventh was under way as they came. Then each of the three in turn.
			if first > 13 || last > 16 {
				t.Errorf("ORG-AC20 the emails of %s went out as number %d and %d of %d, want them in turn with those of A", name, first+1, last+1, len(got))
			}
		}
	})
}

// TestSoManyAtOnce, and no fewer: one that waits for its turn holds up nobody else.
func TestSoManyAtOnce(t *testing.T) { // ORG-AC20
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		turns, box := NewTurns(3), &slowPost{}
		box.takes(nil)
		began := time.Now()
		for _, name := range []string{"A", "B", "C", "D", "E", "F"} {
			sharing(t, turns, box, name, 5).Start()
		}
		time.Sleep(10*time.Second + time.Second/2)
		synctest.Wait()
		if got := len(box.got()); got != 30 || box.most != 3 {
			t.Errorf("ORG-AC20 after %v %d of 30 emails went out, %d at one moment; want all, three at a time", time.Since(began), got, box.most)
		}
	})
}

// TestATurnIsGivenBack when an email is refused, and when sending it breaks.
func TestATurnIsGivenBack(t *testing.T) { // ORG-AC20
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		turns, box := NewTurns(1), &slowPost{}
		box.takes(func(to string) error {
			switch to[0] {
			case 'A':
				return errors.New("no such address")
			case 'B':
				panic("zz-broken")
			}
			return nil
		})
		for _, name := range []string{"A", "B", "C"} {
			sharing(t, turns, box, name, 1).Start()
		}
		time.Sleep(time.Minute)
		synctest.Wait()
		box.each(t, "ORG-AC20 after two that failed", "Ca@example.com")
	})
}

// TestAStopEndsTheWaitForATurn, and what was not begun stays to be sent.
func TestAStopEndsTheWaitForATurn(t *testing.T) { // E13
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		turns, box := NewTurns(1), &slowPost{}
		box.says = func(string) error { time.Sleep(time.Hour); return nil }
		first := sharing(t, turns, box, "A", 1)
		first.Start()
		synctest.Wait()
		waits := sharing(t, turns, box, "B", 1)
		waits.Start()
		synctest.Wait()
		asked := time.Now()
		waits.Work.Stop()
		waits.Work.Wait(context.Background())
		if took := time.Since(asked); took != 0 {
			t.Errorf("E13 the one that waits for its turn ends %v after the stop, want at once", took)
		}
		if is := waits.Store.(*fakeStore).statusOf("a"); is != store.DeliveryStatusPending {
			t.Errorf("E13 its email is %q, want it still to be sent", is)
		}
		time.Sleep(2 * time.Hour)
		synctest.Wait()
		box.each(t, "E13 after the stop of one", "Aa@example.com")
	})
}

// oneLeft fails unless there is one turn and no more. It has none left after it.
func oneLeft(t *testing.T, turns *Turns, when string) {
	t.Helper()
	over := make(chan struct{})
	close(over)
	first, second := turns.take(over), turns.take(over)
	if !first || second {
		t.Fatalf("ORG-AC20 %s: there is one turn: %v, and another: %v; want one", when, first, second)
	}
}

// TestATurnThatComesWithTheStopIsNotLost: whoever waits is told to stop, and is given the turn
// before they have left the line. That is so in most of the rounds, as the lock is held until
// both want it, and there is one turn after each in either case.
func TestATurnThatComesWithTheStopIsNotLost(t *testing.T) { // ORG-AC20, E13
	t.Parallel()
	for range 300 {
		turns := NewTurns(1)
		turns.take(nil)
		stop, got, gave := make(chan struct{}), make(chan bool, 1), make(chan struct{})
		go func() { got <- turns.take(stop) }()
		for waits := 0; waits == 0; runtime.Gosched() {
			turns.mu.Lock()
			waits = len(turns.waiting)
			turns.mu.Unlock()
		}
		turns.mu.Lock()
		go func() { turns.give(); close(gave) }()
		for range 50 {
			runtime.Gosched()
		}
		close(stop)
		for range 50 {
			runtime.Gosched()
		}
		turns.mu.Unlock()
		<-gave
		if <-got {
			turns.give()
		}
		oneLeft(t, turns, "after a stop and a turn at once")
	}
}

// TestWhoeverStoppedWaitingIsGivenNoTurn: the next in the line has it.
func TestWhoeverStoppedWaitingIsGivenNoTurn(t *testing.T) { // ORG-AC20, E13
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		turns := NewTurns(1)
		turns.take(nil)
		stop, gone, next := make(chan struct{}), make(chan bool, 1), make(chan bool, 1)
		go func() { gone <- turns.take(stop) }()
		synctest.Wait()
		go func() { next <- turns.take(nil) }()
		synctest.Wait()
		close(stop)
		if <-gone {
			t.Error("ORG-AC20 whoever was told to stop has a turn that nobody gave")
		}
		turns.give()
		synctest.Wait()
		select {
		case <-next:
		default:
			t.Fatal("ORG-AC20 the next in the line waits, though the turn was given")
		}
		turns.give()
		oneLeft(t, turns, "after one that stopped waiting")
	})
}

// TestWhoeverIsStoppedWhileWaitingGivesNoTurnBack: they never had one. The organization of one
// is closed while it waits, and the others still go one at a time.
func TestWhoeverIsStoppedWhileWaitingGivesNoTurnBack(t *testing.T) { // ORG-AC20, E13
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		box, turns := &slowPost{}, NewTurns(1)
		box.takes(nil)
		sending, closed := sharing(t, turns, box, "a", 5), sharing(t, turns, box, "b", 5)
		sending.Start()
		time.Sleep(time.Second / 4)
		closed.Start()
		time.Sleep(time.Second / 4)
		closed.Work.Stop()
		synctest.Wait()
		for _, name := range []string{"c", "d"} {
			sharing(t, turns, box, name, 5).Start()
		}
		time.Sleep(time.Minute)
		if got := len(box.got()); got != 15 {
			t.Errorf("ORG-AC20 %d emails went out, want the 15 of the three that go on", got)
		}
		if box.most != 1 {
			t.Errorf("ORG-AC20 after one was stopped as it waited, %d went out at once, want one", box.most)
		}
	})
}
