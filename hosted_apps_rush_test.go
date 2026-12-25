package main

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/dbconn"
)

// Registering is open to anybody, so what one place asks for has an end (T11 of phase 2). How
// many are kept of a place, and which goes first, is in internal/access/shared_apps_test.go.

// TestHundredsOfAppsFromOnePlaceCostNobodyTheirs: the one that asks too often is slowed, and
// what others have begun goes on, from that place too.
func TestHundredsOfAppsFromOnePlaceCostNobodyTheirs(t *testing.T) { // ORG-AC15, E16
	t.Parallel()
	onAHeldClock(t, func(t *testing.T) { // a code is good for a minute
		h := theService(t, withApps)
		crowd := h.browser()
		ada := h.as(h.ada, h.acme)
		// Three that others have begun, one of them behind the same address as the crowd.
		waits, half, beside := h.app("Waits"), h.app("Half connected"), h.app("Beside")
		beside.v = crowd
		code, besides := half.lets(ada, h.acme), beside.lets(ada, h.acme)
		connected, has := h.connected(h.ben, h.box)

		const many = 700
		answered := map[int]int{}
		for range many {
			answered[registers(crowd, "One of many").status]++
		}
		if answered[http.StatusTooManyRequests] < many/2 || answered[http.StatusCreated] == 0 || answered[http.StatusCreated]+answered[http.StatusTooManyRequests] != many {
			t.Errorf("E16 %d apps register from one place at once, and are answered %v; want most of them slowed", many, answered)
		}
		if a := registers(h.browser(), "Elsewhere"); a.status != http.StatusCreated {
			t.Errorf("E16 an app of another place registers meanwhile, and is answered %d", a.status)
		}
		if p := half.fetches(code); p.status != http.StatusOK {
			t.Errorf("E16 an app that was half connected fetches its access: %d %q", p.status, p.said)
		}
		if p := beside.fetches(besides); p.status != http.StatusOK {
			t.Errorf("E16 one behind the same address fetches its access: %d %q", p.status, p.said)
		}
		h.sees(t, "let in after the others", waits.fetches(waits.lets(ada, h.acme)).Access, h.acme)
		h.sees(t, "of before", has.Access, h.box)
		if p := connected.renews(has.Refresh); p.status != http.StatusOK {
			t.Errorf("E16 an app of before renews its access: %d %q", p.status, p.said)
		}
		if n := h.calls(crowd.r.(from).ip, has.Access).Code; n != http.StatusOK {
			t.Errorf("E16 an agent behind the same address is answered %d", n)
		}
	})
}

// TestAnAppThatIsBeingLetInIsNotSweptAway: one that nobody let in goes an hour after it
// registered, and one whose code is on its way stays.
func TestAnAppThatIsBeingLetInIsNotSweptAway(t *testing.T) { // ORG-AC15, E16
	t.Parallel()
	onAHeldClock(t, func(t *testing.T) {
		h := theService(t, withApps)
		ada := h.as(h.ada, h.acme)
		forgotten, open, half := h.app("Forgotten"), h.app("Open"), h.app("Half connected")
		registered := func(ago time.Duration, all ...*app) {
			for _, one := range all {
				if _, err := h.main.DB().Exec("UPDATE oauth_clients SET created_at = ? WHERE id = ?", dbconn.Timestamp(time.Now().Add(-ago)), one.id); err != nil {
					t.Fatal(err)
				}
			}
		}
		registered(2*time.Hour, forgotten, half)
		registered(55*time.Minute, open)
		page := ada.askedBy(open)
		code := half.lets(ada, h.acme)
		if err := h.main.CleanExpiredOAuth(); err != nil {
			t.Fatal(err)
		}
		if a := ada.get(forgotten.question); a.status != http.StatusBadRequest || !strings.Contains(a.reads(), "not registered") {
			t.Errorf("E16 an app that nobody let in is there long after: %d", a.status)
		}
		if got := codeOf(t, ada.answers(page, "Allow", nil)); got == "" {
			t.Error("E16 the app went while somebody looked at its question")
		} else {
			h.sees(t, "let in after the round", open.fetches(got).Access, h.acme)
		}
		if p := half.fetches(code); p.status != http.StatusOK {
			t.Errorf("E16 the app went between its code and its access: %d %q", p.status, p.said)
		}
	})
}
