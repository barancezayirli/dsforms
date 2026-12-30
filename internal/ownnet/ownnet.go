// Package ownnet is a network of one test's own, in memory: who answers at an address,
// which addresses a name has, and every connection that was begun.
//
// It exists only for tests, like internal/astcheck. A computer has a fixed number of
// ports, each connection keeps one for a while after it ends, and when other programs
// have used them all, nothing can be reached. So a test of what is said about an address
// must not need any. And no test asks a real name server or goes out to the internet.
// The servers, what they answer, and TLS are the real ones.
package ownnet

import (
	"context"
	"crypto/tls"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
)

// Listener is where a server of this network listens.
type Listener struct {
	address string
	arrived chan net.Conn
	closed  chan struct{}
	once    sync.Once
}

func (l *Listener) Accept() (net.Conn, error) {
	select {
	case c := <-l.arrived:
		return c, nil
	case <-l.closed:
		return nil, net.ErrClosed
	}
}

func (l *Listener) Close() error    { l.once.Do(func() { close(l.closed) }); return nil }
func (l *Listener) Addr() net.Addr  { return place(l.address) }
func (l *Listener) Network() string { return "tcp" }
func (l *Listener) String() string  { return l.address }

// place is an address of this network.
type place string

func (place) Network() string  { return "tcp" }
func (p place) String() string { return string(p) }

// Refused is what the system says of an address where nobody listens.
func Refused(network, address string) error {
	return &net.OpError{Op: "dial", Net: network, Addr: place(address), Err: syscall.ECONNREFUSED}
}

// Dial connects to a server. Nobody listens at nil.
func (l *Listener) Dial(ctx context.Context, network, address string) (net.Conn, error) {
	if l == nil {
		return nil, Refused(network, address)
	}
	ours, theirs := net.Pipe()
	select {
	case l.arrived <- theirs:
		return ours, nil
	case <-l.closed:
		return nil, Refused(network, address)
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func listen(address string) *Listener {
	return &Listener{address: address, arrived: make(chan net.Conn), closed: make(chan struct{})}
}

// Server is a server that will listen at an address once it is started, until the test
// ends.
func Server(t testing.TB, address string, h http.HandlerFunc) (*httptest.Server, *Listener) {
	l := listen(address)
	srv := &httptest.Server{Listener: l, Config: &http.Server{Handler: h}}
	srv.Config.ErrorLog = log.New(io.Discard, "", 0) // the service's log, not ours
	t.Cleanup(srv.Close)
	return srv, l
}

// Net is the internet and what stands inside, as one test has them. Lookup and Connect
// stand in for the system's resolver and for its dialer.
type Net struct {
	t testing.TB

	mu      sync.Mutex
	servers map[string]*Listener
	anybody *Listener
	names   map[string][][]netip.Addr
	asked   map[string]int
	lands   netip.Addr
	reached []string
}

// New is a network without names, where nobody listens.
func New(t testing.TB) *Net {
	return &Net{t: t, servers: map[string]*Listener{}, names: map[string][][]netip.Addr{}, asked: map[string]int{}}
}

// Serve starts a server at an address with its port.
func (n *Net) Serve(address string, h http.HandlerFunc) {
	srv, l := Server(n.t, netip.MustParseAddrPort(address).String(), h)
	n.mu.Lock()
	n.servers[l.address] = l
	n.mu.Unlock()
	srv.Start()
}

// ServeTLS is Serve, with a certificate for example.com that nobody trusts. told is
// called with the name that each caller asks for.
func (n *Net) ServeTLS(address string, told func(name string), h http.HandlerFunc) {
	n.t.Helper()
	n.serveTLS(address, nil, told, h)
}

// ServeWith is ServeTLS with a certificate of the test's own, which it can trust.
func (n *Net) ServeWith(cert tls.Certificate, address string, h http.HandlerFunc) {
	n.t.Helper()
	n.serveTLS(address, []tls.Certificate{cert}, func(string) {}, h)
}

func (n *Net) serveTLS(address string, certs []tls.Certificate, told func(name string), h http.HandlerFunc) {
	srv, l := Server(n.t, netip.MustParseAddrPort(address).String(), h)
	n.mu.Lock()
	n.servers[l.address] = l
	n.mu.Unlock()
	srv.TLS = &tls.Config{Certificates: certs, GetConfigForClient: func(hello *tls.ClientHelloInfo) (*tls.Config, error) {
		told(hello.ServerName)
		return nil, nil
	}}
	srv.StartTLS()
}

// Lose has every connection to an address wait without an answer, until its caller
// gives up.
func (n *Net) Lose(address string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.servers[address] = listen(address)
}

// ServeEveryone has one server listen at every address that has none.
func (n *Net) ServeEveryone(h http.HandlerFunc) {
	srv, l := Server(n.t, "everywhere:0", h)
	n.mu.Lock()
	n.anybody = l
	n.mu.Unlock()
	srv.Start()
}

// plain is a name as the system compares it.
func plain(name string) string { return strings.ToLower(strings.TrimSuffix(name, ".")) }

// Name gives a name its addresses, parted by blanks. With more than one answer, each is
// for the next time it is asked, and the last one stays.
func (n *Net) Name(name string, answers ...string) {
	var all [][]netip.Addr
	for _, answer := range answers {
		var addresses []netip.Addr
		for _, a := range strings.Fields(answer) {
			addresses = append(addresses, netip.MustParseAddr(a))
		}
		all = append(all, addresses)
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	n.names[plain(name)], n.asked[plain(name)] = all, 0
}

// Cards are the addresses of a computer as net.InterfaceAddrs gives them: each with the
// length of the network it is in.
func Cards(addresses ...string) []net.Addr {
	var all []net.Addr
	for _, a := range addresses {
		ip, network, err := net.ParseCIDR(a)
		if err != nil {
			panic(err)
		}
		all = append(all, &net.IPNet{IP: ip, Mask: network.Mask})
	}
	return all
}

// Land has every connection end at this address, whatever address was asked for.
func (n *Net) Land(address string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.lands = netip.MustParseAddr(address)
}

// Reached are the addresses to which a connection was begun, in their order, whether or
// not somebody listened.
func (n *Net) Reached() []string {
	n.mu.Lock()
	defer n.mu.Unlock()
	return slices.Clone(n.reached)
}

// Forget empties Reached.
func (n *Net) Forget() {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.reached = nil
}

// Lookup is what the system says of a name.
func (n *Net) Lookup(ctx context.Context, name string) ([]netip.Addr, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	answers, known := n.names[plain(name)]
	if !known {
		return nil, &net.DNSError{Err: "no such host", Name: name, Server: "192.0.2.53:53", IsNotFound: true}
	}
	this := min(n.asked[plain(name)], len(answers)-1)
	n.asked[plain(name)]++
	return slices.Clone(answers[this]), nil
}

// Connect does what (*net.Dialer).DialContext does: it looks a name up, again, and has
// the dialer's own step judge each address before a connection to it is begun.
func (n *Net) Connect(d *net.Dialer, ctx context.Context, network, address string) (net.Conn, error) {
	host, number, err := net.SplitHostPort(address)
	if err != nil {
		return nil, &net.OpError{Op: "dial", Net: network, Err: err}
	}
	port, err := strconv.ParseUint(number, 10, 16)
	if err != nil {
		return nil, &net.OpError{Op: "dial", Net: network, Err: err}
	}
	addresses := make([]netip.Addr, 1)
	if addresses[0], err = netip.ParseAddr(host); err != nil {
		if addresses, err = n.Lookup(ctx, host); err != nil {
			return nil, &net.OpError{Op: "dial", Net: network, Err: err}
		}
	}
	if d.Timeout > 0 {
		var done context.CancelFunc
		ctx, done = context.WithTimeout(ctx, d.Timeout)
		defer done()
	}
	if !d.Deadline.IsZero() {
		var done context.CancelFunc
		ctx, done = context.WithDeadline(ctx, d.Deadline)
		defer done()
	}
	var first error
	for _, a := range addresses {
		conn, err := n.begin(d, ctx, netip.AddrPortFrom(a.Unmap(), uint16(port)))
		if err == nil {
			return conn, nil
		}
		if first == nil {
			first = err
		}
	}
	return nil, first
}

func (n *Net) begin(d *net.Dialer, ctx context.Context, to netip.AddrPort) (net.Conn, error) {
	n.mu.Lock()
	if n.lands.IsValid() {
		to = netip.AddrPortFrom(n.lands, to.Port())
	}
	n.mu.Unlock()
	network, address := "tcp6", to.String()
	if to.Addr().Is4() {
		network = "tcp4"
	}
	var err error
	switch {
	case d.ControlContext != nil:
		err = d.ControlContext(ctx, network, address, nil)
	case d.Control != nil:
		err = d.Control(network, address, nil)
	}
	if err != nil {
		return nil, &net.OpError{Op: "dial", Net: "tcp", Addr: place(address), Err: err}
	}
	n.mu.Lock()
	n.reached = append(n.reached, address)
	l := n.servers[address]
	if l == nil {
		l = n.anybody
	}
	n.mu.Unlock()
	return l.Dial(ctx, network, address)
}
