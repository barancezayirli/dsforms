package main

import (
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// clocked are the connections of a site, each with a time of its own that passes when a test says
// so. A limit can then be as long as nobody ever needs, and is over at once for the one connection
// where it should be: no other has to be quick, however busy the computer is.
type clocked struct {
	net.Listener
	mu    sync.Mutex
	conns map[string]*clockedConn // by the address of who came
}

// listensByAClock is listens, with connections whose time a test has pass.
func listensByAClock(t *testing.T, r http.Handler) (site string, by *clocked) {
	t.Helper()
	srv := httptest.NewUnstartedServer(newServer(r).Handler)
	by = &clocked{Listener: srv.Listener, conns: map[string]*clockedConn{}}
	srv.Listener = by
	srv.Start()
	t.Cleanup(srv.Close)
	return srv.URL, by
}

func (l *clocked) Accept() (net.Conn, error) {
	conn, err := l.Listener.Accept()
	if err != nil {
		return nil, err
	}
	c := &clockedConn{TCPConn: conn.(*net.TCPConn)}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.conns[conn.RemoteAddr().String()] = c
	return c, nil
}

// of is the program's side of a connection.
func (l *clocked) of(t *testing.T, b *begun) (c *clockedConn) {
	t.Helper()
	if err := support.Until("a connection to be taken", func() (bool, string, error) {
		l.mu.Lock()
		defer l.mu.Unlock()
		c = l.conns[b.conn.LocalAddr().String()]
		return c != nil, "it is not", nil
	}); err != nil {
		t.Fatal(err)
	}
	return c
}

// clockedConn knows until when it is read, as the program and net/http say it.
type clockedConn struct {
	*net.TCPConn
	mu    sync.Mutex
	until time.Time // zero is for ever
	read  int       // bytes
}

func (c *clockedConn) Read(p []byte) (int, error) {
	n, err := c.TCPConn.Read(p)
	c.mu.Lock()
	defer c.mu.Unlock()
	c.read += n
	return n, err
}

func (c *clockedConn) SetReadDeadline(at time.Time) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.until = at
	return c.TCPConn.SetReadDeadline(at)
}

// passes has so much time go by. A limit that is set later begins then.
func (c *clockedConn) passes(t *testing.T, long time.Duration) {
	t.Helper()
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.until.IsZero() {
		return
	}
	c.until = c.until.Add(-long)
	if err := c.TCPConn.SetReadDeadline(c.until); err != nil {
		t.Errorf("the time of a connection does not pass: %v", err)
	}
}

// isLimited waits until no more than so much time is left to read what comes.
func (c *clockedConn) isLimited(t *testing.T, what string, most time.Duration) {
	t.Helper()
	c.is(t, fmt.Sprintf("%s to have at most %v", what, most), func() bool { return !c.until.IsZero() && time.Until(c.until) <= most })
}

// hasNoLimit waits until it may take for ever.
func (c *clockedConn) hasNoLimit(t *testing.T, what string) {
	t.Helper()
	c.is(t, what+" to have no limit any more", func() bool { return c.until.IsZero() })
}

// limit is until when it is read now; zero is for ever.
func (c *clockedConn) limit() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.until
}

// isReadOn waits until more is read than was by now.
func (c *clockedConn) isReadOn(t *testing.T, what string) {
	t.Helper()
	c.mu.Lock()
	before := c.read
	c.mu.Unlock()
	c.is(t, "more to be read of "+what, func() bool { return c.read > before })
}

func (c *clockedConn) is(t *testing.T, what string, holds func() bool) {
	t.Helper()
	if err := support.Until(what, func() (bool, string, error) {
		c.mu.Lock()
		defer c.mu.Unlock()
		left := "no limit"
		if !c.until.IsZero() {
			left = fmt.Sprint(time.Until(c.until).Round(time.Second), " left")
		}
		return holds(), fmt.Sprintf("%d bytes are read, with %s", c.read, left), nil
	}); err != nil {
		t.Fatalf("ORG-AC30 %v", err)
	}
}
