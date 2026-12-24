package orgs_test

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/barancezayirli/formward/internal/orgs"
	"github.com/barancezayirli/formward/internal/ownprocess"
)

// One organization that is slow to close holds up nobody but whoever asks for that one, or
// for a place while that one still has the last.
// Here what is kept for its end holds it up, until the test lets it go.

// slowToClose opens an organization whose closing gets to the gate and no further.
func (w *world) slowToClose(id string) *gate {
	w.t.Helper()
	g := newGate()
	w.must(w.use(id, func(o *orgs.Org) error { o.Work.AtStop("email", g.wait); return nil }))
	return g
}

// letGo opens the gate, once.
func (g *gate) letGo() {
	select {
	case <-g.open:
	default:
		close(g.open)
	}
}

// madeReady is how many times a database was opened and made ready.
func (w *world) madeReady(id string) int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.ready[id]
}

// becomes waits until so many are open.
func (w *world) becomes(what string, want int) {
	w.t.Helper()
	w.untilOpen(what, want, want)
}

// comesDownTo waits until no more than so many are open, as after more were in use than may
// be open.
func (w *world) comesDownTo(what string, most int) {
	w.t.Helper()
	w.untilOpen(what, 0, most)
}

func (w *world) untilOpen(what string, least, most int) {
	w.t.Helper()
	for deadline := time.Now().Add(soon); ; time.Sleep(time.Millisecond) {
		open, _ := w.Count()
		if least <= open && open <= most {
			return
		}
		if time.Now().After(deadline) {
			w.t.Fatalf("ORG-AC30 %s: after %s %d are open, want %d to %d", what, soon, open, least, most)
		}
	}
}

// TestOneThatIsBeingClosedKeepsItsPlace: the next is opened once it is closed, and not
// before. What is open answers meanwhile, and whoever waits goes when their time is over.
func TestOneThatIsBeingClosedKeepsItsPlace(t *testing.T) { // ORG-AC30, E12
	t.Parallel()
	w := newWorld(t, func(o *orgs.Options) { o.Limits.Open = 2 }, "acme", "boxworks", "cargo")
	g := w.slowToClose("acme")
	defer g.letGo()
	w.later(time.Second)
	w.marks("boxworks", "b1")
	stays := begin(func() error { return w.use("cargo", func(o *orgs.Org) error { return mark(o, "stayed") }) })
	happens(t, "the closing to begin", g.came)
	ctx, done := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer done()
	early := begin(func() error { return w.Use(ctx, "cargo", func(o *orgs.Org) error { return mark(o, "early") }) })
	if err := ends(t, "one that is open, while another is being closed", begin(func() error {
		return w.use("boxworks", func(o *orgs.Org) error { return mark(o, "b2") })
	})); err != nil {
		t.Errorf("ORG-AC30 one that is open, while another is being closed: %v", err)
	}
	if err := ends(t, "whoever has little time", early); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("E12 with two open, one of them being closed, a third gives %v, want that its time was over", err)
	}
	if n := w.madeReady("cargo"); n != 0 {
		t.Errorf("E12 a third was opened %d times while the place was taken", n)
	}
	g.letGo()
	if err := ends(t, "whoever waited for the place", stays); err != nil {
		t.Errorf("ORG-AC30 with the place free: %v", err)
	}
	if got := w.has("cargo"); got != "stayed" {
		t.Errorf("ORG-AC30 it holds %q, want what was written once there was a place", got)
	}
	if err := w.use("acme", func(o *orgs.Org) error { return mark(o, "again") }); err != nil {
		t.Errorf("ORG-AC30 the one that was slow to close, asked for again: %v", err)
	}
	w.comesDownTo("after all of it", 2)
}

// TestOneIsNeverOpenTwice: whoever asks for one that is being closed waits until it is, however
// much room there is. What was written before is there then.
func TestOneIsNeverOpenTwice(t *testing.T) { // ORG-AC30, E12
	t.Parallel()
	w := newWorld(t, nil, "acme")
	g := w.slowToClose("acme")
	defer g.letGo()
	w.marks("acme", "before")
	w.later(idle + time.Second)
	begin(func() error { w.CloseIdle(); return nil })
	happens(t, "the closing to begin", g.came)
	stays := begin(func() error { return w.use("acme", func(o *orgs.Org) error { return mark(o, "after") }) })
	ctx, done := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer done()
	if err := ends(t, "whoever has little time", begin(func() error {
		return w.Use(ctx, "acme", func(*orgs.Org) error { return nil })
	})); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("ORG-AC30 while it is being closed it gives %v, want that the time was over", err)
	}
	if n := w.madeReady("acme"); n != 1 {
		t.Errorf("ORG-AC30 before it is closed it was opened %d times, want once", n)
	}
	g.letGo()
	w.must(ends(t, "whoever waited for the closing", stays))
	if got := w.has("acme"); got != "after before" {
		t.Errorf("ORG-AC30 it holds %q, want what was written before and after", got)
	}
}

// TestWhoeverWaitsForAPlaceAtTheEnd is told that it is over, and nothing is opened any more.
func TestWhoeverWaitsForAPlaceAtTheEnd(t *testing.T) { // ORG-AC30, E13
	t.Parallel()
	w := newWorld(t, func(o *orgs.Options) { o.Limits.Open = 1 }, "acme", "boxworks")
	g := w.slowToClose("acme")
	defer g.letGo()
	waits := begin(func() error { return w.use("boxworks", func(o *orgs.Org) error { return mark(o, "late") }) })
	happens(t, "the closing to begin", g.came)
	w.must(ends(t, "the end of the service, with one slow to close", begin(w.Close)))
	g.letGo()
	if err := ends(t, "whoever waited for the place", waits); !errors.Is(err, orgs.ErrClosed) {
		t.Errorf("E13 whoever waited for a place at the end is told %v, want that it is over", err)
	}
	if n := w.madeReady("boxworks"); n != 0 {
		t.Errorf("E13 it was opened %d times after the end", n)
	}
}

// TestNoMoreAreOpenThanMayBe: fewer visitors than places, so that there is always one to be
// closed, ask for many organizations, each of which takes a second to close (the clock is
// synctest's). One that is being opened counts, and one that is being closed.
func TestNoMoreAreOpenThanMayBe(t *testing.T) { // ORG-AC30, E12
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		const open, each = 4, 15
		var ids []string
		for n := range 3 * open {
			ids = append(ids, fmt.Sprint("org", n))
		}
		var mu sync.Mutex
		there, most, counted := 0, 0, 0
		w := newWorld(t, func(o *orgs.Options) {
			o.Limits.Open = open
			o.Ready = func(one *orgs.Org) error {
				mu.Lock()
				defer mu.Unlock()
				there++
				most = max(most, there)
				one.Work.AtStop("", func() {
					time.Sleep(time.Second)
					mu.Lock()
					defer mu.Unlock()
					there--
				})
				return nil
			}
		}, ids...)
		errs := make([]error, open-1)
		var all sync.WaitGroup
		for v := range errs {
			all.Go(func() {
				for i := range each {
					errs[v] = errors.Join(errs[v], w.use(ids[(5*v+i*(v+1))%len(ids)], func(o *orgs.Org) error {
						now, _ := w.Count()
						mu.Lock()
						counted = max(counted, now)
						mu.Unlock()
						return mark(o, fmt.Sprintf("v%d-%d", v, i))
					}))
				}
			})
		}
		all.Wait()
		w.must(errors.Join(errs...))
		if most > open || counted > open {
			t.Errorf("E12 %d were open at one moment, and %d by the count, want at most %d", most, counted, open)
		}
		if _, n := w.Count(); n <= len(ids) {
			t.Errorf("none was closed to make room, so this tests nothing: %d were opened", n)
		}
	})
}

// TestTheyAreClosedSideBySide, and whoever asked for it is told when all of them are.
func TestTheyAreClosedSideBySide(t *testing.T) { // ORG-AC30, E12
	t.Parallel()
	w := newWorld(t, nil, "acme", "boxworks", "cargo")
	var gates []*gate
	for _, id := range w.ids {
		gates = append(gates, w.slowToClose(id))
		defer gates[len(gates)-1].letGo()
	}
	w.later(idle + time.Second)
	open := make(chan int, 1)
	go func() {
		w.CloseIdle()
		n, _ := w.Count()
		open <- n
	}()
	for i, g := range gates {
		happens(t, "the closing of "+w.ids[i]+", with the others not done,", g.came)
	}
	for _, g := range gates {
		select {
		case n := <-open:
			t.Fatalf("ORG-AC30 CloseIdle has returned, and %d are open", n)
		default:
		}
		g.letGo()
	}
	select {
	case n := <-open:
		if n != 0 {
			t.Errorf("ORG-AC30 when CloseIdle returns %d are open", n)
		}
	case <-time.After(soon):
		t.Fatalf("ORG-AC30 after %s CloseIdle has not returned, and all may close", soon)
	}
	w.allClosed("closed side by side")
}

// TestTheRoundsGoOnPastOneThatIsSlowToClose: what New has done from time to time.
func TestTheRoundsGoOnPastOneThatIsSlowToClose(t *testing.T) { // ORG-AC30, E12
	t.Parallel()
	w := newWorld(t, func(o *orgs.Options) { o.Now, o.Limits.Idle = nil, 50*time.Millisecond }, "acme", "boxworks")
	g := w.slowToClose("acme")
	defer g.letGo()
	happens(t, "the closing to begin", g.came)
	w.marks("boxworks", "b1")
	for deadline := time.Now().Add(soon); ; time.Sleep(time.Millisecond) {
		_, err := os.Stat(w.file("boxworks") + "-wal") // is there while it is open
		if errors.Is(err, fs.ErrNotExist) {
			break
		}
		if err != nil || time.Now().After(deadline) {
			t.Fatalf("ORG-AC30 after %s the other is open, and nobody uses it: %v", soon, err)
		}
	}
}

// TestTheEndDoesNotWaitForOneThatIsSlowToClose for longer than its second.
func TestTheEndDoesNotWaitForOneThatIsSlowToClose(t *testing.T) { // ORG-AC30, E13
	t.Parallel()
	w := newWorld(t, func(o *orgs.Options) { o.Limits.Open = 2 }, "acme", "boxworks", "cargo")
	g := w.slowToClose("acme")
	defer g.letGo()
	w.later(idle + time.Second)
	begin(func() error { w.CloseIdle(); return nil })
	happens(t, "the closing to begin", g.came)
	if err := ends(t, "another organization", begin(func() error {
		return w.use("boxworks", func(o *orgs.Org) error { return mark(o, "b1") })
	})); err != nil {
		t.Fatal(err)
	}
	if err := ends(t, "the end, with one that is slow to close,", begin(w.Close)); err != nil {
		t.Errorf("ORG-AC30 the end says %v", err)
	}
	if err := w.use("cargo", func(*orgs.Org) error { return nil }); !errors.Is(err, orgs.ErrClosed) {
		t.Errorf("ORG-AC30 after the end another is %v, want ErrClosed", err)
	}
	g.letGo()
	w.becomes("when the last is closed", 0)
	w.allClosed("after the end")
}

// TestOneThatIsOpenedAsTheEndComes is closed again, and holds up nobody meanwhile, not
// even whoever asks for the count.
func TestOneThatIsOpenedAsTheEndComes(t *testing.T) { // ORG-AC30, E13
	t.Parallel()
	opening, slow := newGate(), newGate()
	w := newWorld(t, func(o *orgs.Options) {
		o.Ready = func(o *orgs.Org) error {
			o.Work.AtStop("email", slow.wait)
			opening.wait()
			return nil
		}
	}, "acme", "boxworks")
	defer slow.letGo()
	defer opening.letGo()
	asked := begin(func() error {
		return w.use("acme", func(*orgs.Org) error { t.Error("ORG-AC30 it is used after the end"); return nil })
	})
	happens(t, "the opening to begin", opening.came)
	w.must(ends(t, "the end, while one is being opened,", begin(w.Close)))
	opening.letGo()
	happens(t, "the closing of the one that was opened", slow.came)

	if err := ends(t, "another that is asked for, while that one is slow to close,", begin(func() error {
		return w.use("boxworks", func(*orgs.Org) error { return nil })
	})); !errors.Is(err, orgs.ErrClosed) {
		t.Errorf("ORG-AC30 after the end another is %v, want ErrClosed", err)
	}
	w.must(ends(t, "the count, while one is slow to close,", begin(func() error { w.Count(); return nil })))
	slow.letGo()
	if err := ends(t, "the one that was opened too late", asked); !errors.Is(err, orgs.ErrClosed) {
		t.Errorf("ORG-AC30 the one that was opened too late is %v, want ErrClosed", err)
	}
	w.isOpen("after the end", 0)
	w.allClosed("after the end")
}

// TestOneThatFailsToOpenAsTheEndComes: whoever asked for it is told so, and waits for nothing.
func TestOneThatFailsToOpenAsTheEndComes(t *testing.T) { // ORG-AC30, E3, E13
	t.Parallel()
	opening, broken := newGate(), errors.New("zz-broken")
	w := newWorld(t, func(o *orgs.Options) {
		o.Ready = func(*orgs.Org) error { opening.wait(); return broken }
	}, "acme")
	defer opening.letGo()
	asked := begin(func() error {
		return w.Use(context.Background(), "acme", func(*orgs.Org) error { return nil })
	})
	happens(t, "the opening to begin", opening.came)
	w.must(ends(t, "the end, while one is being opened,", begin(w.Close)))
	opening.letGo()
	if err := ends(t, "whoever asked for the one that failed", asked); !errors.Is(err, broken) {
		t.Errorf("E3 it is told %v, want why it could not be opened", err)
	}
	w.allClosed("after the end")
}

// TestOneIsClosedOnce, however many find at the same moment that nobody uses it: the closing
// from time to time, and visitors who come for others while more are open than may be.
func TestOneIsClosedOnce(t *testing.T) { // ORG-AC30, E12
	if !ownprocess.Is(t) { // it reads the log
		return
	}
	const times = 20
	w := newWorld(t, func(o *orgs.Options) { o.Limits.Open, o.Limits.Most = 1, 9 }, "acme", "boxworks", "cargo", "dredge", "elm")
	together := func(do ...func()) {
		var all sync.WaitGroup
		for _, one := range do {
			all.Go(one)
		}
		all.Wait()
	}
	uses := func(id string) func() {
		return func() {
			if err := w.use(id, func(*orgs.Org) error { return nil }); err != nil {
				t.Error(err)
			}
		}
	}
	said := ownprocess.Logged(func() {
		for range times {
			uses("acme")()
			w.later(2 * idle)
			together(w.CloseIdle, w.CloseIdle, w.CloseIdle, w.CloseIdle)
		}
		w.must(w.use("elm", func(*orgs.Org) error {
			for range times {
				uses("acme")()
				together(uses("boxworks"), uses("cargo"), uses("dredge"))
			}
			return nil
		}))
	})
	if said != "" {
		t.Errorf("ORG-AC30 the log says:\n%s", said)
	}
	if n := w.madeReady("acme"); n > 2*times || n < times {
		t.Errorf("ORG-AC30 it was opened %d times, want %d to %d", n, times, 2*times)
	}
}
