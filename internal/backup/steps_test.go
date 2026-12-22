package backup

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/sqlfile"
	"github.com/barancezayirli/formward/internal/store"
)

// aRunningRestore is what whoever writes into a restored file is told before the
// restore is finished.
const aRunningRestore = "A restore is running. Wait and try again."

// writers begin writes while a restore is under way: the server, a command that had
// the data file open before, and one that starts at that moment.
type writers struct {
	t      *testing.T
	live   *store.Store
	beside *store.Store
	path   string
	begun  []*late
	steps  []string
	starts map[string]*late // by the step, what a command wrote that started there
}

// kinds are the ways the server is written to by a stranger or an owner: a statement
// by itself, one in a transaction, one with several, and one that is asked for a row.
var kinds = []func(s *store.Store, id string) error{
	func(s *store.Store, id string) error { return s.CreateForm(store.Form{ID: id, Name: id}) },
	func(s *store.Store, id string) error {
		return s.CreateSubmission(store.Submission{ID: id, FormID: "both", RawData: `{}`})
	},
	func(s *store.Store, id string) error {
		return s.CreateHeldSubmission(store.Submission{ID: id, FormID: "both", RawData: `{}`}, 8, 6,
			[]store.SpamSignal{{Check: "markup", Field: "message", Match: "[url=", Weight: 6}})
	},
	func(s *store.Store, id string) error {
		_, _, err := s.CreateEntry(store.WaitlistEntry{ID: id, WaitlistID: "both", Email: id + "@example.com"})
		return err
	},
}

// at begins one write of each at a step.
func (w *writers) at(step string) {
	n := len(w.steps)
	w.steps = append(w.steps, step)
	write := kinds[n%len(kinds)]
	started := begin("a command that starts", fmt.Sprint("starts-", n), w.beside.DB(), func(id string) error {
		s, err := store.Open(w.path)
		if err != nil {
			return err
		}
		return errors.Join(s.CreateForm(store.Form{ID: id, Name: id}), s.Close())
	})
	w.starts[step] = started
	w.begun = append(w.begun, started,
		begin("the server", fmt.Sprint("server-", n), w.live.DB(), func(id string) error { return write(w.live, id) }),
		form("a command", fmt.Sprint("command-", n), w.beside))
}

// kept is how often a write is in the data that is served now.
func (w *writers) kept(id string) (n int) {
	w.t.Helper()
	if err := w.live.DB().QueryRow("SELECT (SELECT count(*) FROM forms WHERE id = ?1) + (SELECT count(*) FROM submissions WHERE id = ?1) + "+
		"(SELECT count(*) FROM waitlist_entries WHERE id = ?1)", id).Scan(&n); err != nil {
		w.t.Fatal(err)
	}
	return n
}

// writeAtEveryStep runs one restore to an end, with writes that begin at each of its
// steps: when it has the turn to write, when the server has let go of the file, after
// each file it moves or removes, and when a file is opened. stall is how long two of
// the steps take. It replaces rename and remove, so its test must not be parallel.
func writeAtEveryStep(t *testing.T, end string, stall time.Duration) {
	live, dbPath, upload := restoreFixture(t)
	defer live.Close()
	uploaded, err := store.Open(upload)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []*store.Store{live, uploaded} { // so that nothing but the restore can refuse a write
		if err := errors.Join(s.CreateForm(store.Form{ID: "both", Name: "Both"}), s.CreateWaitlist(store.Waitlist{ID: "both", Name: "Both"})); err != nil {
			t.Fatal(err)
		}
	}
	if err := uploaded.Close(); err != nil {
		t.Fatal(err)
	}
	beside, err := store.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer beside.Close()
	w := &writers{t: t, live: live, beside: beside, path: dbPath, starts: map[string]*late{}}

	// What a stranger's program would see: can anyone write? It asks once.
	probe, err := sql.Open("sqlite", sqlfile.Address(dbPath, "mode=rw&_txlock=immediate"))
	if err != nil {
		t.Fatal(err)
	}
	defer probe.Close()
	probe.SetMaxOpenConns(1)
	if err := probe.Ping(); err != nil {
		t.Fatal(err)
	}
	const letGo, opening = "the server has let go of the file", "the restored file is opened"
	s := &steppedStore{Store: live, path: dbPath}
	s.onAsk = func(n int) {
		if n == 1 {
			if end == CannotBeMoved {
				if err := os.Remove(upload); err != nil {
					t.Fatal(err)
				}
			}
			return
		}
		if turn, err := probe.Begin(); err == nil { // it has no turn yet: what is done now came before it
			if err := turn.Rollback(); err != nil {
				t.Fatal(err)
			}
			return
		}
		w.at(fmt.Sprint("the restore has its turn, ", n))
	}
	s.onClosed = func() {
		w.at(letGo)
		time.Sleep(stall)
	}
	s.onOpen = func(n int) error {
		w.at(fmt.Sprint(opening, ", ", n))
		if n == 1 {
			time.Sleep(stall)
			if end == CannotBeOpen {
				return errors.New(CannotBeOpen)
			}
		}
		return nil
	}
	realRename, realRemove := rename, remove
	defer func() { rename, remove = realRename, realRemove }()
	rename = func(from, to string) error {
		err := realRename(from, to)
		if err == nil {
			w.at(fmt.Sprintf("%s is %s", filepath.Base(from), filepath.Base(to)))
		}
		return err
	}
	remove = func(name string) error {
		err := realRemove(name)
		if err == nil {
			w.at(filepath.Base(name) + " is removed")
		}
		return err
	}

	if err := Import(s, upload, dbPath); (err == nil) != (end == Works) || err != nil && !errors.Is(err, ErrRolledBack) {
		t.Fatalf("the restore ended with %v", err)
	}
	if len(w.steps) < 4 {
		t.Fatalf("writes began only at %q, so this looks in the wrong place", w.steps)
	}
	said := 0
	for _, l := range w.begun {
		var n int
		if _, err := fmt.Sscanf(l.id[strings.LastIndex(l.id, "-")+1:], "%d", &n); err != nil {
			t.Fatal(err)
		}
		err, kept := l.answer(t), w.kept(l.id)
		if err == nil && kept != 1 {
			t.Errorf("F3 %s wrote when %q: it was told that this is done, and it is not in the data", l.who, w.steps[n])
		}
		if err != nil && kept != 0 {
			t.Errorf("F3 %s wrote when %q: it was told %q, and it is in the data", l.who, w.steps[n], err)
		}
		if err == nil {
			said++
		}
	}
	t.Logf("%d steps, %d writes, %d of them done", len(w.steps), len(w.begun), said)
	if end != CannotBeMoved { // the restored file has the name, and is not in service yet
		if err := w.starts[opening+", 1"].answer(t); err == nil || !strings.Contains(err.Error(), aRunningRestore) {
			t.Errorf("F3 a command that wrote into the restored file before the restore was finished was told %v, want %q", err, aRunningRestore)
		}
	}
	// It is over, so everyone writes again.
	after := map[string]error{"server": live.CreateForm(store.Form{ID: "after-server", Name: "after"})}
	started, err := store.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	after["command"] = errors.Join(started.CreateForm(store.Form{ID: "after-command", Name: "after"}), started.Close())
	for who, err := range after {
		if err != nil || w.kept("after-"+who) != 1 {
			t.Errorf("F3 after the restore the %s wrote and was told %v, and %d are in the data", who, err, w.kept("after-"+who))
		}
	}
	has := "f1"
	if end == Works {
		has = "f2"
	}
	if w.kept(has) != 1 {
		t.Errorf("the data does not hold %q", has)
	}
	if left, err := filepath.Glob(dbPath + rollbackSuffix + "*"); err != nil || len(left) != 0 {
		t.Errorf("the restore left %q, %v", left, err)
	}
}

// TestAWriteBegunAtAnyStep is F3: whoever writes while a restore is under way, at
// whichever step and however the restore ends, is told that it is done only when it is
// in the data that is served afterwards.
func TestAWriteBegunAtAnyStep(t *testing.T) {
	for _, end := range []string{Works, CannotBeMoved, CannotBeOpen} {
		t.Run(end, func(t *testing.T) { writeAtEveryStep(t, end, 0) })
	}
}

// TestSlow_AWriteBegunAtAnyStepOfASlowRestore is the same with a restore that takes
// longer than the 5 seconds it waits for its turn.
func TestSlow_AWriteBegunAtAnyStepOfASlowRestore(t *testing.T) {
	for _, end := range []string{Works, CannotBeOpen} {
		t.Run(end, func(t *testing.T) { writeAtEveryStep(t, end, 6*time.Second) })
	}
}

// TestAnUploadIsBroughtUpToDateBeforeAnythingMoves is F3: a backup of an older
// version has all it needs before it takes the data's name, so that nothing has to
// write into it while nobody may.
func TestAnUploadIsBroughtUpToDateBeforeAnythingMoves(t *testing.T) {
	t.Parallel()
	change := func(t *testing.T, path string, all ...string) {
		t.Helper()
		db, err := sql.Open("sqlite", path)
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		for _, one := range all {
			if _, err := db.Exec(one); err != nil {
				t.Fatalf("%s: %v", one, err)
			}
		}
	}
	const missing = "idx_submissions_held"
	t.Run("an older one", func(t *testing.T) {
		t.Parallel()
		live, dbPath, upload := restoreFixture(t)
		defer live.Close()
		change(t, upload, "DROP INDEX "+missing)
		looked := false
		s := &steppedStore{Store: live, onOpen: func(int) error {
			looked = true
			db, err := sql.Open("sqlite", sqlfile.Address(dbPath, "mode=ro"))
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			var n int
			if err := db.QueryRow("SELECT count(*) FROM sqlite_master WHERE name = ?", missing).Scan(&n); err != nil {
				t.Fatal(err)
			}
			if n != 1 {
				t.Errorf("F3 the restored file has the data's name and is not up to date")
			}
			return nil
		}}
		if err := Import(s, upload, dbPath); err != nil {
			t.Fatal(err)
		}
		if !looked {
			t.Fatal("nothing was opened, so this tests nothing")
		}
	})
	t.Run("one that cannot be", func(t *testing.T) {
		t.Parallel()
		live, dbPath, upload := restoreFixture(t)
		defer live.Close()
		change(t, upload, "DROP INDEX "+missing, "CREATE TABLE "+missing+" (x)")
		closed := false
		s := &steppedStore{Store: live, path: dbPath, onClosed: func() { closed = true }}
		err := Import(s, upload, dbPath)
		if !errors.Is(err, ErrRejected) || errors.Is(err, ErrNotAttempted) || errors.Is(err, ErrRolledBack) {
			t.Errorf("F3 the restore ended with %v, want the file refused", err)
		}
		if closed {
			t.Error("F3 the server had let go of its data by then")
		}
		if got := formNames(t, live); !slices.Equal(got, []string{"Original"}) {
			t.Errorf("the data holds %q", got)
		}
	})
}
