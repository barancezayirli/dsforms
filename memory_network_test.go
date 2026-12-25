package main

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/barancezayirli/formward/internal/ownnet"
)

// memoryNetwork is a network of one test's own, in memory (internal/ownnet says why).
type memoryNetwork struct {
	t       *testing.T
	mu      sync.Mutex
	servers map[string]*ownnet.Listener
	last    int
}

func newMemoryNetwork(t *testing.T) *memoryNetwork {
	return &memoryNetwork{t: t, servers: map[string]*ownnet.Listener{}}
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
	srv, l := ownnet.Server(n.t, n.free(), h)
	n.mu.Lock()
	defer n.mu.Unlock()
	n.servers[l.String()] = l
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
		return l.Dial(ctx, network, address)
	}}
	n.t.Cleanup(tr.CloseIdleConnections)
	return tr
}
