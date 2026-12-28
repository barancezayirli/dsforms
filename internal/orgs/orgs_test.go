package orgs_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/orgs"
	"github.com/barancezayirli/formward/internal/sqlfile"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/underway"
	_ "modernc.org/sqlite"
)

// The driver of this package's tests: the databases of a service in a folder of its own, on
// a clock the test moves. What a test writes in a database is a form, which its name marks.
// What is expected comes from the design (planning/designs/phase-2-organizations.md, §3 and
// E2, E3, E12 to E14) and the epic's T5.

// soon only ends a test that would never end.
const soon = 20 * time.Second

// idle is how long one stays open here that nobody uses.
const idle = 10 * time.Minute

type world struct {
	*orgs.Orgs
	t     testing.TB
	dir   string // HOSTED_DIR
	work  *underway.Work
	clock atomic.Int64 // what the clock says, in nanoseconds
	step  atomic.Int64 // how much later it is at each look
	ids   []string     // every organization there is

	mu    sync.Mutex
	ready map[string]int // how many times each was made ready
}

// newWorld is a service whose organizations have databases that nobody has asked for yet.
func newWorld(t testing.TB, change func(*orgs.Options), ids ...string) *world {
	t.Helper()
	w := &world{t: t, dir: t.TempDir(), work: new(underway.Work), ids: ids, ready: map[string]int{}}
	w.clock.Store(time.Date(2027, time.March, 14, 12, 0, 0, 0, time.UTC).UnixNano())
	o := orgs.Options{
		Dir: w.dir, Work: w.work, Limits: orgs.Limits{Open: 10, Idle: idle, Connections: 2},
		Now: func() time.Time { return time.Unix(0, w.clock.Add(w.step.Load())) },
		IDs: func() ([]string, error) { return w.ids, nil },
	}
	if change != nil {
		change(&o)
	}
	also := o.Ready
	o.Ready = func(one *orgs.Org) error {
		w.mu.Lock()
		w.ready[one.ID]++
		w.mu.Unlock()
		if also != nil {
			return also(one)
		}
		return nil
	}
	w.Orgs = orgs.New(o)
	t.Cleanup(func() { w.Close() })
	for _, id := range ids {
		w.must(w.Make(id))
	}
	// Making one may have opened it: a test begins with none.
	w.later(2 * idle)
	w.CloseIdle()
	if open, _ := w.Count(); open != 0 {
		t.Fatalf("a test begins with %d open", open)
	}
	w.ready = map[string]int{}
	return w
}

func (w *world) must(err error) {
	w.t.Helper()
	if err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) later(d time.Duration) { w.clock.Add(int64(d)) }

// use is Use for as long as a test may take.
func (w *world) use(id string, do func(*orgs.Org) error) error {
	ctx, done := context.WithTimeout(context.Background(), soon)
	defer done()
	return w.Use(ctx, id, do)
}

// mark writes one form into the database that is open.
func mark(o *orgs.Org, name string) error {
	return o.Store.CreateForm(store.Form{ID: name, Name: name})
}

func (w *world) marks(id, name string) {
	w.t.Helper()
	w.must(w.use(id, func(o *orgs.Org) error { return mark(o, name) }))
}

// has is what is written in a database, by name.
func (w *world) has(id string) string {
	w.t.Helper()
	var out []string
	w.must(w.use(id, func(o *orgs.Org) error {
		all, err := o.Store.ListForms(access.AllForms())
		for _, one := range all {
			out = append(out, one.ID)
		}
		return err
	}))
	slices.Sort(out)
	return strings.Join(out, " ")
}

func (w *world) isOpen(what string, want int) {
	w.t.Helper()
	if open, _ := w.Count(); open != want {
		w.t.Errorf("ORG-AC30 %s: %d are open, want %d", what, open, want)
	}
}

// opened is how many times a database was opened while do ran.
func (w *world) opened(do func()) int {
	_, before := w.Count()
	do()
	_, after := w.Count()
	return after - before
}

func (w *world) file(id string) string { return filepath.Join(w.dir, "orgs", id+".db") }

// allClosed fails unless nothing of an open database stands beside the files.
func (w *world) allClosed(what string) {
	w.t.Helper()
	left, err := filepath.Glob(filepath.Join(w.dir, "orgs", "*-*"))
	w.must(err)
	if len(left) > 0 {
		w.t.Errorf("ORG-AC30 %s: %q is left, so a database was not closed", what, left)
	}
}

// raw does something with a file that nothing else has open.
func (w *world) raw(id string, statements ...string) {
	w.t.Helper()
	db, err := sql.Open("sqlite", sqlfile.Address(w.file(id), ""))
	w.must(err)
	db.SetMaxOpenConns(1)
	for _, one := range statements {
		if _, err := db.Exec(one); err != nil {
			w.t.Fatalf("%s: %v", one, err)
		}
	}
	w.must(db.Close())
}

func happens(t testing.TB, what string, is <-chan struct{}) {
	t.Helper()
	select {
	case <-is:
	case <-time.After(soon):
		t.Fatalf("ORG-AC30 waited %s for %s", soon, what)
	}
}

// ends is the error of something that was begun.
func ends(t testing.TB, what string, is <-chan error) error {
	t.Helper()
	select {
	case err := <-is:
		return err
	case <-time.After(soon):
		t.Fatalf("ORG-AC30 waited %s for %s", soon, what)
		return nil
	}
}

func begin(do func() error) <-chan error {
	done := make(chan error, 1)
	go func() { done <- do() }()
	return done
}

// gate keeps whoever comes to it until the test lets them go.
type gate struct{ came, open chan struct{} }

func newGate() *gate { return &gate{make(chan struct{}), make(chan struct{})} }

// wait is for one visitor.
func (g *gate) wait() {
	close(g.came)
	<-g.open
}

func TestEachOrganizationHasADatabaseOfItsOwn(t *testing.T) { // ORG-AC19, ORG-AC30
	t.Parallel()
	w := newWorld(t, nil, "acme", "boxworks", "cargo")
	var first, second *orgs.Org
	n := w.opened(func() {
		w.must(w.use("acme", func(o *orgs.Org) error { first = o; return mark(o, "a1") }))
		w.marks("boxworks", "b1")
		w.must(w.use("acme", func(o *orgs.Org) error { second = o; return mark(o, "a2") }))
	})
	if first.ID != "acme" || first != second || n != 2 {
		t.Errorf("ORG-AC30 asked twice there is %q and another %v, and %d were opened; want one of its own, and 2", first.ID, first != second, n)
	}
	for id, want := range map[string]string{"acme": "a1 a2", "boxworks": "b1", "cargo": ""} {
		if got := w.has(id); got != want {
			t.Errorf("ORG-AC19 %s holds %q, want %q", id, got, want)
		}
	}
	if got := fmt.Sprint(w.ready); got != "map[acme:1 boxworks:1 cargo:1]" {
		t.Errorf("ORG-AC30 each was made ready %s, want once", got)
	}
	w.must(w.Close())
	for _, id := range w.ids {
		if _, err := os.Stat(w.file(id)); err != nil {
			t.Errorf("ORG-AC30 the database of %s is not where a backup looks for it: %v", id, err)
		}
	}
}

func TestWhatIsMadeReadyIsThereForWhoeverUsesIt(t *testing.T) { // ORG-AC30
	t.Parallel()
	var none int
	w := newWorld(t, func(o *orgs.Options) {
		o.Ready = func(o *orgs.Org) error {
			if o.Store == nil || o.Work == nil {
				none++
				return nil
			}
			return errors.Join(mark(o, "from the start"), o.Store.DeleteForm("from the start"))
		}
	}, "acme")
	w.must(w.use("acme", func(o *orgs.Org) error { return mark(o, "a1") }))
	if none > 0 {
		t.Error("ORG-AC30 it is made ready before its database is open")
	}
}

func TestTheErrorOfWhatIsDoneIsGivenBack(t *testing.T) { // ORG-AC30
	t.Parallel()
	w := newWorld(t, nil, "acme")
	mine := errors.New("mine")
	if err := w.use("acme", func(*orgs.Org) error { return mine }); !errors.Is(err, mine) {
		t.Errorf("ORG-AC30 the error is %v, want the one of what was done", err)
	}
	if got := w.opened(func() { w.marks("acme", "a1") }); got != 0 {
		t.Errorf("ORG-AC30 after an error of its own it was opened %d times more, want 0", got)
	}
}

func TestManyAtOnceOpenADatabaseOnce(t *testing.T) { // ORG-AC30
	t.Parallel()
	w := newWorld(t, nil, "acme")
	const many = 20
	var all sync.WaitGroup
	errs := make([]error, many)
	n := w.opened(func() {
		for i := range many {
			all.Go(func() { errs[i] = w.use("acme", func(o *orgs.Org) error { return mark(o, fmt.Sprintf("f%02d", i)) }) })
		}
		all.Wait()
	})
	if err := errors.Join(errs...); err != nil {
		t.Errorf("ORG-AC30 of many at once: %v", err)
	}
	if got := len(strings.Fields(w.has("acme"))); n != 1 || w.ready["acme"] != 1 || got != many {
		t.Errorf("ORG-AC30 opened %d times, made ready %d times, %d of %d written; want 1, 1 and all", n, w.ready["acme"], got, many)
	}
}

func TestTwoUseOneAtTheSameTime(t *testing.T) { // ORG-AC30
	t.Parallel()
	w := newWorld(t, nil, "acme")
	g := newGate()
	first := begin(func() error {
		return w.use("acme", func(o *orgs.Org) error { g.wait(); return mark(o, "a1") })
	})
	happens(t, "the first to have the database", g.came)
	if err := ends(t, "the second, while the first has it", begin(func() error {
		return w.use("acme", func(o *orgs.Org) error { return mark(o, "a2") })
	})); err != nil {
		t.Errorf("ORG-AC30 the second: %v", err)
	}
	close(g.open)
	w.must(ends(t, "the first", first))
	if got := w.has("acme"); got != "a1 a2" {
		t.Errorf("ORG-AC30 it holds %q, want what both wrote", got)
	}
}

// TestEachHasSoManyConnections, and with all of them busy the next waits and is no error.
func TestEachHasSoManyConnections(t *testing.T) { // ORG-AC30, E12
	t.Parallel()
	w := newWorld(t, nil, "acme")
	w.must(w.use("acme", func(o *orgs.Org) error {
		if got := o.Store.DB().Stats().MaxOpenConnections; got != 2 {
			t.Errorf("ORG-AC30 a database has %d connections at most, want the 2 it was given", got)
		}
		errs := make([]error, 12)
		var all sync.WaitGroup
		for i := range errs {
			all.Go(func() {
				_, err := o.Store.ListForms(access.AllForms())
				errs[i] = errors.Join(err, mark(o, fmt.Sprintf("f%02d", i)))
			})
		}
		all.Wait()
		return errors.Join(errs...)
	}))
	if got := len(strings.Fields(w.has("acme"))); got != 12 {
		t.Errorf("ORG-AC30 %d of 12 are written", got)
	}
}

// TestOneConnectionIsKept: hundreds are open at once and each connection costs memory (design
// E12), so the second one is closed as soon as nobody has it.
func TestOneConnectionIsKept(t *testing.T) { // ORG-AC30, E12
	t.Parallel()
	w := newWorld(t, nil, "acme")
	w.must(w.use("acme", func(o *orgs.Org) error {
		one, err := o.Store.DB().Conn(context.Background())
		if err != nil {
			return err
		}
		two, err := o.Store.DB().Conn(context.Background())
		if err != nil {
			return errors.Join(err, one.Close())
		}
		if err := errors.Join(one.Close(), two.Close()); err != nil {
			return err
		}
		if got := o.Store.DB().Stats().OpenConnections; got != 1 {
			t.Errorf("E12 with nobody at it the database has %d connections, want the one that is kept", got)
		}
		return nil
	}))
}

func TestTheUsualNumbers(t *testing.T) { // E12
	t.Parallel()
	// Behind is every work behind there can be at one moment: the ten notices that are sent at
	// once, the round, the look at what was changed, what opens those with emails to send, what
	// takes deleted accounts off the forms, which is one for all of them, and the two files that
	// owners ask for.
	if want := (orgs.Limits{Open: 500, Most: 1000, Idle: 10 * time.Minute, Connections: 2, Behind: 16}); orgs.Usual != want {
		t.Errorf("E12 the service runs with %+v, and the design says %+v", orgs.Usual, want)
	}
}

// TestADatabaseThatIsStillToBeMadeIsMade, and no other that is missing: an empty file in the
// place of one that was lost would hide that everything is gone.
func TestADatabaseThatIsStillToBeMadeIsMade(t *testing.T) { // ORG-AC13, E13
	t.Parallel()
	var told []string
	var mu sync.Mutex
	broken := errors.New("the main database can't be read")
	w := newWorld(t, func(o *orgs.Options) {
		o.ToMake = func(id string) (bool, error) {
			if id == "unread" {
				return false, broken
			}
			return id == "half" || id == "there", nil
		}
		o.Made = func(id string) {
			mu.Lock()
			defer mu.Unlock()
			told = append(told, id)
		}
	}, "there", "lost")
	use := func(id string) error { return w.use(id, func(*orgs.Org) error { return nil }) }
	w.must(os.Remove(w.file("lost")))
	w.must(use("there"))
	w.must(use("half"))
	if _, err := os.Stat(w.file("half")); err != nil {
		t.Errorf("ORG-AC13 the one that was still to be made: %v", err)
	}
	for _, id := range []string{"lost", "unread"} {
		err := use(id)
		if err == nil || id == "unread" && !errors.Is(err, broken) {
			t.Errorf("ORG-AC13 %s is opened, or without its reason: %v", id, err)
		}
		if _, err := os.Stat(w.file(id)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("ORG-AC13 %s was made: %v", id, err)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	slices.Sort(told)
	if want := []string{"half", "there"}; !slices.Equal(told, want) {
		t.Errorf("ORG-AC13 told as made: %q, want %q", told, want)
	}
}
