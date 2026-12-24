package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/orgs"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/underway"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// The program is told to stop while many organizations are open (design E13), as it is built
// and with signals, by the pattern of stop_visitors_test.go.

// aFolderOfMany puts into the program's folder n organizations, each with a form of its own
// that sends an email for a message. The nth has the form "form-n".
func (p *program) aFolderOfMany(t *testing.T, n int) (ids []string) {
	t.Helper()
	ok := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	o := aFolderOfTwo(t, p.data())
	main, err := service.Open(p.data())
	ok(err)
	numbers, days, yes, name := 100, 14, true, "Another one"
	_, err = main.SetPlan("another", service.PlanChange{Name: &name, Change: plan.Change{Forms: &numbers, Users: &numbers,
		Messages: &numbers, HeldDays: &days, Notices: &yes, WaitlistMail: &yes, Agents: &yes}})
	ok(err)
	all := orgs.New(orgs.Options{Dir: p.data(), Limits: orgs.Usual, Work: new(underway.Work)})
	for i := range n {
		one, err := main.CreateOrganization(fmt.Sprint("Number ", i), o.jon.ID)
		ok(err)
		ok(main.PutOnPlan(one.ID, "another")) // or there could be no second one of his
		ok(all.Make(one.ID))
		form := store.Form{ID: fmt.Sprint("form-", i), Name: "Contact", EmailTo: "me@people.example"}
		ok(main.AddAddress(one.ID, service.AForm, form.ID))
		ok(all.Use(context.Background(), one.ID, func(o *orgs.Org) error { return o.Store.CreateForm(form) }))
		ok(support.HadBefore(main.DB(), one.ID, form.EmailTo))
		ids = append(ids, one.ID)
	}
	// Those that were there have emails to a waitlist left to send, which go out once they are
	// opened. The tests here count others.
	for _, id := range []string{o.acme, o.box} {
		ok(all.Use(context.Background(), id, func(o *orgs.Org) error {
			_, err := o.Store.DB().Exec("UPDATE deliveries SET status = 'sent' WHERE status = 'pending'")
			return err
		}))
	}
	ok(errors.Join(all.Close(), main.Close()))
	return ids
}

// closedAll fails unless every database was closed: what is written lies beside one that is
// open, and not in it.
func (p *program) closedAll(t *testing.T) {
	t.Helper()
	for _, dir := range []string{p.data(), p.data("orgs")} {
		left, err := filepath.Glob(filepath.Join(dir, "*.db-*"))
		if err != nil {
			t.Fatal(err)
		}
		if len(left) > 0 {
			t.Errorf("E13 after the end there is %q, so a database was not closed", left)
		}
	}
}

// TestAStopWhileMessagesArriveForMany: visitors send one message after another to six
// organizations until nobody answers. What was told "stored" is in its own organization,
// each email went out once, and every database is closed.
func TestAStopWhileMessagesArriveForMany(t *testing.T) { // ORG-AC30, E13
	t.Parallel()
	const many, visitors = 6, 8
	p := newProgram(t, patient.path(t))
	ids := p.aFolderOfMany(t, many)
	box := postbox.Open(t)
	p.last = append(p.hosting(), mailingBy(box)...)
	site := p.start(t)

	var told sync.Map // what a visitor was thanked for → the organization it is for
	var stored atomic.Int32
	reached := make([]atomic.Bool, many)
	var ended sync.WaitGroup
	for v := range visitors {
		ended.Go(func() {
			for n := 0; ; n++ {
				to, message := (v+n)%many, fmt.Sprintf("message %d of visitor %d", n, v)
				switch a := sends(site, fmt.Sprint("/f/form-", to), v<<12+n, url.Values{"message": {message}}); {
				case a.half:
					t.Errorf("E13 half an answer: %d, %v", a.status, a.err)
					return
				case a.status == 0:
					return
				case a.status != http.StatusOK && a.status != http.StatusServiceUnavailable:
					t.Errorf("E13 %q is answered %d", message, a.status)
					return
				case a.status == http.StatusOK:
					told.Store(message, to)
					stored.Add(1)
					reached[to].Store(true)
				}
			}
		})
	}
	p.until(t, "30 messages to be stored, some in each", func() (bool, string) {
		all := true
		for i := range reached {
			all = all && reached[i].Load()
		}
		return all && stored.Load() >= 30, strconv.Itoa(int(stored.Load()))
	})
	p.stops(t, site, syscall.SIGTERM)
	p.endsWithAllDone(t)
	ended.Wait() // the program is gone, so each has ended
	p.closedAll(t)

	emails := map[string]int{}
	for _, m := range box.Got() {
		emails[rushMessage.FindString(m.Raw)]++
	}
	there := 0
	for i, id := range ids {
		for _, message := range messagesIn(t, p.data("orgs", id+".db")) {
			there++
			if to, ok := told.Load(message); ok && to != i {
				t.Errorf("ORG-AC19 %q was sent to %v, and is in %d", message, to, i)
			}
			told.Delete(message)
			if emails[message] != 1 {
				t.Errorf("E13 %q is stored, and %d emails went out about it, want 1", message, emails[message])
			}
			delete(emails, message)
		}
	}
	told.Range(func(message, to any) bool {
		t.Errorf("E13 %q was told to be stored in %v, and is not there", message, to)
		return true
	})
	if len(emails) > 0 {
		t.Errorf("E13 emails went out about what is not stored: %v", emails)
	}
	if there < 30 {
		t.Errorf("only %d messages are there", there)
	}
}

// TestAStopCountsWhatIsNotFinishedInEach: the time is one for all of them, and so is the line
// that says what was cut off.
func TestAStopCountsWhatIsNotFinishedInEach(t *testing.T) { // ORG-AC30, E13
	t.Parallel()
	p := newProgram(t, hasty.path(t))
	ids := p.aFolderOfMany(t, 3)
	box, mails := slowToGreet(t) // which never says a word
	p.last = append(p.hosting(), mailingBy(box)...)
	site := p.start(t)
	for i := range ids {
		if a := sends(site, fmt.Sprint("/f/form-", i), i, url.Values{"message": {"zz-private"}}); a.status != http.StatusOK {
			t.Fatalf("a message to %d: %+v", i, a)
		}
	}
	p.asked(t, mails, 3, "emails")
	p.stops(t, site, syscall.SIGTERM)
	said := p.ends(t)
	if lines, left := unfinished(said); len(lines) != 1 || fmt.Sprint(left) != "map[email:3]" {
		t.Errorf("E13 it says %q, want one line with 3 emails. It said:\n%s", lines, said)
	}
	if strings.Contains(said, "zz-private") || strings.Contains(said, "@people.example") {
		t.Errorf("E13 the log has something of a visitor in it:\n%s", said)
	}
	for _, id := range ids {
		if got := messagesIn(t, p.data("orgs", id+".db")); !slices.Equal(got, []string{"zz-private"}) {
			t.Errorf("E13 %s holds %q", id, got)
		}
	}
}

// TestAStopWhileAnOrganizationIsBusy: somebody else writes to the database of one and doesn't
// come to an end. The visitor who waits for that is not thanked, and the program ends.
func TestAStopWhileAnOrganizationIsBusy(t *testing.T) { // ORG-AC30, E13
	t.Parallel()
	p := newProgram(t, hasty.path(t))
	ids := p.aFolderOfMany(t, 2)
	p.last = p.hosting()
	site := p.start(t)
	if a := sends(site, "/f/form-1", 1, url.Values{"message": {"zz-well"}}); a.status != http.StatusOK {
		t.Fatalf("a message: %+v", a)
	}
	kind, body := asAlways(text("message", "zz-waits"))
	visitor := begins(t, site, "/f/form-0", kind, body)
	letGo := dbfail.HoldTurn(t, p.data("orgs", ids[0]+".db"))
	visitor.sendsTheRest(t)
	p.stops(t, site, syscall.SIGTERM)
	if code, err := p.ended(20 * time.Second); err != nil || code != 0 { // a writer waits 30
		t.Fatalf("E13 one organization is busy, and the program ends with %d, %v; want 0. It said:\n%s", code, err, p.logged())
	}
	if status, said, err := visitor.hears(longest); err != nil || status != 0 && status < 400 {
		t.Errorf("E13 a visitor whose message is not stored is told %d %q, %v", status, said, err)
	}
	letGo()
	for i, want := range []int{0, 1} {
		if got := messagesIn(t, p.data("orgs", ids[i]+".db")); len(got) != want {
			t.Errorf("E13 of the two messages %d holds %q", i, got)
		}
	}
}
