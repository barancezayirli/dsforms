package hosted

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/orgs"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// The "Data" tab of an organization (T28 of phase 3), against the pages alone: what it says while
// a file is made, when it is there and when it failed. How one is made is in export_made_test.go.

// filing is Acme with Ada signed in, whose files say "all of Acme 1", "all of Acme 2" and so on.
type filing struct {
	*team
	dir  string
	came chan struct{} // a file is begun
	goes chan error    // nil has it written
	n    int
}

func newFiling(t *testing.T) *filing {
	t.Helper()
	o := &filing{team: newTeam(t), dir: t.TempDir(), came: make(chan struct{}, 1), goes: make(chan error, 1)}
	o.clock.Store(time.Date(2031, time.December, 21, 10, 0, 0, 0, time.UTC).UnixNano())
	o.must(os.MkdirAll(filepath.Join(o.dir, "orgs"), 0o700))
	own, err := store.OpenWork(filepath.Join(o.dir, "orgs", o.id+".db"))
	o.must(err)
	o.must(own.Close())
	all := orgs.New(orgs.Options{Dir: o.dir, Limits: orgs.Limits{Open: 2, Idle: time.Hour, Connections: 2}, Now: o.now, Work: o.work,
		IDs: func() (ids []string, err error) {
			made, err := o.main.Organizations()
			for _, one := range made {
				ids = append(ids, one.ID)
			}
			return ids, err
		}})
	t.Cleanup(func() { all.Close() })
	o.exports = NewExports(ExportOptions{Main: o.main.Main, Orgs: all, Work: o.work, Dir: o.dir, Accounts: o.a,
		TakeOut: func(_ context.Context, w io.Writer, _ *service.Main, _ string, _ *store.Store) error {
			o.came <- struct{}{}
			if err := <-o.goes; err != nil {
				return err
			}
			o.n++
			_, err := fmt.Fprint(w, "all of Acme ", o.n)
			return err
		}})
	o.as(o.ada)
	return o
}

// gets asks for an address while a file may be under way, and gives the answer.
func (o *filing) gets(path string) *httptest.ResponseRecorder {
	return o.sends("203.0.113.1", "GET", o.at(path), nil)
}

// tab is what somebody reads on the tab.
func (o *filing) tab() string {
	o.t.Helper()
	w := o.gets("/organization/data")
	if w.Code != http.StatusOK {
		o.t.Errorf("PAY-AC33 the tab is answered %d", w.Code)
	}
	return seen(w.Body.String())
}

func (o *filing) reads(when string, want ...string) {
	o.t.Helper()
	says := o.tab()
	for _, words := range want {
		if without, not := strings.CutPrefix(words, "not "); strings.Contains(says, without) == not {
			o.t.Errorf("PAY-AC33 %s the tab reads %q, want %s", when, says, words)
		}
	}
}

// asks presses the button that prepares a file, and waits until that is begun.
func (o *filing) asks() {
	o.t.Helper()
	w := o.sends("203.0.113.1", "POST", o.at("/organization/data"), nothing)
	if to := w.Header().Get("Location"); w.Code != http.StatusSeeOther || to != o.at("/organization/data") {
		o.t.Fatalf("PAY-AC33 whoever asks for a file is answered %d to %q", w.Code, to)
	}
	support.Within(o.t, support.Hangs, o.came, "a file to be begun")
}

// makes is asks, and then the end of that file.
func (o *filing) makes(ends error) {
	o.t.Helper()
	o.asks()
	o.goes <- ends
	o.settled()
}

// settled waits until what was begun is done.
func (o *filing) settled() {
	o.t.Helper()
	ctx, done := context.WithTimeout(context.Background(), support.Hangs)
	defer done()
	if left := o.work.Wait(ctx); len(left) > 0 {
		o.t.Fatalf("still under way: %v", left)
	}
}

// leadsToTheTab fails unless the address of the file does, with nothing of a file in the answer.
func (o *filing) leadsToTheTab(when string) {
	o.t.Helper()
	w := o.gets("/organization/data/file")
	if to := w.Header().Get("Location"); w.Code != http.StatusSeeOther || to != o.at("/organization/data") || strings.Contains(w.Body.String(), "all of") {
		o.t.Errorf("PAY-AC35 %s the address of the file is answered %d to %q", when, w.Code, to)
	}
}

func TestTheDataTabSaysHowItStandsWithTheFile(t *testing.T) { // PAY-AC33, PAY-AC35
	t.Parallel()
	const stopped = "The export stopped halfway."
	o := newFiling(t)
	o.reads("before anybody asked", "Acme", "You are the owner.", "Prepare the export", "not Download", "not Preparing", "not "+stopped)
	o.leadsToTheTab("before anybody asked")

	o.asks()
	o.reads("while it is made", "Preparing. We email ada@people.example when it is ready. You can leave this page.", "not Prepare", "not Download", "not "+stopped)
	o.leadsToTheTab("while it is made")
	o.goes <- errors.New("a page is damaged")
	o.settled()
	o.reads("after it failed", stopped, "Try again", "not Preparing", "not Download", "not damaged")
	o.leadsToTheTab("after it failed")

	o.makes(nil)
	o.reads("once it is there", "acme-2031-12-21.zip", "13 B, until December 28", "Prepare a new one", "Download", "not "+stopped, "not Preparing")
	w := o.gets("/organization/data/file")
	if w.Code != http.StatusOK || w.Body.String() != "all of Acme 1" {
		t.Errorf("PAY-AC33 the file is answered %d %q", w.Code, w.Body.String())
	}
	for header, want := range map[string]string{"Content-Type": "application/zip", "Cache-Control": "no-store", "Content-Disposition": "attachment; filename=acme-2031-12-21.zip"} {
		if got := w.Header().Get(header); got != want {
			t.Errorf("PAY-AC35 the file comes with %s %q, want %q", header, got, want)
		}
	}

	o.asks()
	o.reads("while the next is made", "Preparing.", "acme-2031-12-21.zip", "Download")
	o.goes <- errors.New("a page is damaged")
	o.settled()
	o.reads("after the next one failed", stopped, "acme-2031-12-21.zip", "Download")

	o.must(o.main.SetRole(o.id, o.mia.ID, service.Owner, o.ada.ID))
	o.reads("with two owners", "You are an owner.")
	o.must(os.RemoveAll(filepath.Join(o.dir, "exports")))
	o.leadsToTheTab("once it is gone from the disk")
	o.reads("once it is gone from the disk", "not Download", "not .zip")
}

// TestTheTabPromisesNoEmailThatDoesNotCome: whoever asked may not have the file any more, or there
// is no mail server. They are not named either.
func TestTheTabPromisesNoEmailThatDoesNotCome(t *testing.T) { // PAY-AC33, PAY-AC35, PAY-AC39, review 3
	t.Parallel()
	for what, tt := range map[string]struct {
		change   func(o *filing) error
		promised bool
	}{
		"an owner still":          {func(*filing) error { return nil }, true},
		"an admin now":            {func(o *filing) error { return o.main.SetRole(o.id, o.mia.ID, service.Admin, o.ada.ID) }, false},
		"out of it":               {func(o *filing) error { return o.main.RemoveMember(o.id, o.mia.ID, o.ada.ID) }, false},
		"their account is gone":   {func(o *filing) error { return o.leaves(o.mia) }, false},
		"there is no mail server": {func(o *filing) error { o.a.Mailer = nil; return nil }, false},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			o := newFiling(t)
			o.must(o.main.SetRole(o.id, o.mia.ID, service.Owner, o.ada.ID))
			o.as(o.mia)
			o.asks()
			o.must(tt.change(o))
			o.as(o.ada)
			want := []string{"Preparing. You can leave this page.", "not We email", "not mia@people.example"}
			if tt.promised {
				want = []string{"Preparing. We email Mia@people.example when it is ready."}
			}
			o.reads(what, want...)
			o.goes <- nil
			o.settled()
			if sent := o.mails() > 0; sent != tt.promised {
				t.Errorf("PAY-AC33 %s: an email went out: %v, and the tab promised one: %v", what, sent, tt.promised)
			}
		})
	}
}

// leaves is somebody deleting their account.
func (o *filing) leaves(u access.User) error {
	u, err := o.main.Main.CheckPassword(u.Username, theirPassword)
	if err != nil {
		return err
	}
	return o.main.Main.DeleteAccount(u)
}

// TestAFileThatCanNotBeReadIsNotSaidToBeGone: the tab and the address of the file say that
// something went wrong, and not where the file is.
func TestAFileThatCanNotBeReadIsNotSaidToBeGone(t *testing.T) { // PAY-AC35, E15
	t.Parallel()
	o := newFiling(t)
	o.makes(nil)
	is := func(what, path string) {
		t.Helper()
		w := o.gets(path)
		if w.Code != http.StatusInternalServerError || strings.Contains(w.Body.String(), "exports") || strings.Contains(w.Body.String(), ".zip") {
			t.Errorf("E15 with %s %s is answered %d %q", what, path, w.Code, seen(w.Body.String()))
		}
	}
	exports := filepath.Join(o.dir, "exports")
	o.must(os.Rename(exports, exports+".away"))
	o.must(os.Symlink(exports, exports)) // it leads to itself, so nothing can be read there
	is("a folder that can't be read", "/organization/data")
	is("a folder that can't be read", "/organization/data/file")
	o.must(os.Remove(exports))
	o.must(os.Rename(exports+".away", exports))
	if os.Geteuid() != 0 { // root reads every file
		all, err := filepath.Glob(filepath.Join(exports, "*.zip"))
		o.must(err)
		o.must(os.Chmod(all[0], 0))
		is("a file that can't be read", "/organization/data/file")
		o.must(os.Chmod(all[0], 0o600))
	}
	if w := o.gets("/organization/data/file"); w.Body.String() != "all of Acme 1" {
		t.Errorf("PAY-AC35 once it can be read the file is answered %d %q", w.Code, w.Body.String())
	}
}

// TestTheTabNeverHidesAFileInTrouble: with any question of the main database refused, the tab and
// the file are whole or say that something went wrong. A file that somebody asks for then is made,
// or they are told that it isn't.
func TestTheTabNeverHidesAFileInTrouble(t *testing.T) { // PAY-AC33, E15
	t.Parallel()
	for path, want := range map[string]string{"/organization/data": "acme-2031-12-21.zip", "/organization/data/file": "all of Acme 1"} {
		t.Run("GET "+path, func(t *testing.T) {
			t.Parallel()
			o := newFiling(t)
			o.makes(nil)
			var w *httptest.ResponseRecorder
			dbfail.Watch(t, o.main.DB()).EachAloneOf(t, 0, 1, func() { w = o.gets(path) }, func(refused string) {
				if body := w.Body.String(); w.Code != http.StatusInternalServerError && (w.Code != http.StatusOK || !strings.Contains(body, want)) {
					t.Errorf("E15 %s it is answered %d %q", refused, w.Code, seen(body))
				}
			})
		})
	}
	t.Run("POST /organization/data", func(t *testing.T) {
		t.Parallel()
		o := newFiling(t)
		o.makes(nil)
		q := dbfail.Watch(t, o.main.DB())
		var w *httptest.ResponseRecorder
		q.EachAloneOf(t, 0, 1, func() {
			w = o.sends("203.0.113.1", "POST", o.at("/organization/data"), nothing)
		}, func(refused string) {
			q.Unwatched(func() {
				is, err := o.exports.Of(o.id)
				o.must(err)
				if told := w.Code == http.StatusSeeOther; told != (is.Making != nil) || !told && w.Code != http.StatusInternalServerError {
					t.Errorf("PAY-AC33 %s whoever asks for a file is answered %d, and one is made: %v", refused, w.Code, is.Making != nil)
				}
				if is.Making != nil {
					support.Within(t, support.Hangs, o.came, "the file that was asked for "+refused+" to be begun")
					o.goes <- nil
				}
				o.settled()
				if got, want := o.gets("/organization/data/file").Body.String(), fmt.Sprint("all of Acme ", o.n); got != want {
					t.Errorf("PAY-AC33 %s the file is %q, want %q", refused, got, want)
				}
			})
		})
	})
}
