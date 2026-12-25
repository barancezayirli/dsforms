package main

import (
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// Whoever sends something may close the page right after the last byte: a script that does not
// wait, a phone that loses its network. What they sent is kept, whatever has to be done
// before somebody answers for it. A recorder has no connection to lose, so these are real ones.

// gone is a server whose visitors hang up behind the last byte. It is a handler, so that every
// browser and agent of the tests can come through it; they are answered nothing.
type gone struct {
	t         *testing.T
	host      string
	noticed   chan struct{} // that the sender is gone
	served    chan struct{} // that the request has been dealt with
	meanwhile func()        // done when the first is so, before the second is waited for
}

func hangsUp(t *testing.T, r http.Handler) *gone {
	t.Helper()
	g := &gone{t: t, noticed: make(chan struct{}, 1), served: make(chan struct{}, 1), meanwhile: func() {}}
	site := listens(t, http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		defer func() { g.served <- struct{}{} }()
		isGone := sync.OnceFunc(func() {
			select {
			case <-req.Context().Done():
			case <-time.After(support.Hangs):
				t.Errorf("after %v the server has not noticed that the sender is gone", support.Hangs)
			}
			g.noticed <- struct{}{}
		})
		if req.ContentLength == 0 {
			isGone()
		}
		req.Body = endsWhenGone{req.Body, isGone}
		r.ServeHTTP(w, req)
	}))
	g.host = strings.TrimPrefix(site, "http://")
	return g
}

// listens has a handler answer on real connections, with the times that the program gives them.
func listens(t *testing.T, r http.Handler) (site string) {
	t.Helper()
	srv := httptest.NewServer(newServer(r).Handler)
	t.Cleanup(srv.Close)
	return srv.URL
}

// endsWhenGone is a body whose end is given once its sender is known to be gone, so that
// whatever follows the reading does come after that.
type endsWhenGone struct {
	io.ReadCloser
	isGone func()
}

func (b endsWhenGone) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	if err == io.EOF {
		b.isGone()
	}
	return n, err
}

func (g *gone) ServeHTTP(_ http.ResponseWriter, r *http.Request) {
	g.t.Helper()
	conn, err := net.DialTimeout("tcp", g.host, longest)
	if err != nil {
		g.t.Fatal(err)
	}
	r.Host = g.host // an agent's question for another one than it reached is refused
	if err := r.Write(conn); err != nil {
		g.t.Fatal(err)
	}
	if err := conn.Close(); err != nil {
		g.t.Fatal(err)
	}
	select {
	case <-g.noticed:
	case <-g.served:
		select {
		case <-g.noticed: // both are so by now, and noticed was first
			g.served <- struct{}{}
		default:
			g.t.Fatalf("%s was dealt with before the end of it was read, so this tests nothing", r.URL.Path)
		}
	case <-time.After(support.Hangs):
		g.t.Fatalf("after %v the end of %s is not read", support.Hangs, r.URL.Path)
	}
	g.meanwhile()
	support.Within(g.t, support.Hangs, g.served, "the request to be dealt with")
}

// itsUse is that the organization has looked at the token of a question. Whether the tool is still
// used when its agent is gone is the matter of who answers agents, and the same on an install.
const itsUse = "SELECT count(*) = 1 FROM api_tokens WHERE last_used_at <> ''"

// sentThen is something that is sent, and the question to a database which has "1" for an answer
// once it is done: the organization's own, but for itsUse.
type sentThen struct {
	send func(visitor, member *visitor, token string)
	kept string
}

// sentAndGone is everything somebody may send and leave, to a form, a waitlist, and by who is
// signed in at root.
func sentAndGone(form, list, root string) map[string]sentThen {
	const typed = "email=zz-gone@example.org&message=zz-gone"
	post := func(path, accept, kind, body string) func(*visitor, *visitor, string) {
		return func(v, _ *visitor, _ string) {
			v.sendsFrom("203.0.113.20", path, accept, kind, strings.NewReader(body))
		}
	}
	parts, withFile := aFileIn(200 << 10)
	return map[string]sentThen{
		"a message":             {post(form, chrome, urlencoded, typed), "SELECT count(*) = 1 FROM submissions WHERE instr(data, 'zz-gone') > 0"},
		"a message by a script": {post(form, asJSON, urlencoded, typed), "SELECT count(*) = 1 FROM submissions WHERE instr(data, 'zz-gone') > 0"},
		"a message with a file": {post(form, chrome, parts, withFile), "SELECT count(*) = 1 FROM submissions WHERE instr(data, 'zz-with-a-file') > 0"},
		"a sign-up":             {post(list, chrome, urlencoded, typed), "SELECT count(*) = 1 FROM waitlist_entries WHERE email = 'zz-gone@example.org'"},
		"a new form, by a member": {func(_, v *visitor, _ string) { v.post(root+"/admin/forms/new", url.Values{"name": {"zz-gone"}}) },
			"SELECT count(*) = 1 FROM forms WHERE name = 'zz-gone'"},
		"all are read, by a member with nothing to send": {func(_, v *visitor, _ string) {
			v.send(httptest.NewRequest("POST", site+root+"/admin/forms/"+strings.TrimPrefix(form, "/f/")+"/read-all", nil))
		}, "SELECT count(*) = 0 FROM submissions WHERE is_held = 0 AND read = 0"},
		"a question, by an agent": {func(v, _ *visitor, token string) { v.send(mcpRequest(initialize, token)) }, itsUse},
	}
}

// TestWhatWasSentIsKeptWhenItsSenderIsGone: with the organization's database closed, and with as
// many of others in use as may be open, one of which is let go a moment later.
func TestWhatWasSentIsKeptWhenItsSenderIsGone(t *testing.T) { // ORG-AC19, ORG-AC30, E12
	t.Parallel()
	const form, list = "/f/zz-box-f", "/w/zz-box-w"
	for when, begins := range map[string]func(t *testing.T) (h *hosted, letsIn func()){
		"its database is closed": func(t *testing.T) (*hosted, func()) { return theService(t, withAgents), func() {} },
		"no place is free": func(t *testing.T) (*hosted, func()) {
			return full(t, func(d *hostedDeps) { withAgents(d); d.limits.Wait = support.Hangs })
		},
	} {
		for what := range sentAndGone(form, list, "") {
			t.Run(when+"/"+what, func(t *testing.T) {
				t.Parallel()
				h, letsIn := begins(t)
				ben, token := h.as(h.ben, h.box), h.token(h.ben, h.box)
				one := sentAndGone(form, list, ben.root)[what]
				g := hangsUp(t, h)
				g.meanwhile, ben.r = letsIn, g
				one.send(newVisitor(t, g), ben, token)
				h.settled()
				db := h.main.DB()
				if one.kept != itsUse {
					h.in(h.box, func(s *store.Store) { db = s.DB() })
				}
				if value(t, db, one.kept) != "1" {
					t.Errorf("ORG-AC19 %s, whose sender is gone right after the last byte, is lost while %s", what, when)
				}
			})
		}
	}
}

// TestWhoeverIsGoneIsWaitedForNoLongerThanAnybody: no place comes free, and what was sent ends
// as that of anybody else does, with nothing kept.
func TestWhoeverIsGoneIsWaitedForNoLongerThanAnybody(t *testing.T) { // ORG-AC30, E12
	t.Parallel()
	h, ends := full(t, withAgents) // where a place is waited for a tenth of a second
	ben, token := h.as(h.ben, h.box), h.token(h.ben, h.box)
	g := hangsUp(t, h)
	ben.r = g
	for _, one := range sentAndGone("/f/zz-box-f", "/w/zz-box-w", ben.root) {
		one.send(newVisitor(t, g), ben, token)
	}
	ends()
	h.in(h.box, func(s *store.Store) {
		if n := value(t, s.DB(), "SELECT (SELECT count(*) FROM submissions WHERE data LIKE '%zz-gone%') + (SELECT count(*) FROM forms WHERE name = 'zz-gone')"); n != "0" {
			t.Errorf("E12 with no place free %s of what was sent are kept", n)
		}
	})
}

// TestAnInstallKeepsWhatWasSentWhenItsSenderIsGone.
func TestAnInstallKeepsWhatWasSentWhenItsSenderIsGone(t *testing.T) { // ORG-AC29
	t.Parallel()
	for what, one := range sentAndGone("/f/f1", "/w/w1", "") {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			install, s, _ := public(t, func(d *serverDeps) { d.cfg.MCPEnabled = true })
			accepted(t, s, "f1", "zz-unread", time.Hour, map[string]string{"message": "hello"})
			token, _, err := s.CreateAPIToken(theAdmin(t, s).ID, "Assistant", []string{"read", "write"}, nil, 0)
			if err != nil {
				t.Fatal(err)
			}
			ada := admin(t, install)
			g := hangsUp(t, install)
			ada.r = g
			one.send(newVisitor(t, g), ada, token)
			if err := support.Until("ORG-AC29 an install to keep "+what+", whose sender is gone right after the last byte", func() (bool, string, error) {
				is := value(t, s.DB(), one.kept)
				return is == "1", is, nil
			}); err != nil {
				t.Error(err)
			}
		})
	}
}
