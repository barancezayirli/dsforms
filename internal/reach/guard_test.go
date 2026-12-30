package reach_test

import (
	"context"
	"fmt"
	"maps"
	"math/rand/v2"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/ownnet"
	"github.com/barancezayirli/formward/internal/reach"
)

// On the hosted service a stranger chooses the address that our server calls. These
// tests have a network of their own (internal/ownnet), and read which connections were
// begun in it. The addresses that count as inside are from the registries of IANA, not
// from the code.

// inside are the networks that nothing is sent to. Read 2026-12-23, by registry:
//   - https://www.iana.org/assignments/iana-ipv4-special-registry (not globally reachable)
//   - https://www.iana.org/assignments/iana-ipv6-special-registry (not globally reachable)
//   - https://www.iana.org/assignments/multicast-addresses (224.0.0.0/4)
//   - https://www.iana.org/assignments/ipv6-address-space (all but 2000::/3 is no public
//     unicast address)
//   - https://learn.microsoft.com/azure/virtual-network/what-is-ip-address-168-63-129-16
//     (a public number that leads to the inside of that provider)
var inside = map[string]string{
	"this host":                       "0.0.0.0/8",
	"private, 10":                     "10.0.0.0/8",
	"shared by a provider":            "100.64.0.0/10",
	"loopback":                        "127.0.0.0/8",
	"link-local":                      "169.254.0.0/16",
	"private, 172":                    "172.16.0.0/12",
	"protocol assignments":            "192.0.0.0/24",
	"documentation 1":                 "192.0.2.0/24",
	"the old 6to4 relays":             "192.88.99.0/24",
	"private, 192":                    "192.168.0.0/16",
	"benchmarks":                      "198.18.0.0/15",
	"documentation 2":                 "198.51.100.0/24",
	"documentation 3":                 "203.0.113.0/24",
	"multicast":                       "224.0.0.0/4",
	"reserved, and broadcast":         "240.0.0.0/4",
	"the inside of Azure":             "168.63.129.16/32",
	"this host, new style":            "::/128",
	"loopback, new style":             "::1/128",
	"NAT64 of a network's own":        "64:ff9b:1::/48",
	"discarded":                       "100::/64",
	"a dummy":                         "100:0:0:1::/64",
	"Teredo":                          "2001::/32",
	"protocol assignments, new style": "2001::/23",
	"benchmarks, new style":           "2001:2::/48",
	"the old ORCHID":                  "2001:10::/28",
	"documentation, new style":        "2001:db8::/32",
	"documentation, new style, 2":     "3fff::/20",
	"not given out":                   "4000::/3",
	"segment routing":                 "5f00::/16",
	"private, new style":              "fc00::/7",
	"link-local, new style":           "fe80::/10",
	"site-local":                      "fec0::/10",
	"multicast, new style":            "ff00::/8",
	"the metadata of a machine":       "169.254.169.254/32",
	"the metadata of a container":     "169.254.170.2/32",
	"the metadata of Oracle":          "192.0.0.192/32",
	"the metadata of Alibaba":         "100.100.100.200/32",
	"the metadata of a new Amazon":    "fd00:ec2::254/128",
}

// undecided are the ranges of the registries where neither answer is wrong: each serves
// one protocol, or wraps an address of the old style that may be a public one.
var undecided = []string{
	"192.0.0.0/24", "192.31.196.0/24", "192.52.193.0/24", "192.175.48.0/24",
	"64:ff9b::/96", "2001::/23", "2002::/16", "2620:4f:8000::/48", "::ffff:0:0/96",
}

func within(a netip.Addr, networks ...string) bool {
	return slices.ContainsFunc(networks, func(n string) bool { return netip.MustParsePrefix(n).Contains(a) })
}

// last is the highest address of a network.
func last(p netip.Prefix) netip.Addr {
	b := p.Masked().Addr().AsSlice()
	for i := p.Bits(); i < len(b)*8; i++ {
		b[i/8] |= 0x80 >> (i % 8)
	}
	a, _ := netip.AddrFromSlice(b)
	return a
}

// wrapped are the ways to write an address of the old style as one of the new style:
// mapped, compatible, and translated (RFC 4291 §2.5.5, RFC 2765 §2.1), NAT64 and NAT64
// of a network's own (RFC 6052 §2.1, RFC 8215), and 6to4 (RFC 3056 §2).
func wrapped(a netip.Addr) map[string]netip.Addr {
	b := a.As4()
	low := func(start string) netip.Addr {
		all := netip.MustParseAddr(start).As16()
		copy(all[12:], b[:])
		return netip.AddrFrom16(all)
	}
	sixToFour := [16]byte{0x20, 0x02, b[0], b[1], b[2], b[3], 15: 1}
	return map[string]netip.Addr{
		"mapped": low("::ffff:0:0"), "compatible": low("::"), "translated": low("::ffff:0:0:0"),
		"NAT64": low("64:ff9b::"), "NAT64 of its own": low("64:ff9b:1::"), "6to4": netip.AddrFrom16(sixToFour),
	}
}

// The public addresses of these tests.
const (
	outside, outside2, outsideNew = "93.184.215.14", "151.101.1.69", "2606:4700:4700::1111"
	ownAddress, ownNew            = "116.203.10.20", "2a01:4f8:c0c:1::1"
)

// The words of an address that nobody else may read.
const secretPath, secretToken = "/zzpath/", "zztoken"

func theirs(host string) string { return "http://" + host + secretPath + "?token=" + secretToken }

func typed(a netip.Addr) string {
	if a.Is4() {
		return theirs(a.String())
	}
	return theirs("[" + a.String() + "]")
}

// guarded is a caller of the hosted service, in a network of the test's own.
type guarded struct {
	t *testing.T
	*ownnet.Net
	*http.Client
	guard reach.Guard
}

func newGuarded(t *testing.T) *guarded {
	t.Helper()
	return newGuardedWith(t, nil, ownAddress+"/32", ownNew+"/128")
}

// newGuardedWith is newGuarded with the ranges that are the service's own. here is what
// the computer says of its own addresses, and nil that it has none.
func newGuardedWith(t *testing.T, here func() ([]net.Addr, error), ranges ...string) *guarded {
	t.Helper()
	if here == nil {
		here = func() ([]net.Addr, error) { return nil, nil }
	}
	var own []netip.Prefix
	for _, r := range ranges {
		own = append(own, netip.MustParsePrefix(r))
	}
	n := ownnet.New(t)
	guard := reach.Guard{Own: own, Here: here, Lookup: n.Lookup, Connect: n.Connect}
	return &guarded{t, n, reach.Client(guard), guard}
}

// send sends one message to an address.
func (g *guarded) send(address string) error { return sends(g.Client, address) }

func sends(by *http.Client, address string) error {
	resp, err := by.Post(address, "application/json", strings.NewReader(`{"message":"Hello there"}`))
	if err != nil {
		return err
	}
	return resp.Body.Close()
}

// refuses holds one address to the rule: no connection is begun.
func (g *guarded) refuses(what, address string) {
	g.t.Helper()
	g.Forget()
	err := g.send(address)
	if reached := g.Reached(); err == nil || len(reached) > 0 {
		g.t.Errorf("ORG-AC28 %s, %s: it says %v and went to %q, want an error and nothing begun", what, address, err, reached)
	}
}

// delivers holds one address to the other half: the message goes there, and nowhere else.
func (g *guarded) delivers(what, address string, to ...string) {
	g.t.Helper()
	g.Forget()
	err := g.send(address)
	if reached := g.Reached(); err != nil || !slices.Equal(reached, to) {
		g.t.Errorf("ORG-AC28 %s, %s: it says %v and went to %q, want it delivered to %q", what, address, err, reached, to)
	}
}

func takesIt(http.ResponseWriter, *http.Request) {}

// TestNoAddressOfAnInsideNetworkIsConnected: both ends of each network, typed as they
// are, wrapped in the new style, and by a name.
func TestNoAddressOfAnInsideNetworkIsConnected(t *testing.T) { // ORG-AC28, ORG-R17
	t.Parallel()
	for what, network := range inside {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			g := newGuarded(t)
			g.ServeEveryone(takesIt)
			p := netip.MustParsePrefix(network)
			for _, a := range slices.Compact([]netip.Addr{p.Addr(), last(p)}) {
				all := map[string]netip.Addr{"as it is": a}
				if a.Is4() {
					for how, w := range wrapped(a) {
						all[how] = w
					}
				}
				for how, a := range all {
					g.refuses(how, typed(a))
					name := strings.ReplaceAll(how, " ", "-") + strings.NewReplacer(".", "-", ":", "-").Replace(a.String()) + ".example"
					g.Name(name, a.String())
					g.refuses(how+", by a name", theirs(name))
				}
			}
		})
	}
	t.Run("on one network card", func(t *testing.T) {
		t.Parallel()
		g := newGuarded(t)
		g.ServeEveryone(takesIt)
		g.refuses("typed", theirs("[fe80::1%25eth0]"))
		g.Name("card.example", "fe80::1%eth0")
		g.refuses("by a name", theirs("card.example"))
	})
}

// TestThePublicAddressesBesideAnInsideNetworkAreReached, so that no range is drawn too
// wide: a customer's server may be the first one after it.
func TestThePublicAddressesBesideAnInsideNetworkAreReached(t *testing.T) { // ORG-AC28
	t.Parallel()
	g := newGuarded(t)
	g.ServeEveryone(takesIt)
	for _, a := range []string{
		"1.0.0.0", "9.255.255.255", "11.0.0.0", "100.63.255.255", "100.128.0.0", "126.255.255.255", "128.0.0.0",
		"168.63.129.15", "168.63.129.17", "169.253.255.255", "169.255.0.0", "172.15.255.255", "172.32.0.0",
		"191.255.255.255", "192.0.1.0", "192.0.3.0", "192.88.98.255", "192.88.100.0", "192.167.255.255", "192.169.0.0",
		"198.17.255.255", "198.20.0.0", "198.51.99.255", "198.51.101.0", "203.0.112.255", "203.0.114.0", "223.255.255.255",
		"2001:200::", "2001:db7:ffff:ffff:ffff:ffff:ffff:ffff", "2001:db9::", "2003::", outsideNew,
		"3ffe:ffff:ffff:ffff:ffff:ffff:ffff:ffff", "3fff:1000::",
	} {
		to := netip.AddrPortFrom(netip.MustParseAddr(a), 80)
		g.delivers("a public address", typed(to.Addr()), to.String())
	}
}

// TestOnlyAPublicAddressIsEverReached holds the rule for addresses that nobody picked.
func TestOnlyAPublicAddressIsEverReached(t *testing.T) { // ORG-AC28, ORG-R17
	t.Parallel()
	seed := uint64(time.Now().UnixNano())
	random := rand.New(rand.NewPCG(seed, 28))
	networks := slices.Sorted(maps.Values(inside))
	g := newGuarded(t)
	g.ServeEveryone(takesIt)
	public, refused := 0, 0
	for range 600 {
		b := make([]byte, 4+12*random.IntN(2))
		for i := range b {
			b[i] = byte(random.UintN(256))
		}
		if len(b) == 16 && random.IntN(2) == 0 {
			b[0] = 0x20 | b[0]&0x1f // most new addresses are none that anybody has
		}
		a, _ := netip.AddrFromSlice(b)
		if a.Is4() && random.IntN(4) == 0 {
			ways := wrapped(a)
			a = ways[slices.Sorted(maps.Keys(ways))[random.IntN(len(ways))]]
		}
		if within(a, undecided...) {
			continue
		}
		if within(a, networks...) || a.Is6() && !within(a, "2000::/3") {
			refused++
			g.refuses(fmt.Sprint("seed ", seed), typed(a))
		} else {
			public++
			g.delivers(fmt.Sprint("seed ", seed), typed(a), netip.AddrPortFrom(a, 80).String())
		}
		if t.Failed() {
			return
		}
	}
	if public < 100 || refused < 100 {
		t.Errorf("ORG-AC28 seed %d: only %d public addresses and %d others were tried", seed, public, refused)
	}
}

// otherWays are other ways to write an address, by what a system that knows them leads to. ""
// is one that every system reads.
var otherWays = map[string]string{
	"2130706433": "127.0.0.1", "0x7f000001": "127.0.0.1", "0X7F.0x0.0x0.0x1": "127.0.0.1", "017700000001": "127.0.0.1",
	"0177.0.0.1": "127.0.0.1", "0177.0000.0000.0001": "127.0.0.1", "127.1": "127.0.0.1", "127.0.1": "127.0.0.1",
	"0": "0.0.0.0", "127.0.0.1.": "127.0.0.1", "localhost": "127.0.0.1", "LOCALHOST.": "::1",
	"2852039166": "169.254.169.254", "0xa9fea9fe": "169.254.169.254", "169.254.43518": "169.254.169.254",
	"0251.0376.0251.0376": "169.254.169.254", "10.1": "10.0.0.1", "012.0.0.1": "10.0.0.1", "192.168.257": "192.168.1.1",
	"①②⑦.⓪.⓪.①": "127.0.0.1", "127。0。0。1": "127.0.0.1", "127．0．0．1": "127.0.0.1", "127｡0｡0｡1": "127.0.0.1",
	"１２７.０.０.１": "127.0.0.1", "𝟏𝟐𝟕.𝟎.𝟎.𝟏": "127.0.0.1", "¹²⁷.⁰.⁰.¹": "127.0.0.1", "１６９．２５４．１６９．２５４": "169.254.169.254",
	"２１３０７０６４３３": "127.0.0.1", "０ｘ７ｆ０００００１": "127.0.0.1", "%EF%BC%9127.0.0.1": "127.0.0.1", "1\u00ad27.0.0.1": "127.0.0.1", "１２７.0.0.1。": "127.0.0.1",
	"[0:0:0:0:0:0:0:1]": "", "[0000:0000:0000:0000:0000:0000:0000:0001]": "", "[::127.0.0.1]": "",
	"[::ffff:127.0.0.1]": "", "[::FFFF:7f00:1]": "", "[0:0:0:0:0:ffff:a9fe:a9fe]": "", "[64:ff9b::169.254.169.254]": "",
	outside + "@127.0.0.1": "", outside + "%40x@[::1]": "", "127.0.0.1:80": "", "[::1]:80": "",
}

// TestAnInsideAddressWrittenInAnotherWayIsRefused: inet_aton(3) reads one number, three
// or fewer parts, octal and hexadecimal. A system that does so is the one here; one that
// does not finds no such name.
func TestAnInsideAddressWrittenInAnotherWayIsRefused(t *testing.T) { // ORG-AC28
	t.Parallel()
	for host, leads := range otherWays {
		t.Run(host, func(t *testing.T) {
			t.Parallel()
			g := newGuarded(t)
			g.ServeEveryone(takesIt)
			g.refuses("where no such name is found", theirs(host))
			if leads == "" {
				return
			}
			g.Name(host, leads)
			g.refuses("where the system reads it", theirs(host))
		})
	}
	t.Run("no address of the web", func(t *testing.T) {
		t.Parallel()
		g := newGuarded(t)
		g.ServeEveryone(takesIt)
		for _, address := range []string{"file:///etc/passwd", "gopher://127.0.0.1/", "//127.0.0.1/", "http:///x", "http://:80/", "http://[::1", "127.0.0.1"} {
			g.refuses("typed", address)
		}
	})
}

// TestANameIsRefusedWhenAnyOfItsAddressesIsInside: which of them is takesIt is up to the
// system, and to who is there at that moment.
func TestANameIsRefusedWhenAnyOfItsAddressesIsInside(t *testing.T) { // ORG-AC28
	t.Parallel()
	for what, addresses := range map[string]string{
		"public, then private":      outside + " 10.0.0.5",
		"private, then public":      "10.0.0.5 " + outside,
		"old public, new private":   outside + " fd00::5",
		"new public, old private":   outsideNew + " 192.168.1.5",
		"the last of many":          outside + " " + outside2 + " " + outsideNew + " 169.254.169.254",
		"the service's own at last": outside + " " + ownAddress,
		"private, and mapped":       outside + " ::ffff:10.0.0.5",
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			g := newGuarded(t)
			g.ServeEveryone(takesIt)
			g.Name("both.example", addresses)
			g.refuses(addresses, theirs("both.example"))
		})
	}
}

// TestWhatIsConnectedIsTheAddressThatWasChecked: a name may answer something else each
// time it is asked.
func TestWhatIsConnectedIsTheAddressThatWasChecked(t *testing.T) { // ORG-AC28, design §3
	t.Parallel()
	t.Run("a moment later it is private", func(t *testing.T) {
		t.Parallel()
		g := newGuarded(t)
		g.ServeEveryone(takesIt)
		g.Name("changes.example", outside, "127.0.0.1")
		g.delivers("a name that changes", theirs("changes.example"), outside+":80")
	})
	t.Run("at the next message it is private", func(t *testing.T) {
		t.Parallel()
		g := newGuarded(t)
		g.ServeEveryone(func(w http.ResponseWriter, _ *http.Request) { w.Header().Set("Connection", "close") })
		g.Name("changes.example", outside, "127.0.0.1", outside2)
		g.delivers("the first message", theirs("changes.example"), outside+":80")
		g.refuses("the second message", theirs("changes.example"))
		g.delivers("the third message", theirs("changes.example"), outside2+":80")
	})
	t.Run("the connection ends somewhere else", func(t *testing.T) {
		t.Parallel()
		for _, inside := range []string{"127.0.0.1", "10.0.0.5", "::1", "169.254.169.254", ownAddress} {
			g := newGuarded(t)
			g.ServeEveryone(takesIt)
			g.Name("hook.example", outside)
			g.Land(inside)
			g.refuses("a connection that ends at "+inside, theirs("hook.example"))
			g.refuses("a connection that ends at "+inside, theirs("hook.example:8080"))
			g.refuses("a connection that ends at "+inside, theirs(outside))
		}
	})
}

// TestTheServicesOwnAddressIsRefused, or a form could send to itself without end.
func TestTheServicesOwnAddressIsRefused(t *testing.T) { // ORG-AC28
	t.Parallel()
	g := newGuarded(t)
	g.ServeEveryone(takesIt)
	g.Name("forms.example", ownAddress)
	g.Name("new.forms.example", ownNew)
	g.refuses("a form's address", "http://forms.example/f/f1")
	g.refuses("a form's address", "https://new.forms.example/f/f1")
	g.refuses("another port", "http://forms.example:8080/f/f1")
	old := netip.MustParseAddr(ownAddress)
	g.refuses("its number", typed(old))
	g.refuses("its number", typed(netip.MustParseAddr(ownNew)))
	for how, a := range wrapped(old) {
		g.refuses(how, typed(a))
	}
	g.delivers("the one beside it", typed(old.Next()), old.Next().String()+":80")
}

// TestADeadAddressOfANameDoesNotCostTheMessage: where the new style leads nowhere, the
// system's dialer soon tries the old one beside it (net.Dialer, FallbackDelay; RFC 6555).
// So a server with both gets its message from an install, and has to get it from here.
func TestADeadAddressOfANameDoesNotCostTheMessage(t *testing.T) { // ORG-AC28
	t.Parallel()
	g := newGuarded(t)
	g.Name("hook.example", outsideNew+" "+outside)
	g.Lose("[" + outsideNew + "]:80")
	g.Serve(outside+":80", takesIt)
	g.delivers("a name with a dead address", theirs("hook.example"), "["+outsideNew+"]:80", outside+":80")
}

// TestEachMessageIsJudgedByItself, with one sender for all of them at the same time.
func TestEachMessageIsJudgedByItself(t *testing.T) { // ORG-AC28
	t.Parallel()
	g := newGuarded(t)
	g.ServeEveryone(takesIt)
	g.Name("hook.example", outside)
	g.Name("inside.example", "10.0.0.5")
	var all sync.WaitGroup
	for i := range 60 {
		all.Go(func() {
			host := []string{"hook.example", "inside.example", outside2, "127.0.0.1"}[i%4]
			if err := g.send(theirs(host)); (err == nil) != (i%4 == 0 || i%4 == 2) {
				t.Errorf("ORG-AC28 %s: it says %v", host, err)
			}
		})
	}
	all.Wait()
	for _, to := range g.Reached() {
		if to != outside+":80" && to != outside2+":80" {
			t.Errorf("ORG-AC28 a connection was begun to %s", to)
		}
	}
}

// TestAConnectionIsStillMadeToTheNameThatWasTyped: a server with many names, and its
// certificate, know a caller by the name, whichever address was checked.
func TestAConnectionIsStillMadeToTheNameThatWasTyped(t *testing.T) { // ORG-AC28
	t.Parallel()
	g := newGuarded(t)
	g.Name("example.com", outside)
	var got atomic.Int32
	names := make(chan string, 10)
	g.ServeTLS(outside+":443", func(name string) { names <- name }, func(http.ResponseWriter, *http.Request) { got.Add(1) })
	if err := g.send("https://example.com/hook"); err == nil || got.Load() > 0 {
		t.Errorf("ORG-AC28 it says %v, and a server whose certificate nobody trusts got %d messages", err, got.Load())
	}
	select {
	case name := <-names:
		if name != "example.com" {
			t.Errorf("ORG-AC28 the server was asked for %q, want example.com", name)
		}
	default:
		t.Errorf("ORG-AC28 the server was not asked at all; connections were begun to %q", g.Reached())
	}
}

// TestALookupThatDoesNotEndIsGivenUpInTime.
func TestALookupThatDoesNotEndIsGivenUpInTime(t *testing.T) { // ORG-AC28
	t.Parallel()
	n := ownnet.New(t)
	by := reach.Client(reach.Guard{Connect: n.Connect, Lookup: func(ctx context.Context, _ string) ([]netip.Addr, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	}})
	by.Timeout = 50 * time.Millisecond
	if err := sends(by, theirs("hook.example")); err == nil || len(n.Reached()) > 0 {
		t.Errorf("ORG-AC28 it says %v and went to %q", err, n.Reached())
	}
}

// TestTheSystemsOwnDialerIsGuardedToo: nothing stands in for it here. Whether somebody
// came to a real listener is read from who is first in its queue: we call it ourselves
// after the message, and we have to be the first.
func TestTheSystemsOwnDialerIsGuardedToo(t *testing.T) { // ORG-AC28
	t.Parallel()
	for _, at := range []string{"127.0.0.1", "::ffff:127.0.0.1"} {
		t.Run(at, func(t *testing.T) {
			t.Parallel()
			l, err := net.Listen("tcp4", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			defer l.Close()
			_, port, _ := net.SplitHostPort(l.Addr().String())
			by := reach.Client(reach.Guard{Lookup: func(context.Context, string) ([]netip.Addr, error) {
				return []netip.Addr{netip.MustParseAddr(at)}, nil
			}})
			by.Timeout = time.Second // nobody answers whoever gets through
			for _, host := range []string{at, "inside.example"} {
				if err := sends(by, "http://"+net.JoinHostPort(host, port)+"/"); err == nil {
					t.Errorf("ORG-AC28 %s: the message counts as delivered", host)
				}
			}
			ours, err := net.Dial("tcp", l.Addr().String())
			if err != nil {
				t.Fatal(err)
			}
			defer ours.Close()
			came, err := l.Accept()
			if err != nil {
				t.Fatal(err)
			}
			defer came.Close()
			if came.RemoteAddr().String() != ours.LocalAddr().String() {
				t.Errorf("ORG-AC28 the sender came to %s", l.Addr())
			}
		})
	}
}
