package orgs_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/barancezayirli/formward/internal/orgs"
)

// The number that may be open is kept against what nobody uses, and not against visitors.

// TestNoVisitorIsKeptOutByOthersThatAreSlow: all that may be open are held by visitors who
// send their post slowly, and three times as many ask for others. Each gets its own while
// all the others are still held. The work behind waits, and once nobody uses them no more
// are open than may be.
func TestNoVisitorIsKeptOutByOthersThatAreSlow(t *testing.T) { // ORG-AC30, E12
	t.Parallel()
	ids := []string{"a", "b", "c", "d", "e", "f", "g", "h", "i"}
	w := newWorld(t, func(o *orgs.Options) { o.Limits.Open, o.Limits.Most = 2, len(ids) }, ids...)
	in, goes := make(chan string, len(ids)), make(chan struct{})
	var visitors []<-chan error
	arrive := func(id string) {
		visitors = append(visitors, begin(func() error {
			return w.use(id, func(o *orgs.Org) error {
				in <- id
				<-goes
				return mark(o, id)
			})
		}))
	}
	gets := func(n int) {
		t.Helper()
		ctx, done := context.WithTimeout(context.Background(), soon)
		defer done()
		for range n {
			select {
			case <-in:
			case <-ctx.Done():
				close(goes)
				t.Fatalf("ORG-AC30 with %d held by slow visitors another is kept waiting", w.madeReadyOf(ids))
			}
		}
	}
	for _, id := range ids[:2] {
		arrive(id)
	}
	gets(2)
	for _, id := range ids[2:8] {
		arrive(id)
	}
	gets(6)
	behind := begin(func() error {
		return w.UseBehind(context.Background(), "i", func(o *orgs.Org) error { return mark(o, "round") })
	})
	ctx, done := context.WithTimeout(context.Background(), soon/100)
	defer done()
	if err := w.UseBehind(ctx, "i", func(*orgs.Org) error { return nil }); err == nil || w.madeReady("i") != 0 {
		t.Errorf("E12 with more open than may be, the work behind has one opened: %v", err)
	}
	close(goes)
	for _, one := range visitors {
		w.must(ends(t, "a visitor", one))
	}
	w.must(ends(t, "the work behind", behind))
	w.comesDownTo("when nobody uses them", 2)
}

// TestAtTheMostAVisitorWaitsForAPlace: there is an end to how many are opened for
// visitors, or the files of the program would run out for everybody. At it one more waits,
// goes in when a place comes free, and is refused after its time. One that is open already
// never waits. The clock is synctest's.
func TestAtTheMostAVisitorWaitsForAPlace(t *testing.T) { // ORG-AC30, E12
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t, func(o *orgs.Options) { o.Limits.Open = 1 }, "a", "b", "c") // at most 2
		goes := map[string]chan struct{}{"a": make(chan struct{}), "b": make(chan struct{})}
		var held sync.WaitGroup
		for id, one := range goes {
			held.Go(func() {
				if err := w.use(id, func(*orgs.Org) error { <-one; return nil }); err != nil {
					t.Error(err)
				}
			})
		}
		synctest.Wait()
		asks := func(ctx context.Context) <-chan error {
			done := make(chan error, 1)
			go func() { done <- w.Use(ctx, "c", func(o *orgs.Org) error { return mark(o, "c") }) }()
			return done
		}
		waits := func(what string, done <-chan error) {
			t.Helper()
			synctest.Wait()
			select {
			case err := <-done:
				t.Fatalf("E12 %s it is answered: %v", what, err)
			default:
			}
		}

		refused := asks(context.Background())
		time.Sleep(4 * time.Second)
		waits("after 4 seconds at the most", refused)
		w.must(w.use("a", func(*orgs.Org) error { return nil })) // open already
		time.Sleep(2 * time.Second)
		if err := <-refused; !errors.Is(err, orgs.ErrBusy) {
			t.Errorf("E12 after its time it is told %v, want that there is no place", err)
		}
		if n := w.madeReady("c"); n != 0 {
			t.Errorf("E12 it was opened %d times beyond the most", n)
		}

		ctx, gone := context.WithCancel(context.Background())
		left := asks(ctx)
		waits("at the most", left)
		gone()
		if err := <-left; !errors.Is(err, context.Canceled) {
			t.Errorf("E12 whoever goes away while waiting is told %v", err)
		}

		in := asks(context.Background())
		waits("at the most", in)
		close(goes["a"])
		if err := <-in; err != nil {
			t.Errorf("ORG-AC30 with a place free: %v", err)
		}
		close(goes["b"])
		held.Wait()
	})
}

// TestHowManyAndHowLongAreGiven: the end and the wait at it are those of the Limits.
func TestHowManyAndHowLongAreGiven(t *testing.T) { // ORG-AC30, E12
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t, func(o *orgs.Options) { o.Limits.Open, o.Limits.Most, o.Limits.Wait = 1, 3, time.Minute }, "a", "b", "c", "d")
		began := time.Now()
		w.must(w.use("a", func(*orgs.Org) error {
			return w.use("b", func(*orgs.Org) error {
				return w.use("c", func(*orgs.Org) error {
					if waited := time.Since(began); waited > time.Second {
						t.Errorf("E12 the third of 3 waited %v", waited)
					}
					began = time.Now()
					err := w.Use(context.Background(), "d", func(*orgs.Org) error { return nil })
					if waited := time.Since(began); !errors.Is(err, orgs.ErrBusy) || waited < time.Minute || waited > time.Minute+time.Second {
						t.Errorf("E12 the fourth is told %v after %v, want that there is no place after a minute", err, waited)
					}
					return nil
				})
			})
		}))
	})
}

// TestTheWorkBehindWaitsAsLongAsItTakes: at the most a visitor is refused after a while, and
// the work of the night is not: nobody would ask for it again before the next.
func TestTheWorkBehindWaitsAsLongAsItTakes(t *testing.T) { // ORG-AC30, ORG-AC27, E12
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t, func(o *orgs.Options) { o.Limits.Open, o.Limits.Most = 1, 1 }, "a", "b")
		behind := make(chan error, 1)
		w.must(w.use("a", func(*orgs.Org) error {
			go func() {
				behind <- w.UseBehind(context.Background(), "b", func(o *orgs.Org) error { return mark(o, "round") })
				close(behind)
			}()
			time.Sleep(10 * time.Second) // of synctest's clock; use gives up after 20
			select {
			case err := <-behind:
				t.Errorf("E12 with no place the work behind is answered: %v", err)
			default:
			}
			return nil
		}))
		w.must(<-behind)
		if got := w.has("b"); got != "round" {
			t.Errorf("ORG-AC27 with a place free it did %q, want its work", got)
		}
	})
}

// TestOneThatIsOpenedForNobodyIsNotClosedYet: whoever asked for it went away. Another who
// comes gets theirs, and once it is open it is over the number.
func TestOneThatIsOpenedForNobodyIsNotClosedYet(t *testing.T) { // ORG-AC30, E12
	t.Parallel()
	g := newGate()
	w := newWorld(t, func(o *orgs.Options) {
		o.Limits.Open = 1
		o.Ready = func(one *orgs.Org) error {
			if one.ID == "a" {
				g.wait()
			}
			return nil
		}
	}, "a", "b")
	ctx, gone := context.WithCancel(context.Background())
	asked := begin(func() error { return w.Use(ctx, "a", func(*orgs.Org) error { return nil }) })
	happens(t, "the opening to begin", g.came)
	gone()
	if err := ends(t, "whoever has gone", asked); !errors.Is(err, context.Canceled) {
		t.Errorf("whoever has gone is told %v", err)
	}
	w.later(2 * idle)
	w.CloseIdle()
	if err := ends(t, "another", begin(func() error { return w.use("b", func(o *orgs.Org) error { return mark(o, "b1") }) })); err != nil {
		t.Errorf("ORG-AC30 another, while one is opened for nobody: %v", err)
	}
	close(g.open)
	w.must(w.use("a", func(o *orgs.Org) error { return mark(o, "a1") }))
	w.comesDownTo("after both", 1)
	if a, b := w.has("a"), w.has("b"); a != "a1" || b != "b1" {
		t.Errorf("ORG-AC30 they hold %q and %q, want what was written", a, b)
	}
}

// TestOverTheNumberNobodyWaitsForASlowClosing: its place would not be free with it closed.
func TestOverTheNumberNobodyWaitsForASlowClosing(t *testing.T) { // ORG-AC30, E12
	t.Parallel()
	w := newWorld(t, func(o *orgs.Options) { o.Limits.Open, o.Limits.Most = 1, 5 }, "a", "b", "c")
	g := newGate()
	defer close(g.open)
	w.must(w.use("a", func(*orgs.Org) error { // busy, and beyond the number with the next
		return w.use("b", func(b *orgs.Org) error {
			b.Work.AtStop("", g.wait)
			return nil
		})
	}))
	w.must(w.use("a", func(*orgs.Org) error {
		happens(t, "the closing to begin", g.came)
		return ends(t, "a third, while one is slow to close", begin(func() error {
			return w.use("c", func(o *orgs.Org) error { return mark(o, "c") })
		}))
	}))
}

// madeReadyOf is how many of these were opened.
func (w *world) madeReadyOf(ids []string) (n int) {
	for _, id := range ids {
		n += w.madeReady(id)
	}
	return n
}
