package orgs_test

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/barancezayirli/formward/internal/orgs"
)

// The work behind, the round of a night and the emails, has places of its own beside those of
// the visitors (design E12): however many come, it goes on, and no visitor is worse off for it.

// stay is somebody who uses an organization until they are let go.
type stay struct {
	in   chan struct{} // closed once they have it
	goes chan struct{}
	done <-chan error
}

func (w *world) stays(use func(context.Context, string, func(*orgs.Org) error) error, id string) *stay {
	s := &stay{in: make(chan struct{}), goes: make(chan struct{})}
	s.done = begin(func() error {
		return use(context.Background(), id, func(*orgs.Org) error {
			close(s.in)
			<-s.goes
			return nil
		})
	})
	w.t.Cleanup(s.letGo) // a test that fails leaves nobody waiting
	return s
}

func (s *stay) letGo() {
	select {
	case <-s.goes:
	default:
		close(s.goes)
	}
}

func (s *stay) ends(t testing.TB) {
	t.Helper()
	s.letGo()
	if err := ends(t, "somebody who was let go", s.done); err != nil {
		t.Error(err)
	}
}

// full is a service with so many places, of which visitors have all that they may ever have: v0
// and on.
func full(t testing.TB, open, most, behind int) (w *world, visitors []*stay) {
	t.Helper()
	var ids []string
	for n := range 9 {
		ids = append(ids, fmt.Sprint("v", n), fmt.Sprint("b", n))
	}
	w = newWorld(t, func(o *orgs.Options) {
		o.Limits.Open, o.Limits.Most, o.Limits.Behind, o.Limits.Wait = open, most, behind, 50*time.Millisecond
	}, ids...)
	for n := range most {
		one := w.stays(w.Use, fmt.Sprint("v", n))
		happens(t, "a visitor to get in", one.in)
		visitors = append(visitors, one)
	}
	return w, visitors
}

// waits fails when somebody is in who has no place. What it looks at would have happened in the
// time that everything else here takes a small part of; a slow computer hides a mistake then,
// and never makes one.
func (s *stay) waits(t testing.TB, what string) {
	t.Helper()
	select {
	case <-s.in:
		t.Errorf("E12 %s one more gets in", what)
	case err := <-s.done:
		t.Errorf("E12 %s it is answered: %v", what, err)
	case <-time.After(100 * time.Millisecond):
	}
}

// TestTheWorkBehindGetsInWhateverVisitorsHold, as many at once as it has places. One more waits
// for one of those, and not for a visitor.
func TestTheWorkBehindGetsInWhateverVisitorsHold(t *testing.T) { // ORG-AC30, ORG-AC27, E12
	t.Parallel()
	for what, most := range map[string]int{"the usual number": 2, "all there ever are": 4} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			w, visitors := full(t, 2, most, 2)
			first, second := w.stays(w.UseBehind, "b1"), w.stays(w.UseBehind, "b2")
			happens(t, "the work behind to get in", first.in)
			happens(t, "a second to get in", second.in)
			w.isOpen("with both places of the work behind taken", most+2)

			third := w.stays(w.UseBehind, "b3")
			third.waits(t, "beyond the places of the work behind")
			w.isOpen("with a third that waits", most+2)
			first.ends(t)
			happens(t, "the third to have the place of the first", third.in)
			w.isOpen("with the third in the place of the first", most+2)
			if w.madeReady("b1") != 1 || w.madeReady("b3") != 1 {
				t.Errorf("E12 the first was opened %d times and the third %d, want once", w.madeReady("b1"), w.madeReady("b3"))
			}

			second.ends(t)
			third.ends(t)
			w.becomes("when the work behind is done, while the visitors go on", most)
			for _, one := range visitors {
				one.ends(t)
			}
			w.comesDownTo("after all of them", 2)
		})
	}
}

// TestOneThatIsOpenTakesNoPlaceOfTheWorkBehind: it is used as it is, also when a second work
// comes to one that the first had opened.
func TestOneThatIsOpenTakesNoPlaceOfTheWorkBehind(t *testing.T) { // ORG-AC30, E12
	t.Parallel()
	w, visitors := full(t, 2, 2, 1)
	for n := range visitors {
		w.stays(w.UseBehind, fmt.Sprint("v", n))
	}
	one := w.stays(w.UseBehind, "b1")
	happens(t, "the work behind to have its one place", one.in)
	same := w.stays(w.UseBehind, "b1")
	happens(t, "another work to use the same", same.in)
	w.isOpen("with three works at what is open and two at one more", 3)
	one.ends(t)
	other := w.stays(w.UseBehind, "b2")
	other.waits(t, "while one of two is still at it")
	same.ends(t)
	happens(t, "the next to have the place", other.in)
}

// TestWithAUsualPlaceFreeTheWorkBehindTakesThat, and leaves it open as any other: its own places
// are for when there is none.
func TestWithAUsualPlaceFreeTheWorkBehindTakesThat(t *testing.T) { // ORG-AC30, E12
	t.Parallel()
	w := newWorld(t, func(o *orgs.Options) { o.Limits.Open, o.Limits.Most, o.Limits.Behind = 3, 3, 1 }, "a", "b", "c", "d")
	one, two := w.stays(w.UseBehind, "a"), w.stays(w.UseBehind, "b")
	happens(t, "one", one.in)
	happens(t, "another beside it", two.in)
	one.ends(t)
	two.ends(t)
	w.CloseIdle()
	w.isOpen("after the work behind had two usual places", 2)
}

// TestAVisitorKeepsWhatTheWorkBehindOpened: whoever comes to it finds it open and is let in at
// once, though visitors have all they may have. It stays open for them when the work is done,
// and the work behind has its place back.
func TestAVisitorKeepsWhatTheWorkBehindOpened(t *testing.T) { // ORG-AC30, E12
	t.Parallel()
	w, visitors := full(t, 2, 3, 2)
	work := w.stays(w.UseBehind, "b1")
	happens(t, "the work behind to get in", work.in)
	guest := w.stays(w.Use, "b1")
	happens(t, "a visitor to get into what is open", guest.in)
	work.ends(t)
	next := w.stays(w.UseBehind, "b2")
	happens(t, "the next work", next.in)
	next.ends(t)
	w.CloseIdle()
	w.must(ends(t, "another visitor of it", begin(func() error {
		return w.Use(context.Background(), "b1", func(o *orgs.Org) error { return mark(o, "seen") })
	})))
	if n := w.madeReady("b1"); n != 1 {
		t.Errorf("E12 it was opened %d times, want once: it was closed under a visitor", n)
	}
	guest.ends(t)
	for _, one := range visitors {
		one.ends(t)
	}
	w.comesDownTo("after all of them", 2)
	if got := w.has("b1"); got != "seen" {
		t.Errorf("ORG-AC30 it holds %q, want what the visitor wrote", got)
	}
}

// TestWhatAVisitorStaysInIsNoPlaceOfTheWorkBehind: from then on it counts as a visitor's, so that
// the one place is there for the next work while the visitor is still at it.
func TestWhatAVisitorStaysInIsNoPlaceOfTheWorkBehind(t *testing.T) { // ORG-AC30, E12
	t.Parallel()
	w := newWorld(t, func(o *orgs.Options) { o.Limits.Open, o.Limits.Most, o.Limits.Behind = 1, 4, 1 }, "a", "b", "c")
	visitor := w.stays(w.Use, "a")
	happens(t, "a visitor to have the usual place", visitor.in)
	work := w.stays(w.UseBehind, "b")
	happens(t, "the work behind to get in", work.in)
	guest := w.stays(w.Use, "b")
	happens(t, "a visitor to get into what is open", guest.in)
	work.ends(t)
	next := w.stays(w.UseBehind, "c")
	happens(t, "the next work, while the visitor stays in the first", next.in)
	w.isOpen("with two visitors and one work", 3)
}

// TestVisitorsAreNoWorseOffForTheWorkBehind: with every place of it taken as many visitors get in
// as ever, at once, and the next is refused after the same time. The clock is synctest's.
func TestVisitorsAreNoWorseOffForTheWorkBehind(t *testing.T) { // ORG-AC30, E12
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t, func(o *orgs.Options) { o.Limits.Open, o.Limits.Most, o.Limits.Behind = 1, 3, 2 }, "a", "b", "c", "d", "w", "x", "y")
		first := w.stays(w.Use, "a")
		happens(t, "the first visitor to get in", first.in)
		// Both are beyond the usual number, which the first visitor has.
		for _, id := range []string{"x", "y"} {
			happens(t, "the work behind to get in", w.stays(w.UseBehind, id).in)
		}
		began := time.Now()
		for _, id := range []string{"b", "c"} {
			happens(t, "a visitor to get in", w.stays(w.Use, id).in)
		}
		if waited := time.Since(began); waited > 0 {
			t.Errorf("E12 beside the work behind two visitors waited %v, want nothing", waited)
		}
		w.isOpen("with visitors and the work behind at their most", 5)
		err := w.Use(context.Background(), "d", func(*orgs.Org) error { return nil })
		if waited := time.Since(began); !errors.Is(err, orgs.ErrBusy) || waited < 5*time.Second || waited > 6*time.Second {
			t.Errorf("E12 the next is told %v after %v, want that there is no place after 5 seconds", err, waited)
		}
	})
}

// TestWhatTheWorkBehindBeganIsDoneBeforeItIsClosed: it opens one, and what goes on in there is
// not over when it leaves. It is closed after that, by itself, and gives its place to the next.
func TestWhatTheWorkBehindBeganIsDoneBeforeItIsClosed(t *testing.T) { // ORG-AC30, E12
	t.Parallel()
	w, _ := full(t, 1, 1, 1)
	g := newGate()
	var over atomic.Bool
	w.must(ends(t, "the work behind", begin(func() error {
		return w.UseBehind(context.Background(), "b1", func(o *orgs.Org) error {
			o.Work.Go("email", func() { g.wait(); over.Store(true) })
			return nil
		})
	})))
	happens(t, "what it began", g.came)
	next := w.stays(w.UseBehind, "b2")
	next.waits(t, "while something goes on in the first")
	close(g.open)
	happens(t, "the next to have the place", next.in)
	if !over.Load() {
		t.Error("ORG-AC30 it was closed while something went on in it")
	}
}

// TestOneThatTheWorkBehindCanNotOpenGivesItsPlaceBack.
func TestOneThatTheWorkBehindCanNotOpenGivesItsPlaceBack(t *testing.T) { // ORG-AC30, E3, E14
	t.Parallel()
	w, _ := full(t, 1, 1, 1)
	for range 3 {
		if err := ends(t, "one that is not there", begin(func() error {
			return w.UseBehind(context.Background(), "zz-missing", func(*orgs.Org) error { return nil })
		})); err == nil {
			t.Error("E3 one that is not there is used")
		}
	}
	next := w.stays(w.UseBehind, "b1")
	happens(t, "one that is there", next.in)
}

// TestVisitorsAndTheWorkBehindAtRandom: neither has more open than it may at any moment, those
// being opened and closed counted, the work behind is never refused, and all that was written
// is there. The seed is said.
func TestVisitorsAndTheWorkBehindAtRandom(t *testing.T) { // ORG-AC30, E12
	t.Parallel()
	const open, most, behind, visitors, works, each = 3, 5, 2, 9, 4, 60
	seed := rand.Uint64()
	t.Logf("the seed is %d", seed)
	var there, top atomic.Int32
	var ids []string
	for n := range 20 {
		ids = append(ids, fmt.Sprint("org", n))
	}
	w := newWorld(t, func(o *orgs.Options) {
		o.Limits.Open, o.Limits.Most, o.Limits.Behind, o.Limits.Wait = open, most, behind, time.Millisecond
		o.Ready = func(one *orgs.Org) error {
			now := there.Add(1)
			for was := top.Load(); now > was && !top.CompareAndSwap(was, now); was = top.Load() {
			}
			one.Work.AtStop("", func() { time.Sleep(time.Millisecond); there.Add(-1) })
			return nil
		}
	}, ids...)
	top.Store(0)
	var mu sync.Mutex
	wrote := map[string]int{}
	var all sync.WaitGroup
	comes := func(who int, use func(context.Context, string, func(*orgs.Org) error) error, refused bool) {
		all.Go(func() {
			picks := rand.New(rand.NewPCG(seed, uint64(who)))
			for i := range each {
				id := ids[picks.IntN(len(ids))]
				ctx, done := context.WithTimeout(context.Background(), soon)
				err := use(ctx, id, func(o *orgs.Org) error { return mark(o, fmt.Sprintf("w%d-%d", who, i)) })
				done()
				switch {
				case err == nil:
					mu.Lock()
					wrote[id]++
					mu.Unlock()
				case !refused || !errors.Is(err, orgs.ErrBusy):
					t.Errorf("ORG-AC30 number %d is told %v", who, err)
					return
				}
			}
		})
	}
	for n := range visitors {
		comes(n, w.Use, true)
	}
	for n := range works {
		comes(visitors+n, w.UseBehind, false)
	}
	all.Wait()
	if n := top.Load(); n > most+behind {
		t.Errorf("E12 %d were open at one moment, want at most %d for visitors and %d behind", n, most, behind)
	} else if n <= most {
		t.Logf("at most %d were open at one moment", n)
	}
	w.comesDownTo("after all of them", open)
	for id, n := range wrote {
		var have int
		w.must(w.use(id, func(o *orgs.Org) error { return o.Store.DB().QueryRow("SELECT COUNT(*) FROM forms").Scan(&have) }))
		if have != n {
			t.Errorf("ORG-AC30 %s holds %d, want the %d that were written", id, have, n)
		}
	}
}
