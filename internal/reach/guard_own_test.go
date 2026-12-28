package reach_test

import (
	"errors"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"testing"

	"github.com/barancezayirli/formward/internal/ownnet"
	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/reach"
)

// What belongs to the service itself: the ranges it is given, and what this computer says
// of its own addresses.

// TestARangeOfTheServicesOwnIsRefusedWhole, up to its ends and not beyond, in whichever
// way it is written.
func TestARangeOfTheServicesOwnIsRefusedWhole(t *testing.T) { // ORG-AC28, L2
	t.Parallel()
	for what, tt := range map[string]struct {
		own             string
		refused, public []string
	}{
		"one address":               {"116.203.10.20/32", []string{"116.203.10.20"}, []string{"116.203.10.19", "116.203.10.21"}},
		"a range":                   {"116.203.10.16/28", []string{"116.203.10.16", "116.203.10.20", "116.203.10.31"}, []string{"116.203.10.15", "116.203.10.32"}},
		"bits behind its length":    {"116.203.10.20/28", []string{"116.203.10.16", "116.203.10.20", "116.203.10.31"}, []string{"116.203.10.15", "116.203.10.32"}},
		"one address, mapped":       {"::ffff:116.203.10.20/128", []string{"116.203.10.20"}, []string{"116.203.10.21"}},
		"a range, mapped":           {"::ffff:116.203.10.16/124", []string{"116.203.10.16", "116.203.10.31"}, []string{"116.203.10.15", "116.203.10.32"}},
		"one address, new style":    {ownNew + "/128", []string{ownNew}, []string{"2a01:4f8:c0c:1::2", "116.203.10.20"}},
		"a range, new style":        {"2a01:4f8:c0c:1::/64", []string{"2a01:4f8:c0c:1::", "2a01:4f8:c0c:1:ffff:ffff:ffff:ffff"}, []string{"2a01:4f8:c0c::", "2a01:4f8:c0c:2::"}},
		"new style, bits behind it": {"2a01:4f8:c0c:1::7/64", []string{"2a01:4f8:c0c:1::", "2a01:4f8:c0c:1:ffff:ffff:ffff:ffff"}, []string{"2a01:4f8:c0c:2::"}},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			g := newGuardedWith(t, nil, "151.101.0.0/22", tt.own) // each of them counts
			g.ServeEveryone(takesIt)
			for _, text := range tt.refused {
				a := netip.MustParseAddr(text)
				g.refuses("typed", typed(a))
				g.Name("own.example", text)
				g.refuses("by a name", theirs("own.example"))
				if a.Is4() {
					for how, w := range wrapped(a) {
						g.refuses(how, typed(w))
					}
				}
			}
			for _, text := range tt.public {
				a := netip.MustParseAddr(text)
				g.delivers("beside it", typed(a), netip.AddrPortFrom(a, 80).String())
			}
		})
	}
}

// TestAnAddressOfThisComputerIsRefused, though nobody named it: it has public ones too.
// Its neighbours in the same network are other people's.
func TestAnAddressOfThisComputerIsRefused(t *testing.T) { // ORG-AC28, L1
	t.Parallel()
	const old, fresh = "138.201.5.6", "2a01:4f9:1:2::3"
	cards := ownnet.Cards("127.0.0.1/8", "::1/128", "fe80::1/64", old+"/24", fresh+"/64")
	t.Run("typed, wrapped and by a name", func(t *testing.T) {
		t.Parallel()
		g := newGuardedWith(t, func() ([]net.Addr, error) { return cards, nil }, ownAddress+"/32")
		g.ServeEveryone(takesIt)
		g.Name("old.example", old)
		g.Name("fresh.example", fresh)
		g.Name("both.example", outside+" "+fresh)
		g.refuses("its old style", theirs(old))
		g.refuses("its new style", theirs("["+fresh+"]"))
		g.refuses("another port", theirs("["+fresh+"]:8080"))
		for _, name := range []string{"old.example", "fresh.example", "both.example"} {
			g.refuses("by a name", theirs(name))
		}
		for how, a := range wrapped(netip.MustParseAddr(old)) {
			g.refuses(how, typed(a))
		}
		g.refuses("the one that was given", theirs(ownAddress))
		g.delivers("a neighbour", theirs("138.201.5.7"), "138.201.5.7:80")
		g.delivers("a neighbour, new style", theirs("[2a01:4f9:1:2::4]"), "[2a01:4f9:1:2::4]:80")
	})
	t.Run("as they are at each connection", func(t *testing.T) {
		t.Parallel()
		var now []net.Addr
		g := newGuardedWith(t, func() ([]net.Addr, error) { return now, nil })
		g.ServeEveryone(takesIt)
		to := theirs("[" + fresh + "]")
		g.delivers("before it is ours", to, "["+fresh+"]:80")
		now = ownnet.Cards(fresh + "/64")
		g.refuses("when it is ours", to)
		now = ownnet.Cards("2a01:4f9:1:2::9/64")
		g.delivers("when it is no longer ours", to, "["+fresh+"]:80")
	})
	t.Run("where a connection ends", func(t *testing.T) {
		t.Parallel()
		g := newGuardedWith(t, func() ([]net.Addr, error) { return cards, nil })
		g.ServeEveryone(takesIt)
		g.Name("hook.example", outside)
		for _, a := range []string{old, fresh} {
			g.Land(a)
			g.refuses("a connection that ends at "+a, theirs("hook.example"))
		}
	})
	t.Run("sent on to it", func(t *testing.T) {
		t.Parallel()
		g := newGuardedWith(t, func() ([]net.Addr, error) { return cards, nil })
		g.ServeEveryone(takesIt)
		g.Serve(outside+":80", http.RedirectHandler(theirs("["+fresh+"]"), http.StatusTemporaryRedirect).ServeHTTP)
		err := g.send(theirs(outside))
		if reached := g.Reached(); err == nil || !slices.Equal(reached, []string{outside + ":80"}) {
			t.Errorf("ORG-AC28 it says %v and went to %q, want an error after %s:80 alone", err, reached, outside)
		}
	})
}

// TestTheSystemsOwnResolverIsGuardedToo: no Lookup is given. localhost is in the file of
// names of every computer. For other names the resolver of the system is given a name
// server of the test's own, for the whole process, so this is in one of its own.
func TestTheSystemsOwnResolverIsGuardedToo(t *testing.T) { // ORG-AC28, T2
	if !ownprocess.Is(t) {
		return
	}
	n := ownnet.New(t)
	n.ServeEveryone(takesIt)
	guard := reach.Guard{Connect: n.Connect}
	g := &guarded{t, n, reach.Client(guard), guard}
	refused := func(name string) {
		t.Helper()
		g.refuses("by the system's resolver", theirs(name))
		if err := g.send(theirs(name)); !errors.Is(err, reach.ErrRefused) {
			t.Errorf("ORG-AC28 %s: it says %v, want that the address is not a public one", name, err)
		}
	}
	refused("localhost")

	net.DefaultResolver = n.Resolver()
	n.Name("old.example", outside)
	n.Name("new.example", outsideNew)
	n.Name("old-inside.example", "10.0.0.5")
	n.Name("new-inside.example", "fd00::5")
	n.Name("both.example", outside+" fd00::5")
	g.delivers("an old address alone", theirs("old.example"), outside+":80")
	g.delivers("a new address alone", theirs("new.example"), "["+outsideNew+"]:80")
	refused("old-inside.example")
	refused("new-inside.example")
	refused("both.example")
}
