package orgs_test

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/barancezayirli/formward/internal/orgs"
)

func TestOneThatNobodyUsesIsClosedAfterAWhile(t *testing.T) { // ORG-AC30, E12
	t.Parallel()
	w := newWorld(t, nil, "acme", "boxworks")
	w.marks("acme", "a1")
	w.marks("boxworks", "b1")
	w.later(idle - time.Second)
	w.marks("boxworks", "b2") // which is used again
	w.CloseIdle()
	w.isOpen("a second before the time is over", 2)
	w.later(2 * time.Second)
	w.CloseIdle()
	w.isOpen("after it, for the one that was not used again", 1)
	if n := w.opened(func() { w.marks("boxworks", "b3") }); n != 0 {
		t.Errorf("ORG-AC30 the one in use was closed")
	}
	if n := w.opened(func() { w.marks("acme", "a2") }); n != 1 {
		t.Errorf("ORG-AC30 the other was opened %d times when it was asked for again, want once", n)
	}
	if got := w.has("acme"); got != "a1 a2" {
		t.Errorf("ORG-AC30 it holds %q, want what was written before and after", got)
	}
	w.later(2 * idle)
	w.CloseIdle()
	w.isOpen("long after", 0)
	w.allClosed("long after")
}

// TestOneThatIsUsedForLongStaysOpen: its time begins when the last has done with it.
func TestOneThatIsUsedForLongStaysOpen(t *testing.T) { // ORG-AC30, E12
	t.Parallel()
	w := newWorld(t, nil, "acme")
	w.must(w.use("acme", func(o *orgs.Org) error {
		w.later(6 * idle)
		w.CloseIdle()
		return mark(o, "a1")
	}))
	w.CloseIdle()
	w.isOpen("just used", 1)
	w.later(idle + time.Second)
	w.CloseIdle()
	w.isOpen("after its time", 0)
}

func TestWhatGoesOnInTheBackgroundKeepsItOpen(t *testing.T) { // ORG-AC30, E12
	t.Parallel()
	w := newWorld(t, nil, "acme")
	g, wrote := newGate(), make(chan error, 1)
	w.must(w.use("acme", func(o *orgs.Org) error {
		o.Work.Go("email", func() { g.wait(); wrote <- mark(o, "the email went out") })
		return mark(o, "a1")
	}))
	happens(t, "the email to begin", g.came)
	w.later(6 * idle)
	w.CloseIdle()
	w.isOpen("with an email under way", 1)
	close(g.open)
	if err := ends(t, "the email", wrote); err != nil {
		t.Errorf("ORG-AC30 what goes on in the background can't write any more: %v", err)
	}
	ctx, done := context.WithTimeout(context.Background(), soon)
	defer done()
	if left := w.work.Wait(ctx); len(left) > 0 {
		t.Fatalf("ORG-AC30 %v is under way, and the email is done", left)
	}
	w.later(idle + time.Second)
	w.CloseIdle()
	w.isOpen("after it", 0)
}

// TestOverTheNumberTheOneUsedLongestAgoIsClosed, however short that was.
func TestOverTheNumberTheOneUsedLongestAgoIsClosed(t *testing.T) { // ORG-AC30, E12
	t.Parallel()
	w := newWorld(t, func(o *orgs.Options) { o.Limits.Open = 2 }, "acme", "boxworks", "cargo")
	w.marks("acme", "a1")
	w.later(time.Second)
	w.marks("boxworks", "b1")
	w.later(time.Second)
	w.marks("acme", "a2") // now the other is the one used longest ago
	w.later(time.Second)
	w.marks("cargo", "c1")
	w.isOpen("with one more asked for than may be open", 2)
	if n := w.opened(func() { w.marks("acme", "a3"); w.marks("cargo", "c2") }); n != 0 {
		t.Errorf("ORG-AC30 of two used a moment ago %d were closed", n)
	}
	if n := w.opened(func() { w.marks("boxworks", "b2") }); n != 1 {
		t.Errorf("ORG-AC30 the one used longest ago was opened %d times, want that it was closed and opened again", n)
	}
	if got := w.has("boxworks"); got != "b1 b2" {
		t.Errorf("ORG-AC30 it holds %q, want what was written before and after", got)
	}
}

func TestWithAllBusyOneMoreIsOpenedAllTheSame(t *testing.T) { // ORG-AC30, E12
	t.Parallel()
	w := newWorld(t, func(o *orgs.Options) { o.Limits.Open = 2 }, "acme", "boxworks", "cargo")
	g, mailed := newGate(), make(chan error, 1)
	w.must(w.use("acme", func(a *orgs.Org) error { // busy with an email, and nobody asks for it
		a.Work.Go("email", func() { g.wait(); mailed <- mark(a, "mailed") })
		return nil
	}))
	happens(t, "the email to begin", g.came)
	w.must(w.use("boxworks", func(b *orgs.Org) error {
		err := w.use("cargo", func(c *orgs.Org) error {
			w.isOpen("with two busy and one more", 3)
			w.CloseIdle()
			w.isOpen("with all three busy", 3)
			return mark(c, "c1")
		})
		return errors.Join(err, mark(b, "b1"))
	}))
	close(g.open)
	if err := ends(t, "the email", mailed); err != nil {
		t.Errorf("ORG-AC30 one with an email under way was closed: %v", err)
	}
	ctx, done := context.WithTimeout(context.Background(), soon)
	defer done()
	w.work.Wait(ctx)
	w.CloseIdle()
	if open, _ := w.Count(); open > 2 {
		t.Errorf("ORG-AC30 when none is busy any more %d are open, want 2 at most", open)
	}
}

// TestWhatIsOverTheNumberIsClosedAsItsWorkEnds: what goes on in the background of one ends after
// the last who used it has gone, and nobody comes after that. What is over the number is closed
// then all the same, and not at the next look, which is up to a minute later; what is within it
// stays. The clock is synctest's.
func TestWhatIsOverTheNumberIsClosedAsItsWorkEnds(t *testing.T) { // ORG-AC30, E12
	t.Parallel()
	for name, of := range map[string]struct {
		behind int
		// begins leaves three open where two may be. busy uses one and leaves an email under way.
		begins func(t *testing.T, w *world, busy func(use useOf, id string))
	}{
		"the last who leaves": {begins: func(t *testing.T, w *world, busy func(useOf, string)) {
			busy(w.Use, "a")
			busy(w.Use, "b")
			busy(w.Use, "c")
		}},
		"others stay in theirs": {begins: func(t *testing.T, w *world, busy func(useOf, string)) {
			busy(w.Use, "a") // within the number, as it is left
			happens(t, "one to get in", w.stays(w.Use, "b").in)
			happens(t, "another to get in", w.stays(w.Use, "c").in)
		}},
		"a place of the work behind": {behind: 1, begins: func(t *testing.T, w *world, busy func(useOf, string)) {
			happens(t, "one to get in", w.stays(w.Use, "a").in)
			happens(t, "another to get in", w.stays(w.Use, "b").in)
			busy(w.UseBehind, "c")
		}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				w := newWorld(t, func(o *orgs.Options) { o.Limits.Open, o.Limits.Most, o.Limits.Behind = 2, 4, of.behind }, "a", "b", "c")
				email := make(chan struct{})
				of.begins(t, w, func(use useOf, id string) {
					w.must(use(context.Background(), id, func(o *orgs.Org) error {
						o.Work.Go("email", func() { <-email })
						return nil
					}))
				})
				time.Sleep(time.Second)
				w.isOpen("with an email under way", 3)
				close(email)
				time.Sleep(time.Second)
				w.isOpen("a second after the email went out", 2)
			})
		})
	}
}

// TestOneThatIsOpenedForNobodyOverTheNumberIsClosed: whoever asked for it went away before it was
// open, so nobody leaves it. The clock is synctest's.
func TestOneThatIsOpenedForNobodyOverTheNumberIsClosed(t *testing.T) { // ORG-AC30, E12
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		opening := make(chan struct{})
		w := newWorld(t, func(o *orgs.Options) {
			o.Limits.Open = 1
			o.Ready = func(one *orgs.Org) error {
				if one.ID == "b" {
					<-opening
				}
				return nil
			}
		}, "a", "b")
		happens(t, "a visitor to have the usual place", w.stays(w.Use, "a").in)
		ctx, gone := context.WithCancel(context.Background())
		asked := begin(func() error { return w.Use(ctx, "b", func(*orgs.Org) error { return nil }) })
		synctest.Wait()
		gone()
		if err := ends(t, "whoever has gone", asked); !errors.Is(err, context.Canceled) {
			t.Errorf("whoever has gone is told %v", err)
		}
		close(opening)
		time.Sleep(time.Second)
		if n := w.madeReady("b"); n != 1 {
			t.Fatalf("it was opened %d times, want once: this tests nothing else", n)
		}
		w.isOpen("a second after one was opened for nobody", 1)
	})
}

// TestAPlaceBehindThatBecomesAUsualOneIsCounted: once visitors alone are in what the work behind
// opened it is a usual one, and with it one more may be open than the number says. The one that
// nobody uses is closed then, though nobody has left one that was over the number. The clock is
// synctest's.
func TestAPlaceBehindThatBecomesAUsualOneIsCounted(t *testing.T) { // ORG-AC30, E12
	t.Parallel()
	for name, turns := range map[string]func(t *testing.T, w *world){
		"the work leaves, and a visitor stays": func(t *testing.T, w *world) {
			work := w.stays(w.UseBehind, "b")
			happens(t, "the work behind to get in", work.in)
			happens(t, "a visitor to get into what is open", w.stays(w.Use, "b").in)
			w.isOpen("with the work and a visitor in one place behind", 2)
			work.ends(t)
		},
		"a visitor comes after the work has left": func(t *testing.T, w *world) {
			email := make(chan struct{})
			t.Cleanup(func() { close(email) })
			w.must(w.UseBehind(context.Background(), "b", func(o *orgs.Org) error {
				o.Work.Go("email", func() { <-email })
				return nil
			}))
			w.isOpen("with an email under way in a place behind", 2)
			happens(t, "a visitor to get into what is open", w.stays(w.Use, "b").in)
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				w := newWorld(t, func(o *orgs.Options) { o.Limits.Open, o.Limits.Most, o.Limits.Behind = 1, 3, 1 }, "a", "b")
				w.marks("a", "a1") // it stays open, and nobody uses it
				turns(t, w)
				time.Sleep(time.Second)
				w.isOpen("a second after a place behind became a usual one", 1)
			})
		})
	}
}

// TestManyShortWorksDoNotOpenItEachTime: works come one right after another into one place behind,
// each with something in the background that ends before the next comes. What is over the number is
// looked for ten times a second at most, so nearly all of them find it open; and after the last it
// is closed within a second. The clock is synctest's.
func TestManyShortWorksDoNotOpenItEachTime(t *testing.T) { // ORG-AC30, E12
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		const works, apart, looks = 50, 5 * time.Millisecond, 100 * time.Millisecond
		w := newWorld(t, func(o *orgs.Options) { o.Limits.Open, o.Limits.Most, o.Limits.Behind = 1, 3, 1 }, "a", "b")
		happens(t, "a visitor to have the usual place", w.stays(w.Use, "a").in)
		began := time.Now()
		for range works {
			w.must(w.UseBehind(context.Background(), "b", func(o *orgs.Org) error {
				o.Work.Go("email", func() { time.Sleep(apart / 5) })
				return nil
			}))
			time.Sleep(apart)
		}
		// The first opening, and one after each look there was time for.
		most := 2 + int(time.Since(began)/looks)
		if n := w.madeReady("b"); n > most {
			t.Errorf("E12 for %d short works in %v it was opened %d times, want at most %d", works, time.Since(began), n, most)
		}
		time.Sleep(time.Second)
		w.isOpen("a second after the last of them", 1)
	})
}

// TestAskedForWhileItIsBeingClosed: what is kept for the end is done as it is closed, and
// holds that up here. Whoever asks meanwhile gets an open database, and both are written.
func TestAskedForWhileItIsBeingClosed(t *testing.T) { // ORG-AC30, E12
	t.Parallel()
	w := newWorld(t, nil, "acme", "boxworks")
	g, kept := newGate(), make(chan error, 1)
	w.must(w.use("acme", func(o *orgs.Org) error {
		o.Work.AtStop("email", func() { g.wait(); kept <- mark(o, "kept") })
		return nil
	}))
	w.later(idle + time.Second)
	closing := begin(func() error { w.CloseIdle(); return nil })
	happens(t, "the closing to begin", g.came)
	arrives := begin(func() error { return w.use("acme", func(o *orgs.Org) error { return mark(o, "arrived") }) })
	if err := ends(t, "another organization, while one is being closed", begin(func() error {
		return w.use("boxworks", func(o *orgs.Org) error { return mark(o, "b1") })
	})); err != nil {
		t.Errorf("ORG-AC30 another organization: %v", err)
	}
	close(g.open)
	if err := ends(t, "what was kept for the end", kept); err != nil {
		t.Errorf("ORG-AC30 what was kept for the end can't write any more: %v", err)
	}
	w.must(ends(t, "the closing", closing))
	if err := ends(t, "what arrived meanwhile", arrives); err != nil {
		t.Errorf("ORG-AC30 what arrived while it was closed: %v", err)
	}
	if got := w.has("acme"); got != "arrived kept" {
		t.Errorf("ORG-AC30 it holds %q, want both", got)
	}
}

// TestWhateverIsAskedWhileOthersAreClosedIsWritten: every look at the clock is an hour after
// the last, so all that is not in use is to be closed at once.
func TestWhateverIsAskedWhileOthersAreClosedIsWritten(t *testing.T) { // ORG-AC30, E12
	t.Parallel()
	w := newWorld(t, func(o *orgs.Options) { o.Limits.Open = 2 }, "acme", "boxworks", "cargo", "dredge")
	w.step.Store(int64(time.Hour))
	const visitors, each = 6, 12
	asked := make(chan struct{})
	closer := begin(func() error {
		for {
			select {
			case <-asked:
				return nil
			default:
				w.CloseIdle()
			}
		}
	})
	errs := make([]error, visitors)
	n, rounds := 0, 0
	// Another round, until one was closed meanwhile: on a busy computer all can be in use
	// whenever one is looked for to close.
	for until := time.Now().Add(soon); rounds == 0 || n <= len(w.ids) && time.Now().Before(until); rounds++ {
		n += w.opened(func() {
			var all sync.WaitGroup
			for v := range visitors {
				all.Go(func() {
					for i := range each {
						id := w.ids[(v+i)%len(w.ids)]
						errs[v] = errors.Join(errs[v], w.use(id, func(o *orgs.Org) error { return mark(o, fmt.Sprintf("%s-%d-%d-%d", id, rounds, v, i)) }))
					}
				})
			}
			all.Wait()
		})
	}
	close(asked)
	w.must(ends(t, "the last round of closing", closer))
	if err := errors.Join(errs...); err != nil {
		t.Errorf("ORG-AC30 asked for while it was closed: %v", err)
	}
	there := 0
	for _, id := range w.ids {
		for _, one := range strings.Fields(w.has(id)) {
			there++
			if !strings.HasPrefix(one, id+"-") {
				t.Errorf("ORG-AC19 %s was written to %s", one, id)
			}
		}
	}
	if want := rounds * visitors * each; there != want {
		t.Errorf("ORG-AC30 %d of %d are there", there, want)
	}
	if n <= len(w.ids) {
		t.Errorf("only %d were opened, so none was closed meanwhile and this tests nothing", n)
	}
}

func TestOneThatNobodyUsesIsClosedByItself(t *testing.T) { // ORG-AC30, E12
	t.Parallel()
	w := newWorld(t, func(o *orgs.Options) { o.Now, o.Limits.Idle = nil, 50*time.Millisecond }, "acme")
	w.marks("acme", "a1")
	w.comesDownTo("where nobody uses the one there is", 0)
	if got := w.has("acme"); got != "a1" {
		t.Errorf("ORG-AC30 opened again it holds %q", got)
	}
}

// TestWhatBreaksWithADatabaseLetsGoOfIt: a page that breaks is recovered further out.
func TestWhatBreaksWithADatabaseLetsGoOfIt(t *testing.T) { // ORG-AC30
	t.Parallel()
	w := newWorld(t, nil, "acme")
	func() {
		defer func() {
			if recover() == nil {
				t.Error("ORG-AC30 what broke was not handed on, so nobody is told")
			}
		}()
		_ = w.use("acme", func(*orgs.Org) error { panic("zz-broken") })
	}()
	w.marks("acme", "a1")
	w.later(idle + time.Second)
	w.CloseIdle()
	w.isOpen("after something broke", 0)
}

// given is what is under way in the whole service.
func (w *world) given() map[string]int {
	over, cancel := context.WithCancel(context.Background())
	cancel()
	return w.work.Wait(over)
}

// TestTheServiceKnowsWhatGoesOnInEveryOrganization: a stop asks one place alone.
func TestTheServiceKnowsWhatGoesOnInEveryOrganization(t *testing.T) { // ORG-AC30, E13
	t.Parallel()
	w := newWorld(t, nil, "acme", "boxworks", "cargo")
	g := newGate()
	var a, b *orgs.Org
	kept := make(chan struct{})
	w.must(w.use("acme", func(o *orgs.Org) error { a = o; o.Work.Go("email", g.wait); return nil }))
	w.must(w.use("boxworks", func(o *orgs.Org) error { b = o; o.Work.AtStop("webhook", func() { close(kept); <-g.open }); return nil }))
	happens(t, "the email to begin", g.came)
	if left := w.given(); left["email"] != 1 || left["webhook"] != 0 {
		t.Errorf("E13 with one email under way the service knows of %v", left)
	}
	if a.Work.Stopped() || b.Work.Stopped() {
		t.Error("E13 an organization stops, and nobody asked the service to")
	}

	w.work.Stop()
	happens(t, "what was kept for the stop to begin", kept)
	if !a.Work.Stopped() || !b.Work.Stopped() {
		t.Error("E13 the service stops, and an organization does not")
	}
	if left := w.given(); left["email"] != 1 || left["webhook"] != 1 {
		t.Errorf("E13 as the stop begins the service knows of %v, want an email and a webhook", left)
	}
	// What was under way is answered, also for one that nobody had asked for yet.
	w.must(w.use("cargo", func(o *orgs.Org) error {
		if !o.Work.Stopped() {
			t.Error("E13 one that is opened during a stop does not know of it")
		}
		return mark(o, "c1")
	}))
	w.marks("acme", "a1")

	a.Work.GiveUp("email")
	if got := w.work.GivenUp(); !maps.Equal(got, map[string]int{"email": 1}) {
		t.Errorf("E13 one email was cut off, and the service knows of %v", got)
	}
	close(g.open)
	ctx, done := context.WithTimeout(context.Background(), soon)
	defer done()
	if left := w.work.Wait(ctx); len(left) > 0 {
		t.Errorf("E13 all is done, and the service waits for %v", left)
	}
	w.must(w.Close())
	w.allClosed("after the stop")
}

// TestWhatGoesOnEndsBeforeItIsClosed: rounds of its own, such as the cleaning of a limit,
// would go on for a database that is not there, and be more with each time it is opened.
func TestWhatGoesOnEndsBeforeItIsClosed(t *testing.T) { // ORG-AC30, E12
	t.Parallel()
	w := newWorld(t, nil, "acme")
	var before *orgs.Org
	w.must(w.use("acme", func(o *orgs.Org) error { before = o; return nil }))
	w.later(idle + time.Second)
	w.CloseIdle()
	if !before.Work.Stopped() {
		t.Error("ORG-AC30 it is closed, and what goes on in its background is not told")
	}
	if w.work.Stopped() {
		t.Error("ORG-AC30 one is closed, and the whole service stops")
	}
	w.must(w.use("acme", func(o *orgs.Org) error {
		if o.Work.Stopped() {
			t.Error("ORG-AC30 opened again, its background work is over before it began")
		}
		return mark(o, "a1")
	}))
}

func TestAfterTheEndNothingIsOpen(t *testing.T) { // ORG-AC30, E13
	t.Parallel()
	w := newWorld(t, nil, "acme", "boxworks", "cargo")
	w.marks("acme", "a1")
	w.marks("boxworks", "b1")
	w.must(w.Close())
	w.isOpen("after the end", 0)
	w.allClosed("after the end")
	for _, id := range w.ids {
		if err := w.use(id, func(*orgs.Org) error { t.Errorf("ORG-AC30 %s is used after the end", id); return nil }); !errors.Is(err, orgs.ErrClosed) {
			t.Errorf("ORG-AC30 after the end %s is %v, want ErrClosed", id, err)
		}
	}
	w.allClosed("asked for after the end")
	w.CloseIdle()
	if err := w.Close(); err != nil {
		t.Errorf("ORG-AC30 a second end: %v", err)
	}
}
