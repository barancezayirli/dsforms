package main

import (
	"database/sql"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/oauth"
)

// Registering is open to anybody, so what one place asks for has an end (T11 of phase 2). How
// many are kept of a place, and which goes first, is in internal/access/shared_apps_test.go.

// TestHundredsOfAppsFromOnePlaceCostNobodyTheirs: the one that asks too often is slowed, and
// what others have begun goes on, from that place too.
func TestHundredsOfAppsFromOnePlaceCostNobodyTheirs(t *testing.T) { // ORG-AC15, E16
	t.Parallel()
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
}

// TestAnAppThatIsBeingLetInIsNotSweptAway: one that nobody looks at goes after its time; one
// whose question is open, or whose code is on its way, stays.
func TestAnAppThatIsBeingLetInIsNotSweptAway(t *testing.T) { // ORG-AC15, E16
	t.Parallel()
	h := theService(t, withApps)
	ada := h.as(h.ada, h.acme)
	forgotten, open, half := h.app("Forgotten"), h.app("Open"), h.app("Half connected")
	if _, err := h.main.DB().Exec("UPDATE oauth_clients SET created_at = '2020-01-01 00:00:00'"); err != nil {
		t.Fatal(err)
	}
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
}

// TestAnAppIsLookedAtAsLongAsItCanBeAllowed: its page can be answered for a time, and as long
// the app stays, and no longer.
func TestAnAppIsLookedAtAsLongAsItCanBeAllowed(t *testing.T) { // ORG-AC15, E16
	t.Parallel()
	h := theService(t, withApps)
	ada := h.as(h.ada, h.acme)
	db := h.main.DB()
	for what, c := range map[string]struct {
		passed, stays int // seconds since it was looked at; how many are there after a round
	}{
		"shortly before the end of its time": {int(oauth.ConsentTTL.Seconds()) - 60, 1},
		"shortly after it":                   {int(oauth.ConsentTTL.Seconds()) + 60, 0},
	} {
		a := h.app("Open")
		if _, err := db.Exec("UPDATE oauth_clients SET created_at = '2020-01-01 00:00:00' WHERE id = ?", a.id); err != nil {
			t.Fatal(err)
		}
		before := columnsOf(t, db, a.id)
		ada.askedBy(a)
		moved := 0
		for name, now := range columnsOf(t, db, a.id) {
			if now == before[name] {
				continue
			}
			// What looking at it wrote is a time, whatever it is called.
			if _, err := db.Exec("UPDATE oauth_clients SET "+name+" = datetime("+name+", ?) WHERE id = ?", fmt.Sprint(-c.passed, " seconds"), a.id); err != nil {
				t.Fatalf("%s was %q, and is %q, which is no time: %v", name, before[name], now, err)
			}
			moved++
		}
		if moved == 0 {
			t.Fatal("E16 somebody looks at an app, and nothing says so")
		}
		if err := h.main.CleanExpiredOAuth(); err != nil {
			t.Fatal(err)
		}
		if n := value(t, db, "SELECT count(*) FROM oauth_clients WHERE id = ?", a.id); n != fmt.Sprint(c.stays) {
			t.Errorf("E16 looked at, and %s, there are %s of the app after a round, want %d", what, n, c.stays)
		}
	}
}

// columnsOf is what the main database holds of an app, by column.
func columnsOf(t *testing.T, db *sql.DB, id string) map[string]string {
	t.Helper()
	rows, err := db.Query("SELECT name FROM pragma_table_info('oauth_clients')")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var names []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		names = append(names, name)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	all := map[string]string{}
	for _, name := range names {
		all[name] = value(t, db, "SELECT CAST("+name+" AS TEXT) FROM oauth_clients WHERE id = ?", id)
	}
	return all
}
