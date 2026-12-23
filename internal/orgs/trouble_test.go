package orgs_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"

	"github.com/barancezayirli/formward/internal/dirstate"
	"github.com/barancezayirli/formward/internal/orgs"
	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/sqlfile"
	"github.com/barancezayirli/formward/internal/store"
)

// noID are what no organization is called: some would lead out of the folder.
var noID = []string{"", ".", "..", "../service", "a/../acme", "a/b", `a\b`, "a b", "acme.db", "acme?mode=memory", "acme#", "%61cme",
	"acme\x00", "acme\n", "caf\u00e9", ":memory:", strings.Repeat("a", 65)}

func TestAnIDWithOtherCharactersLeadsNowhere(t *testing.T) { // ORG-AC9
	t.Parallel()
	w := newWorld(t, nil, "acme", "service")
	before := dirstate.Of(t, w.dir)
	for _, id := range noID {
		n := w.opened(func() {
			if err := w.use(id, func(o *orgs.Org) error { t.Errorf("ORG-AC9 %q is used as %q", id, o.ID); return nil }); err == nil {
				t.Errorf("ORG-AC9 asked for %q there is no error", id)
			}
		})
		if err := w.Make(id); err == nil {
			t.Errorf("ORG-AC9 a database is made for %q", id)
		}
		if n != 0 {
			t.Errorf("ORG-AC9 for %q a database was opened", id)
		}
	}
	if after := dirstate.Of(t, w.dir); after != before {
		t.Errorf("ORG-AC9 the folder changed.\nbefore:\n%s\nafter:\n%s", before, after)
	}
}

// broken are the ways in which a database can't be opened.
var broken = map[string]func(w *world, id string){
	"it is missing": func(w *world, id string) { w.must(os.Remove(w.file(id))) },
	// A new one in its place would look as if everything was deleted.
	"an empty file is there": func(w *world, id string) { w.must(os.Truncate(w.file(id), 0)) },
	"it is no database": func(w *world, id string) {
		w.must(os.WriteFile(w.file(id), []byte(strings.Repeat("no database ", 500)), 0o600))
	},
	"it is another program's": func(w *world, id string) { w.raw(id, "PRAGMA application_id = 7") },
	"it is an install's": func(w *world, id string) {
		w.must(os.Remove(w.file(id)))
		s, err := store.New(w.file(id))
		w.must(err)
		w.must(s.Close())
	},
	"a folder is there":              func(w *world, id string) { w.must(os.Remove(w.file(id))); w.must(os.Mkdir(w.file(id), 0o700)) },
	"it can't be brought up to date": func(w *world, id string) { w.raw(id, "DROP TABLE forms", "CREATE VIEW forms AS SELECT 1 AS n") },
}

// TestOneThatCanNotBeOpenedHarmsNoOther, is left as it is, and is there again once it can.
func TestOneThatCanNotBeOpenedHarmsNoOther(t *testing.T) { // ORG-AC19, E3, E14
	t.Parallel()
	for what, breaks := range broken {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t, nil, "acme", "boxworks")
			w.marks("boxworks", "b1")
			w.later(2 * idle)
			w.CloseIdle()
			aside := filepath.Join(t.TempDir(), "aside.db")
			content, err := os.ReadFile(w.file("boxworks"))
			w.must(err)
			w.must(os.WriteFile(aside, content, 0o600))
			breaks(w, "boxworks")

			for _, time := range []string{"first", "second"} {
				err := w.use("boxworks", func(*orgs.Org) error { t.Error("E3 it is used"); return nil })
				if err == nil || !strings.Contains(err.Error(), "boxworks") {
					t.Errorf("E3 asked for the %s time it is %v, want an error that names the organization", time, err)
				}
				w.marks("acme", "a "+time)
			}
			w.isOpen("with one that can't be", 1)
			info, err := os.Stat(w.file("boxworks"))
			switch {
			case what == "it is missing" && !errors.Is(err, fs.ErrNotExist):
				t.Errorf("E3 it is missing, and something was put in its place: %v", err)
			case what == "an empty file is there" && (err != nil || info.Size() != 0):
				t.Errorf("E3 it was empty, and tables were made in it: %v, %v", info, err)
			}

			w.must(os.RemoveAll(w.file("boxworks")))
			for _, beside := range []string{"-wal", "-shm"} {
				w.must(os.RemoveAll(w.file("boxworks") + beside))
			}
			w.must(os.WriteFile(w.file("boxworks"), content, 0o600))
			if got := w.has("boxworks"); got != "b1" {
				t.Errorf("E3 put back it holds %q, want what it held", got)
			}
		})
	}
}

func TestWhatCanNotBeMadeReadyIsNotUsed(t *testing.T) { // ORG-AC19, E3
	t.Parallel()
	mine := errors.New("no pages")
	fails := true
	w := newWorld(t, func(o *orgs.Options) {
		o.Ready = func(o *orgs.Org) error {
			if o.ID == "boxworks" && fails {
				return mine
			}
			return nil
		}
	}, "acme", "boxworks")
	if err := w.use("boxworks", func(*orgs.Org) error { t.Error("E3 it is used"); return nil }); !errors.Is(err, mine) || !strings.Contains(err.Error(), "boxworks") {
		t.Errorf("E3 one that can't be made ready is %v, want why, and which", err)
	}
	w.isOpen("with one that could not be made ready", 0)
	w.allClosed("with one that could not be made ready")
	w.marks("acme", "a1")
	fails = false
	w.marks("boxworks", "b1")
}

// lock keeps the turn to write in a database, as another program would.
func (w *world) lock(id string) (letGo func()) {
	w.t.Helper()
	db, err := sql.Open("sqlite", sqlfile.Address(w.file(id), "_txlock=immediate"))
	w.must(err)
	w.t.Cleanup(func() { db.Close() })
	tx, err := db.Begin()
	w.must(err)
	return func() { w.must(errors.Join(tx.Rollback(), db.Close())) }
}

// TestOneThatIsLockedHoldsUpNoOther, and whoever goes away meanwhile does not wait for it.
func TestOneThatIsLockedHoldsUpNoOther(t *testing.T) { // ORG-AC19, E3
	t.Parallel()
	w := newWorld(t, nil, "acme", "boxworks", "cargo")
	letGo := w.lock("boxworks")
	first := begin(func() error { return w.use("boxworks", func(o *orgs.Org) error { return mark(o, "b1") }) })
	if err := ends(t, "another organization, while one is locked", begin(func() error {
		return errors.Join(w.use("acme", func(o *orgs.Org) error { return mark(o, "a1") }), w.use("cargo", func(o *orgs.Org) error { return mark(o, "c1") }))
	})); err != nil {
		t.Errorf("E3 another organization: %v", err)
	}
	letGo()
	if err := ends(t, "the one that was locked", first); err != nil {
		t.Errorf("E3 when its turn came: %v", err)
	}
}

func TestOneThatOpensSlowlyHoldsUpNoOther(t *testing.T) { // ORG-AC19, ORG-AC30, E3
	t.Parallel()
	g := newGate()
	slow := false
	w := newWorld(t, func(o *orgs.Options) {
		o.Ready = func(o *orgs.Org) error {
			if slow && o.ID == "boxworks" {
				g.wait()
			}
			return nil
		}
	}, "acme", "boxworks")
	slow = true
	first := begin(func() error { return w.use("boxworks", func(o *orgs.Org) error { return mark(o, "b1") }) })
	happens(t, "the slow one to be opened", g.came)
	if err := ends(t, "another organization, while one is opened", begin(func() error {
		return w.use("acme", func(o *orgs.Org) error { return mark(o, "a1") })
	})); err != nil {
		t.Errorf("ORG-AC30 another organization: %v", err)
	}
	ctx, gone := context.WithCancel(context.Background())
	second := begin(func() error {
		return w.Use(ctx, "boxworks", func(*orgs.Org) error { t.Error("ORG-AC30 it is used for whoever has gone"); return nil })
	})
	gone()
	if err := ends(t, "whoever has gone", second); !errors.Is(err, context.Canceled) {
		t.Errorf("ORG-AC30 whoever has gone is told %v, want that", err)
	}
	close(g.open)
	if err := ends(t, "the slow one", first); err != nil {
		t.Errorf("ORG-AC30 the slow one: %v", err)
	}
	if got := w.has("boxworks"); got != "b1" || w.ready["boxworks"] != 1 {
		t.Errorf("ORG-AC30 it holds %q and was made ready %d times", got, w.ready["boxworks"])
	}
}

// older makes a database what an earlier version left: without a table and a column.
var older = []string{"ALTER TABLE forms DROP COLUMN webhook_format", "DROP TABLE filter_rules"}

func upToDate(o *orgs.Org) error {
	err := o.Store.CreateForm(store.Form{ID: "new", Name: "New", WebhookFormat: "slack"})
	if err != nil {
		return err
	}
	form, err := o.Store.GetForm("new")
	if err == nil && form.WebhookFormat != "slack" {
		err = fmt.Errorf("a form keeps %q of what it was made with, want slack", form.WebhookFormat)
	}
	_, rules := o.Store.ListFilterRules()
	return errors.Join(err, rules)
}

func TestAnOlderDatabaseIsBroughtUpToDateAsItIsOpened(t *testing.T) { // ORG-AC30, E14
	t.Parallel()
	w := newWorld(t, nil, "acme")
	w.marks("acme", "a1")
	w.later(2 * idle)
	w.CloseIdle()
	w.raw("acme", older...)
	if err := w.use("acme", upToDate); err != nil {
		t.Errorf("E14 an older one is not brought up to date: %v", err)
	}
	if got := w.has("acme"); got != "a1 new" {
		t.Errorf("E14 it holds %q, want what it held too", got)
	}
}

// TestEachIsDoneWithEveryOrganization: with few that may be open, one that is older, one
// that can't be opened, and one that fails.
func TestEachIsDoneWithEveryOrganization(t *testing.T) { // ORG-AC30, E14, E12
	t.Parallel()
	w := newWorld(t, func(o *orgs.Options) { o.Limits.Open = 2 }, "acme", "boxworks", "cargo", "dredge", "elm")
	w.raw("boxworks", "PRAGMA application_id = 7")
	w.raw("cargo", older...)
	mine := errors.New("mine")
	var seen []string
	err := w.Each(context.Background(), func(o *orgs.Org) error {
		seen = append(seen, o.ID)
		// No other is being closed but the one that made room for this.
		if open, _ := w.Count(); open > 3 {
			t.Errorf("E12 while each is asked %d are open, want 2 at most and one that is being closed", open)
		}
		w.comesDownTo("while each is asked", 2)
		if o.ID == "acme" {
			return mine
		}
		return upToDate(o)
	})
	slices.Sort(seen)
	if got := strings.Join(seen, " "); got != "acme cargo dredge elm" {
		t.Errorf("E14 it is done with %q, want every one that can be opened, once", got)
	}
	if err == nil || !errors.Is(err, mine) || !strings.Contains(err.Error(), "acme") || !strings.Contains(err.Error(), "boxworks") {
		t.Errorf("E14 the error is %v, want what went wrong, with the names of both", err)
	}
	for _, well := range []string{"cargo", "dredge", "elm"} {
		if err != nil && strings.Contains(err.Error(), well) {
			t.Errorf("E14 the error names %s, which is well: %v", well, err)
		}
	}
}

func TestEachIsDoneWithNobodyWhenNobodyIsKnown(t *testing.T) { // ORG-AC30, E15
	t.Parallel()
	mine := errors.New("the main database can't be read")
	w := newWorld(t, func(o *orgs.Options) { o.IDs = func() ([]string, error) { return nil, mine } }, "acme")
	if err := w.Each(context.Background(), func(*orgs.Org) error { t.Error("E15 it is done with one"); return nil }); !errors.Is(err, mine) {
		t.Errorf("E15 the error is %v, want why nobody is known", err)
	}
}

func TestEachGoesNoFurtherOnceItIsOver(t *testing.T) { // ORG-AC30
	t.Parallel()
	w := newWorld(t, nil, "acme", "boxworks", "cargo")
	ctx, over := context.WithCancel(context.Background())
	defer over()
	n := 0
	err := w.Each(ctx, func(*orgs.Org) error { n++; over(); return nil })
	if n != 1 || !errors.Is(err, context.Canceled) {
		t.Errorf("ORG-AC30 over with the first, it was done with %d and says %v; want 1, and that it was over", n, err)
	}
}

func TestADatabaseIsMadeOnce(t *testing.T) { // ORG-AC30
	t.Parallel()
	w := newWorld(t, nil)
	if err := w.use("acme", func(*orgs.Org) error { t.Error("ORG-AC30 it is used"); return nil }); err == nil {
		t.Error("ORG-AC30 one that was never made is no error")
	}
	w.must(w.Make("acme"))
	w.marks("acme", "a1")
	w.must(w.Make("acme")) // while it is open
	w.later(2 * idle)
	w.CloseIdle()
	w.must(w.Make("acme"))
	if got := w.has("acme"); got != "a1" {
		t.Errorf("ORG-AC30 made again it holds %q, want what it held", got)
	}
}

// TestOnlyItsOwnerReadsADatabase: no file or folder of an organization is for anybody else
// on that computer, whatever mask the program was started with.
func TestOnlyItsOwnerReadsADatabase(t *testing.T) { // ORG-AC29, L1
	t.Parallel()
	if !ownprocess.Is(t) { // the mask is one for the whole process
		return
	}
	before := syscall.Umask(0)
	defer syscall.Umask(before)
	w := newWorld(t, nil, "acme")
	seen := 0
	w.must(w.use("acme", func(o *orgs.Org) error {
		if err := mark(o, "a1"); err != nil {
			return err
		}
		return filepath.WalkDir(w.dir, func(path string, d fs.DirEntry, err error) error {
			if err != nil || path == w.dir {
				return err
			}
			info, err := d.Info()
			if err != nil {
				return err
			}
			seen++
			if info.Mode().Perm()&0o077 != 0 {
				t.Errorf("L1 %s has the rights %v, want none for others", filepath.Base(path), info.Mode())
			}
			return nil
		})
	}))
	if seen < 4 {
		t.Errorf("only %d files were looked at, want the folder, the database and what is beside it", seen)
	}
}
