package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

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

// TestMissedEmailsAreNamedWhereTheyGoOut: only with emails in the plan and an address that
// they go to.
func TestMissedEmailsAreNamedWhereTheyGoOut(t *testing.T) { // ORG-AC20, ORG-R13, ORG-R16
	t.Parallel()
	for what, c := range map[string]struct {
		notices bool
		to      string
		want    bool
	}{
		"in the plan, to an address": {true, "one@people.example", true},
		"in the plan, to nobody":     {true, "", false},
		"not in the plan":            {false, "one@people.example", false},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			h := theService(t, withContact)
			h.addsForm(h.acme, store.Form{ID: "zz-mails", Name: "Mails", EmailTo: c.to})
			h.allows(plan.Change{Notices: &c.notices})
			h.waitsSince(1, "zz-mails", "", 3)
			ada := h.as(h.ada, h.acme)
			box := notice(t, ada.at("/forms/zz-mails"), waitFor(3, "message"))
			if promises := regexp.MustCompile(`(?i)\bemails? you missed\b|\bthe emails?\b`).MatchString(box.words); promises != c.want {
				t.Errorf("ORG-R16 while they wait the box speaks of their emails: %v, want %v: %q", promises, c.want, box.words)
			}
			h.letsIn(3)
			page := ada.at("/forms/zz-mails")
			page.saysAll(t, "ORG-AC20", "3 messages moved to your inbox.")
			if says := strings.Contains(page.reads(), missed); says != c.want {
				t.Errorf("ORG-R16 the page says that the missed emails go out: %v, want %v", says, c.want)
			}
		})
	}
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
		"a script of the page": {"GET", map[string]string{"Sec-Fetch-Dest": "empty", "Sec-Fetch-Mode": "cors", "Sec-Fetch-Site": "same-origin"}},
		"a browser, ahead":     {"GET", map[string]string{"Sec-Fetch-Dest": "document", "Sec-Fetch-Mode": "navigate", "Sec-Purpose": "prefetch"}},
		"the head alone":       {"HEAD", nil},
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
	h := theService(t, withContact)
	const tries = 60
	h.waitsSince(1, "zz-acme-f", "", tries)
	h.letsIn(1)
	mia := h.as(h.mia, h.acme)
	h.settled()
	h.in(h.acme, func(s *store.Store) {
		q := dbfail.Watch(t, s.DB())
		var a answer
		let, looked := 1, 0
		eachAlone(t, q, func() { a = mia.get(mia.root + "/admin/forms/zz-acme-f") }, func(refused string) {
			looked++
			said := a.status == http.StatusOK && movedOn(a) != ""
			q.Unwatched(func() {
				next := movedOn(mia.at("/forms/zz-acme-f"))
				if !said && next == "" {
					t.Errorf("ORG-AC20 %s the page answers %d and says nothing of what came in, and neither does the next look", refused, a.status)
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
}

// tallyNow is what the fullest month of an organization's file counts.
func tallyNow(t *testing.T, s *store.Store) (n int) {
	t.Helper()
	if _, err := fmt.Sscan(value(t, s.DB(), "SELECT coalesce(max(accepted), 0) FROM tally"), &n); err != nil {
		t.Fatal(err)
	}
	return n
}
