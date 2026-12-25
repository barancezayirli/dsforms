package orgs_test

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/dirstate"
	"github.com/barancezayirli/formward/internal/orgs"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// One organization is closed and its files are deleted (T29 of phase 3). What is expected comes
// from planning/designs/phase-3-payments.md, §3 and E18, and AC37 of planning/specs/payments.md.

// filesOf is what stands in the folder of the databases, by name.
func (w *world) filesOf() (names []string) {
	w.t.Helper()
	all, err := os.ReadDir(filepath.Join(w.dir, "orgs"))
	w.must(err)
	for _, one := range all {
		names = append(names, one.Name())
	}
	return names
}

// removes is Remove, which has to end by itself.
func (w *world) removes(id string) error {
	w.t.Helper()
	return ends(w.t, "the removing of "+id, begin(func() error { return w.Remove(id) }))
}

// isRefused fails unless nobody gets into it now, and no file is made for whoever tries.
func (w *world) isRefused(what, id string, want error) {
	w.t.Helper()
	for way, use := range map[string]func(context.Context, string, func(*orgs.Org) error) error{"a visitor": w.Use, "the work behind": w.UseBehind, "what goes on for long": w.UseToStay} {
		err := ends(w.t, way+", "+what, begin(func() error {
			ctx, done := context.WithTimeout(context.Background(), soon)
			defer done()
			return use(ctx, id, func(*orgs.Org) error { w.t.Errorf("PAY-AC37 %s: %s gets in", what, way); return nil })
		}))
		if err == nil || errors.Is(err, context.DeadlineExceeded) || want != nil && !errors.Is(err, want) {
			w.t.Errorf("PAY-AC37 %s: %s is told %v, want %v at once", what, way, err, want)
		}
	}
}

// besides is the folder without what is one organization's.
func (w *world) besides(id string) string {
	w.t.Helper()
	var out []string
	for _, line := range strings.Split(dirstate.Of(w.t, w.dir), "\n") {
		if !strings.Contains(line, "orgs/"+id+".db") && !strings.Contains(line, "-"+id+".db") {
			out = append(out, line)
		}
	}
	return strings.Join(out, "\n")
}

// TestOneThatIsRemovedLeavesNoFile, of its database, of what SQLite has beside it, and of a
// restore that was stopped. Those of every other stay as they were, also where the ids look alike.
func TestOneThatIsRemovedLeavesNoFile(t *testing.T) { // PAY-AC37, PAY-R21
	t.Parallel()
	for what, open := range map[string]bool{"that is open": true, "that nobody opened": false} {
		t.Run("one "+what, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t, nil, "acme", "acme2", "my-acme", "boxworks")
			for _, id := range w.ids {
				w.marks(id, "f-"+id)
			}
			w.later(2 * idle)
			w.CloseIdle()
			beside := func(names ...string) {
				for _, name := range names {
					w.must(os.WriteFile(filepath.Join(w.dir, "orgs", name), []byte("kept in "+name), 0o600))
				}
			}
			beside(".unfinished-41-acme.db", ".unfinished-41-acme.db-journal", ".unfinished-7-acme.db-wal") // its own
			beside(".unfinished-41-acme2.db", ".unfinished-41-my-acme.db", "acme.db2", "notes.txt")
			if open {
				w.marks("acme", "f-more")
			} else {
				beside("acme.db-journal") // what a program that was killed may leave
			}
			before := w.besides("acme")
			// The two whose ids look alike are left out by besides too.
			var alike []string
			for _, name := range w.filesOf() {
				if strings.Contains(name, "my-acme") {
					alike = append(alike, name)
				}
			}
			if err := w.removes("acme"); err != nil {
				t.Fatalf("PAY-AC37 %v", err)
			}
			want := append([]string{".unfinished-41-acme2.db", "acme.db2", "acme2.db", "boxworks.db", "notes.txt"}, alike...)
			slices.Sort(want)
			if got := w.filesOf(); !slices.Equal(got, want) {
				t.Errorf("PAY-AC37 the folder has %q, want %q", got, want)
			}
			if after := w.besides("acme"); after != before {
				t.Errorf("PAY-AC37 what is another's changed.\nbefore:\n%s\nafter:\n%s", before, after)
			}
			w.isRefused("once it is removed", "acme", nil)
			if slices.Contains(w.filesOf(), "acme.db") {
				t.Error("PAY-AC37 whoever asked afterwards made it anew")
			}
			for _, id := range []string{"acme2", "my-acme", "boxworks"} {
				if got := w.has(id); got != "f-"+id {
					t.Errorf("PAY-AC37 %s holds %q", id, got)
				}
			}
		})
	}
}

// TestWhoeverIsInItEndsFirst: a visitor whose message is being written, and work behind. What
// they wrote is no error to them, and nobody else gets in while they are waited for.
func TestWhoeverIsInItEndsFirst(t *testing.T) { // PAY-AC37, design E18
	t.Parallel()
	w := newWorld(t, nil, "acme", "boxworks")
	visitor, behind := newGate(), newGate()
	writes := func(use func(context.Context, string, func(*orgs.Org) error) error, g *gate, name string) <-chan error {
		return begin(func() error {
			return use(context.Background(), "acme", func(o *orgs.Org) error { g.wait(); return mark(o, name) })
		})
	}
	first, second := writes(w.Use, visitor, "a1"), writes(w.UseBehind, behind, "a2")
	happens(t, "a visitor to be in it", visitor.came)
	happens(t, "work behind to be in it", behind.came)

	removed := begin(func() error { return w.Remove("acme") })
	w.untilRefused("acme")
	w.isRefused("while somebody is in it", "acme", orgs.ErrRemoved)
	w.marks("boxworks", "b1") // which waits for nobody
	close(visitor.open)
	if err := ends(t, "the visitor", first); err != nil {
		t.Errorf("PAY-AC37 the visitor who was in it: %v", err)
	}
	select {
	case err := <-removed:
		t.Errorf("PAY-AC37 it is removed (%v) with work behind in it", err)
	default:
	}
	if !slices.Contains(w.filesOf(), "acme.db") {
		t.Error("PAY-AC37 its file is gone with work behind in it")
	}
	close(behind.open)
	if err := ends(t, "the work behind", second); err != nil {
		t.Errorf("PAY-AC37 the work behind that was in it: %v", err)
	}
	if err := ends(t, "the removing", removed); err != nil {
		t.Errorf("PAY-AC37 %v", err)
	}
	w.later(2 * idle)
	w.CloseIdle()
	if got := w.filesOf(); !slices.Equal(got, []string{"boxworks.db"}) {
		t.Errorf("PAY-AC37 the folder has %q", got)
	}
	if got := w.has("boxworks"); got != "b1" {
		t.Errorf("PAY-AC37 the other one holds %q", got)
	}
}

// untilRefused waits until nobody gets into it any more. Whoever does before that leaves at once.
func (w *world) untilRefused(id string) {
	w.t.Helper()
	if err := support.Until("nobody to get into "+id, func() (bool, string, error) {
		err := w.use(id, func(*orgs.Org) error { return nil })
		return err != nil, "somebody gets in", nil
	}); err != nil {
		w.t.Fatal(err)
	}
}

// TestWhatGoesOnInItIsToldToStop, such as a list of emails: it is waited for, and writes what it
// has to before the file goes.
func TestWhatGoesOnInItIsToldToStop(t *testing.T) { // PAY-AC37, design E18
	t.Parallel()
	w := newWorld(t, nil, "acme", "boxworks")
	began, wrote, others := make(chan struct{}), make(chan error, 1), make(chan struct{})
	goesOn := func(began chan struct{}, at func(o *orgs.Org)) func(o *orgs.Org) error {
		return func(o *orgs.Org) error {
			o.Work.Go("email", func() { close(began); <-o.Work.Stopping(); at(o) })
			return nil
		}
	}
	w.must(w.use("acme", goesOn(began, func(o *orgs.Org) { wrote <- mark(o, "as far as it came") })))
	stopped := atomic.Bool{}
	w.must(w.use("boxworks", goesOn(others, func(*orgs.Org) { stopped.Store(true) })))
	happens(t, "its emails to begin", began)
	happens(t, "the other's emails to begin", others)
	if err := w.removes("acme"); err != nil {
		t.Errorf("PAY-AC37 %v", err)
	}
	if err := ends(t, "its emails to end", wrote); err != nil {
		t.Errorf("PAY-AC37 what went on in it could not note how far it came: %v", err)
	}
	if stopped.Load() {
		t.Error("PAY-AC37 what goes on in the other one was stopped too")
	}
	if slices.Contains(w.filesOf(), "acme.db") {
		t.Error("PAY-AC37 its file is there")
	}
}

// TestWhoeverWaitsForItGetsNoNewOne: while it is closed, and with a database that would be made
// anew where it is missing.
func TestWhoeverWaitsForItGetsNoNewOne(t *testing.T) { // PAY-AC37, design E18
	t.Parallel()
	w := newWorld(t, func(o *orgs.Options) { o.ToMake = func(string) (bool, error) { return true, nil } }, "acme", "boxworks")
	g := w.slowToClose("acme")
	t.Cleanup(g.letGo)
	w.later(2 * idle)
	go w.CloseIdle() // it is being closed as any that nobody uses
	happens(t, "it to be being closed", g.came)
	const many = 8
	waits := make([]<-chan error, many)
	for n := range waits {
		waits[n] = begin(func() error {
			return w.use("acme", func(*orgs.Org) error { t.Error("PAY-AC37 whoever waited gets in"); return nil })
		})
	}
	removed := begin(func() error { return w.Remove("acme") })
	for n, one := range waits {
		if err := ends(t, "one who waited", one); !errors.Is(err, orgs.ErrRemoved) {
			t.Errorf("PAY-AC37 number %d of those who waited is told %v, want %v", n, err, orgs.ErrRemoved)
		}
	}
	g.letGo()
	if err := ends(t, "the removing", removed); err != nil {
		t.Errorf("PAY-AC37 %v", err)
	}
	if got := w.filesOf(); !slices.Equal(got, []string{"boxworks.db"}) {
		t.Errorf("PAY-AC37 the folder has %q", got)
	}
}

// TestOneThatIsJustBeingOpened is opened for whoever asked before, and removed then.
func TestOneThatIsJustBeingOpened(t *testing.T) { // PAY-AC37, design E18
	t.Parallel()
	g := newGate()
	var armed atomic.Bool // newWorld may open each once itself
	w := newWorld(t, func(o *orgs.Options) {
		o.Ready = func(one *orgs.Org) error {
			if one.ID == "acme" && armed.CompareAndSwap(true, false) {
				g.wait()
			}
			return nil
		}
	}, "acme", "boxworks")
	t.Cleanup(g.letGo)
	armed.Store(true)
	first := begin(func() error { return w.use("acme", func(o *orgs.Org) error { return mark(o, "a1") }) })
	happens(t, "it to be being opened", g.came)
	removed := begin(func() error { return w.Remove("acme") })
	g.letGo()
	// Whichever of the two was first.
	if err := ends(t, "whoever asked before", first); err != nil && !errors.Is(err, orgs.ErrRemoved) {
		t.Errorf("PAY-AC37 whoever asked before is told %v", err)
	}
	if err := ends(t, "the removing", removed); err != nil {
		t.Errorf("PAY-AC37 %v", err)
	}
	if got := w.filesOf(); !slices.Equal(got, []string{"boxworks.db"}) {
		t.Errorf("PAY-AC37 the folder has %q", got)
	}
}

// TestItIsRemovedOnce, however often that is asked for: at the same time, again, and where there
// was never a file.
func TestItIsRemovedOnce(t *testing.T) { // PAY-AC37, design E18
	t.Parallel()
	w := newWorld(t, nil, "acme", "boxworks")
	w.marks("acme", "a1")
	var all sync.WaitGroup
	errs := make([]error, 6)
	for n := range errs {
		all.Go(func() { errs[n] = w.Remove("acme") })
	}
	done := make(chan struct{})
	go func() { all.Wait(); close(done) }()
	happens(t, "all who remove it", done)
	if err := errors.Join(errs...); err != nil {
		t.Errorf("PAY-AC37 many at once: %v", err)
	}
	for what, id := range map[string]string{"once more": "acme", "one that never was opened": "cargo"} {
		if err := w.removes(id); err != nil {
			t.Errorf("PAY-AC37 %s: %v", what, err)
		}
	}
	if got := w.filesOf(); !slices.Equal(got, []string{"boxworks.db"}) {
		t.Errorf("PAY-AC37 the folder has %q", got)
	}
	// Put back from a copy it is there as any other, with no start in between.
	w.must(w.Make("acme"))
	w.marks("acme", "put back")
	if got := w.has("acme"); got != "put back" {
		t.Errorf("PAY-AC37 put back it holds %q", got)
	}
}

// TestWhatCanNotBeRemovedIsSaid, and it is removed when it is asked for again.
func TestWhatCanNotBeRemovedIsSaid(t *testing.T) { // PAY-AC37, design E18
	t.Parallel()
	if os.Geteuid() == 0 {
		t.Skip("root may delete everything")
	}
	w := newWorld(t, nil, "acme")
	w.marks("acme", "a1")
	folder := filepath.Join(w.dir, "orgs")
	w.must(os.Chmod(folder, 0o500))
	t.Cleanup(func() { _ = os.Chmod(folder, 0o700) })
	if err := w.removes("acme"); !errors.Is(err, fs.ErrPermission) || !strings.Contains(fmt.Sprint(err), "acme") {
		t.Errorf("PAY-AC37 with its file still there it says %v, want why and of which", err)
	}
	w.must(os.Chmod(folder, 0o700))
	if err := w.removes("acme"); err != nil {
		t.Errorf("PAY-AC37 asked again: %v", err)
	}
	if got := w.filesOf(); len(got) != 0 {
		t.Errorf("PAY-AC37 the folder has %q", got)
	}
}

func TestAnIDWithOtherCharactersRemovesNothing(t *testing.T) { // ORG-AC9, PAY-AC37
	t.Parallel()
	w := newWorld(t, nil, "acme", "service")
	before := dirstate.Of(t, w.dir)
	for _, id := range append(slices.Clone(noID), "", "*", "acm?", "[a]cme") {
		if err := w.removes(id); err == nil {
			t.Errorf("ORG-AC9 %q is removed", id)
		}
	}
	if after := dirstate.Of(t, w.dir); after != before {
		t.Errorf("ORG-AC9 the folder changed.\nbefore:\n%s\nafter:\n%s", before, after)
	}
}

// TestItsPlaceIsFree: with one place for all, the next one is opened in it.
func TestItsPlaceIsFree(t *testing.T) { // PAY-AC37, ORG-AC30
	t.Parallel()
	w := newWorld(t, func(o *orgs.Options) { o.Limits.Open, o.Limits.Most = 1, 1 }, "acme", "boxworks")
	in := w.stays(w.Use, "acme")
	happens(t, "somebody to be in it", in.in)
	removed := begin(func() error { return w.Remove("acme") })
	w.untilRefused("acme")
	in.ends(t)
	if err := ends(t, "the removing", removed); err != nil {
		t.Errorf("PAY-AC37 %v", err)
	}
	w.isOpen("once it is removed", 0)
	w.marks("boxworks", "b1")
	w.isOpen("with the next one", 1)
}

// TestOneThatIsDamagedIsRemoved: nobody can open it, and it goes all the same.
func TestOneThatIsDamagedIsRemoved(t *testing.T) { // PAY-AC37, ORG-AC19, E14
	t.Parallel()
	for what, breaks := range broken {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t, nil, "acme", "boxworks")
			breaks(w, "acme")
			err := w.removes("acme")
			// A folder is nothing that the service makes, so it may stay, and is said.
			if left := slices.Contains(w.filesOf(), "acme.db"); left && err == nil || err != nil && what != "a folder is there" {
				t.Errorf("PAY-AC37 its file is there: %v, and it says %v", left, err)
			}
		})
	}
}

// TestAConnectionThatIsBeingOpenedEndsFirst: database/sql opens one by itself where somebody waited
// for it, and goes on with that when nobody waits any more. Until it is closed the database is open:
// SQLite writes back nothing, and has files of its own beside the place.
func TestAConnectionThatIsBeingOpenedEndsFirst(t *testing.T) { // PAY-AC37, design E18
	t.Parallel()
	w, g := newWorld(t, nil, "acme"), newGate()
	var db *sql.DB
	t.Cleanup(g.letGo)
	w.must(w.use("acme", func(o *orgs.Org) error {
		db = o.Store.DB()
		ctx, done := context.WithTimeout(context.Background(), soon)
		defer done()
		one, err := db.Conn(ctx)
		w.must(err)
		two, err := db.Conn(ctx)
		w.must(err)
		third := begin(func() error {
			three, err := db.Conn(ctx)
			if err != nil {
				return err
			}
			return three.Close()
		})
		w.must(support.Until("somebody to wait for a connection", func() (bool, string, error) {
			return db.Stats().WaitCount == 1, fmt.Sprintf("%+v", db.Stats()), nil
		}))
		q, watched := dbfail.WatchFile(t, filepath.Join(w.dir, "orgs", "acme.db")), make(chan struct{})
		go q.During(func(int) bool { g.wait(); return false }, func() { close(watched); <-g.open })
		happens(t, "the test to see the next connection", watched)
		_ = one.Raw(func(any) error { return driver.ErrBadConn }) // it is of no use any more
		happens(t, "another one to be being opened", g.came)
		w.must(two.Close())
		w.must(ends(t, "who waited", third))
		return nil
	}))
	left := make(chan int, 1)
	removed := begin(func() error {
		defer func() { left <- db.Stats().OpenConnections }()
		return w.Remove("acme")
	})
	w.must(support.Until("its database to be closed", func() (bool, string, error) {
		err := db.PingContext(context.Background())
		return err != nil, fmt.Sprint(err), nil
	}))
	// It can't end while that connection is held up. One that does has a moment to show it, and one
	// that waits costs the test that moment.
	select {
	case n := <-left:
		t.Errorf("PAY-AC37 it is removed while a connection is being opened, and %d are open", n)
		left <- n
	case <-time.After(300 * time.Millisecond):
	}
	g.letGo()
	w.must(ends(t, "the removing", removed))
	if n := <-left; n != 0 {
		t.Errorf("PAY-AC37 it is removed, and %d connections to it are open", n)
	}
	if all := w.filesOf(); len(all) != 0 {
		t.Errorf("PAY-AC37 the folder has %q", all)
	}
}
