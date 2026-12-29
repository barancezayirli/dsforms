package orgs_test

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/barancezayirli/formward/internal/orgs"
)

// TestWhoeverGivesUpLeavesTheLine: one has the place for what goes on long, a second wants it and gives up,
// and then a third comes. As the first goes the third has the place at once: nobody is before it. The
// clock is synctest's.
func TestWhoeverGivesUpLeavesTheLine(t *testing.T) { // ORG-AC30, E12
	t.Parallel()
	const second = "c"
	aWhile := func(t *testing.T) context.Context {
		ctx, over := context.WithTimeout(t.Context(), time.Second)
		t.Cleanup(over)
		return ctx
	}
	nothing := func(*orgs.Org) error { return nil }
	for what, givesUp := range map[string]func(t *testing.T, w *world){
		"its time is over as it waits for a place": func(t *testing.T, w *world) {
			if err := w.UseToStay(aWhile(t), second, nothing); !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("it is told %v, so this tests nothing", err)
			}
		},
		"its time is over while other work has it open": func(t *testing.T, w *world) {
			other := w.stays(w.UseBehind, second)
			happens(t, "the other work to get in", other.in)
			_ = w.UseToStay(aWhile(t), second, nothing) // told that it may not stay, or that its time is over
			other.ends(t)
		},
		"its time is over while it is being opened": func(t *testing.T, w *world) {
			other := w.stays(w.UseBehind, second)
			time.Sleep(time.Millisecond)
			if err := w.UseToStay(aWhile(t), second, nothing); !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("it is told %v, so this tests nothing", err)
			}
			happens(t, "the other work to get in", other.in)
			other.ends(t)
		},
		"it is removed after it was turned away": func(t *testing.T, w *world) {
			if err := w.TryToStay(t.Context(), second, nothing); !errors.Is(err, orgs.ErrNoPlace) {
				t.Fatalf("it is told %v, so this tests nothing", err)
			}
			w.must(w.Remove(second))
		},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				w := newWorld(t, func(o *orgs.Options) {
					o.Now = time.Now
					o.Limits.Open, o.Limits.Most, o.Limits.Behind = 1, 1, 3
					o.Ready = func(one *orgs.Org) error {
						if one.ID == second {
							time.Sleep(3 * time.Second)
						}
						return nil
					}
				}, "a", "b", second, "d")
				visitor := w.stays(w.Use, "a")
				happens(t, "a visitor to have the usual place", visitor.in)
				first := w.stays(w.UseToStay, "b")
				happens(t, "the first to have the place", first.in)
				givesUp(t, w)
				third := w.stays(w.UseToStay, "d")
				third.waits(t, "while the first has the place")
				began := time.Now()
				first.ends(t)
				select {
				case <-third.in:
				case <-time.After(time.Hour):
				}
				if took := time.Since(began); took > time.Second {
					t.Errorf("E12 the third has the place %v after the first has gone, want at once: whoever gave up is before it", took)
				}
				third.ends(t)
				visitor.ends(t)
				w.must(w.Close())
			})
		})
	}
}

// TestAVisitorGetsInWhereTheWorkBehindGivesUp: other work has an organization opened, a visitor comes to
// it meanwhile, and the work gives up before it is open. The visitor has it once it is, and nobody else is
// kept out.
func TestAVisitorGetsInWhereTheWorkBehindGivesUp(t *testing.T) { // ORG-AC30, E12
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t, func(o *orgs.Options) {
			o.Now = time.Now
			o.Limits.Open, o.Limits.Most, o.Limits.Behind = 1, 9, 5
			o.Ready = func(one *orgs.Org) error {
				if one.ID == "b" {
					time.Sleep(3 * time.Second)
				}
				return nil
			}
		}, "a", "b")
		has := w.stays(w.Use, "a")
		happens(t, "a visitor to have the usual place", has.in)
		ctx, over := context.WithTimeout(t.Context(), 2*time.Second)
		defer over()
		work := begin(func() error { return w.UseBehind(ctx, "b", func(*orgs.Org) error { return nil }) })
		time.Sleep(time.Second)
		visitor := w.stays(w.Use, "b")
		if err := ends(t, "the work that gives up", work); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("it is told %v, so this tests nothing", err)
		}
		happens(t, "the visitor to get in", visitor.in)
		visitor.ends(t)
		has.ends(t)
		w.must(w.Close())
	})
}

// TestWhoeverWaitsInTheLineHearsOfAStop: a run waits for its turn in an organization that other work has
// open. As the service stops, or the organization is removed, it is told at once that it may not stay. If it
// were not, it would have its turn once the place is free, in a database that is being closed.
func TestWhoeverWaitsInTheLineHearsOfAStop(t *testing.T) { // ORG-AC30, E12
	t.Parallel()
	for what, comes := range map[string]func(w *world){
		"a stop":    func(w *world) { w.work.Stop() },
		"a removal": func(w *world) { go func() { _ = w.Remove("c") }() },
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				w := newWorld(t, func(o *orgs.Options) {
					o.Now = time.Now
					o.Limits.Open, o.Limits.Most, o.Limits.Behind = 1, 1, 3
				}, "a", "b", "c")
				visitor := w.stays(w.Use, "a")
				happens(t, "a visitor to have the usual place", visitor.in)
				first := w.stays(w.UseToStay, "b")
				happens(t, "the first to have the place", first.in)
				other := w.stays(w.UseBehind, "c")
				happens(t, "the other work to get in", other.in)
				told := make(chan bool, 1)
				run := begin(func() error {
					return w.UseToStay(context.Background(), "c", func(o *orgs.Org) error {
						told <- o.WaitToStay(context.Background())
						return nil
					})
				})
				time.Sleep(time.Second)
				select {
				case may := <-told:
					t.Fatalf("the run is told %v before anything comes, so this tests nothing", may)
				default:
				}
				comes(w)
				time.Sleep(time.Second)
				select {
				case may := <-told:
					if may {
						t.Error("E12 the run may stay, and the place is another's")
					}
				default:
					t.Error("E12 a second later the run still waits for its turn")
				}
				first.ends(t)
				other.ends(t)
				if err := ends(t, "the run", run); err != nil {
					t.Error(err)
				}
				visitor.ends(t)
				w.must(w.Close())
			})
		})
	}
}

// TestWhoHasNothingLeftIsNotInTheLine: a list of emails had its last piece and leaves the place. Its sender
// looks once more while it is being closed, and somebody waits. Nobody comes for the list again, so the
// place is theirs.
func TestWhoHasNothingLeftIsNotInTheLine(t *testing.T) { // ORG-AC30, E12
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t, func(o *orgs.Options) {
			o.Now = time.Now
			o.Limits.Open, o.Limits.Most, o.Limits.Behind = 1, 1, 3
		}, "a", "b", "c", "d")
		visitor := w.stays(w.Use, "a")
		happens(t, "a visitor to have the usual place", visitor.in)
		var second *stay
		w.must(w.UseToStay(t.Context(), "b", func(list *orgs.Org) error {
			if one, aside := list.Piece(); !one || aside {
				t.Errorf("E12 the first look of a list is told %v, %v, want that it has a piece", one, aside)
			}
			second = w.stays(w.UseToStay, "c")
			second.waits(t, "while the list has the place")
			list.Leave()
			if _, aside := list.Piece(); !aside {
				t.Error("E12 a list that leaves may begin one more piece")
			}
			return nil
		}))
		happens(t, "the one that waited to have the place", second.in)
		third := w.stays(w.UseToStay, "d")
		third.waits(t, "while the second has the place")
		began := time.Now()
		second.ends(t)
		select {
		case <-third.in:
		case <-time.After(time.Hour):
		}
		if took := time.Since(began); took > time.Second {
			t.Errorf("E12 the third has the place %v after the second has gone, want at once: a list with nothing left is before it", took)
		}
		third.ends(t)
		visitor.ends(t)
		w.must(w.Close())
	})
}
