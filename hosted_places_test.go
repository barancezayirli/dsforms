package main

import (
	"fmt"
	"net/http"
	"net/url"
	"testing"

	"github.com/barancezayirli/formward/internal/access"
)

// Where somebody comes from (T11 of phase 2): what counts as one place, for every limit of the
// service, and what is kept of the apps of one. The rule itself is in internal/ratelimit, and
// which app goes first in internal/access.

// limits are the ways to ask the service for something too often, by what is asked. Each has a
// limit of its own that is below aLot.
func limits(h *hosted) map[string]func(v *visitor, n int) int {
	ip := func(v *visitor) string { return v.r.(from).ip }
	token := h.token(h.ada, h.acme)
	form := func(path string) func(v *visitor, n int) int {
		return func(v *visitor, _ int) int {
			return v.post(path, url.Values{"email": {"visitor@people.example"}}).status
		}
	}
	return map[string]func(v *visitor, n int) int{
		"registering an app": func(v *visitor, _ int) int { return registers(v, "One").status },
		"an app that fetches its access": func(v *visitor, _ int) int {
			return v.post("/oauth/token", url.Values{"client_id": {"zz-never"}, "grant_type": {"refresh_token"}}).status
		},
		"a password that is wrong": func(v *visitor, n int) int {
			return v.post("/admin/login", url.Values{"username": {fmt.Sprintf("nobody-%d@people.example", n)}, "password": {"a wrong one, twice"}}).status
		},
		"an email that is asked for": func(v *visitor, n int) int {
			return v.post("/forgot", url.Values{"email": {fmt.Sprintf("nobody-%d@people.example", n)}}).status
		},
		"a token that never was": func(v *visitor, _ int) int { return h.calls(ip(v), "fwd_zz-never").Code },
		"an agent":               func(v *visitor, _ int) int { return h.calls(ip(v), token).Code },
		"a form that never was":  form("/f/zz-never-f"),
		"a form":                 form("/f/zz-acme-f"),
		"a waitlist":             form("/w/zz-box-w"),
	}
}

// TestANetworkOfIPv6IsOnePlaceForEveryLimit: whoever has one has more addresses than there are
// numbers for, and is counted as one, whatever they ask for.
func TestANetworkOfIPv6IsOnePlaceForEveryLimit(t *testing.T) { // ORG-AC7, ORG-AC15, E16
	t.Parallel()
	onAHeldClock(t, func(t *testing.T) {
		h := theService(t, func(d *hostedDeps) {
			withApps(d)
			d.cfg.RateBurst, d.cfg.RatePerMinute = 5, 6
		})
		network := 0
		for what, ask := range limits(h) {
			network++
			its := network
			at := func(subnet, n int) *visitor {
				return newVisitor(t, from{fmt.Sprintf("2001:db8:%x:%x:%x::%x", its, subnet, n, n+1), h})
			}
			after, _ := slowed(t, what+", from the addresses of one network of IPv6,", func(n int) answer { return answer{status: ask(at(1, n), n)} })
			if got := ask(at(2, 0), aLot); got == http.StatusTooManyRequests || after == 0 {
				t.Errorf("E16 %s: one network is slowed down after %d, and the one beside it is answered %d", what, after, got)
			}
		}

		// And of what is kept: two of one network, and one beside it.
		for _, ip := range []string{"2001:db8:ffff:1::1", "2001:db8:ffff:1:2::9", "2001:db8:ffff:2::1"} {
			must(t, registers(newVisitor(t, from{ip, h}), "Kept"), http.StatusCreated)
		}
		if n := value(t, h.main.DB(), "SELECT count(DISTINCT place) FROM oauth_clients WHERE name = 'Kept'"); n != "2" {
			t.Errorf("E16 of two apps of one network and one of another %s places are kept, want 2", n)
		}
	})
}

// TestAnInstallCountsEachAddressByItself: its limits are as they were.
func TestAnInstallCountsEachAddressByItself(t *testing.T) { // ORG-AC29, ORG-R18
	t.Parallel()
	r, _ := oauthRouter(t, site, true)
	for n := range aLot {
		v := newVisitor(t, from{fmt.Sprintf("2001:db8:1:1::%x", n+1), r})
		for what, got := range map[string]int{
			"registering an app": registers(v, "One").status,
			"signing in":         v.post("/admin/login", url.Values{"username": {"admin"}, "password": {"a wrong one, twice"}}).status,
		} {
			if got == http.StatusTooManyRequests {
				t.Fatalf("ORG-AC29 %s, address %d of a network is slowed down", what, n+1)
			}
		}
	}
}

// TestAPlaceThatIsFullIsAnsweredAsOneThatAsksTooOften: where people look at each app it has,
// until one of them is done. Each holds three at most.
func TestAPlaceThatIsFullIsAnsweredAsOneThatAsksTooOften(t *testing.T) { // ORG-AC15, E16
	t.Parallel()
	onAHeldClock(t, func(t *testing.T) {
		s := withStaff(t)
		h := s.hosted
		zoe, err := h.main.CreateAccount("zoe@people.example", theirPassphrase, "2027-01")
		if err != nil {
			t.Fatal(err)
		}
		h.joins(zoe, h.acme, h.ada)
		const most, each = 20, 3
		asked := make([]*app, most)
		for n := range asked {
			asked[n] = h.app(fmt.Sprint("App ", n))
		}
		// As if each had come from the place of the first.
		if _, err := h.main.DB().Exec("UPDATE oauth_clients SET place = (SELECT place FROM oauth_clients WHERE id = ?)", asked[0].id); err != nil {
			t.Fatal(err)
		}
		everybody := []*visitor{}
		for _, u := range append([]access.User{zoe}, s.all["ada"], s.all["ben"], s.all["mia"], s.all["jon"], s.all["omar"], s.all["eve"]) {
			everybody = append(everybody, h.as(u, h.acme))
		}
		pages := make([]answer, most)
		for n, one := range asked {
			pages[n] = everybody[n/each].askedBy(one)
		}
		there := func() string { return value(t, h.main.DB(), "SELECT count(*) FROM oauth_clients") }

		full := registers(asked[0].v, "One more")
		crowd := h.browser()
		_, tooOften := slowed(t, "registering", func(int) answer { return registers(crowd, "One of many") })
		if _, err := h.main.DB().Exec("DELETE FROM oauth_clients WHERE name = 'One of many'"); err != nil {
			t.Fatal(err)
		}
		if is := sameAnswer(full, tooOften); full.status != http.StatusTooManyRequests || is != "" {
			t.Errorf("E16 the place is full, and one more is answered %d %.200q; want as one that asks too often: %s", full.status, full.body, is)
		}
		if n := there(); n != fmt.Sprint(most) {
			t.Errorf("E16 after one that is refused there are %s apps, want %d", n, most)
		}

		everybody[0].answers(pages[1], "Don't allow", nil)
		if a := registers(asked[0].v, "One more"); a.status != http.StatusCreated {
			t.Errorf("E16 somebody has answered no, and the next app of the place is answered %d", a.status)
		}
		if a := everybody[0].get(asked[1].question); a.status != http.StatusBadRequest {
			t.Errorf("E16 the app that was turned away is the one to go, and its question is answered %d", a.status)
		}
		if a := everybody[0].get(asked[0].question); a.status != http.StatusOK {
			t.Errorf("E16 the app that she looks at still is gone: %d", a.status)
		}
	})
}

// TestTheServiceKeepsSoManyAppsThatNobodyLetIn, of all places together: far more than are ever
// waiting honestly.
func TestTheServiceKeepsSoManyAppsThatNobodyLetIn(t *testing.T) { // ORG-AC15, E16
	t.Parallel()
	h := theService(t, withApps)
	const most = 10_000
	if _, err := h.main.DB().Exec("INSERT INTO oauth_clients (id, name, redirect_uris, place, created_at) WITH RECURSIVE n(value) AS (SELECT 1 UNION ALL SELECT value + 1 FROM n WHERE value < ?) "+
		"SELECT 'waits-' || value, 'Waits', ?, 'place-' || (value % 700), datetime('now', '-10 minutes') FROM n", most-1, callback); err != nil {
		t.Fatal(err)
	}
	for n, want := range []int{most, most, most} {
		a := h.app("One more")
		if got := value(t, h.main.DB(), "SELECT count(*) FROM oauth_clients"); got != fmt.Sprint(want) {
			t.Errorf("E16 with %d more than %d there are %s apps, want %d", n+1, most-1, got, want)
		}
		if got := value(t, h.main.DB(), "SELECT count(*) FROM oauth_clients WHERE id = ?", a.id); got != "1" {
			t.Error("E16 the newest is the one that went")
		}
	}
}
