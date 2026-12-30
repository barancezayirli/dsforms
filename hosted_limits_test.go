package main

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/mcpserver"
	"github.com/barancezayirli/formward/internal/ownnet"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/screen"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// What visitors meet when an organization has used its month, and what is counted (T10 of
// phase 2). What the store does with it is tested in internal/store, what the pages and the
// agents show of it in hosted_waiting_test.go, "Not spam" in hosted_release_test.go, and
// what may be made in hosted_making_test.go. Every number of a plan here is made up.

// aboutLimits are words that only an organization with a plan is told.
var aboutLimits = regexp.MustCompile(`(?i)\b(waits?|waiting|hidden|over the limit|your plan)\b`)

// withoutUnread is what stands on a page but for what it says of the unread ones: that they
// are waiting for you; and for the words over a new form, of which only the name is needed (form.new).
func withoutUnread(a answer) string {
	return strings.NewReplacer("waiting for you", "", "The rest can wait.", "").Replace(mainOf(a).words)
}

func number(n int) *int { return &n }

// allows is what the plan of both organizations allows from now on, beside what it did, as
// the command sets it: nothing that is running is told.
func (h *hosted) allows(c plan.Change) {
	h.t.Helper()
	if _, err := h.main.SetPlan("first", service.PlanChange{Change: c}); err != nil {
		h.t.Fatal(err)
	}
}

// except gives one organization an exception that holds.
func (h *hosted) except(id string, c plan.Change) {
	h.t.Helper()
	lasts, err := plan.NewException(c, time.Now().AddDate(1, 0, 0))
	if err == nil {
		err = h.main.SetException(service.Exception{Organization: id, Exception: lasts, Why: "a test"})
	}
	if err != nil {
		h.t.Fatal(err)
	}
}

// fate is where the messages of an organization with a word in them are.
type fate struct{ In, Wait, Held, Hidden int }

func (h *hosted) fate(id, word string) (f fate) {
	h.t.Helper()
	h.in(id, func(s *store.Store) {
		if err := s.DB().QueryRow(`SELECT count(*) FILTER (WHERE is_held = 0), count(*) FILTER (WHERE is_held = 2),
			count(*) FILTER (WHERE is_held = 1 AND unread_text = 0), count(*) FILTER (WHERE is_held = 1 AND unread_text = 1)
			FROM submissions WHERE instr(data, ?) > 0`, word).Scan(&f.In, &f.Wait, &f.Held, &f.Hidden); err != nil {
			h.t.Fatal(err)
		}
	})
	return f
}

// joined is how many sign-ups with a word in their address are on the lists, and how many wait.
func (h *hosted) joined(id, word string) (on, wait int) {
	h.t.Helper()
	h.in(id, func(s *store.Store) {
		if err := s.DB().QueryRow(`SELECT count(*) FILTER (WHERE waits_until = ''), count(*) FILTER (WHERE waits_until <> '')
			FROM waitlist_entries WHERE instr(email, ?) > 0`, word).Scan(&on, &wait); err != nil {
			h.t.Fatal(err)
		}
	})
	return on, wait
}

// counted is what the main database has of an organization, in all months together: a test
// that runs as a month ends has a part in each.
func (h *hosted) counted(id string) (t service.Tally, err error) {
	err = h.main.DB().QueryRow("SELECT coalesce(sum(accepted), 0), coalesce(sum(held), 0) FROM usage WHERE organization_id = ?", id).Scan(&t.Accepted, &t.Held)
	return t, err
}

// counts waits until the main database has so many of an organization: they are written a
// moment after the answer.
func (h *hosted) counts(when, id string, want service.Tally) {
	h.t.Helper()
	if err := support.Until(fmt.Sprintf("%s, the service to have %+v", when, want), func() (bool, string, error) {
		got, err := h.counted(id)
		return got == want, fmt.Sprintf("%+v", got), err
	}); err != nil {
		h.t.Errorf("E4 %v", err)
	}
}

// writes sends a message or a sign-up as the nth visitor, from a computer of their own: the
// third message from one would be held.
func writes(t *testing.T, r http.Handler, n int, path, accept, fields string) answer {
	t.Helper()
	return newVisitor(t, r).sendsFrom(fmt.Sprintf("2001:db8:9::%x", n+1), path, accept, urlencoded, strings.NewReader(fields))
}

// thanksAfter is our page after a post to an address: that of its form, and one for all waitlists.
func thanksAfter(path string) string {
	if of := regexp.MustCompile(`^/f/[^/?]+`).FindString(path); of != "" {
		return of + "/thanks"
	}
	return "/success"
}

// thanked fails when a visitor of a form was not sent on as whoever is thanked.
func thanked(t *testing.T, what string, a answer) {
	t.Helper()
	to, _, _ := strings.Cut(a.to, "?")
	if a.status != http.StatusFound || !strings.HasSuffix(to, thanksAfter(a.path)) {
		t.Errorf("ORG-AC19 %s: the visitor is answered %d, to %q; want thanks", what, a.status, a.to)
	}
}

// spam is a message that Acme's rule holds.
const spam = "message=casino+zz-acme+"

// TestAVisitorCanNotTellThatTheMonthIsFull: whoever writes before the limit, after it, or
// what is held with room and without, is answered as by an install that has the same form.
func TestAVisitorCanNotTellThatTheMonthIsFull(t *testing.T) { // ORG-AC19, ORG-AC21, ORG-AC22, ORG-D3, E6
	t.Parallel()
	install, s, _ := public(t, nil)
	if _, err := s.AddFilterRule(screen.KindBlock, screen.TypeKeyword, "casino zz-acme", ""); err != nil {
		t.Fatal(err)
	}
	h := theService(t, nil)
	h.addsForm(h.acme, store.Form{ID: "f1", Name: "Contact"})
	h.addsWaitlist(h.acme, store.Waitlist{ID: "w1", Name: "Launch"})
	h.allows(plan.Change{Messages: number(3)})
	n := 0
	both := func(what, path, accept, fields string) (a answer) {
		t.Helper()
		n++
		a = writes(t, h, n, path, accept, fields)
		if is := sameAnswer(a, asTheServiceGives(writes(t, install, n, path, accept, fields))); is != "" {
			t.Errorf("ORG-AC19 %s: on the service and on an install: %s", what, is)
		}
		return a
	}
	is := func(what string, got, want any) {
		t.Helper()
		if fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("ORG-AC19 %s: %v, want %v", what, got, want)
		}
	}

	// A wave of spam comes first, and takes none of the month's messages.
	for i := range 5 {
		accept := []string{chrome, asJSON}[i%2]
		both(fmt.Sprintf("spam number %d of 3", i+1), "/f/f1", accept, spam+"zz-wave")
	}
	is("ORG-AC22 the wave", h.fate(h.acme, "zz-wave"), fate{Held: 3, Hidden: 2})

	both("the first sign-up", "/w/w1", asJSON, "email=zz-p1@example.org")
	both("the last but one", "/f/f1", chrome, "message=zz-last+but+one")
	is("so far", h.fate(h.acme, "zz-last"), fate{In: 1})
	thanked(t, "the last of the month", both("the last of the month", "/f/f1", chrome, "message=zz-last"))
	thanked(t, "the first after the limit", both("the first after the limit", "/f/f1", chrome, "message=zz-over"))
	both("the second after it, by a script", "/f/f1", asJSON, "message=zz-over&email=zz-jane@example.org")
	both("one to a page of theirs", "/f/f1", chrome, "message=zz-over&_redirect=/thanks")
	both("one to a page elsewhere", "/f/f1", chrome, "message=zz-over&_redirect=https://evil.example/")
	both("one that is refused", "/f/f1", chrome, "email=nobody")
	both("an empty one", "/f/f1", asJSON, "")
	both("a robot", "/f/f1", chrome, "message=zz-robot&_honeypot=x")
	both("more spam", "/f/f1", chrome, spam+"zz-late")
	is("ORG-AC19 up to the limit", h.fate(h.acme, "zz-last"), fate{In: 2})
	is("ORG-AC19 over the limit", h.fate(h.acme, "zz-over"), fate{Wait: 4})
	is("ORG-AC21 more spam", h.fate(h.acme, "zz-late"), fate{Hidden: 1})
	is("a robot's", h.fate(h.acme, "zz-robot"), fate{})

	// Sign-ups count too: these three wait, and each has their place.
	for i, accept := range []string{asJSON, chrome, asJSON} {
		a := both(fmt.Sprintf("sign-up number %d", i+2), "/w/w1", accept, fmt.Sprintf("email=zz-p%d@example.org&name=Jo", i+2))
		if accept == asJSON && !strings.Contains(a.body, fmt.Sprintf(`"position":%d`, i+2)) || accept == chrome && !strings.Contains(a.to, fmt.Sprintf("position=%d", i+2)) {
			t.Errorf("ORG-D3 sign-up number %d is told %q, to %q", i+2, a.body, a.to)
		}
	}
	if a := both("one who waits, again", "/w/w1", asJSON, "email=ZZ-p3@example.org"); !strings.Contains(a.body, `"position":3`) || !strings.Contains(a.body, `"already_joined":true`) {
		t.Errorf("ORG-D3 one who waits signs up again and is told %q", a.body)
	}
	both("one on the list, again", "/w/w1", chrome, "email=zz-p1@example.org")
	// A robot is told the next place, or it would learn how many wait.
	for _, accept := range []string{asJSON, chrome} {
		if a := both("a robot", "/w/w1", accept, "email=zz-robot@example.org&_honeypot=x"); !strings.Contains(a.body+a.to, "position") || !strings.Contains(a.body+a.to, "5") {
			t.Errorf("ORG-D3 a robot is told %q, to %q; want the next position, 5", a.body, a.to)
		}
	}
	both("a sign-up that is refused", "/w/w1", asJSON, "email=nobody")
	if on, wait := h.joined(h.acme, "zz-"); on != 1 || wait != 3 {
		t.Errorf("ORG-D3 %d are on the list and %d wait, want 1 and 3", on, wait)
	}
	h.counts("after all of it", h.acme, service.Tally{Accepted: 3, Held: 3})
	if got, err := h.counted(h.box); got != (service.Tally{}) || err != nil {
		t.Errorf("ORG-AC19 the other organization has %+v, %v", got, err)
	}
}

// TestManyVisitorsForTwoPlaces: messages and sign-ups, all under way before the first is stored.
func TestManyVisitorsForTwoPlaces(t *testing.T) { // ORG-AC19, E5
	t.Parallel()
	h := theService(t, nil)
	h.allows(plan.Change{Messages: number(2)})
	thanked(t, "one before", writes(t, h, 99, "/w/zz-acme-w", chrome, "email=before@example.org")) // it is open now
	h.allows(plan.Change{Messages: number(3)})
	h.settled()
	letGo := dbfail.HoldTurn(t, h.file(h.acme))
	const many = 10
	answers := make([]answer, many)
	var all sync.WaitGroup
	for n := range many {
		all.Go(func() {
			path, fields := "/f/zz-acme-f", "message=zz-crowd"
			if n%2 == 1 {
				path, fields = "/w/zz-acme-w", fmt.Sprintf("email=zz-crowd-%d@example.org", n)
			}
			answers[n] = writes(t, h, n, path, chrome, fields)
		})
	}
	h.in(h.acme, func(s *store.Store) {
		if err := support.Until("a visitor to wait for the turn", func() (bool, string, error) {
			n := s.DB().Stats().InUse
			return n > 0, fmt.Sprint(n, " connections in use"), nil
		}); err != nil {
			t.Error(err)
		}
	})
	letGo()
	all.Wait()
	for n, a := range answers {
		thanked(t, fmt.Sprint("visitor ", n), a)
	}
	f := h.fate(h.acme, "zz-crowd")
	on, wait := h.joined(h.acme, "zz-crowd")
	if f.In+on != 2 || f.Wait+wait != many-2 || f.Held+f.Hidden != 0 {
		t.Errorf("E5 of %d for two places %+v are the messages, and %d sign-ups are on the list and %d wait; want 2 in and the others waiting", many, f, on, wait)
	}
	h.counts("after the crowd", h.acme, service.Tally{Accepted: 3})
}

// TestThePlanIsAskedAtEachMessage: a plan and an exception that a command changes hold for
// the next one, for the organizations they are for.
func TestThePlanIsAskedAtEachMessage(t *testing.T) { // ORG-AC19, ORG-R10, ORG-R12
	t.Parallel()
	h := theService(t, nil)
	n := 0
	sends := func(when, id string, want fate) {
		t.Helper()
		n++
		word := fmt.Sprintf("zz-asked-%d-", n)
		thanked(t, when, writes(t, h, n, "/f/"+h.markOf(id)+"-f", chrome, "message="+word))
		if got := h.fate(id, word); got != want {
			t.Errorf("ORG-R10 %s the next message of %s is %+v, want %+v", when, h.markOf(id), got, want)
		}
	}
	in, waits := fate{In: 1}, fate{Wait: 1}
	h.allows(plan.Change{Messages: number(1)})
	sends("with one message a month", h.acme, in)
	sends("with that one used", h.acme, waits)
	sends("with one that another organization used", h.box, in)
	h.allows(plan.Change{Messages: number(2)})
	sends("with one more", h.acme, in)
	h.allows(plan.Change{Messages: number(1)})
	sends("with fewer than are used", h.acme, waits)
	h.except(h.acme, plan.Change{Messages: number(3)})
	sends("with an exception", h.acme, in)
	sends("with an exception for another", h.box, waits)
	if err := h.main.EndException(h.acme); err != nil {
		t.Fatal(err)
	}
	sends("with the exception ended", h.acme, waits)
	// Deleting gives nothing back.
	h.in(h.acme, func(s *store.Store) {
		if _, err := s.DB().Exec("DELETE FROM submissions WHERE is_held = 0"); err != nil {
			t.Fatal(err)
		}
	})
	h.allows(plan.Change{Messages: number(3)})
	sends("with all deleted", h.acme, waits)
	h.allows(plan.Change{Messages: number(0)})
	sends("with none", h.box, waits)
}

// TestAMessageIsKeptWhenThePlanCanNotBeRead: whose it is can be read, and what they may have
// can't. Nobody is turned away for that and nothing is lost, and nothing is let in or shown
// that the plan may keep back.
func TestAMessageIsKeptWhenThePlanCanNotBeRead(t *testing.T) { // ORG-AC19, ORG-AC21, E4, E15
	t.Parallel()
	h := theService(t, nil)
	thanked(t, "with all well", writes(t, h, 0, "/f/zz-acme-f", chrome, "message=zz-well"))
	h.sendsNoMore(h.acme) // or it takes the one question that is answered
	q := dbfail.Watch(t, h.main.DB())
	n := 0
	trouble := func(path, accept, fields string) (a answer) {
		t.Helper()
		n++
		asked := q.During(func(at int) bool { return at > 1 }, func() {
			a = writes(t, h, n, path, accept, fields)
			h.settled() // what an answer leaves to be written fails with it
		})
		if asked < 2 {
			t.Errorf("for %s the main database is asked %d times, so nobody asked what the plan allows", path, asked)
		}
		if a.status >= 400 || strings.Contains(a.body, dbfail.Word) {
			t.Errorf("E4 with a plan that can't be read %s answers %d: %.200q", path, a.status, a.body)
		}
		return a
	}
	thanked(t, "with a plan that can't be read", trouble("/f/zz-acme-f", chrome, "message=zz-dark"))
	trouble("/f/zz-acme-f", asJSON, "message=zz-dark")
	thanked(t, "spam with a plan that can't be read", trouble("/f/zz-acme-f", chrome, spam+"zz-shady"))
	if a := trouble("/w/zz-acme-w", asJSON, "email=zz-dark@example.org"); !strings.Contains(a.body, `"position":3`) {
		t.Errorf("ORG-D3 with a plan that can't be read a sign-up is told %q, want position 3", a.body)
	}
	if got := h.fate(h.acme, "zz-dark"); got != (fate{Wait: 2}) {
		t.Errorf("E4 with a plan that can't be read the messages are %+v, want both waiting", got)
	}
	if got := h.fate(h.acme, "zz-shady"); got != (fate{Hidden: 1}) {
		t.Errorf("ORG-AC21 with a plan that can't be read spam is %+v, want it held, and hidden", got)
	}
	if on, wait := h.joined(h.acme, "zz-dark"); on != 0 || wait != 1 {
		t.Errorf("ORG-D3 with a plan that can't be read %d sign-ups are on the list and %d wait, want 0 and 1", on, wait)
	}
	n++
	thanked(t, "when it can be read again", writes(t, h, n, "/f/zz-acme-f", chrome, "message=zz-light"))
	if got := h.fate(h.acme, "zz-light"); got != (fate{In: 1}) {
		t.Errorf("E4 when it can be read again the next one is %+v, want it in the inbox", got)
	}
}

// TestACountThatFailsIsMadeUpForByTheNextMessage: the main database takes no count for a
// while. That is no visitor's trouble, and what it missed comes with the next message.
func TestACountThatFailsIsMadeUpForByTheNextMessage(t *testing.T) { // ORG-AC19, E4
	t.Parallel()
	h := theService(t, nil)
	exec := func(statement string) {
		t.Helper()
		if _, err := h.main.DB().Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	for _, op := range []string{"INSERT", "UPDATE"} {
		exec("CREATE TRIGGER zz_" + op + " BEFORE " + op + " ON usage BEGIN SELECT RAISE(ABORT, 'zz-no-count'); END")
	}
	for n := range 2 {
		thanked(t, "while nothing is counted", writes(t, h, n, "/f/zz-acme-f", chrome, "message=zz-uncounted"))
	}
	thanked(t, "a sign-up while nothing is counted", writes(t, h, 2, "/w/zz-acme-w", chrome, "email=zz-uncounted@example.org"))
	thanked(t, "spam while nothing is counted", writes(t, h, 3, "/f/zz-acme-f", chrome, spam+"zz-odd"))
	h.settled()
	if got := h.fate(h.acme, "zz-uncounted"); got != (fate{In: 2}) {
		t.Errorf("E4 while nothing is counted the messages are %+v, want both in the inbox", got)
	}
	if got, err := h.counted(h.acme); got != (service.Tally{}) || err != nil {
		t.Fatalf("the service has %+v, %v, so its count did not fail and this tests nothing", got, err)
	}
	exec("DROP TRIGGER zz_INSERT")
	exec("DROP TRIGGER zz_UPDATE")
	thanked(t, "the next one", writes(t, h, 4, "/f/zz-acme-f", chrome, "message=zz-counted"))
	h.counts("after the next message", h.acme, service.Tally{Accepted: 4, Held: 1})
}

// TestTheCountHoldsUpNoVisitor: somebody else has the turn to write to the main database.
func TestTheCountHoldsUpNoVisitor(t *testing.T) { // ORG-AC19, E4
	t.Parallel()
	h := theService(t, nil)
	h.allows(plan.Change{Messages: number(2)})
	thanked(t, "one before", writes(t, h, 0, "/f/zz-acme-f", chrome, "message=zz-before"))
	h.settled()
	letGo := dbfail.HoldTurn(t, filepath.Join(h.dir, "service.db"))
	for n, path := range []string{"/f/zz-acme-f", "/f/zz-acme-f", "/w/zz-acme-w"} {
		thanked(t, path, soonAnswered(t, path+", while the service can't count", func() answer {
			return writes(t, h, n+1, path, chrome, fmt.Sprintf("message=zz-prompt&email=zz-prompt-%d@example.org", n))
		}))
	}
	// What is let in is known without the main database's count.
	if got := h.fate(h.acme, "zz-prompt"); got != (fate{In: 1, Wait: 1}) {
		t.Errorf("E4 the messages are %+v, want one in and one waiting", got)
	}
	if got, err := h.counted(h.acme); got.Accepted != 1 || err != nil {
		t.Errorf("the service has %+v, %v, so nothing was held up and this tests nothing", got, err)
	}
	letGo()
	h.counts("when the turn is free", h.acme, service.Tally{Accepted: 2})
}

// TestTheServiceKnowsWhatWasCounted: what the plan is judged by, and what the owners will
// read, is the organization's own count, whatever became of the messages.
func TestTheServiceKnowsWhatWasCounted(t *testing.T) { // ORG-AC19, ORG-R12, E4
	t.Parallel()
	h := theService(t, withAgents)
	h.allows(plan.Change{Messages: number(4)})
	ada, token := h.as(h.ada, h.acme), h.token(h.ada, h.acme)
	idOf := func(word string) (id string) {
		t.Helper()
		h.in(h.acme, func(s *store.Store) {
			id = value(t, s.DB(), "SELECT id FROM submissions WHERE instr(data, ?) > 0", word)
		})
		return id
	}
	for n, one := range []string{"message=zz-one", "message=zz-two", spam + "zz-three"} {
		thanked(t, one, writes(t, h, n, "/f/zz-acme-f", chrome, one))
	}
	h.counts("two messages and spam", h.acme, service.Tally{Accepted: 2, Held: 1})

	must(t, ada.post(ada.root+"/admin/quarantine/"+idOf("zz-three")+"/restore", nil), http.StatusSeeOther)
	h.counts("one given back", h.acme, service.Tally{Accepted: 3, Held: 1})

	h.asks(token, "mark_spam", map[string]any{"submission_id": idOf("zz-one")})
	if got := h.fate(h.acme, "zz-one"); got != (fate{Held: 1}) {
		t.Fatalf("marked as spam it is %+v, want held", got)
	}
	must(t, ada.post(ada.root+"/admin/quarantine/picked", url.Values{"do": {"restore"}, "ids": {idOf("zz-one")}}), http.StatusSeeOther)
	if got := h.fate(h.acme, "zz-one"); got != (fate{In: 1}) {
		t.Errorf("ORG-R12 back from the quarantine it is %+v, want it in the inbox: it was counted when it came", got)
	}
	must(t, ada.post(ada.root+"/admin/submissions/"+idOf("zz-two")+"/delete", nil), http.StatusFound)
	thanked(t, "a sign-up", writes(t, h, 9, "/w/zz-acme-w", chrome, "email=zz-four@example.org"))
	h.counts("one marked, given back again, one deleted, and a sign-up", h.acme, service.Tally{Accepted: 4, Held: 1})
	uses, err := h.main.Usage(h.acme)
	if err != nil || uses.Forms != 1 || uses.Users != 2 {
		t.Errorf("ORG-R12 it uses %+v, %v; want one form and two people", uses, err)
	}
}

// goesOut is the service with a form and a waitlist of Acme that have everything there is to
// send sent: the emails arrive in the box, and said is what the chat is told.
func goesOut(t *testing.T, messages int, more ...func(*hostedDeps)) (h *hosted, box *postbox.Box, said func() string) {
	t.Helper()
	box = postbox.Open(t)
	chat := ownnet.New(t)
	chat.Name("hook.example", "93.184.215.14")
	var told sync.Mutex
	var words strings.Builder
	chat.Serve("93.184.215.14:80", func(_ http.ResponseWriter, r *http.Request) {
		told.Lock()
		defer told.Unlock()
		_, _ = io.Copy(&words, r.Body)
	})
	said = func() string {
		told.Lock()
		defer told.Unlock()
		return words.String()
	}
	h = theService(t, func(d *hostedDeps) {
		d.sendsTo(box)
		withContact(d)
		d.guard.Lookup, d.guard.Connect = chat.Lookup, chat.Connect
		d.guard.Here = func() ([]net.Addr, error) { return nil, nil }
		for _, change := range more {
			change(d)
		}
	})
	h.addsForm(h.acme, store.Form{ID: "f1", Name: "Contact", EmailTo: "one@people.example", WebhookURL: "http://hook.example/x", WebhookFormat: "slack"})
	h.addsWaitlist(h.acme, store.Waitlist{ID: "w1", Name: "Spring", ConfirmSubject: "You are in", ConfirmBody: "Thank you."})
	h.allows(plan.Change{Messages: number(messages)})
	return h, box, said
}

// ofALimit is the subject of the emails that tell an owner of a limit, which are about no message
// of their own (T14, hosted_mail_plan_test.go).
var ofALimit = regexp.MustCompile(`(?m)^Subject: .*(?:left this month|waiting for you|emails? of [A-Z][a-z]+ (?:is|are) used)\r?$`)

// emailed is how many new emails there are to somebody, or with a word in them. Without a word
// it is how many tell of a message or a sign-up.
func emailed(box *postbox.Box, word string) (n int) {
	for _, m := range newLetters(box) {
		if word == "" && ofALimit.MatchString(m.Raw) {
			continue
		}
		if strings.Contains(fmt.Sprint(m.To, m.Raw), word) {
			n++
		}
	}
	return n
}

// TestOfWhatWaitsNothingIsSent: no email, no word to a chat, no confirmation, for what waits
// and for what is held.
func TestOfWhatWaitsNothingIsSent(t *testing.T) { // ORG-AC19, ORG-AC21, ORG-D3, E7
	t.Parallel()
	h, box, said := goesOut(t, 2)
	n := 0
	sends := func(path, fields string) {
		t.Helper()
		n++
		thanked(t, fields, writes(t, h, n, path, chrome, fields))
	}
	sends("/f/f1", "message=zz-inside")
	sends("/w/w1", "email=zz-inside@example.org")
	sends("/f/f1", "message=zz-outside")
	sends("/w/w1", "email=zz-outside@example.org")
	for range 3 {
		sends("/f/f1", spam+"zz-outside")
	}
	h.settled() // all that was begun is over
	if got := h.fate(h.acme, "zz-outside"); got != (fate{Wait: 1, Held: 2, Hidden: 1}) {
		t.Fatalf("the others are %+v, so this tests something else", got)
	}
	if got := emailed(box, ""); got != 2 || emailed(box, "one@people.example") != 1 || emailed(box, "zz-inside@example.org") != 1 {
		t.Errorf("ORG-AC19 %d emails went out, %d to the owner and %d to whoever is on the list; want one each", got, emailed(box, "one@people.example"), emailed(box, "zz-inside@example.org"))
	}
	if n := emailed(box, "zz-outside"); n != 0 {
		t.Errorf("ORG-AC19 %d emails have something in them of what waits or is held", n)
	}
	if told := said(); strings.Count(told, "zz-inside") != 1 || strings.Contains(told, "zz-outside") {
		t.Errorf("ORG-AC19 the chat is told %q, want the one that was let in", told)
	}
}

// TestAStopLosesNoCount: what was answered just before the program stops is counted, or is
// with the next message after the start.
func TestAStopLosesNoCount(t *testing.T) { // ORG-AC19, E4, E13
	t.Parallel()
	h := theService(t, nil)
	thanked(t, "the last before the stop", writes(t, h, 0, "/f/zz-acme-f", chrome, "message=zz-early"))
	h.startsAgain(nil)
	thanked(t, "the first after the start", writes(t, h, 1, "/f/zz-acme-f", chrome, "message=zz-fresh"))
	h.counts("after the start", h.acme, service.Tally{Accepted: 2})
}

// TestAnInstallHasNoLimit: nothing waits, nothing is hidden and nothing is counted, whatever
// comes, and all that is asked for is made.
func TestAnInstallHasNoLimit(t *testing.T) { // ORG-AC29, ORG-R18
	t.Parallel()
	r, s, _ := public(t, func(d *serverDeps) { d.cfg.MCPEnabled = true })
	if _, err := s.AddFilterRule(screen.KindBlock, screen.TypeKeyword, "casino zz-acme", ""); err != nil {
		t.Fatal(err)
	}
	v := admin(t, r)
	for n := range 25 {
		thanked(t, "a message", writes(t, r, 3*n, "/f/f1", chrome, "message=zz-many"))
		thanked(t, "spam", writes(t, r, 3*n+1, "/f/f1", chrome, spam))
		thanked(t, "a sign-up", writes(t, r, 3*n+2, "/w/w1", chrome, fmt.Sprintf("email=zz-%d@example.org", n)))
		must(t, v.post("/admin/forms/new", url.Values{"name": {fmt.Sprint("Form ", n)}}), http.StatusFound)
		must(t, v.post("/admin/waitlists/new", url.Values{"name": {fmt.Sprint("List ", n)}}), http.StatusFound)
	}
	must(t, v.post("/admin/quarantine/"+value(t, s.DB(), "SELECT min(id) FROM submissions WHERE is_held = 1")+"/restore", nil), http.StatusSeeOther)
	for query, want := range map[string]string{
		"submissions WHERE is_held = 0": "26", "submissions WHERE is_held = 1": "24", "waitlist_entries": "25", "forms": "26", "waitlists": "26", "tally": "0",
		"submissions WHERE is_held = 2 OR waits_until <> '' OR held_until <> '' OR unread_text <> 0": "0", "waitlist_entries WHERE waits_until <> ''": "0",
	} {
		if got := value(t, s.DB(), "SELECT count(*) FROM "+query); got != want {
			t.Errorf("ORG-AC29 on an install there are %s in %s, want %s", got, query, want)
		}
	}
	if a := must(t, v.get("/admin/quarantine"), http.StatusOK); !strings.Contains(a.words, "Auto-deleted after 30 days") {
		t.Errorf("ORG-AC29 the quarantine of an install says %.300q", mainOf(a).words)
	}
	for _, page := range []string{"/admin/forms/f1", "/admin/quarantine", "/admin/waitlists/w1"} {
		if a := must(t, v.get(page), http.StatusOK); aboutLimits.MatchString(withoutUnread(a)) {
			t.Errorf("ORG-AC29 %s of an install speaks of %q", page, aboutLimits.FindString(withoutUnread(a)))
		}
	}
}

// TestAProgramThatWasToldNoLimitsLetsNothingIn: whoever makes it and forgets to say them has
// made something that does not start, and never an install.
func TestAProgramThatWasToldNoLimitsLetsNothingIn(t *testing.T) { // ORG-AC29
	t.Parallel()
	why := ""
	func() {
		defer func() {
			if r := recover(); r != nil {
				why = fmt.Sprint(r)
			}
		}()
		public(t, func(d *serverDeps) { d.limits = nil })
	}()
	if !strings.Contains(why, "limits") {
		t.Errorf("ORG-AC29 made without limits it starts, or does not say what it lacks: %q", why)
	}
}

// TestAnAgentOfAnInstallIsToldOfNothingHidden: an install hides nothing, so neither what its
// tools answer nor what they say of themselves names it. The agent of an organization is told.
func TestAnAgentOfAnInstallIsToldOfNothingHidden(t *testing.T) { // ORG-AC29, ORG-R18, E8
	t.Parallel()
	const field = "text_hidden"
	list := func(r http.Handler, token string) string {
		t.Helper()
		w := httptest.NewRecorder()
		r.ServeHTTP(w, mcpRequest(`{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}`, token))
		if !strings.Contains(w.Body.String(), "list_quarantine") {
			t.Fatalf("the list of tools is %d %.300q", w.Code, w.Body)
		}
		return w.Body.String()
	}
	r, s, _ := public(t, func(d *serverDeps) { d.cfg.MCPEnabled = true })
	var scopes []string
	for _, one := range mcpserver.AllScopes {
		scopes = append(scopes, string(one))
	}
	token, _, err := s.CreateAPIToken(theAdmin(t, s).ID, "Assistant", scopes, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	thanked(t, "spam", writes(t, r, 0, "/f/f1", chrome, "message=[url=http://example.com]look[/url]"))
	status, said, err := support.Ask(through(r), site, token, "list_quarantine", nil)
	if err != nil || status != http.StatusOK || !strings.Contains(fmt.Sprint(said), "example.com") {
		t.Fatalf("the quarantine of an install is %d %v, %v", status, said, err)
	}
	if strings.Contains(fmt.Sprint(said), field) {
		t.Errorf("ORG-AC29 an install's list_quarantine says %s: %v", field, said)
	}
	if strings.Contains(list(r, token), field) {
		t.Errorf("ORG-R18 the tools of an install speak of %s", field)
	}
	h := theService(t, withAgents)
	if !strings.Contains(list(h, h.token(h.ada, h.acme)), field) {
		t.Errorf("E8 the tools of an organization do not say what %s is", field)
	}
}
