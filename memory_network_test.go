package main

import (
	"context"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"sync"
	"syscall"
	"testing"
)

// memoryNetwork is a network of one test's own, in memory. A computer has a fixed
// number of ports, each connection keeps one for a while after it ends, and when other
// programs have used them all, nothing can be reached. So a test of what is said about
// an address must not need any. The servers, what they answer, and TLS are the real
// ones.
type memoryNetwork struct {
	t       *testing.T
	mu      sync.Mutex
	servers map[string]*memoryListener
	last    int
}

type memoryListener struct {
	address string
	arrived chan net.Conn
	closed  chan struct{}
	once    sync.Once
}

func (l *memoryListener) Accept() (net.Conn, error) {
	select {
	case c := <-l.arrived:
		return c, nil
	case <-l.closed:
		return nil, net.ErrClosed
	}
}

func (l *memoryListener) Close() error    { l.once.Do(func() { close(l.closed) }); return nil }
func (l *memoryListener) Addr() net.Addr  { return l }
func (l *memoryListener) Network() string { return "tcp" }
func (l *memoryListener) String() string  { return l.address }

func newMemoryNetwork(t *testing.T) *memoryNetwork {
	return &memoryNetwork{t: t, servers: map[string]*memoryListener{}}
}

// free is an address where nobody answers. Its name is the one that the certificate
// of httptest is for.
func (n *memoryNetwork) free() string {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.last++
	return fmt.Sprint("example.com:", 8000+n.last)
}

func (n *memoryNetwork) server(h http.HandlerFunc) *httptest.Server {
	l := &memoryListener{address: n.free(), arrived: make(chan net.Conn), closed: make(chan struct{})}
	n.mu.Lock()
	defer n.mu.Unlock()
	n.servers[l.address] = l
	srv := &httptest.Server{Listener: l, Config: &http.Server{Handler: h}}
	srv.Config.ErrorLog = log.New(io.Discard, "", 0) // the service's log, not ours
	n.t.Cleanup(srv.Close)
	return srv
}

// serve starts a server, and gives its address.
func (n *memoryNetwork) serve(h http.HandlerFunc) string {
	srv := n.server(h)
	srv.Start()
	return srv.URL
}

// serveTLS is serve, with a certificate that nobody trusts.
func (n *memoryNetwork) serveTLS(h http.HandlerFunc) string {
	srv := n.server(h)
	srv.StartTLS()
	return srv.URL
}

// transport is how a sender reaches this network, and nothing else.
func (n *memoryNetwork) transport() *http.Transport {
	tr := &http.Transport{DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
		n.mu.Lock()
		l := n.servers[address]
		n.mu.Unlock()
		if l == nil {
			return nil, &net.OpError{Op: "dial", Net: network, Addr: &memoryListener{address: address}, Err: syscall.ECONNREFUSED}
		}
		ours, theirs := net.Pipe()
		select {
		case l.arrived <- theirs:
			return ours, nil
		case <-l.closed:
			return nil, &net.OpError{Op: "dial", Net: network, Addr: l, Err: syscall.ECONNREFUSED}
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}}
	n.t.Cleanup(tr.CloseIdleConnections)
	return tr
}
