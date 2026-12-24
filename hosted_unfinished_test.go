package main

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/auth"
	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/orgs"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// Somebody sends what they send slowly, which they may for minutes. It costs nobody else
// anything: no organization is kept open for it, and one place has only so many of them.

// atOnceFromOnePlace is how many posts from one place may be unfinished.
const atOnceFromOnePlace = 20

// slowly is a body of which a part has come, and the rest comes when the test says so.
type slowly struct {
	first, rest io.Reader
	began       chan struct{} // closed when the rest is waited for
	goes        chan error    // nil has the rest come, and an error is the end of the connection
	went        bool
}

func (s *slowly) Read(p []byte) (int, error) {
	if !s.went {
		if n, err := s.first.Read(p); n > 0 || err != io.EOF {
			return n, err
		}
		s.went = true
		close(s.began)
		if err := <-s.goes; err != nil {
			s.rest = nil
		}
	}
	if s.rest == nil {
		return 0, io.ErrUnexpectedEOF
	}
	return s.rest.Read(p)
}

// partSent is a request whose body has come in part.
type partSent struct {
	t     *testing.T
	what  string
	goes  chan error
	gives chan answer
}

// sendsPart sends a request with the first part of its body, and returns when the rest is waited
// for: whoever answers without it has not read it.
func sendsPart(t *testing.T, what string, first, rest io.Reader, send func(body io.Reader) answer) *partSent {
	t.Helper()
	u := &partSent{t: t, what: what, goes: make(chan error, 1), gives: make(chan answer, 1)}
	body := &slowly{first: first, rest: rest, began: make(chan struct{}), goes: u.goes}
	go func() { u.gives <- send(body) }()
	select {
	case <-body.began:
	case a := <-u.gives:
		t.Fatalf("%s is answered %d before the rest of it has come", what, a.status)
	case <-time.After(support.Hangs):
		t.Fatalf("after %v nobody has read %s", support.Hangs, what)
	}
	return u
}

// ends sends the rest, or breaks off with an error, and gives the answer.
func (u *partSent) ends(how error) answer {
	u.t.Helper()
	u.goes <- how
	return support.Within(u.t, support.Hangs, u.gives, "the answer to "+u.what)
}

// inTwo is a body cut in the middle.
func inTwo(body string) (first, rest io.Reader) {
	half := len(body) / 2
	return strings.NewReader(body[:half]), strings.NewReader(body[half:])
}

// TestWhoeverSendsSlowlyKeepsNoOrganizationsPlace: there is room for one organization alone.
// Something is sent to Acme and does not end. Boxworks answers its visitors and its members, and
// what was sent is taken when it has come whole.
func TestWhoeverSendsSlowlyKeepsNoOrganizationsPlace(t *testing.T) { // ORG-AC30, ORG-AC19, E3, E12
	t.Parallel()
	const typed = "email=zz-slow@example.org&message=zz-slow"
	parts, withFile := aFileIn(200 << 10)
	visitor := func(path, kind string) func(h *hosted, body io.Reader) answer {
		return func(h *hosted, body io.Reader) answer {
			return newVisitor(h.t, h).sendsFrom("203.0.113.20", path, chrome, kind, body)
		}
	}
	for what, one := range map[string]struct {
		body   string
		send   func(h *hosted, body io.Reader) answer
		status int
		table  string // where it is kept
		mark   string
	}{
		"a message":                 {typed, visitor("/f/zz-acme-f", urlencoded), http.StatusFound, "submissions", "zz-slow"},
		"a message with a file":     {withFile, visitor("/f/zz-acme-f", parts), http.StatusFound, "submissions", "zz-with-a-file"},
		"a sign-up":                 {typed, visitor("/w/zz-acme-w", urlencoded), http.StatusFound, "waitlist_entries", "zz-slow"},
		"a new form, by a member":   {"name=zz-slow", func(h *hosted, body io.Reader) answer { return h.memberSends("/admin/forms/new", body) }, http.StatusFound, "forms", "zz-slow"},
		"a question, by an agent":   {initialize, (*hosted).agentSends, http.StatusOK, "", ""},
		"all are read, by a member": {typed, func(h *hosted, body io.Reader) answer { return h.memberSends("/admin/forms/zz-acme-f/read-all", body) }, http.StatusFound, "", ""},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			h := theService(t, func(d *hostedDeps) {
				withAgents(d)
				d.limits = orgs.Limits{Open: 1, Most: 1, Wait: 5 * time.Second, Idle: 10 * time.Minute, Connections: 2}
			})
			first, rest := inTwo(one.body)
			ben := h.as(h.ben, h.box)
			slow := sendsPart(t, what, first, rest, func(body io.Reader) answer { return one.send(h, body) })
			for n := range 3 {
				if a := writes(t, h, n, "/f/zz-box-f", chrome, "message=zz-meanwhile"); a.status != http.StatusFound {
					t.Errorf("ORG-AC30 %s to Acme is unfinished, and a visitor of Boxworks is answered %d, want thanks", what, a.status)
					break
				}
			}
			if a := ben.get(ben.root + "/admin/forms"); a.status != http.StatusOK {
				t.Errorf("ORG-AC30 %s to Acme is unfinished, and a member of Boxworks is answered %d", what, a.status)
			}
			if a := slow.ends(nil); a.status != one.status {
				t.Errorf("ORG-AC19 %s that has come whole is answered %d, want %d", what, a.status, one.status)
			}
			if one.table == "" {
				return
			}
			column := map[string]string{"forms": "name"}[one.table]
			if column == "" {
				column = "data || " + map[string]string{"submissions": "''", "waitlist_entries": "email"}[one.table]
			}
			h.in(h.acme, func(s *store.Store) {
				if n := value(t, s.DB(), "SELECT count(*) FROM "+one.table+" WHERE instr("+column+", ?) > 0", one.mark); n != "1" {
					t.Errorf("ORG-AC19 %s that has come whole is kept %s times, want once", what, n)
				}
			})
		})
	}
}

// memberSends is a post by Ada to a page of Acme.
func (h *hosted) memberSends(path string, body io.Reader) answer {
	return h.as(h.ada, h.acme).sendsBody(path, body)
}

// sendsBody is a post to a page of the visitor's organization, of whatever comes out of body.
func (v *visitor) sendsBody(path string, body io.Reader) answer {
	req := httptest.NewRequest("POST", site+v.root+path, body)
	req.Header.Set("Content-Type", urlencoded)
	return v.send(req)
}

// agentSends is what an agent of Acme's asks.
func (h *hosted) agentSends(body io.Reader) answer {
	return h.questions(h.token(h.ada, h.acme), body)
}

// questions is what an agent with a token asks.
func (h *hosted) questions(token string, body io.Reader) answer {
	req := mcpRequest("", token)
	req.Body, req.ContentLength = io.NopCloser(body), -1
	return newVisitor(h.t, h).send(req)
}

// TestOnePlaceHasSoManyUnfinishedPosts over all organizations, whichever address of its network
// each comes from: the next is told to come again, at once and whatever its own body does. Nobody
// else is, and each that ends makes room, also one that breaks off.
func TestOnePlaceHasSoManyUnfinishedPosts(t *testing.T) { // ORG-AC30, E3, E16
	t.Parallel()
	h := theService(t, nil)
	to := []string{"/f/zz-acme-f", "/f/zz-box-f", "/w/zz-acme-w", "/w/zz-box-w"}
	n := 0
	from := func() string { n++; return fmt.Sprintf("2001:db8:5:5::%x", n) } // one connection has them all
	one := func(ip, path string) *partSent {
		n++
		mark := fmt.Sprintf("email=zz-open-%d@example.org&message=zz-open-%d", n, n)
		first, rest := inTwo(mark)
		return sendsPart(t, "a post to "+path, first, rest, func(body io.Reader) answer {
			return newVisitor(t, h).sendsFrom(ip, path, chrome, urlencoded, body)
		})
	}
	whole := func(ip, path, accept string) answer {
		n++
		return newVisitor(t, h).sendsFrom(ip, path, accept, urlencoded, strings.NewReader(fmt.Sprintf("email=zz-whole-%d@example.org&message=zz-whole", n)))
	}
	var open []*partSent
	for i := range atOnceFromOnePlace {
		open = append(open, one(from(), to[i%len(to)]))
	}
	full := func(when string) {
		t.Helper()
		for _, path := range to {
			a := soonAnswered(t, path+" "+when, func() answer { return whole(from(), path, chrome) })
			ownPage(t, "E3 "+path+" "+when, a, http.StatusTooManyRequests, "Too many tries")
			a = soonAnswered(t, path+" "+when, func() answer { return whole(from(), path, asJSON) })
			ownJSON(t, "E3 "+path+" "+when, a, http.StatusTooManyRequests)
		}
	}
	full("with 20 unfinished")
	thanked(t, "somebody else, with 20 of one place unfinished", whole("203.0.113.77", to[0], chrome))
	thanked(t, "the network beside it", whole("2001:db8:5:6::1", to[1], chrome))

	thanked(t, "one that has come whole", open[0].ends(nil))
	thanked(t, "the next, with 19 unfinished", whole(from(), to[2], chrome))
	open[0] = one(from(), to[0])
	full("with 20 unfinished again")
	if a := open[1].ends(io.ErrUnexpectedEOF); a.status != http.StatusBadRequest {
		t.Errorf("E3 one that broke off is answered %d", a.status)
	}
	open[1] = one(from(), to[1])
	full("with another in the place of one that broke off")
	for _, u := range open {
		thanked(t, u.what+", which has come whole", u.ends(nil))
	}
	for range 2 * atOnceFromOnePlace { // one after another, none is unfinished
		thanked(t, "one after another", whole(from(), to[3], chrome))
	}
}

// keptOfOne is how many requests of the members and agents of one organization are kept while they
// are read, before it is opened for them.
const keptOfOne = 20

// TestAnOrganizationHasSoManyUnfinishedRequestsKept, of its members and its agents together. For the
// next it is opened, which takes one place, its own, however many more there are; and each
// that ends makes room. Another organization has as many of its own.
func TestAnOrganizationHasSoManyUnfinishedRequestsKept(t *testing.T) { // ORG-AC30, E3, E12
	t.Parallel()
	h := theService(t, withAgents)
	n := 0
	begin := func(id string, who access.User) *partSent {
		t.Helper()
		if n++; n%2 == 0 {
			token := h.tokenNamed(who, id, fmt.Sprint("Assistant ", n))
			first, rest := inTwo(initialize)
			return sendsPart(t, "a question", first, rest, func(body io.Reader) answer { return h.questions(token, body) })
		}
		v := h.as(who, id)
		first, rest := inTwo(fmt.Sprint("name=zz-slow-", n))
		return sendsPart(t, "a new form", first, rest, func(body io.Reader) answer { return v.sendsBody("/admin/forms/new", body) })
	}
	ends := func(u *partSent) {
		t.Helper()
		if a := u.ends(nil); a.status != http.StatusOK && (a.status != http.StatusFound || !strings.Contains(a.to, "/admin/forms/")) {
			t.Errorf("ORG-AC30 %s that has come whole is answered %d, to %q", u.what, a.status, a.to)
		}
	}
	opened := func(when string, want int, do func()) {
		t.Helper()
		if n := h.opens(do); n != want {
			t.Errorf("ORG-AC30 %s: %d databases are opened, want %d", when, n, want)
		}
	}
	var open, more []*partSent
	opened("20 begin in Acme", 0, func() {
		for range keptOfOne {
			open = append(open, begin(h.acme, h.ada))
		}
	})
	opened("four more", 1, func() {
		for range 4 {
			more = append(more, begin(h.acme, h.ada))
		}
	})
	var theirs []*partSent
	opened("20 in Boxworks", 0, func() {
		for range keptOfOne {
			theirs = append(theirs, begin(h.box, h.ben))
		}
	})
	for _, u := range more {
		ends(u)
	}
	ends(open[0])
	if a := open[1].ends(io.ErrUnexpectedEOF); a.status < 400 || a.status >= 500 {
		t.Errorf("ORG-AC30 %s that breaks off is answered %d", open[1].what, a.status)
	}
	h.closesAll()
	opened("two in the places of one that ended and one that broke off", 0, func() {
		open[0], open[1] = begin(h.acme, h.ada), begin(h.acme, h.ada)
	})
	opened("and one more", 1, func() { more = []*partSent{begin(h.acme, h.ada)} })
	for _, u := range slices.Concat(open, more, theirs) {
		ends(u)
	}
}

// TestAnAgentOfTheServiceHasAsLongAsAnybody for what it asks: its connection is ended then, also
// beyond the twenty that are kept. A question that came whole in time has no limit any more,
// however long its answer takes.
func TestAnAgentOfTheServiceHasAsLongAsAnybody(t *testing.T) { // ORG-AC30, E3
	t.Parallel()
	p := newProgram(t, strict.path(t))
	o := aFolderOfTwo(t, p.data())
	main, err := service.Open(p.data())
	if err != nil {
		t.Fatal(err)
	}
	token, _, err := main.For(o.acme).CreateAPIToken(o.ada.ID, "Assistant", []string{"read", "write"}, nil, 0)
	if err := errors.Join(err, main.Close()); err != nil {
		t.Fatal(err)
	}
	p.last = append(p.hosting(), "MCP_ENABLED=true", "MCP_ALLOW_INSECURE=true")
	site := p.start(t)
	begin := func(question string, n int) *begun {
		return begins(t, site, "/mcp", "application/json", question, "Authorization: Bearer "+token, fmt.Sprint("X-Forwarded-For: 198.51.100.", n))
	}
	first := begin(initialize, 100) // which opens the database, so that the turn can be held
	first.sendsTheRest(t)
	if status, said, err := first.hears(longest); status != http.StatusOK {
		t.Fatalf("an agent is answered %d %q, %v", status, said, err)
	}

	letGo := dbfail.HoldTurn(t, p.data("orgs", o.acme+".db"))
	waits := begin(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"mark_read","arguments":{"submission_id":"zz-acme-1"}}}`, 101)
	waits.sendsTheRest(t)
	var slow []*begun
	for n := range keptOfOne + 2 {
		slow = append(slow, begin(initialize, n+1))
	}
	for _, b := range slow {
		if b.isEnded(t, "a question that never ends"); t.Failed() {
			return // and none of the others would be
		}
	}
	letGo()
	if status, said, err := waits.hears(longest); status != http.StatusOK || strings.Contains(said, "isError") {
		t.Errorf("ORG-AC30 a question that came in time, and is answered after it, is answered %d %q, %v", status, said, err)
	}
	p.stop()
	db := openRead(t, p.data("orgs", o.acme+".db"))
	defer db.Close()
	if value(t, db, "SELECT read FROM submissions WHERE id = 'zz-acme-1'") != "1" {
		t.Error("ORG-AC30 and what it asked for is not done")
	}
}

// TestNothingIsReadOfWhoIsNotLetIn: they are answered before what they send has come.
func TestNothingIsReadOfWhoIsNotLetIn(t *testing.T) { // ORG-AC30, ORG-AC10, E3
	t.Parallel()
	h := theService(t, withAgents)
	member := func(v *visitor) func(io.Reader) answer {
		v.root = rootOf(h.acme)
		return func(body io.Reader) answer { return v.sendsBody("/admin/forms/new", body) }
	}
	agent := func(token string) func(io.Reader) answer {
		return func(body io.Reader) answer { return h.questions(token, body) }
	}
	stranger := newVisitor(t, h)
	stranger.hold(auth.CookieName, "zz-no-session")
	for what, tc := range map[string]struct {
		status int
		send   func(io.Reader) answer
	}{
		"nobody signed in":           {http.StatusFound, member(newVisitor(t, h))},
		"a session that never was":   {http.StatusFound, member(stranger)},
		"a member of another":        {http.StatusNotFound, member(h.as(h.ben, h.box))},
		"an agent without a token":   {http.StatusUnauthorized, agent("")},
		"a token that never was":     {http.StatusUnauthorized, agent("zz-no-token")},
		"a session, sent as a token": {http.StatusUnauthorized, agent(h.as(h.ada, h.acme).cookie(auth.CookieName))},
	} {
		body := &slowly{first: strings.NewReader("name=zz"), rest: strings.NewReader("-slow"), began: make(chan struct{}), goes: make(chan error, 1)}
		var a answer
		if n := h.opens(func() { a = soonAnswered(t, what, func() answer { return tc.send(body) }) }); n != 0 {
			t.Errorf("ORG-AC30 for %s %d databases are opened", what, n)
		}
		if a.status != tc.status {
			t.Errorf("ORG-AC10 %s is answered %d, want %d", what, a.status, tc.status)
		}
		if left, _ := io.ReadAll(body.first); string(left) != "name=zz" {
			t.Errorf("ORG-AC30 of what %s sends all but %q was read", what, left)
		}
	}
}

// TestWhatVisitorsSendIsKeptUpToATotal of 64 MB for the whole service, before the organization is
// opened for it. Beyond that a post is read as it comes, with its organization open: nobody is
// refused for it. What members and agents send does not count toward it.
func TestWhatVisitorsSendIsKeptUpToATotal(t *testing.T) { // ORG-AC30, ORG-AC19, E3, E12
	t.Parallel()
	const (
		each   = 63 << 10 // of the 64 KB that a post may have
		within = 1000     // are under 64 MB, whether or not a whole post is counted for each
		beyond = 1100     // are over it
	)
	h := theService(t, withAgents)
	text := strings.Repeat("zz-wide ", each/8)
	begin := func(place int, path string) *partSent {
		return sendsPart(t, "a post", strings.NewReader("message="+text), strings.NewReader("zz-end"), func(body io.Reader) answer {
			return newVisitor(t, h).sendsFrom(fmt.Sprintf("203.0.113.%d", place+1), path, chrome, urlencoded, body)
		})
	}
	var open []*partSent
	begins := func(when string, upTo, want int) {
		t.Helper()
		if n := h.opens(func() {
			for len(open) < upTo {
				open = append(open, begin(len(open)/atOnceFromOnePlace, "/f/zz-acme-f"))
			}
		}); n != want {
			t.Errorf("ORG-AC30 %s: %d databases are opened, want %d", when, n, want)
		}
	}
	begins("with 61 MB of what visitors send", within, 0)
	begins("with 67 MB", beyond, 1)
	ben := h.as(h.ben, h.box)
	var theirs *partSent
	if n := h.opens(func() {
		first, rest := inTwo("name=zz-slow")
		theirs = sendsPart(t, "a new form", first, rest, func(body io.Reader) answer { return ben.sendsBody("/admin/forms/new", body) })
	}); n != 0 {
		t.Error("ORG-AC30 what visitors send is counted for a member too")
	}
	if a := theirs.ends(nil); a.status != http.StatusFound {
		t.Errorf("ORG-AC30 the member is answered %d", a.status)
	}
	thanked(t, "with 67 MB of what others send, a visitor of Boxworks", writes(t, h, 1, "/f/zz-box-f", chrome, "message=zz-short"))
	thanked(t, "the first of them", open[0].ends(nil))
	thanked(t, "the last of them", open[len(open)-1].ends(nil))
	breakOff := func(all []*partSent) {
		t.Helper()
		for _, u := range all {
			u.goes <- io.ErrUnexpectedEOF
		}
		for _, u := range all {
			if a := support.Within(t, support.Hangs, u.gives, "the answer to a post that broke off"); a.status != http.StatusBadRequest {
				t.Fatalf("E3 a post that broke off is answered %d", a.status)
			}
		}
	}
	breakOff(open[1 : len(open)-1])
	h.settled()
	if n := h.has(h.acme, "submissions", "zz-end"); n != 2 {
		t.Errorf("ORG-AC19 %d of the two that came whole are kept", n)
	}
	h.closesAll()
	open = nil
	begins("when all of these have ended", within, 0)
	breakOff(open)
}

// TestAnInstallTakesAsManyUnfinishedPostsAsCome.
func TestAnInstallTakesAsManyUnfinishedPostsAsCome(t *testing.T) { // ORG-AC29
	t.Parallel()
	install, _, _ := public(t, nil)
	var open []*partSent
	for i := range 2*atOnceFromOnePlace + 1 {
		first, rest := inTwo(fmt.Sprintf("email=zz-%d@example.org&message=zz-hello", i))
		open = append(open, sendsPart(t, "a post", first, rest, func(body io.Reader) answer {
			return newVisitor(t, install).sendsFrom("203.0.113.20", "/f/f1", chrome, urlencoded, body)
		}))
	}
	for _, u := range open {
		thanked(t, u.what+", which has come whole", u.ends(nil))
	}
}

// TestAFileInAnUnfinishedPostIsKeptNowhere: eight posts have sent nine megabytes each of a file.
// It is not parallel, since the memory and the folder for passing files are the whole program's.
func TestAFileInAnUnfinishedPostIsKeptNowhere(t *testing.T) { // GRD-AC51, ORG-AC30
	const mega, each, many = 1 << 20, 9, 8
	passing := t.TempDir()
	t.Setenv("TMPDIR", passing)
	h := theService(t, nil)
	thanked(t, "the first", writes(t, h, 1, "/f/zz-acme-f", chrome, "message=zz-first"))
	h.settled()
	memory := func() uint64 {
		var m runtime.MemStats
		runtime.GC()
		runtime.GC()
		runtime.ReadMemStats(&m)
		return m.HeapAlloc
	}
	before := memory()
	head, tail := around(chosen("cv", "cv.pdf", ""), text("message", "zz-a-file"))
	var open []*partSent
	for i := range many {
		open = append(open, sendsPart(t, "a post with a file", everyByte(t, head, each*mega, ""), strings.NewReader(tail), func(body io.Reader) answer {
			return newVisitor(t, h).sendsFrom(fmt.Sprintf("203.0.113.%d", i+1), "/f/zz-acme-f", chrome, inPartsType, body)
		}))
	}
	if now := memory(); now > before+many*each*mega/4 {
		t.Errorf("GRD-AC51 with %d MB of files sent, %d MB more are in memory", many*each, (now-before)/mega)
	}
	if all, err := os.ReadDir(passing); err != nil || len(all) > 0 {
		t.Errorf("GRD-AC51 the folder for passing files has %v, %v", all, err)
	}
	for _, u := range open {
		thanked(t, u.what, u.ends(nil))
	}
	if n := h.has(h.acme, "submissions", "cv.pdf (file not kept)"); n != many {
		t.Errorf("GRD-AC51 %d messages name their file, want %d", n, many)
	}
}
