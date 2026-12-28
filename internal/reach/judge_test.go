package reach_test

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/barancezayirli/formward/internal/ownnet"
	"github.com/barancezayirli/formward/internal/reach"
)

// An address is judged twice: when it is saved, by Judge, and at each call, by Client. What
// counts as inside is one list, and its tests at a call are in guard_test.go.

// isRefused holds one address to the rule at the moment of saving: it is refused, nothing is
// connected to, and the sentence does not say what stands there.
func (g *guarded) isRefused(what, address string) {
	g.t.Helper()
	g.Forget()
	err := g.guard.Judge(address)
	if !errors.Is(err, reach.ErrRefused) {
		g.t.Errorf("ACT-AC49 %s, %s: as it is saved it is told %v, want that it is not a public one", what, address, err)
	} else if said := err.Error(); strings.ContainsAny(said, "0123456789:/[]") || strings.Contains(said, "zz") || strings.Contains(said, ".example") {
		g.t.Errorf("ACT-AC49 %s, %s: the sentence says what is there: %q", what, address, said)
	}
	if reached := g.Reached(); len(reached) > 0 {
		g.t.Errorf("ACT-AC49 %s, %s: to judge it, connections were begun to %q", what, address, reached)
	}
}

// maySave holds one address to the other half.
func (g *guarded) maySave(what, address string) {
	g.t.Helper()
	g.Forget()
	err := g.guard.Judge(address)
	if reached := g.Reached(); err != nil || len(reached) > 0 {
		g.t.Errorf("ACT-AC49 %s, %s: as it is saved it is told %v, and connections were begun to %q; want it saved, and none", what, address, err, reached)
	}
}

// TestAnAddressInsideIsRefusedWhenItIsSaved: both ends of each network, as they are, wrapped
// in the new style, and by a name.
func TestAnAddressInsideIsRefusedWhenItIsSaved(t *testing.T) { // ACT-AC49
	t.Parallel()
	g := newGuarded(t)
	for what, network := range inside {
		p := netip.MustParsePrefix(network)
		for _, a := range slices.Compact([]netip.Addr{p.Addr(), last(p)}) {
			all := map[string]netip.Addr{"as it is": a}
			if a.Is4() {
				for how, w := range wrapped(a) {
					all[how] = w
				}
			}
			for how, a := range all {
				g.isRefused(what+", "+how, typed(a))
				g.Name("inside.example", a.String())
				g.isRefused(what+", "+how+", by a name", theirs("inside.example"))
			}
		}
	}
	g.isRefused("on one network card", theirs("[fe80::1%25eth0]"))
	g.isRefused("another port", "https://10.0.0.5:8443/")
	g.isRefused("the service's own", theirs(ownAddress))
	g.isRefused("the service's own, new style", theirs("["+ownNew+"]"))
}

// TestAnInsideAddressWrittenInAnotherWayIsRefusedWhenItIsSaved, on a system that reads it and
// on one that doesn't: no name ends in a number, so one that does is an address. net/http makes
// plain digits, letters and dots of the signs that look like them, so what it calls is judged.
func TestAnInsideAddressWrittenInAnotherWayIsRefusedWhenItIsSaved(t *testing.T) { // ACT-AC49
	t.Parallel()
	for host, leads := range otherWays {
		g := newGuarded(t)
		g.isRefused("where no such name is found", theirs(host))
		if leads != "" {
			g.Name(host, leads)
			g.isRefused("where the system reads it", theirs(host))
		}
	}
}

// TestAPublicNumberInOtherSignsMayBeSaved, and is called where it leads.
func TestAPublicNumberInOtherSignsMayBeSaved(t *testing.T) { // ACT-AC49
	t.Parallel()
	for _, host := range []string{"９３.184.215.14", "93。184。215。14", "⑨③.184.215.14"} {
		g := newGuarded(t)
		g.ServeEveryone(takesIt)
		g.maySave("in other signs", theirs(host))
		if err := g.send(theirs(host)); err != nil || !slices.Equal(g.Reached(), []string{outside + ":80"}) {
			t.Errorf("ACT-AC49 %s: the call says %v and went to %q", host, err, g.Reached())
		}
	}
}

// insideNames are names that only a network inside has.
var insideNames = []string{
	"localhost", "router", "db", "internal", "ｌｏｃａｌｈｏｓｔ", "metadata.google.internal", "printer.local", "app.localhost", "nas.lan", "a.b.lan",
	"router.home.arpa", "wiki.intranet", "ad.corp", "printer．local", "nas。lan",
}

// written are the ways to write a name that mean the same.
func written(name string) []string {
	return []string{name, strings.ToUpper(name), name + ".", strings.ToUpper(name) + "."}
}

// TestANameThatOnlyANetworkInsideHasIsRefusedBeforeItIsLookedUp, wherever it would lead, by the
// one sentence: whoever saves would learn else which names there are. As it is saved, at a call,
// and behind a redirect.
func TestANameThatOnlyANetworkInsideHasIsRefusedBeforeItIsLookedUp(t *testing.T) { // ACT-AC49, design E14
	t.Parallel()
	for _, name := range insideNames {
		for _, host := range written(name) {
			t.Run(host, func(t *testing.T) {
				t.Parallel()
				g := newGuarded(t)
				g.ServeEveryone(takesIt)
				g.Serve(outside+":80", http.RedirectHandler(theirs(host), http.StatusTemporaryRedirect).ServeHTTP)
				asked := make(chan string, 9)
				g.guard.Lookup = func(_ context.Context, name string) ([]netip.Addr, error) {
					asked <- name
					return []netip.Addr{netip.MustParseAddr(outside2)}, nil
				}
				g.Client = reach.Client(g.guard)
				g.isRefused("a name of inside", theirs(host))
				if err := g.guard.Judge(theirs(host)); err == nil || err.Error() != reach.ErrRefused.Error() {
					t.Errorf("ACT-AC49 %s: it says %v, want the one sentence %q", host, err, reach.ErrRefused)
				}
				if err := g.send(theirs(host)); !errors.Is(err, reach.ErrRefused) || len(g.Reached()) > 0 {
					t.Errorf("ACT-AC49 %s: the call says %v and went to %q, want it refused", host, err, g.Reached())
				}
				if err := g.send(theirs(outside)); !errors.Is(err, reach.ErrRefused) || !slices.Equal(g.Reached(), []string{outside + ":80"}) {
					t.Errorf("ACT-AC49 sent on to %s it says %v and went to %q, want it refused there", host, err, g.Reached())
				}
				select {
				case name := <-asked:
					t.Errorf("ACT-AC49 %s: the resolver was asked for %q", host, name)
				default:
				}
			})
		}
	}
}

// TestANameThatOnlyLooksLikeOneOfInsideMayBeSaved, and is called.
func TestANameThatOnlyLooksLikeOneOfInsideMayBeSaved(t *testing.T) { // ACT-AC49, design E14
	t.Parallel()
	for _, name := range []string{"internal.example", "local.example", "localhost.example", "hook.mylan", "hook.notlocal", "hook.corporate", "hook.arpa", "intranet.example", "corp.example"} {
		for _, host := range written(name) {
			g := newGuarded(t)
			g.ServeEveryone(takesIt)
			g.Name(name, outside)
			g.maySave("a name of outside", theirs(host))
			if err := g.send(theirs(host)); err != nil || !slices.Equal(g.Reached(), []string{outside + ":80"}) {
				t.Errorf("ACT-AC49 %s: the call says %v and went to %q", host, err, g.Reached())
			}
		}
	}
}

// TestAnInstallMaySaveANameOfItsOwnNetwork, in whatever way it or a number is written.
func TestAnInstallMaySaveANameOfItsOwnNetwork(t *testing.T) { // ACT-AC49, ACT-R23, design E14
	t.Parallel()
	open := reach.Guard{Open: true, Lookup: ownnet.New(t).Lookup}
	for _, name := range append([]string{"１２７.０.０.１", "2130706433"}, insideNames...) {
		for _, host := range written(name) {
			if err := open.Judge(theirs(host)); err != nil {
				t.Errorf("ACT-AC49 an install may not save %s: %v", host, err)
			}
		}
	}
}

// TestANameWithAnyAddressInsideIsRefusedWhenItIsSaved.
func TestANameWithAnyAddressInsideIsRefusedWhenItIsSaved(t *testing.T) { // ACT-AC49
	t.Parallel()
	g := newGuarded(t)
	for _, addresses := range []string{outside + " 10.0.0.5", "10.0.0.5 " + outside, outside + " fd00::5", outside + " ::ffff:10.0.0.5", outside + " " + ownAddress} {
		g.Name("both.example", addresses)
		g.isRefused(addresses, theirs("both.example"))
	}
}

// TestAPublicAddressMayBeSaved, and so may one of which nothing is known yet.
func TestAPublicAddressMayBeSaved(t *testing.T) { // ACT-AC49
	t.Parallel()
	g := newGuarded(t)
	g.Name("hook.example", outside+" "+outsideNew)
	g.Name("nowhere.example", "")
	for what, address := range map[string]string{
		"a number": theirs(outside), "a number, new style": theirs("[" + outsideNew + "]"), "a name": theirs("hook.example"),
		"a name over https, with a port": "https://hook.example:8443/x", "a name that nobody knows": theirs("nobody.example"),
		"a name without any address": theirs("nowhere.example"), "a name that begins with a number": theirs("10.0.0.5.nobody.example"),
	} {
		g.maySave(what, address)
	}
}

// TestWhatIsNoAddressOfTheWebIsNotSaved.
func TestWhatIsNoAddressOfTheWebIsNotSaved(t *testing.T) { // ACT-AC49
	t.Parallel()
	g := newGuarded(t)
	for _, address := range []string{"", "file:///etc/passwd", "gopher://" + outside + "/", "//" + outside + "/", "http:///x", "http://:80/", "http://[::1", outside, "hook.example"} {
		if err := g.guard.Judge(address); err == nil {
			t.Errorf("ACT-AC49 %q may be saved", address)
		}
	}
}

// TestAnAddressIsJudgedAgainAtEachCall: what it led to when it was saved counts for nothing.
func TestAnAddressIsJudgedAgainAtEachCall(t *testing.T) { // ACT-AC49
	t.Parallel()
	for what, tt := range map[string]struct {
		saved, called string // "" is a name that nobody knows
		reached       []string
	}{
		"outside, then inside":  {outside, "10.0.0.5", nil},
		"outside, then to both": {outside, outside + " 10.0.0.5", nil},
		"unknown, then inside":  {"", "169.254.169.254", nil},
		"unknown, then outside": {"", outside, []string{outside + ":80"}},
		"outside both times":    {outside, outside2, []string{outside2 + ":80"}},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			g := newGuarded(t)
			g.ServeEveryone(takesIt)
			if tt.saved != "" {
				g.Name("hook.example", tt.saved)
			}
			g.maySave(what, theirs("hook.example"))
			g.Name("hook.example", tt.called)
			err := g.send(theirs("hook.example"))
			if refused := errors.Is(err, reach.ErrRefused); refused != (tt.reached == nil) || !slices.Equal(g.Reached(), tt.reached) {
				t.Errorf("ACT-AC49 the call says %v and went to %q, want it at %q", err, g.Reached(), tt.reached)
			}
		})
	}
}

// TestARedirectInsideIsRefusedAtThatStep, for whoever calls through the guard.
func TestARedirectInsideIsRefusedAtThatStep(t *testing.T) { // ACT-AC49
	t.Parallel()
	for _, status := range []int{301, 302, 303, 307, 308} {
		for _, to := range []string{"http://10.0.0.5/", "http://inside.example/", "http://both.example/", "http://[::ffff:127.0.0.1]/", "http://" + ownAddress + "/"} {
			g := newGuarded(t)
			g.ServeEveryone(takesIt)
			g.Name("inside.example", "192.168.1.5")
			g.Name("both.example", outside2+" 192.168.1.5")
			g.Serve(outside+":80", http.RedirectHandler(to, status).ServeHTTP)
			err := g.send(theirs(outside))
			if reached := g.Reached(); !errors.Is(err, reach.ErrRefused) || !slices.Equal(reached, []string{outside + ":80"}) {
				t.Errorf("ACT-AC49 sent on to %s with %d it says %v and went to %q, want it refused there", to, status, err, reached)
			}
		}
	}
}

// TestNothingIsSavedWhileTheComputersAddressesCantBeRead: it could be one of them.
func TestNothingIsSavedWhileTheComputersAddressesCantBeRead(t *testing.T) { // ACT-AC49
	t.Parallel()
	g := newGuardedWith(t, func() ([]net.Addr, error) { return nil, errors.New("zz no cards") })
	if err := g.guard.Judge(theirs(outside)); !errors.Is(err, reach.ErrUnread) || strings.Contains(err.Error(), "zz") {
		t.Errorf("ACT-AC49 it is told %v, want that this computer's addresses could not be read", err)
	}
	cards := ownnet.Cards("138.201.5.6/24")
	g = newGuardedWith(t, func() ([]net.Addr, error) { return cards, nil })
	g.isRefused("this computer's own", theirs("138.201.5.6"))
	g.maySave("its neighbour", theirs("138.201.5.7"))
}

// TestALookupThatDoesNotEndHoldsUpNobodyWhoSaves: nothing is found, so it is saved and judged
// at each call. The time is the clock of the bubble.
func TestALookupThatDoesNotEndHoldsUpNobodyWhoSaves(t *testing.T) { // ACT-AC49
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		g := reach.Guard{
			Here: func() ([]net.Addr, error) { return nil, nil },
			Lookup: func(ctx context.Context, _ string) ([]netip.Addr, error) {
				select {
				case <-ctx.Done():
					return nil, ctx.Err()
				case <-time.After(time.Hour):
					return nil, errors.New("nobody gave up")
				}
			},
		}
		begun := time.Now()
		if err := g.Judge(theirs("hook.example")); err != nil || time.Since(begun) > 10*time.Second {
			t.Errorf("ACT-AC49 it is told %v after %s, want it saved within 10 seconds", err, time.Since(begun))
		}
	})
}

// TestAnInstallMayCallWhatItLikes: its own network, by a number or a name, as it is saved and
// as it is called.
func TestAnInstallMayCallWhatItLikes(t *testing.T) { // ACT-AC49, ACT-R23
	t.Parallel()
	n := ownnet.New(t)
	n.Name("home.example", "192.168.1.5")
	open := reach.Guard{Open: true, Lookup: n.Lookup, Own: []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8")}}
	for _, address := range []string{"http://127.0.0.1:3000/", "http://[::1]/", "http://192.168.1.5/", "http://home.example/", "http://localhost/", "https://hook.example/"} {
		if err := open.Judge(address); err != nil {
			t.Errorf("ACT-AC49 an install may not save %s: %v", address, err)
		}
	}
	got := make(chan string, 1)
	home := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { got <- r.Method }))
	defer home.Close()
	if err := sends(reach.Client(open), home.URL); err != nil {
		t.Fatalf("ACT-AC49 an install's call to a program at home says %v", err)
	}
	if method := <-got; method != "POST" {
		t.Errorf("ACT-AC49 the program at home got a %s", method)
	}
}
