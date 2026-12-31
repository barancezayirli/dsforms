// Package reach is how the program calls an address that somebody typed: a webhook, a chat,
// a Twenty. On the hosted service a stranger types it, and nothing inside our network may be
// called; an install may call what it likes.
package reach

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"time"
)

// Guard keeps a caller away from the network it runs in, where a stranger chooses the
// address it calls. One that says nothing guards.
type Guard struct {
	// Open is an install's: whatever is typed may be called, the home network too.
	Open bool

	// Own are the service's own public addresses, and those of machines that let only
	// this service in. One address is a range of one.
	Own []netip.Prefix

	// Here are the addresses of this computer, asked for at each connection, since they
	// change. Nil is net.InterfaceAddrs.
	Here func() ([]net.Addr, error)

	// Lookup asks for the addresses of a name, and Connect has the dialer connect to
	// one. Nil is the system's resolver, and (*net.Dialer).DialContext.
	Lookup  func(ctx context.Context, name string) ([]netip.Addr, error)
	Connect func(d *net.Dialer, ctx context.Context, network, address string) (net.Conn, error)
}

// withSystem is g with what the system has for each part that is nil.
func (g Guard) withSystem() Guard {
	if g.Here == nil {
		g.Here = net.InterfaceAddrs
	}
	if g.Lookup == nil {
		g.Lookup = func(ctx context.Context, name string) ([]netip.Addr, error) {
			return net.DefaultResolver.LookupNetIP(ctx, "ip", name)
		}
	}
	if g.Connect == nil {
		g.Connect = (*net.Dialer).DialContext
	}
	return g
}

// limit is how long one call has, from the lookup of its name to the answer.
const limit = 5 * time.Second

// Client calls only what g lets through. It keeps no connection, and has 5 seconds for a
// call; whoever needs another limit sets its Timeout.
func Client(g Guard) *http.Client {
	t := transport()
	if !g.Open {
		// Through a proxy, only the proxy's address would be judged.
		t.Proxy = nil
		t.DialContext = g.withSystem().dial
	} else {
		t.DialContext = dialOpen(t.DialContext)
	}
	return &http.Client{Timeout: limit, Transport: t}
}

// asked is the key under which the context of a request has what Before was given.
type asked struct{}

// Before is ctx with may, which a client of this package asks just before each connection of a request with it begins,
// once the name is looked up. Where may gives an error, that connection is not made. It can be asked on another
// goroutine, also after the request is over.
func Before(ctx context.Context, may func() error) context.Context {
	return context.WithValue(ctx, asked{}, may)
}

func mayConnect(ctx context.Context) error {
	if may, is := ctx.Value(asked{}).(func() error); is {
		return may()
	}
	return nil
}

// dialOpen is usual, the dialing of an open client, but for a request that has something to be asked: the system's
// dialer asks that once it has looked the name up.
func dialOpen(usual func(context.Context, string, string) (net.Conn, error)) func(context.Context, string, string) (net.Conn, error) {
	return func(ctx context.Context, network, address string) (net.Conn, error) {
		if ctx.Value(asked{}) == nil {
			return usual(ctx, network, address)
		}
		d := &net.Dialer{Timeout: 30 * time.Second, ControlContext: func(ctx context.Context, _, _ string, _ syscall.RawConn) error { return mayConnect(ctx) }}
		return d.DialContext(ctx, network, address)
	}
}

// transport is a copy of the default one that keeps no connection: on a kept one,
// net/http writes what the other side sends unasked to the log, in its words.
func transport() *http.Transport {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.DisableKeepAlives = true
	return t
}

// Judge says of an address, as it is saved, whether it may be called: ErrRefused when it is
// or leads inside, and ErrNotWeb for what is no address of the web. A name that nothing is
// found for may be saved, since it is judged again at each call; one that ends in a number
// is no name, and is refused. It judges the host as net/http will read it.
func (g Guard) Judge(address string) error {
	u, err := url.Parse(address)
	if err != nil || u.Scheme != "http" && u.Scheme != "https" || u.Hostname() == "" {
		return ErrNotWeb
	}
	if g.Open {
		return nil
	}
	host := read(u)
	ctx, done := context.WithTimeout(context.Background(), limit)
	defer done()
	_, _, err = g.withSystem().judged(ctx, host)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, ErrRefused), errors.Is(err, ErrUnread):
		return err
	case numbered.MatchString(host):
		return ErrRefused
	}
	return nil
}

// read is the host of u as net/http will ask for it: it makes plain digits, letters and dots
// of signs that look like them. It is asked itself, with a dialer that only notes what it is
// given and never connects.
func read(u *url.URL) string {
	asked := make(chan string, 1)
	t := &http.Transport{DialContext: func(_ context.Context, _, address string) (net.Conn, error) {
		asked <- address
		return nil, ErrRefused
	}}
	res, err := t.RoundTrip(&http.Request{Method: http.MethodGet, URL: &url.URL{Scheme: "http", Host: u.Host}, Header: http.Header{}})
	if err == nil {
		_ = res.Body.Close() // there is none: nothing was connected
	}
	select {
	case address := <-asked:
		if host, _, err := net.SplitHostPort(address); err == nil {
			return host
		}
	default: // net/http asks for no such host
	}
	return u.Hostname()
}

// inside are the ends of names that only a network inside has. A name of one word is one too.
var inside = []string{".internal", ".local", ".localhost", ".lan", ".home.arpa", ".intranet", ".corp"}

// ofInside says whether host is such a name. It is refused before it is looked up: the answer
// would tell which names there are.
func ofInside(host string) bool {
	if _, err := netip.ParseAddr(host); err == nil {
		return false
	}
	name := strings.ToLower(strings.TrimSuffix(host, "."))
	return !strings.Contains(name, ".") || slices.ContainsFunc(inside, func(end string) bool { return strings.HasSuffix(name, end) })
}

// numbered is a host that ends in a number, decimal or hexadecimal, as an address written
// in another way does and a name never does.
// https://url.spec.whatwg.org/#ends-in-a-number-checker
var numbered = regexp.MustCompile(`(^|\.)([0-9]+|0[xX][0-9a-fA-F]*)\.?$`)

var (
	// ErrNotWeb is what is no http or https address with a host.
	ErrNotWeb = errors.New("this is not an address of the web")
	// ErrRefused is an address that is not a public one, or is the service's own.
	ErrRefused = errors.New("the address is not a public one")
	// ErrUnread is that nobody knows which addresses are this computer's own.
	ErrUnread = errors.New("this computer's own addresses could not be read")
)

// dial connects to the server of address, "name:port". The name is asked for once,
// every address it has is judged, and what is connected is one of those addresses,
// never the name again. It is called for each new connection, a redirect's too.
func (g Guard) dial(ctx context.Context, network, address string) (net.Conn, error) {
	// net/http hands a dial no deadline of the request.
	ctx, done := context.WithTimeout(ctx, limit)
	defer done()

	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	g, all, err := g.judged(ctx, host)
	if err != nil {
		return nil, err
	}

	end, _ := ctx.Deadline()
	var first error
	for i, a := range all {
		// The time that is left, shared by the addresses that are left, so that a
		// dead one does not cost the others their turn.
		d := &net.Dialer{Timeout: time.Until(end) / time.Duration(len(all)-i), Control: g.control}
		if err := mayConnect(ctx); err != nil {
			return nil, err
		}
		conn, err := g.Connect(d, ctx, network, net.JoinHostPort(a.String(), port))
		if err == nil {
			return conn, nil
		}
		if first == nil {
			first = err
		}
	}
	return nil, first
}

// judged are the addresses of host, every one of which may be called. this is g with this
// computer's own counted as the service's, for this once.
func (g Guard) judged(ctx context.Context, host string) (this Guard, all []netip.Addr, err error) {
	if ofInside(host) {
		return g, nil, ErrRefused
	}
	here, err := g.here()
	if err != nil {
		return g, nil, err
	}
	g.Own = append(slices.Clip(g.Own), here...)
	if a, err := netip.ParseAddr(host); err == nil {
		all = []netip.Addr{a}
	} else if all, err = g.Lookup(ctx, host); err != nil {
		return g, nil, err
	}
	if len(all) == 0 {
		return g, nil, &net.DNSError{Err: "no address", Name: host, IsNotFound: true}
	}
	if slices.ContainsFunc(all, func(a netip.Addr) bool { return !g.allows(a) }) {
		return g, nil, ErrRefused
	}
	return g, all, nil
}

// here are the addresses of this computer, each as a range of one. Whatever can't be
// understood leaves unknown which are its own.
func (g Guard) here() ([]netip.Prefix, error) {
	all, err := g.Here()
	if err != nil {
		return nil, ErrUnread
	}
	out := make([]netip.Prefix, len(all))
	for i, a := range all {
		n, ok := a.(*net.IPNet)
		if !ok {
			return nil, ErrUnread
		}
		ip, ok := netip.AddrFromSlice(n.IP)
		if !ok {
			return nil, ErrUnread
		}
		// The address alone: its neighbours in the network are other people's.
		out[i] = netip.PrefixFrom(ip.Unmap(), ip.Unmap().BitLen())
	}
	return out, nil
}

// Reason says why a request failed, in words of our own. An address may work like a password,
// and the errors of net and net/http repeat it, its server and where it leads to, our own
// resolver and the address we call from, so none of their words are passed on.
func Reason(err error) string {
	var dns *net.DNSError
	var cert *tls.CertificateVerificationError
	var timed interface{ Timeout() bool }
	switch {
	case errors.Is(err, ErrRefused):
		return ErrRefused.Error()
	case errors.Is(err, ErrUnread):
		return ErrUnread.Error()
	case errors.As(err, &timed) && timed.Timeout():
		return "it did not answer in time"
	case errors.Is(err, syscall.ECONNREFUSED):
		return "connection refused"
	case errors.As(err, &dns):
		return "the server's name was not found"
	case errors.As(err, &cert):
		return "its certificate is not trusted"
	}
	return "the address could not be reached"
}

// control judges what the dialer is about to connect to, at the moment it does.
func (g Guard) control(_, address string, _ syscall.RawConn) error {
	to, err := netip.ParseAddrPort(address)
	if err != nil || !g.allows(to.Addr()) {
		return ErrRefused
	}
	return nil
}

// allows says whether a is a public unicast address that is not the service's own.
func (g Guard) allows(a netip.Addr) bool {
	a = a.Unmap() // an address of the old style, written in the new one
	holds := func(p netip.Prefix) bool { return p.Contains(a) }
	own := func(p netip.Prefix) bool {
		// A range of the old style, written in the new one, holds old addresses.
		if p.Addr().Is4In6() && p.Bits() >= 96 {
			p = netip.PrefixFrom(p.Addr().Unmap(), p.Bits()-96)
		}
		return p.Contains(a)
	}
	switch {
	case slices.ContainsFunc(g.Own, own):
		return false
	case a.Is4():
		return !slices.ContainsFunc(closed4, holds)
	default:
		// Contains is false for an address with a zone, so none with one is let through.
		return public6.Contains(a) && !slices.ContainsFunc(closed6, holds)
	}
}

// Of the old style, what is not in closed4 is public.
var closed4 = prefixes(
	// https://www.iana.org/assignments/iana-ipv4-special-registry
	"0.0.0.0/8",       // this host
	"10.0.0.0/8",      // private
	"100.64.0.0/10",   // shared by a provider
	"127.0.0.0/8",     // loopback
	"169.254.0.0/16",  // link-local, the metadata of a machine among them
	"172.16.0.0/12",   // private
	"192.0.0.0/24",    // protocol assignments
	"192.0.2.0/24",    // documentation
	"192.88.99.0/24",  // the old 6to4 relays
	"192.168.0.0/16",  // private
	"198.18.0.0/15",   // benchmarks
	"198.51.100.0/24", // documentation
	"203.0.113.0/24",  // documentation
	"240.0.0.0/4",     // reserved, and broadcast
	// https://www.iana.org/assignments/multicast-addresses
	"224.0.0.0/4", // multicast
	// https://learn.microsoft.com/azure/virtual-network/what-is-ip-address-168-63-129-16
	"168.63.129.16/32", // a public number that leads inside at that provider
)

// Of the new style, only global unicast is public, and not all of it. Outside it are
// loopback, the private, link-local and multicast ones, and those that wrap an address
// of the old style (NAT64 and the like).
// https://www.iana.org/assignments/ipv6-address-space
var public6 = netip.MustParsePrefix("2000::/3")

var closed6 = prefixes(
	// https://www.iana.org/assignments/iana-ipv6-special-registry
	"2001::/23",     // protocol assignments, Teredo among them
	"2001:db8::/32", // documentation
	"2002::/16",     // 6to4, which wraps an address of the old style
	"3fff::/20",     // documentation
)

func prefixes(all ...string) []netip.Prefix {
	out := make([]netip.Prefix, len(all))
	for i, p := range all {
		out[i] = netip.MustParsePrefix(p)
	}
	return out
}
