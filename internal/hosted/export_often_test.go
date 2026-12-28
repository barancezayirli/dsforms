package hosted

import (
	"context"
	"errors"
	"net/http"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// How often "Export everything" can be asked for (phase 3 end, P1): five files at once for each
// organization and each person, and one more every five hours. The driver is in export_page_test.go.

// tooOften is what a page says of anything that was asked for too often, as of invites and links.
var tooOften = regexp.MustCompile(`Too many [a-z ]+\. Try again later\.`)

const (
	filesAtOnce = 5
	nextFile    = 5 * time.Hour
)

// another is one more organization of somebody, with a database of its own.
func (o *filing) another(who access.User, name string) string {
	o.t.Helper()
	_, err := o.main.DB().Exec("UPDATE organizations SET made_by = ''") // or a second one can't be free
	o.must(err)
	made, err := o.main.CreateOrganization(name, who.ID)
	o.must(err)
	own, err := store.OpenWork(filepath.Join(o.dir, "orgs", made.ID+".db"))
	o.must(err)
	o.must(own.Close())
	return made.ID
}

// ends lets each file that was begun end so, until none is under way, and says how many there were.
func (o *filing) ends(how error) (files int) {
	o.t.Helper()
	ctx, stop := context.WithTimeout(context.Background(), support.Hangs)
	defer stop()
	left := make(chan map[string]int, 1)
	go func() { left <- o.work.Wait(ctx) }()
	for {
		select {
		case <-o.came:
			files++
			o.goes <- how
		case still := <-left:
			if len(still) > 0 {
				o.t.Fatalf("still under way: %v", still)
			}
			return files
		}
	}
}

// presses is the button of an organization, by whoever is signed in, and what they then read.
func (o *filing) presses(id string) (says string) {
	o.t.Helper()
	w := o.sends("203.0.113.1", "POST", "/o/"+id+"/admin/organization/data", nothing)
	said := seen(w.Body.String())
	if to := w.Header().Get("Location"); w.Code == http.StatusSeeOther {
		for _, c := range w.Result().Cookies() { // what is said once
			o.jar[c.Name] = c.Value
			defer delete(o.jar, c.Name)
		}
		said = seen(o.sends("203.0.113.1", "GET", to, nil).Body.String())
	}
	return said
}

// gives fails unless a press of an organization has a file made and told of, or neither of the two.
func (o *filing) gives(what, id string, want bool) {
	o.t.Helper()
	letters := o.lettersOf()
	says := o.presses(id)
	files, emails := o.ends(nil), o.lettersOf()-letters
	n := 0
	if want {
		n = 1
	}
	if files != n || emails != n {
		o.t.Errorf("PAY-AC33 %s a press makes %d files and sends %d emails, want %d of each", what, files, emails, n)
	}
	if told := tooOften.MatchString(says); told == want {
		o.t.Errorf("PAY-AC33 %s it is said that it was asked for too often: %v, want %v. The page reads %q", what, told, !want, says)
	}
}

func (o *filing) lettersOf() int {
	o.letters.mu.Lock()
	defer o.letters.mu.Unlock()
	return len(o.letters.all)
}

// givesAll is gives for as many presses, one after the other.
func (o *filing) givesAll(what, id string, times int) {
	o.t.Helper()
	for range times {
		o.gives(what, id, true)
	}
}

// TestAnExportIsMadeSoOften: beyond it nothing is made and nothing is sent, and the file that is there
// stays. Each five hours there is one more.
func TestAnExportIsMadeSoOften(t *testing.T) { // PAY-AC33, PAY-AC35, phase 3 end P1
	t.Parallel()
	o := newFiling(t)
	o.givesAll("at first", o.id, filesAtOnce)
	for range 3 {
		o.gives("after five of them", o.id, false)
	}
	if w := o.gets("/organization/data/file"); w.Code != http.StatusOK || w.Body.String() != "all of Acme 5" {
		t.Errorf("PAY-AC33 the file that was there is answered %d %q", w.Code, w.Body)
	}
	o.reads("after a press that made nothing", "Download", ".zip", "not Preparing", "not The export stopped halfway.")
	o.later(nextFile - time.Minute)
	o.gives("a minute before five hours are over", o.id, false)
	o.later(2 * time.Minute)
	o.gives("after five hours", o.id, true)
	o.gives("after that one", o.id, false)
	o.later(3 * nextFile)
	o.givesAll("after fifteen hours", o.id, 3)
	o.gives("after those", o.id, false)
}

// TestTheExportsOfAnOrganizationAndOfAPersonAreCounted, each for itself: another owner has no more of the
// same organization, and one person no more by a second one.
func TestTheExportsOfAnOrganizationAndOfAPersonAreCounted(t *testing.T) { // PAY-AC33, phase 3 end P1
	t.Parallel()
	t.Run("two owners of one", func(t *testing.T) {
		t.Parallel()
		o := newFiling(t)
		o.must(o.main.SetRole(o.id, o.mia.ID, service.Owner, o.ada.ID))
		hers := o.another(o.mia, "Boxworks")
		o.givesAll("by Ada", o.id, 3)
		o.as(o.mia)
		o.givesAll("by Mia", o.id, 2)
		o.gives("by Mia, after five of both", o.id, false)
		// What was refused took nothing off what she has herself.
		o.givesAll("by Mia, of her own organization", hers, 3)
		o.gives("by Mia, after five of her own", hers, false)
	})
	t.Run("two organizations of one person", func(t *testing.T) {
		t.Parallel()
		o := newFiling(t)
		o.must(o.main.SetRole(o.id, o.mia.ID, service.Owner, o.ada.ID))
		second := o.another(o.ada, "Boxworks")
		o.givesAll("of Acme", o.id, 3)
		o.givesAll("of Boxworks", second, 2)
		o.gives("of Boxworks, after five of both", second, false)
		o.gives("of Acme, after five of both", o.id, false)
		o.as(o.mia) // and what Ada had doesn't stop another owner
		o.givesAll("of Acme, by Mia", o.id, 2)
	})
}

// TestAnExportThatFailsTakesNoTry: no email went out for it. Neither does a press while one is made.
func TestAnExportThatFailsTakesNoTry(t *testing.T) { // PAY-AC33, phase 3 end P1
	t.Parallel()
	o := newFiling(t)
	for n := range 2 * filesAtOnce {
		if says := o.presses(o.id); tooOften.MatchString(says) {
			t.Errorf("PAY-AC33 after %d that failed the page reads %q", n, says)
		}
		if files := o.ends(errors.New("a page is damaged")); files != 1 {
			t.Fatalf("PAY-AC33 after %d that failed a press begins %d files, want one", n, files)
		}
	}
	o.reads("after ten that failed", "The export stopped halfway.", "Try again")
	for range 2 * filesAtOnce { // somebody who presses as long as nothing comes
		if says := o.presses(o.id); tooOften.MatchString(says) || !strings.Contains(says, "Preparing.") {
			t.Errorf("PAY-AC33 while one is made the page reads %q", says)
		}
	}
	if files := o.ends(nil); files != 1 {
		t.Errorf("PAY-AC33 ten presses while one is made begin %d files, want one", files)
	}
	o.givesAll("after those", o.id, filesAtOnce-1)
	o.gives("after five that are whole", o.id, false)
}

// TestTwoPressesAtOnceHaveOneTry where one is left: it is taken before the work begins.
func TestTwoPressesAtOnceHaveOneTry(t *testing.T) { // PAY-AC33, phase 3 end P1
	t.Parallel()
	o := newFiling(t)
	second := o.another(o.ada, "Boxworks")
	o.givesAll("at first", o.id, filesAtOnce-1)
	letters := o.lettersOf()
	var both sync.WaitGroup
	for _, id := range []string{o.id, second} {
		both.Go(func() { o.sends("203.0.113.1", "POST", "/o/"+id+"/admin/organization/data", nothing) })
	}
	both.Wait()
	if files, emails := o.ends(nil), o.lettersOf()-letters; files != 1 || emails != 1 {
		t.Errorf("PAY-AC33 two presses at once with one try left make %d files and send %d emails, want one", files, emails)
	}
}

// TestTheExportsOfOthersAreTheirOwn: an organization at its limit changes nothing for another person's.
func TestTheExportsOfOthersAreTheirOwn(t *testing.T) { // PAY-AC33, phase 3 end P1
	t.Parallel()
	o := newFiling(t)
	hers := o.another(o.mia, "Boxworks")
	o.givesAll("of Acme", o.id, filesAtOnce)
	o.gives("of Acme, after five", o.id, false)
	o.as(o.mia)
	o.givesAll("of Boxworks", hers, filesAtOnce)
}

// TestAnExportWhoseOrganizationIsDeletedLeavesNoCount: however the file ends, nothing is kept of its try, or
// it would be there until the program starts anew.
func TestAnExportWhoseOrganizationIsDeletedLeavesNoCount(t *testing.T) { // PAY-AC33, PAY-AC36, phase 3 end P1
	t.Parallel()
	counts := func(o *filing) int {
		o.exports.mu.Lock()
		defer o.exports.mu.Unlock()
		return len(o.exports.back)
	}
	isWritten := func(how error) func(o *filing) (ends func()) {
		return func(o *filing) func() {
			o.asks()
			return func() { o.goes <- how }
		}
	}
	for what, begins := range map[string]func(o *filing) (ends func()){
		"while it is written":               isWritten(nil),
		"while it is written, and it fails": isWritten(errors.New("a page is damaged")),
		"while it waits for its turn": func(o *filing) func() {
			for range exportsAtOnce {
				o.exports.turns.Take(o.work.Stopping())
			}
			o.presses(o.id)
			return func() {
				for range exportsAtOnce {
					o.exports.turns.Give()
				}
			}
		},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			o := newFiling(t)
			ends := begins(o)
			if n := counts(o); n != 1 {
				t.Fatalf("while one is made %d are counted, so this tests nothing", n)
			}
			o.must(o.main.DeleteOrganization(o.id, "Acme", o.ada.ID))
			o.must(o.exports.Drop(o.id))
			o.must(o.main.OrganizationGone(o.id))
			ends()
			o.settled()
			if n := counts(o); n != 0 {
				t.Errorf("PAY-AC33 deleted %s, its organization leaves %d counts, want none", what, n)
			}
		})
	}
}
