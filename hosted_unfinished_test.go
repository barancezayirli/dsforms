package main

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/orgs"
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
	ada := h.as(h.ada, h.acme)
	req := httptest.NewRequest("POST", site+ada.root+path, body)
	req.Header.Set("Content-Type", urlencoded)
	return ada.send(req)
}

// agentSends is what an agent of Acme's asks.
func (h *hosted) agentSends(body io.Reader) answer {
	req := mcpRequest("", h.token(h.ada, h.acme))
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
