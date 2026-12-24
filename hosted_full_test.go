package main

import (
	"context"
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/orgs"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// As many databases are open as ever may be, all of them in use, and somebody comes for
// another: they are told to come again, and nothing they sent is thanked for.

// full is the service with Acme in use, and no place for Boxworks. ends lets Acme go.
func full(t *testing.T, change func(*hostedDeps)) (h *hosted, ends func()) {
	t.Helper()
	h = theService(t, func(d *hostedDeps) {
		d.limits = orgs.Limits{Open: 1, Most: 1, Wait: 100 * time.Millisecond, Idle: 10 * time.Minute, Connections: 2}
		if change != nil {
			change(d)
		}
	})
	in, goes, gone := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	go func() {
		gone <- h.orgs.Use(context.Background(), h.acme, func(*orgs.Org) error { close(in); <-goes; return nil })
	}()
	select {
	case <-in:
	case err := <-gone:
		t.Fatalf("Acme can't be used: %v", err)
	}
	over := false
	ends = func() {
		if !over {
			over = true
			close(goes)
			if err := <-gone; err != nil {
				t.Error(err)
			}
		}
	}
	t.Cleanup(ends)
	return h, ends
}

// comesAgain asks as whoever was told to come again does, until something else is answered,
// which is given back. The place is free once the database of the one that was let go is closed,
// however long that takes here: where nobody uses it and it stays, nobody gets in until Hangs.
func comesAgain(t *testing.T, who string, ask func() (status int, header http.Header)) (status int) {
	t.Helper()
	for end := time.Now().Add(support.Hangs); ; {
		status, header := ask()
		if status != http.StatusServiceUnavailable {
			return status
		}
		tellsWhen(t, who, header)
		if time.Now().After(end) {
			t.Fatalf("ORG-AC30 with a place free %s is still answered 503 after %v", who, support.Hangs)
		}
	}
}

// tellsWhen fails unless an answer says in how many seconds to come again.
func tellsWhen(t *testing.T, where string, header http.Header) {
	t.Helper()
	if after, err := strconv.Atoi(header.Get("Retry-After")); err != nil || after < 1 || after > 600 {
		t.Errorf("E12 %s: Retry-After %q, want a number of seconds", where, header.Get("Retry-After"))
	}
}

func TestWhoeverFindsNoPlaceIsToldToComeAgain(t *testing.T) { // ORG-AC30, ORG-AC19, E12, E3
	t.Parallel()
	h, ends := full(t, nil)
	ben, mia := h.as(h.ben, h.box), h.as(h.mia, h.acme)
	const typed = "email=zz-eve%40example.org&message=zz-lost"
	for path, noun := range map[string]string{"/f/zz-box-f": "message", "/w/zz-box-w": "sign-?up"} {
		a := newVisitor(t, h).sends(path, chrome, urlencoded, typed)
		ownPage(t, "E12 "+path, a, http.StatusServiceUnavailable, notSent(noun))
		tellsWhen(t, path, a.header)
		a = newVisitor(t, h).sends(path, asJSON, urlencoded, typed)
		ownJSON(t, "E12 "+path, a, http.StatusServiceUnavailable)
		tellsWhen(t, path+" by a script", a.header)
	}
	a := ben.get(ben.root + "/admin/forms")
	broke(t, "a member's page", a)
	if a.status != http.StatusServiceUnavailable {
		t.Errorf("E12 a member is answered %d, want 503", a.status)
	}
	tellsWhen(t, "a member's page", a.header)

	// The one that is open answers meanwhile.
	must(t, mia.get(mia.root+"/admin/forms/zz-acme-f"), http.StatusOK)
	must(t, newVisitor(t, h).sends("/f/zz-acme-f", chrome, urlencoded, typed), http.StatusFound)

	ends()
	comesAgain(t, "a member", func() (int, http.Header) { a = ben.get(ben.root + "/admin/forms"); return a.status, a.header })
	must(t, a, http.StatusOK)
	must(t, newVisitor(t, h).sends("/f/zz-box-f", chrome, urlencoded, "message=zz-after"), http.StatusFound)
	for table, name := range map[string]string{"submissions": "messages", "waitlist_entries": "sign-ups"} {
		if n := h.has(h.box, table, "zz-lost") + h.has(h.box, table, "zz-eve"); n != 0 {
			t.Errorf("ORG-AC19 %d %s that were refused are stored", n, name)
		}
	}
}

func TestAnAgentThatFindsNoPlaceIsToldToComeAgain(t *testing.T) { // ORG-AC30, E12, E3
	t.Parallel()
	h, ends := full(t, withAgents)
	token := h.token(h.ben, h.box)
	w := h.calls("203.0.113.9", token)
	if w.Code != http.StatusServiceUnavailable || w.Header().Get("WWW-Authenticate") != "" {
		t.Errorf("E12 an agent is answered %d, and asked for %q; want 503, as its token is good", w.Code, w.Header().Get("WWW-Authenticate"))
	}
	tellsWhen(t, "an agent", w.Header())
	if w := h.calls("203.0.113.9", h.token(h.ada, h.acme)); w.Code != http.StatusOK {
		t.Errorf("E12 an agent of the one that is open is answered %d", w.Code)
	}
	ends()
	if status := comesAgain(t, "an agent", func() (int, http.Header) { w := h.calls("203.0.113.9", token); return w.Code, w.Header() }); status != http.StatusOK {
		t.Errorf("E12 with a place free the agent is answered %d", status)
	}
}
