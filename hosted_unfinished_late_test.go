package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/auth"
	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/mcpserver"
	"github.com/barancezayirli/formward/internal/orgs"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// What is sent beyond what is kept is read with its organization open, and so has little time:
// ten seconds in all. A recorder has no such limit, so whoever is held to it comes over a real
// connection, while recorders use up what is kept. In most tests here the limit is longer than
// anything takes, and the test has it pass for the one connection that is to be cut off (clocked).

// theLimit is that of a test. It is shorter than the one for a body that is kept (postWithin).
const theLimit = support.Hangs

// beyondWhatIsKept is something that is sent to Boxworks when there is no room to keep it.
type beyondWhatIsKept struct {
	what       string
	uses       func(h *hosted, but int) // uses up all the room, but for so many
	path, kind string
	body       string // short, as most are
	long       string // the same, and more than comes in one piece
	by         func(h *hosted) (header string)
	status     int    // of one that came whole
	kept       string // is 1 in the organization's database once one is kept, and 0 before
}

// aPlaceOfItsOwn is how many of everythingBeyond come first and are kept in one of so many places.
// The others share a number of bytes, of which each has only as much as it has sent.
const aPlaceOfItsOwn = 5

// everythingBeyond is one of each kind for each bound there is.
func everythingBeyond(h *hosted) []beyondWhatIsKept {
	const (
		typed = "email=zz-late@example.org&message=zz-late"
		read  = `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"mark_read","arguments":{"submission_id":"zz-box-1"}}}`
		isIn  = "SELECT count(*) FROM submissions WHERE instr(data, 'zz-late') > 0"
	)
	more, blanks := "&more="+strings.Repeat("and more ", 3000), strings.Repeat(" ", 30_000)
	parts, withFile := aFileIn(100)
	_, withLargeFile := aFileIn(200 << 10)
	nobody := func(*hosted) string { return "X-Forwarded-For: 203.0.113.250" }
	member := func(h *hosted) string {
		return "Cookie: " + auth.CookieName + "=" + h.as(h.ben, h.box).cookie(auth.CookieName)
	}
	agent := func(h *hosted) string { return "Authorization: Bearer " + h.token(h.ben, h.box) }
	aForm, isMade := rootOf(h.box)+"/admin/forms/new", "SELECT count(*) FROM forms WHERE name LIKE 'zz-late%'"
	isRead := "SELECT read FROM submissions WHERE id = 'zz-box-1'"
	return []beyondWhatIsKept{
		{"a message", (*hosted).visitorsUseAll, "/f/zz-box-f", urlencoded, typed, typed + more, nobody, http.StatusOK, isIn},
		{"a message with a file", (*hosted).visitorsUseAll, "/f/zz-box-f", parts, withFile, withLargeFile, nobody, http.StatusOK,
			"SELECT count(*) FROM submissions WHERE instr(data, 'zz-with-a-file') > 0"},
		{"a sign-up", (*hosted).visitorsUseAll, "/w/zz-box-w", urlencoded, typed, typed + more, nobody, http.StatusOK,
			"SELECT count(*) FROM waitlist_entries WHERE email = 'zz-late@example.org'"},
		{"a new form, by a member", (*hosted).itsOwnUseAll, aForm, urlencoded, "name=zz-late", "name=zz-late" + more, member, http.StatusFound, isMade},
		{"a question, by an agent", (*hosted).itsOwnUseAll, "/mcp", "application/json", read, read + blanks, agent, http.StatusOK, isRead},
		{"a new form, with 64 MB of all organizations", (*hosted).othersUseAll, aForm, urlencoded, "name=zz-late", "name=zz-late" + more, member, http.StatusFound, isMade},
		{"a question, with 64 MB of all organizations", (*hosted).othersUseAll, "/mcp", "application/json", read, read + blanks, agent, http.StatusOK, isRead},
	}
}

// unfinishedUntilTheEnd begins so many posts, none of which has an end before the test has one.
func (h *hosted) unfinishedUntilTheEnd(many int, begin func(n int) *partSent) {
	h.t.Helper()
	var open []*partSent
	h.t.Cleanup(func() {
		for _, u := range open {
			u.goes <- io.ErrUnexpectedEOF
		}
		for _, u := range open {
			support.Within(h.t, support.Hangs, u.gives, "the answer to "+u.what+" that broke off")
		}
	})
	if n := h.opens(func() {
		for n := range many {
			open = append(open, begin(n))
		}
	}); n != 0 {
		h.t.Fatalf("ORG-AC30 %d are to be kept, and for them %d databases are opened", many, n)
	}
}

// visitorsUseAll that is kept of what visitors send: 64 MB, in which each has the 64 KB that a
// post may be long.
func (h *hosted) visitorsUseAll(but int) {
	h.t.Helper()
	h.unfinishedUntilTheEnd(64<<20/(64<<10)-but, func(n int) *partSent {
		return sendsPart(h.t, "a post", strings.NewReader("message=zz"), nil, func(body io.Reader) answer {
			return newVisitor(h.t, h).sendsFrom(fmt.Sprintf("203.0.113.%d", n/atOnceFromOnePlace+1), "/f/zz-acme-f", asJSON, urlencoded, body)
		})
	})
}

// itsOwnUseAll that is kept of what the members and agents of Boxworks send.
func (h *hosted) itsOwnUseAll(but int) {
	h.t.Helper()
	ben := h.as(h.ben, h.box)
	h.unfinishedUntilTheEnd(keptOfOne-but, func(int) *partSent {
		return sendsPart(h.t, "a new form", strings.NewReader("name=zz"), nil, func(body io.Reader) answer { return ben.twin().sendsBody("/admin/forms/new", body) })
	})
}

// othersUseAll that is kept of what the members and agents of all organizations send: 64 MB, in
// questions as long as one may be, from four organizations of which each may have 20.
func (h *hosted) othersUseAll(but int) {
	h.t.Helper()
	kim, err := h.main.CreateAccount("kim@people.example", theirPassphrase, "2027-01")
	if err != nil {
		h.t.Fatal(err)
	}
	tokens := []string{h.token(h.ada, h.acme)}
	for name, who := range map[string]access.User{"Of Mia": h.mia, "Of Jon": h.jon, "Of Kim": kim} { // each may have one
		one, err := h.main.CreateOrganization(name, who.ID)
		if err != nil {
			h.t.Fatal(err)
		}
		tokens = append(tokens, h.token(who, one.ID))
	}
	long := strings.Repeat(" ", mcpserver.MaxRequestBody)
	h.unfinishedUntilTheEnd(64<<20/mcpserver.MaxRequestBody-but, func(n int) *partSent {
		return sendsPart(h.t, "a question", strings.NewReader(long), nil, func(body io.Reader) answer { return h.questions(tokens[n%len(tokens)], body) })
	})
}

// onePlace is the service with one place, on real connections whose time passes when the test says so.
func onePlace(t *testing.T) (h *hosted, site string, by *clocked) {
	t.Helper()
	h = theService(t, func(d *hostedDeps) {
		withAgents(d)
		d.limits = orgs.Limits{Open: 1, Most: 1, Wait: support.Hangs, Idle: 10 * time.Minute, Connections: 2}
		d.beyond = theLimit
	})
	site, by = listensByAClock(t, h)
	return h, site, by
}

// begins sends the headers and a half of the body, and returns once somebody reads it.
func (one beyondWhatIsKept) begins(t *testing.T, h *hosted, site, body string) *begun {
	t.Helper()
	return begins(t, site, one.path, one.kind, body, one.by(h))
}

// beginsBeyond is begins, and fails unless the organization is open to read the rest within the limit.
func (one beyondWhatIsKept) beginsBeyond(t *testing.T, h *hosted, site string, by *clocked, body string) (*begun, *clockedConn) {
	t.Helper()
	b := one.begins(t, h, site, body)
	its := by.of(t, b)
	its.isLimited(t, one.what, theLimit)
	return b, its
}

// isTaken fails unless one that has come whole is answered so and kept once.
func (one beyondWhatIsKept) isTaken(t *testing.T, h *hosted, when string, b *begun) {
	t.Helper()
	if status, said, err := b.hears(longest); status != one.status || err != nil || strings.Contains(said, "isError") {
		t.Errorf("ORG-AC30 %s %s is answered %d %.200q, %v; want %d", one.what, when, status, said, err, one.status)
	}
	one.isKept(t, h, when, "1")
}

func (one beyondWhatIsKept) isKept(t *testing.T, h *hosted, when, want string) {
	t.Helper()
	h.in(h.box, func(s *store.Store) {
		if got := value(t, s.DB(), one.kept); got != want {
			t.Errorf("ORG-AC19 of %s %s %s are kept, want %s", one.what, when, got, want)
		}
	})
}

// eachBeyond has something done for each of these, by its place in the list.
func eachBeyond(t *testing.T, all []beyondWhatIsKept, do func(t *testing.T, which int)) {
	for which, one := range all {
		t.Run(one.what, func(t *testing.T) {
			t.Parallel()
			do(t, which)
		})
	}
}

// TestWhoeverSendsSlowlyBeyondWhatIsKeptIsCutOff: one that stops halfway, and one that goes on byte
// by byte. It is answered as one that broke off, its place is free for another organization, and
// what comes whole after it is taken, with as little room as before.
func TestWhoeverSendsSlowlyBeyondWhatIsKeptIsCutOff(t *testing.T) { // ORG-AC30, ORG-AC19, E3, E12
	t.Parallel()
	for how, goesOn := range map[string]bool{"stops halfway": false, "goes on byte by byte": true} {
		t.Run(how, func(t *testing.T) {
			t.Parallel()
			eachBeyond(t, everythingBeyond(&hosted{}), func(t *testing.T, which int) {
				h, site, by := onePlace(t)
				one := everythingBeyond(h)[which]
				ada := h.as(h.ada, h.acme)
				one.uses(h, 0)
				slow, its := one.beginsBeyond(t, h, site, by, one.long)
				its.passes(t, theLimit/2)
				if goesOn { // which gives it no more time
					go trickles(slow.conn, slow.rest)
					its.isReadOn(t, one.what)
				}
				its.passes(t, theLimit/2)
				if goesOn {
					slow.isEnded(t, one.what+" that never ends")
				} else if status, said, err := slow.hears(longest); status != http.StatusBadRequest || err != nil {
					t.Errorf("ORG-AC30 %s that %s is answered %d %.200q, %v; want 400 as for one that broke off", one.what, how, status, said, err)
				}
				if t.Failed() {
					return // it has the place, and nobody gets another
				}
				if a := ada.get(ada.root + "/admin/forms"); a.status != http.StatusOK {
					t.Fatalf("ORG-AC30 %s to Boxworks that %s is cut off, and a member of Acme is answered %d", one.what, how, a.status)
				}
				one.isKept(t, h, "that "+how, "0")
				whole := one.begins(t, h, site, one.body)
				whole.sendsTheRest(t)
				one.isTaken(t, h, "that comes whole", whole)
			})
		})
	}
}

// TestTheTimeBeyondWhatIsKeptBeginsWithAPlace: whoever has sent all of it, and waits for a place
// longer than the limit, is not refused for it.
func TestTheTimeBeyondWhatIsKeptBeginsWithAPlace(t *testing.T) { // ORG-AC30, ORG-AC19, E12
	t.Parallel()
	eachBeyond(t, everythingBeyond(&hosted{}), func(t *testing.T, which int) {
		h, ends := full(t, func(d *hostedDeps) {
			withAgents(d)
			d.limits.Wait, d.beyond = support.Hangs, theLimit
		})
		site, by := listensByAClock(t, h)
		one := everythingBeyond(h)[which]
		one.uses(h, 0)
		b := asks(t, site, one.path, one.kind, one.long, one.by(h), "Connection: close")
		b.sendsTheRest(t)
		if status, said, err := b.hears(time.Second); err == nil {
			t.Fatalf("with no place free %s is answered %d %.200q, so this tests nothing", one.what, status, said)
		}
		by.of(t, b).passes(t, theLimit)
		ends()
		one.isTaken(t, h, "that waited for a place", b)
	})
}

// TestTheTimeBeyondWhatIsKeptEndsWithTheBody: an answer that takes longer arrives whole, and what was
// asked is done. One that begins later, and has only a half, is cut off meanwhile.
func TestTheTimeBeyondWhatIsKeptEndsWithTheBody(t *testing.T) { // ORG-AC30, ORG-AC19, F7
	t.Parallel()
	eachBeyond(t, everythingBeyond(&hosted{}), func(t *testing.T, which int) {
		h, _, _ := onePlace(t)
		one := everythingBeyond(h)[which]
		one.uses(h, 0)
		one.isKept(t, h, "before any is sent", "0") // which opens the database, so that the turn can be held
		h.settled()
		letGo := dbfail.HoldTurn(t, h.file(h.box))
		asked := make(chan context.Context, 2)
		site, by := listensByAClock(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			asked <- r.Context()
			h.ServeHTTP(w, r)
		}))
		waits := one.begins(t, h, site, one.body)
		waits.sendsTheRest(t)
		its := by.of(t, waits)
		its.hasNoLimit(t, one.what+" that has come whole")
		later, itsOwn := one.beginsBeyond(t, h, site, by, one.long)
		itsOwn.passes(t, theLimit)
		if later.isEnded(t, one.what+" that stops halfway"); t.Failed() {
			return // no time was up, so the rest would test nothing
		}
		if at := its.limit(); !at.IsZero() {
			t.Errorf("ORG-AC30 %s has come whole, and has a limit again while it waits for its answer: %v", one.what, time.Until(at))
		}
		if err := (<-asked).Err(); err != nil {
			t.Errorf("ORG-AC30 %s has come whole, and is ended before it is answered: %v", one.what, err)
		}
		letGo()
		one.isTaken(t, h, "whose answer takes longer than the limit", waits)
	})
}

// TestWhatIsKeptHasItsTimeAsBefore: one that has the last room there is goes on when another, which
// came later and found none, is cut off.
func TestWhatIsKeptHasItsTimeAsBefore(t *testing.T) { // ORG-AC30, ORG-AC19
	t.Parallel()
	eachBeyond(t, everythingBeyond(&hosted{})[:aPlaceOfItsOwn], func(t *testing.T, which int) {
		h, site, by := onePlace(t)
		one := everythingBeyond(h)[which]
		one.uses(h, 1)
		first := one.begins(t, h, site, one.body)
		later, its := one.beginsBeyond(t, h, site, by, one.long)
		by.of(t, first).passes(t, theLimit)
		its.passes(t, theLimit)
		if later.isEnded(t, one.what+" beyond what is kept"); t.Failed() {
			return
		}
		first.sendsTheRest(t)
		one.isTaken(t, h, "that is kept while it is read", first)
	})
}

// TestSlow_WhatIsSentBeyondWhatIsKeptHasTenSeconds in the service as it is started. An install knows
// nothing of it: what somebody sends slowly there is taken after that time.
func TestSlow_WhatIsSentBeyondWhatIsKeptHasTenSeconds(t *testing.T) { // ORG-AC30, ORG-AC29, E12
	t.Parallel()
	const limit = 10 * time.Second
	h := theService(t, withAgents)
	site := listens(t, h)
	h.visitorsUseAll(0)
	h.itsOwnUseAll(0)

	install, s, _ := public(t, func(d *serverDeps) { d.cfg.MCPEnabled = true })
	token, _, err := s.CreateAPIToken(theAdmin(t, s).ID, "Assistant", []string{"read", "write"}, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	itsSite := listens(t, install)
	onIt := map[string]func(t *testing.T) *begun{
		"a message": func(t *testing.T) *begun { return begins(t, itsSite, "/f/f1", urlencoded, "message=zz-late") },
		"a question": func(t *testing.T) *begun {
			return begins(t, itsSite, "/mcp", "application/json", initialize, "Authorization: Bearer "+token)
		},
	}

	t.Run("each", func(t *testing.T) {
		for _, one := range everythingBeyond(h)[:aPlaceOfItsOwn] {
			t.Run(one.what, func(t *testing.T) {
				t.Parallel()
				began := time.Now()
				slow := one.begins(t, h, site, one.long)
				status, said, err := slow.hears(longest)
				took := time.Since(began)
				if status != http.StatusBadRequest || err != nil {
					t.Fatalf("ORG-AC30 %s that stops halfway is answered %d %.200q, %v; want 400", one.what, status, said, err)
				}
				if took < limit || took > 2*limit {
					t.Errorf("ORG-AC30 %s that stops halfway is cut off after %v, want %v", one.what, took, limit)
				}
			})
		}
		// Each begins as it is its turn to run: an install waits for minutes, and not for ever.
		for what, comes := range onIt {
			t.Run(what+" on an install", func(t *testing.T) {
				t.Parallel()
				b := comes(t)
				<-time.After(limit + time.Second) // the time itself is what is tested
				b.sendsTheRest(t)
				if status, said, err := b.hears(longest); status != http.StatusOK || err != nil {
					t.Errorf("ORG-AC29 %s that an install is sent slowly is answered %d %.200q, %v", what, status, said, err)
				}
			})
		}
	})
}

// TestWhatNobodyReadsAheadHasASecondOnceItIsAnswered: of a kind that is not read, there is room or
// not, so its answer begins while the rest still comes, with the organization open. From then on
// the rest has unreadWithin, however slowly it goes on.
func TestWhatNobodyReadsAheadHasASecondOnceItIsAnswered(t *testing.T) { // ORG-AC30, PAY-AC31, E3, E12
	t.Parallel()
	for what, kind := range map[string]string{"text": "text/plain", "parts without a boundary": "multipart/form-data"} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			h, site, by := onePlace(t)
			one := everythingBeyond(h)[0] // a message
			one.kind = kind
			ada := h.as(h.ada, h.acme)
			// Not asking first whether to send it, and staying: what is left of it is read.
			slow := newBegun(dial(t, site))
			slow.rest = one.long
			if _, err := fmt.Fprintf(slow.conn, "POST %s HTTP/1.1\r\nHost: x\r\nContent-Type: %s\r\nContent-Length: %d\r\nAccept: text/html\r\n\r\n", one.path, one.kind, len(one.long)); err != nil {
				t.Fatal(err)
			}
			slow.sendsHalf(t)
			go trickles(slow.conn, slow.rest) // for minutes
			// No time passes here but the real one: which limit there is changes as the answer begins.
			by.of(t, slow).isLimited(t, what+" once it is answered", howLong(unreadWithin))
			if slow.isEnded(t, what+" that never ends"); t.Failed() {
				return // it has the place, and nobody gets another
			}
			if a := ada.get(ada.root + "/admin/forms"); a.status != http.StatusOK {
				t.Fatalf("ORG-AC30 %s to Boxworks that never ends is cut off, and a member of Acme is answered %d", what, a.status)
			}
		})
	}
}
