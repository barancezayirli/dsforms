package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/store"
)

// What waited and was let in is said on the page of its form or its waitlist (T12 of phase
// 2): once to each person who sees it, however many times it was let in meanwhile. Who lets it
// in, and when, comes with T13.

// cameIn is how a page says that messages or sign-ups came in.
var cameIn = regexp.MustCompile(`([\d,]+) (messages?|sign-ups?) moved to your (inbox|waitlist)\.`)

const missed = "The emails you missed are on their way."

// letsIn has room for so many more in the month in which those in Acme began to wait, and
// lets in as many.
func (h *hosted) letsIn(n int) {
	h.t.Helper()
	h.in(h.acme, func(s *store.Store) {
		in, err := s.ReleaseWaiting(store.Allow(h.now(), tallyNow(h.t, s)+n, 0, 14))
		if err != nil || len(in.Messages)+len(in.Entries) != n {
			h.t.Fatalf("%d messages and %d sign-ups were let in, %v; want %d together", len(in.Messages), len(in.Entries), err, n)
		}
	})
}

// movedOn is what a page says came in, "" for nothing.
func movedOn(a answer) string { return cameIn.FindString(a.reads()) }

// TestWhatCameInIsSaidOnceToEachPerson who sees the form: also when it came in several times,
// and in whichever browser they look.
func TestWhatCameInIsSaidOnceToEachPerson(t *testing.T) { // ORG-AC20, ORG-R13, limit.waiting.released
	t.Parallel()
	h := theService(t, withContact)
	h.addsForm(h.acme, store.Form{ID: "zz-other", Name: "Another"})
	const form = "/forms/zz-acme-f"
	h.waitsSince(1, "zz-acme-f", "", 45)
	h.waitsSince(1, "zz-other", "", 1)
	ada, mia := h.as(h.ada, h.acme), h.as(h.mia, h.acme)
	if words := movedOn(ada.at(form)); words != "" {
		t.Errorf("ORG-AC20 nothing came in, and the form says %q", words)
	}
	h.letsIn(40)
	h.letsIn(2) // in pieces, as many come in
	for _, path := range []string{"", "/forms", "/quarantine", "/forms/zz-other"} {
		if words := movedOn(ada.at(path)); words != "" {
			t.Errorf("ORG-AC20 /admin%s says %q, which is of another page", path, words)
		}
	}
	says := func(when string, v *visitor, want string) {
		t.Helper()
		a := v.at(form)
		if is := movedOn(a); is != want {
			t.Errorf("ORG-AC20 %s the form says %q, want %q", when, is, want)
		}
		if n := len(cameIn.FindAllString(a.reads(), -1)); n > 1 {
			t.Errorf("limit.waiting.released %s it is said %d times", when, n)
		}
	}
	says("at Ada's first look", ada, "42 messages moved to your inbox.")
	says("at her second", ada, "")
	says("in another browser of hers", h.as(h.ada, h.acme), "")
	h.letsIn(1)
	says("after one more, to her", ada, "1 message moved to your inbox.")
	says("at Mia's first look", mia, "43 messages moved to your inbox.")
	says("at her second", mia, "")
	h.letsIn(3)
	if is := movedOn(mia.at("/forms/zz-other")); is != "1 message moved to your inbox." {
		t.Errorf("ORG-AC20 the other form says %q, want its own one message", is)
	}
	says("beside another form", mia, "2 messages moved to your inbox.")
	says("with nothing that waits any more", mia, "")
	if words := withoutUnread(mia.at(form)); aboutLimits.MatchString(words) {
		t.Errorf("ORG-AC20 none wait any more, and the form speaks of %q", aboutLimits.FindString(words))
	}
}

// TestWhatCameInToAWaitlist is said there, and the messages of the same moment are not.
func TestWhatCameInToAWaitlist(t *testing.T) { // ORG-AC20, ORG-R13, limit.waiting.waitlist
	t.Parallel()
	h := theService(t, withContact)
	h.waitsSince(2, "", "zz-acme-w", 7)
	h.waitsSince(1, "zz-acme-f", "", 1)
	h.letsIn(8)
	mia := h.as(h.mia, h.acme)
	for i, want := range []string{"7 sign-ups moved to your waitlist.", ""} {
		if is := movedOn(mia.at("/waitlists/zz-acme-w")); is != want {
			t.Errorf("ORG-AC20 at look %d the waitlist says %q, want %q", i+1, is, want)
		}
	}
	if is := movedOn(mia.at("/forms/zz-acme-f")); is != "1 message moved to your inbox." {
		t.Errorf("ORG-AC20 the form says %q, want its one message", is)
	}
}

// TestOnlyWhatCameInSinceSomebodyJoinedIsNewsToThem: whoever joins, or joins again, was not
// there for what came in before, however much of it nobody told them.
func TestOnlyWhatCameInSinceSomebodyJoinedIsNewsToThem(t *testing.T) { // ORG-AC20, ORG-R13, limit.waiting.released
	t.Parallel()
	for _, on := range []struct{ form, list, path, says string }{
		{"zz-acme-f", "", "/forms/zz-acme-f", "%s moved to your inbox."},
		{"", "zz-acme-w", "/waitlists/zz-acme-w", "%s moved to your waitlist."},
	} {
		t.Run(on.path, func(t *testing.T) {
			t.Parallel()
			h := theService(t, withContact)
			h.waitsSince(1, on.form, on.list, 40)
			step := func() { h.later(5 * time.Minute) }
			reads := func(when string, who access.User, n int) {
				t.Helper()
				want := ""
				if n > 0 {
					want = fmt.Sprintf(on.says, plural(n, map[bool]string{true: "message", false: "sign-up"}[on.list == ""]))
				}
				if is := movedOn(h.as(who, h.acme).at(on.path)); is != want {
					t.Errorf("ORG-AC20 %s, %s reads %q, want %q", when, who.Username, is, want)
				}
			}
			leaves := func(who access.User) {
				t.Helper()
				if err := h.main.RemoveMember(h.acme, who.ID, who.ID); err != nil {
					t.Fatal(err)
				}
				step()
			}
			joins := func(who access.User) { t.Helper(); h.joins(who, h.acme, h.ada); step() }

			h.letsIn(5)
			step()
			joins(h.ben)
			reads("joined after five came in", h.ben, 0)
			h.letsIn(2)
			step()
			reads("after two more", h.ben, 2)
			reads("there all the while", h.ada, 7)
			joins(h.jon)
			leaves(h.mia) // who never looked
			leaves(h.ben) // who was told of some
			h.letsIn(3)
			step()
			joins(h.mia)
			joins(h.ben)
			reads("away while three came in, and told of nothing before", h.mia, 0)
			reads("away while three came in, and told of what was before", h.ben, 0)
			h.letsIn(1)
			step()
			reads("back when one came in", h.mia, 1)
			reads("back when one came in", h.ben, 1)
			reads("who joined after seven and has not looked", h.jon, 4)
			reads("there all the while", h.ada, 4)
		})
	}
}

// plural is so many of something.
func plural(n int, one string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %ss", n, one)
}

// TestMissedEmailsAreNamedWhereTheyGoOut: only with emails in the plan that are left, and with somebody that
// a form writes to or something that a waitlist writes.
func TestMissedEmailsAreNamedWhereTheyGoOut(t *testing.T) { // ORG-AC20, ORG-R13, ORG-R16, PAY-R18
	t.Parallel()
	const to = "one@people.example"
	for what, c := range map[string]struct {
		left int // emails of this month, or -1 for a plan without
		form store.Form
		list store.Waitlist
		want bool
	}{
		"in the plan, to an address":           {2, store.Form{ID: "zz-mails", EmailTo: to}, store.Waitlist{}, true},
		"in the plan, to nobody":               {2, store.Form{ID: "zz-mails"}, store.Waitlist{}, false},
		"not in the plan":                      {-1, store.Form{ID: "zz-mails", EmailTo: to}, store.Waitlist{}, false},
		"in the plan, and all used":            {0, store.Form{ID: "zz-mails", EmailTo: to}, store.Waitlist{}, false},
		"a confirmation":                       {2, store.Form{}, store.Waitlist{ID: "zz-mails", ConfirmSubject: "You are in"}, true},
		"no confirmation":                      {2, store.Form{}, store.Waitlist{ID: "zz-mails", ConfirmBody: "Thank you."}, false},
		"a confirmation that the plan has not": {-1, store.Form{}, store.Waitlist{ID: "zz-mails", ConfirmSubject: "You are in"}, false},
		"a confirmation, and all used":         {0, store.Form{}, store.Waitlist{ID: "zz-mails", ConfirmSubject: "You are in"}, false},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			h := theService(t, withContact)
			path, kind, promise := "/forms/zz-mails", "message", "and the emails you missed are sent."
			if c.form.ID != "" {
				c.form.Name = "Mails"
				h.addsForm(h.acme, c.form)
			} else {
				c.list.Name = "Mails"
				h.addsWaitlist(h.acme, c.list)
				path, kind, promise = "/waitlists/zz-mails", "sign-up", "and they get their email."
			}
			if c.left < 0 {
				h.allows(plan.Change{Emails: number(0)})
			} else {
				h.emailsLeft(c.left)
			}
			h.waitsSince(1, c.form.ID, c.list.ID, 3)
			ada := h.as(h.ada, h.acme)
			box := notice(t, ada.at(path), waitFor(3, kind))
			if says := strings.Contains(box.words, promise); says != c.want || !c.want && regexp.MustCompile(`(?i)\bemails?\b`).MatchString(box.words) {
				t.Errorf("ORG-R16 while they wait the box promises %q: %v, want %v: %q", promise, says, c.want, box.words)
			}
			h.letsIn(3)
			page := ada.at(path)
			if is := movedOn(page); is == "" {
				t.Errorf("ORG-AC20 the page does not say that three came in: %q", mainOf(page).words)
			}
			if says := strings.Contains(page.reads(), missed); says != (c.want && c.form.ID != "") {
				t.Errorf("ORG-R16 the page says that the missed emails go out: %v, want that of a form alone: %v", says, c.want)
			}
		})
	}
}

// TestTheMissedEmailsAreOnTheirWayForADay: after that they are there, or were given up. What
// came in is said all the same.
func TestTheMissedEmailsAreOnTheirWayForADay(t *testing.T) { // ORG-AC20, ORG-R13, limit.waiting.released
	t.Parallel()
	h := theService(t, withContact)
	h.addsForm(h.acme, store.Form{ID: "zz-mails", Name: "Mails", EmailTo: "one@people.example"})
	h.waitsSince(1, "zz-mails", "", 30)
	reads := func(when string, who access.User, want, email string) {
		t.Helper()
		a := h.as(who, h.acme).at("/forms/zz-mails")
		if is := movedOn(a); is != want {
			t.Errorf("ORG-AC20 %s it says %q, want %q", when, is, want)
		}
		if is := regexp.MustCompile(`The emails? you missed (?:is|are) on (?:its|their) way\.`).FindString(a.reads()); is != email {
			t.Errorf("limit.waiting.released %s it says %q of the emails, want %q", when, is, email)
		}
	}
	h.letsIn(3)
	h.later(23*time.Hour + 59*time.Minute)
	reads("on the day they came in", h.ada, "3 messages moved to your inbox.", missed)
	h.later(2 * time.Minute)
	reads("a day after they came in", h.mia, "3 messages moved to your inbox.", "")
	h.letsIn(1)
	h.later(time.Hour)
	reads("soon after one more", h.ada, "1 message moved to your inbox.", "The email you missed is on its way.")
	h.joins(h.ben, h.acme, h.ada)
	h.letsIn(2)
	h.later(20 * time.Hour)
	reads("of three, two of them today", h.mia, "3 messages moved to your inbox.", missed)
	h.later(9 * 24 * time.Hour)
	reads("ten days after", h.ben, "2 messages moved to your inbox.", "")
}

// TestALookThatNobodyHadUsesNothingUp: a page that a script asks for behind the one that is
// open, one that a browser fetches ahead, and a question for its head alone.
func TestALookThatNobodyHadUsesNothingUp(t *testing.T) { // ORG-AC20, limit.waiting.released
	t.Parallel()
	h := theService(t, withContact)
	h.waitsSince(1, "zz-acme-f", "", 2)
	h.letsIn(2)
	mia := h.as(h.mia, h.acme)
	path := mia.root + "/admin/forms/zz-acme-f"
	for what, as := range map[string]struct {
		method string
		says   map[string]string
	}{
		"a script of the page":    {"GET", map[string]string{"Sec-Fetch-Dest": "empty", "Sec-Fetch-Mode": "cors", "Sec-Fetch-Site": "same-origin"}},
		"an older browser, ahead": {"GET", map[string]string{"Purpose": "prefetch"}},
		"a browser, ahead":        {"GET", map[string]string{"Sec-Fetch-Dest": "document", "Sec-Fetch-Mode": "navigate", "Sec-Purpose": "prefetch"}},
		"the head alone":          {"HEAD", nil},
	} {
		req := httptest.NewRequest(as.method, site+path, nil)
		for name, value := range as.says {
			req.Header.Set(name, value)
		}
		if a := mia.send(req); a.status >= 500 {
			t.Errorf("ORG-AC20 %s is answered %d", what, a.status)
		}
	}
	req := httptest.NewRequest("GET", site+path, nil)
	for name, value := range map[string]string{"Sec-Fetch-Dest": "document", "Sec-Fetch-Mode": "navigate", "Sec-Fetch-Site": "none", "Sec-Fetch-User": "?1"} {
		req.Header.Set(name, value)
	}
	if is := movedOn(mia.send(req)); is != "2 messages moved to your inbox." {
		t.Errorf("ORG-AC20 whoever then opens the page reads %q: it was used up by looks that nobody had", is)
	}
}

// TestInTroubleWhatCameInIsNotLost: with each question refused, the page says it then or at
// the next look.
func TestInTroubleWhatCameInIsNotLost(t *testing.T) { // ORG-AC20
	t.Parallel()
	for path, on := range map[string]struct{ form, list string }{"/forms/zz-acme-f": {form: "zz-acme-f"}, "/waitlists/zz-acme-w": {list: "zz-acme-w"}} {
		t.Run(path, func(t *testing.T) {
			t.Parallel()
			h := theService(t, withContact)
			const tries = 60
			h.waitsSince(1, on.form, on.list, tries)
			h.letsIn(1)
			mia := h.as(h.mia, h.acme)
			h.settled()
			h.in(h.acme, func(s *store.Store) {
				q := dbfail.Watch(t, s.DB())
				var a answer
				let, looked := 1, 0
				q.EachAloneOf(t, 0, 1, func() { a = mia.get(mia.root + "/admin" + path) }, func(refused string) {
					looked++
					said := a.status == http.StatusOK && movedOn(a) != ""
					q.Unwatched(func() {
						next := movedOn(mia.at(path))
						if !said && next == "" {
							t.Errorf("ORG-AC20 %s the page answers %d and says nothing of what came in, and neither does the next look", refused, a.status)
						}
						if !said && a.status == http.StatusOK && !strings.Contains(a.words, notAll) {
							t.Errorf("ORG-AC20 %s the page says nothing of what came in, nor that something is missing", refused)
						}
						if let++; let > tries {
							t.Fatal("more questions than this test has messages for")
						}
						if _, err := s.ReleaseWaiting(store.Allow(h.now(), tallyNow(t, s)+1, 0, 14)); err != nil {
							t.Fatal(err)
						}
					})
				})
				if looked < 4 {
					t.Errorf("%d queries were refused, so this tests little", looked)
				}
			})
		})
	}
}

// tallyNow is what the fullest month of an organization's file counts.
func tallyNow(t *testing.T, s *store.Store) (n int) {
	t.Helper()
	if _, err := fmt.Sscan(value(t, s.DB(), "SELECT coalesce(max(accepted), 0) FROM tally"), &n); err != nil {
		t.Fatal(err)
	}
	return n
}
