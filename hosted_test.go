package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/auth"
	"github.com/barancezayirli/formward/internal/config"
	"github.com/barancezayirli/formward/internal/orgs"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/screen"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/underway"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// The driver of the tests of the hosted service (T5 of phase 2): its front door over a
// folder with two organizations. What is expected comes from the spec
// (planning/specs/organizations.md), the design (planning/designs/phase-2-organizations.md)
// and the epic's T5; where the words are "as today", from the program of an install.

// theirPassphrase is everybody's.
const theirPassphrase = "a long passphrase"

// two is what the folder holds. Every word of Acme's data has zz-acme in it, every one of
// Boxworks' zz-box, and what belongs to one is called as what belongs to the other.
type two struct {
	acme, box string            // the ids of the organizations
	ada       access.User       // owns Acme
	ben       access.User       // owns Boxworks
	mia       access.User       // a member of both
	jon       access.User       // is in none
	rules     map[string]string // of each organization, the id of its rule
	letters   map[string]string // the id of the email to its waitlist
}

// hosted is the service, on a clock the test moves.
type hosted struct {
	*door
	two
	t     *testing.T
	dir   string // HOSTED_DIR
	site  string // BASE_URL
	main  *service.Main
	work  *underway.Work
	clock atomic.Int64
	asked atomic.Int64 // how often an agent has
	came  atomic.Int64 // how many browsers have (hosted_browser_test.go)
}

// markOf is the word in everything an organization holds.
func (o two) markOf(id string) string {
	if id == o.acme {
		return "zz-acme"
	}
	return "zz-box"
}

// rootOf is what stands before /admin in the addresses of an organization.
func rootOf(id string) string { return "/o/" + id }

// The one folder that every test gets a copy of: a passphrase takes long to keep.
var made struct {
	sync.Mutex
	dir string
	two
}

// runBySomebody are the settings that the service doesn't start without, beside those of an install. Who runs it and who
// helps are made up, and so is each place.
func runBySomebody(dir string) config.Hosted {
	return config.Hosted{Dir: dir, Contact: contact,
		Name: "Ada Example", Kind: "person", Address: "1 Sample Street, 00000 Exampletown, Nowhereland", Law: "Nowhereland", Currency: "XTS",
		Helpers: []config.Helper{
			{Name: "Sample Servers", Place: "Farland", For: "the computer it all runs on", Messages: true},
			{Name: "Example Mail", Place: "Otherland", For: "sending our emails", Messages: true},
			{Name: "Made-up Payments", Place: "Thirdland", For: "taking payments"},
		},
		KeepBackups: 31, KeepLogs: 15, KeepVisits: 401}
}

// theService is the service as it is right after a start: nothing of an organization is open.
func theService(t *testing.T, change func(*hostedDeps)) *hosted {
	t.Helper()
	h := &hosted{t: t, dir: t.TempDir(), work: new(underway.Work)}
	h.two = aFolderOfTwo(t, h.dir)
	var err error
	if h.main, err = service.Open(h.dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { h.main.Close() })
	h.clock.Store(time.Now().UnixNano())
	h.main.Now = h.now
	h.starts(change)
	return h
}

// now is the test's clock. It is that of whatever is open, of the main database, and of what is
// counted of the tries at an account.
func (h *hosted) now() time.Time { return time.Unix(0, h.clock.Load()) }

// aFolderOfTwo puts into an empty folder what the service keeps for the two.
func aFolderOfTwo(t *testing.T, dir string) two {
	t.Helper()
	made.Lock()
	defer made.Unlock()
	if made.dir == "" {
		of := filepath.Join(shared, "hosted")
		if err := os.RemoveAll(of); err != nil { // of a test that failed halfway
			t.Fatal(err)
		}
		made.two = fillTwo(t, of)
		made.dir = of
	}
	if err := os.CopyFS(dir, os.DirFS(made.dir)); err != nil {
		t.Fatal(err)
	}
	return made.two
}

// starts is a start of the program on the folder.
func (h *hosted) starts(change func(*hostedDeps)) {
	h.t.Helper()
	d := hostedDeps{
		cfg: config.Config{Hosted: runBySomebody(h.dir),
			BaseURL: site, SecretKey: strings.Repeat("a", 32), RateBurst: 1000, RatePerMinute: 6000},
		main: h.main, templates: shippedTemplates(h.t), work: h.work,
		limits: orgs.Limits{Open: 10, Idle: 10 * time.Minute, Connections: 2},
		now:    h.now,
	}
	if change != nil {
		change(&d)
	}
	// By a setting each service of the tests sells plans in a Stripe of its own, so that the tests of
	// organizations hold there too (PAY-AC42; the command is in planning/progress/phase-3/T31-tests.md).
	if d.till == nil && os.Getenv("WITH_STRIPE") != "" {
		s, _ := aStripe(h.t)
		d.paidAt(h.t, s)
	}
	h.site = d.cfg.BaseURL
	h.door = newDoor(d)
	h.t.Cleanup(func() {
		h.work.Stop()
		ctx, done := context.WithTimeout(context.Background(), support.Hangs)
		defer done()
		if left := h.work.Wait(ctx); len(left) > 0 {
			h.t.Errorf("%v after the stop there is %v under way", support.Hangs, left)
		}
		if err := h.orgs.Close(); err != nil {
			h.t.Errorf("closing the organizations: %v", err)
		}
	})
}

// startsAgain is a stop that all under way has the time to end for, and the next start.
func (h *hosted) startsAgain(change func(*hostedDeps)) {
	h.t.Helper()
	h.work.Stop()
	h.settled()
	if err := h.orgs.Close(); err != nil {
		h.t.Fatal(err)
	}
	h.work = new(underway.Work)
	h.starts(change)
}

// folderLike is a copy of a folder as it is at one moment.
func (h *hosted) folderLike(dir string) (made string) {
	h.t.Helper()
	// Where a service is still at work in the folder, a database that it closes meanwhile takes
	// its log away: then it is copied once more.
	if err := support.Until("a copy of the folder as it is at one moment", func() (bool, string, error) {
		made = filepath.Join(h.t.TempDir(), "copied")
		err := os.CopyFS(made, os.DirFS(dir))
		if errors.Is(err, fs.ErrNotExist) {
			return false, err.Error(), nil
		}
		return err == nil, "", err
	}); err != nil {
		h.t.Fatal(err)
	}
	return made
}

// onAFolderLike is a service of its own on a copy of a folder: of what a backup holds, or of what
// is on the disk in the moment in which a program is killed.
func (h *hosted) onAFolderLike(dir string, change func(*hostedDeps)) *hosted {
	h.t.Helper()
	other := &hosted{t: h.t, work: new(underway.Work), two: h.two}
	other.dir = h.folderLike(dir)
	var err error
	if other.main, err = service.Open(other.dir); err != nil {
		h.t.Fatal(err)
	}
	h.t.Cleanup(func() { other.main.Close() })
	other.clock.Store(h.clock.Load())
	other.main.Now = other.now
	other.starts(change)
	return other
}

// allOn is a plan for so many forms and people and so many messages of a month, 14 days for a
// held one, more emails than any test sends, and with everything that is on or off on.
func allOn(numbers, messages int) plan.Change {
	return support.SwitchedOn(plan.Change{Forms: &numbers, Users: &numbers, Messages: &messages, HeldDays: ptrTo(14), Emails: ptrTo(support.Plenty)})
}

// fillTwo makes the folder.
func fillTwo(t *testing.T, dir string) (o two) {
	t.Helper()
	ok := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	ok(os.Mkdir(dir, 0o700))
	main, err := service.Open(dir)
	ok(err)
	main.Work = new(underway.Work)
	_, err = main.SetPlan("first", service.PlanChange{Name: ptrTo("The first one"), First: true, Change: allOn(100, 100)})
	ok(err)
	person := func(name string) access.User {
		u, err := main.CreateAccount(name+"@people.example", theirPassphrase, termsNow)
		ok(err)
		return u
	}
	o.ada, o.ben, o.mia, o.jon = person("ada"), person("ben"), person("mia"), person("jon")
	all := orgs.New(orgs.Options{Dir: dir, Limits: orgs.Usual, Work: new(underway.Work)})
	o.rules, o.letters = map[string]string{}, map[string]string{}
	organization := func(name, mark string, owner access.User) string {
		t.Helper()
		one, err := main.CreateOrganization(name+" "+mark, owner.ID)
		ok(err)
		ok(all.Make(one.ID))
		// Noted here as the service notes it once, or its first page would do so while a test looks for changes.
		main.DatabaseMadeLater(one.ID)
		raw, _, err := main.CreateInvite(service.Invite{Organization: one.ID, Email: o.mia.Username, Role: service.Member, By: owner.ID, Until: time.Now().Add(time.Hour)})
		ok(err)
		_, err = main.Join(raw, o.mia.ID)
		ok(err)
		form, list := mark+"-f", mark+"-w"
		ok(main.AddAddress(one.ID, service.AForm, form))
		ok(main.AddAddress(one.ID, service.AWaitlist, list))
		ok(all.Use(context.Background(), one.ID, func(it *orgs.Org) error {
			aForm(t, it.Store, form, "Quotes "+mark)
			for i, n := range []string{"1", "2", "3"} {
				// The first is the newest, however long it takes to write them.
				ago := time.Hour + time.Duration(i)*time.Minute
				accepted(t, it.Store, form, mark+"-"+n, ago, map[string]string{"name": "Jane " + mark, "email": mark + "@visitors.example", "message": "About " + mark})
				held(t, it.Store, form, mark+"-h"+n, ago, map[string]string{"name": "Joe " + mark, "message": "Offer " + mark})
			}
			aWaitlist(t, it.Store, list, "Launch "+mark, 2)
			letter := store.Broadcast{ID: mark + "-b", WaitlistID: list, Subject: "News " + mark, Body: "We open soon, " + mark}
			_, err := it.Store.BroadcastToWaitlist(letter, nil)
			rule, err2 := it.Store.AddFilterRule(screen.KindBlock, screen.TypeKeyword, "casino "+mark, "")
			o.rules[mark], o.letters[mark] = rule.ID, letter.ID
			return errors.Join(err, err2)
		}))
		return one.ID
	}
	o.acme, o.box = organization("Acme", "zz-acme", o.ada), organization("Boxworks", "zz-box", o.ben)
	if left := main.Work.Wait(context.Background()); len(left) > 0 {
		t.Fatalf("filling the service leaves under way: %v", left)
	}
	for _, id := range []string{o.acme, o.box} {
		if one, err := main.Organization(id); err != nil || one.DatabaseToMake {
			t.Fatalf("the database of %s is not noted: %v", id, err)
		}
	}
	ok(all.Close())
	ok(main.Close())
	return o
}

// as is a browser in which somebody is signed in, at an organization.
func (h *hosted) as(who access.User, id string) *visitor {
	h.t.Helper()
	session, err := h.main.CreateSession(who, 24*time.Hour)
	if err != nil {
		h.t.Fatal(err)
	}
	v := newVisitor(h.t, h)
	v.root = rootOf(id)
	v.hold(auth.CookieName, session)
	return v
}

// in does something with the data of an organization, beside the pages. It comes again until
// there is a place, however short a test has visitors wait for one.
func (h *hosted) in(id string, do func(s *store.Store)) {
	h.t.Helper()
	ctx, done := context.WithTimeout(context.Background(), support.Hangs)
	defer done()
	use := func() error { return h.orgs.Use(ctx, id, func(o *orgs.Org) error { do(o.Store); return nil }) }
	err := use()
	if errors.Is(err, orgs.ErrBusy) {
		err = support.Until("a place for organization "+id, func() (bool, string, error) {
			if err := use(); !errors.Is(err, orgs.ErrBusy) {
				return true, "", err
			}
			return false, "none is free", nil
		})
	}
	if err != nil {
		h.t.Fatal(err)
	}
}

// holds is how much an organization holds of everything, and its messages.
func (h *hosted) holds(id string) (rows string) {
	h.t.Helper()
	h.in(id, func(s *store.Store) {
		rows = everything(h.t, s) + strings.Join(ids(h.t, s, h.markOf(id)+"-f"), " ")
	})
	return rows
}

// staysOpen closes no database that nobody uses, for a test that watches one and lets hours go by: the program looks for such
// ones once a minute, which a slow test comes to see.
func staysOpen(d *hostedDeps) { d.limits.Idle = 1000 * 24 * time.Hour }

// opens is how many times a database of an organization was opened while do ran.
func (h *hosted) opens(do func()) int {
	_, before := h.orgs.Count()
	do()
	_, after := h.orgs.Count()
	return after - before
}

// closesAll is a long time in which nobody asks for anything.
func (h *hosted) closesAll() {
	h.t.Helper()
	h.clock.Add(int64(time.Hour))
	// One that still does something in the background is closed when that is done.
	if err := support.Until("every organization to be closed", func() (bool, string, error) {
		h.orgs.CloseIdle()
		open, _ := h.orgs.Count()
		return open == 0, fmt.Sprint(open), nil
	}); err != nil {
		h.t.Fatalf("E12 an hour later: %v", err)
	}
}

// file is the database of an organization.
func (h *hosted) file(id string) string { return filepath.Join(h.dir, "orgs", id+".db") }

// aPiece is a request for a piece of a page, as the side panel makes one.
func aPiece(method, path string) *http.Request {
	req := asBrowser(method, path)
	req.Header.Set("X-Fragment", "1")
	return req
}
