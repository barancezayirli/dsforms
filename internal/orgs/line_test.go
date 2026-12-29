package orgs_test

import (
	"context"
	"errors"
	"sync/atomic"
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

// TestAListThatIsTriedAsItsOrganizationClosesKeepsItsTurn: a list had its piece, stands at the end of the
// line, and its organization is held on its way to being closed. A look at what is due comes to the list
// once more there, which sends nothing. Whoever asked after it is not before it for that.
func TestAListThatIsTriedAsItsOrganizationClosesKeepsItsTurn(t *testing.T) { // ORG-AC30, E12
	t.Parallel()
	w, _ := full(t, 1, 1, 3)
	free := make(chan struct{}, 9)
	w.WhenPlaceToStayIsFree(func() { free <- struct{}{} })
	// looks is a look at the list of one: whether it has a piece, stands aside, or finds no place.
	looks := func(id string) (one, aside bool, err error) {
		err = w.TryToStay(t.Context(), id, func(list *orgs.Org) error {
			one, aside = list.Piece()
			return nil
		})
		return one, aside, err
	}
	turnedAway := func(id string) {
		t.Helper()
		if _, _, err := looks(id); !errors.Is(err, orgs.ErrNoPlace) {
			t.Fatalf("E12 the list of %s is told %v, want that the place is another's", id, err)
		}
	}
	closing := newGate()
	t.Cleanup(closing.letGo)
	w.must(w.TryToStay(t.Context(), "b1", func(list *orgs.Org) error {
		if one, _ := list.Piece(); !one {
			t.Error("the first look of a list has no piece, so this tests nothing")
		}
		turnedAway("b2")
		if _, aside := list.Piece(); !aside {
			t.Error("E12 a list goes on in the place, and somebody waits for it")
		}
		list.Work.Go("email", closing.wait)
		return nil
	}))
	happens(t, "what holds up the closing", closing.came)
	if _, aside, err := looks("b1"); err != nil || !aside {
		t.Fatalf("the look at a list whose organization is closing: aside %v, %v, so this tests nothing", aside, err)
	}
	turnedAway("b3")
	closing.letGo()
	happens(t, "the place to be free", free)
	if one, _, err := looks("b2"); err != nil || !one {
		t.Fatalf("E12 the second list has a piece: %v, %v, want its turn", one, err)
	}
	happens(t, "the place to be free again", free)
	turnedAway("b3") // the first asked before it
	if one, _, err := looks("b1"); err != nil || !one {
		t.Errorf("E12 the first list has a piece: %v, %v, want its turn", one, err)
	}
}

// TestOneThatIsClosedHasNotBecomeAUsualOne: whoever waits to hear that an organization in a place of the
// work behind is a usual one hears it where visitors alone are left in it, and not as it is closed,
// whichever way that comes. A list that heard it would be taken to be at work there.
func TestOneThatIsClosedHasNotBecomeAUsualOne(t *testing.T) { // ORG-AC30, E12
	t.Parallel()
	const id = "b1"
	broken := errors.New("it can't be made ready")
	for what, tc := range map[string]struct {
		want  int64
		fails bool
		// leaves is how it goes on once the work behind is in it.
		leaves func(t *testing.T, w *world, work *stay)
	}{
		"a visitor stays in it": {want: 1, leaves: func(t *testing.T, w *world, work *stay) {
			visitor := w.stays(w.Use, id)
			happens(t, "the visitor to get in", visitor.in)
			work.ends(t)
			w.isOpen("with visitors alone", 2)
		}},
		"the last goes": {leaves: func(t *testing.T, w *world, work *stay) {
			work.ends(t)
			w.becomes("once the last has gone", 1)
		}},
		"it is removed": {leaves: func(t *testing.T, w *world, work *stay) {
			removed := begin(func() error { return w.Remove(id) })
			w.untilRefused(id)
			work.ends(t)
			w.must(ends(t, "the removal", removed))
		}},
		"the service stops": {leaves: func(t *testing.T, w *world, work *stay) {
			w.must(w.Close())
			work.ends(t)
		}},
		"it can't be opened": {fails: true, leaves: func(t *testing.T, w *world, work *stay) {
			if err := ends(t, "the opening", work.done); !errors.Is(err, broken) {
				t.Errorf("the opening is told %v, so this tests nothing", err)
			}
		}},
	} {
		for stays, use := range map[string]func(w *world) func(context.Context, string, func(*orgs.Org) error) error{
			"for what is soon done": func(w *world) func(context.Context, string, func(*orgs.Org) error) error { return w.UseBehind },
			"for a list":            func(w *world) func(context.Context, string, func(*orgs.Org) error) error { return w.TryToStay },
		} {
			t.Run(what+", "+stays, func(t *testing.T) {
				t.Parallel()
				var heard atomic.Int64
				w := newWorld(t, func(o *orgs.Options) {
					o.Limits.Open, o.Limits.Most, o.Limits.Behind = 1, 9, 3
					o.Ready = func(one *orgs.Org) error {
						if one.ID != id {
							return nil
						}
						one.WhenUsual(func() { heard.Add(1) })
						if tc.fails {
							return broken
						}
						return nil
					}
				}, "a", id)
				visitor := w.stays(w.Use, "a")
				happens(t, "a visitor to have the usual place", visitor.in)
				work := w.stays(use(w), id)
				if !tc.fails {
					happens(t, "the work behind to get in", work.in)
				}
				tc.leaves(t, w, work)
				// What closes one is work of the service, and says what it has to say before it ends.
				w.work.Stop()
				ctx, over := context.WithTimeout(t.Context(), soon)
				defer over()
				if left := w.work.Wait(ctx); len(left) > 0 {
					t.Fatalf("%v is still under way", left)
				}
				if got := heard.Load(); got != tc.want {
					t.Errorf("E12 it was said %d times that it is a usual one, want %d", got, tc.want)
				}
			})
		}
	}
}
