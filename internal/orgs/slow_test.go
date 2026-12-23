package orgs_test

import (
	"errors"
	"io/fs"
	"os"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/orgs"
)

// One organization that is slow to close holds up nobody but whoever asks for that one.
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

// becomes waits until so many are open.
func (w *world) becomes(what string, want int) {
	w.t.Helper()
	w.untilOpen(what, want, want)
}

// comesDownTo waits until no more than so many are open: whoever has one opened begins to
// close another, and does not wait for that, so for a moment there is one more.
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

// TestOneThatIsSlowToCloseHoldsUpNoOpening: room is made for the one that is opened, and
// it is there before that is done.
func TestOneThatIsSlowToCloseHoldsUpNoOpening(t *testing.T) { // ORG-AC30, E12
	t.Parallel()
	w := newWorld(t, func(o *orgs.Options) { o.Limits.Open = 1 }, "acme", "boxworks", "cargo")
	g := w.slowToClose("acme")
	defer g.letGo()
	for _, id := range []string{"boxworks", "cargo"} {
		if err := ends(t, id+", while another is slow to close", begin(func() error {
			return w.use(id, func(o *orgs.Org) error { return mark(o, id) })
		})); err != nil {
			t.Errorf("ORG-AC30 %s: %v", id, err)
		}
	}
	happens(t, "the closing to begin", g.came)
	again := begin(func() error { return w.use("acme", func(o *orgs.Org) error { return mark(o, "again") }) })
	g.letGo()
	if err := ends(t, "the one that was slow to close", again); err != nil {
		t.Errorf("ORG-AC30 the one that was slow to close, asked for again: %v", err)
	}
	w.CloseIdle()
	w.becomes("when it is closed", 1)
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
	w := newWorld(t, func(o *orgs.Options) { o.Limits.Open = 1 }, "acme", "boxworks", "cargo")
	g := w.slowToClose("acme")
	defer g.letGo()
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
