package ownnet

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

// TestADialerIsAskedHereAsTheSystemAsksIt compares Connect with the dialer it stands in
// for: the step that judges an address is told the same, and its answer comes back. The
// real one goes nowhere, since the step says no.
func TestADialerIsAskedHereAsTheSystemAsksIt(t *testing.T) { // ORG-AC28
	t.Parallel()
	no := errors.New("no")
	for _, address := range []string{"127.0.0.1:81", "[::1]:81", "[::ffff:127.0.0.1]:81"} {
		var here, there []string
		step := func(said *[]string) func(string, string, syscall.RawConn) error {
			return func(network, address string, _ syscall.RawConn) error {
				*said = append(*said, network+" "+address)
				return no
			}
		}
		n := New(t)
		_, err := n.Connect(&net.Dialer{Control: step(&here)}, context.Background(), "tcp", address)
		_, theirs := (&net.Dialer{Control: step(&there)}).DialContext(context.Background(), "tcp", address)
		if !slices.Equal(here, there) || len(here) != 1 {
			t.Errorf("%s: the step is told %q here, and %q by the system", address, here, there)
		}
		if !errors.Is(err, no) || !errors.Is(theirs, no) || err.Error() != theirs.Error() {
			t.Errorf("%s: it ends in %v here, and in %v there", address, err, theirs)
		}
		if reached := n.Reached(); len(reached) > 0 {
			t.Errorf("%s: a refused connection was begun to %q", address, reached)
		}
	}

	// Of two steps the one with a context counts.
	asked := ""
	_, err := New(t).Connect(&net.Dialer{
		Control:        func(string, string, syscall.RawConn) error { asked += "Control "; return no },
		ControlContext: func(context.Context, string, string, syscall.RawConn) error { asked += "ControlContext "; return no },
	}, context.Background(), "tcp", "127.0.0.1:81")
	if asked != "ControlContext " || !errors.Is(err, no) {
		t.Errorf("asked was %q, which ends in %v", asked, err)
	}
}

func TestANetworkOfOnesOwn(t *testing.T) { // ORG-AC28
	t.Parallel()
	n := New(t)
	n.Serve("8.8.8.8:80", func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "served ", r.Host) })
	n.Name("Twice.example", "8.8.8.8", "1.1.1.1 ::1")
	ctx := context.Background()

	for i, want := range []string{"[8.8.8.8]", "[1.1.1.1 ::1]", "[1.1.1.1 ::1]"} {
		if got, err := n.Lookup(ctx, "twice.example."); err != nil || fmt.Sprint(got) != want {
			t.Errorf("answer %d is %v, %v, want %s", i+1, got, err, want)
		}
	}
	var unknown *net.DNSError
	if _, err := n.Lookup(ctx, "nobody.example"); !errors.As(err, &unknown) || !unknown.IsNotFound {
		t.Errorf("an unknown name gives %v", err)
	}

	// Each has connections of its own: one that is kept would not be begun again.
	get := func(address string) (string, error) {
		tr := &http.Transport{DisableKeepAlives: true, DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			return n.Connect(new(net.Dialer), ctx, network, address)
		}}
		resp, err := (&http.Client{Transport: tr}).Get(address)
		if err != nil {
			return "", err
		}
		defer resp.Body.Close()
		said, err := io.ReadAll(resp.Body)
		return string(said), err
	}
	if said, err := get("http://8.8.8.8/"); said != "served 8.8.8.8" {
		t.Errorf("the server says %q, %v", said, err)
	}
	if _, err := get("http://twice.example/"); !errors.Is(err, syscall.ECONNREFUSED) {
		t.Errorf("where nobody listens it ends in %v", err)
	}
	if want := []string{"8.8.8.8:80", "1.1.1.1:80", "[::1]:80"}; !slices.Equal(n.Reached(), want) {
		t.Errorf("connections were begun to %q, want %q", n.Reached(), want)
	}
	n.Forget()
	n.ServeEveryone(func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, "anybody") })
	n.Land("10.0.0.1")
	if said, err := get("http://8.8.8.8/"); said != "anybody" || !slices.Equal(n.Reached(), []string{"10.0.0.1:80"}) {
		t.Errorf("a connection that ends elsewhere says %q, %v, and went to %q", said, err, n.Reached())
	}

	// A lost connection ends when its caller, or the dialer, gives up.
	n = New(t)
	n.Lose("9.9.9.9:80")
	for how, d := range map[string]*net.Dialer{"Timeout": {Timeout: time.Millisecond}, "Deadline": {Deadline: time.Now().Add(time.Millisecond)}} {
		if _, err := n.Connect(d, ctx, "tcp", "9.9.9.9:80"); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("a lost connection with a %s ends in %v", how, err)
		}
	}
}

// TestTheSystemsResolverKnowsTheseNames: each style alone, both, and none.
func TestTheSystemsResolverKnowsTheseNames(t *testing.T) { // ORG-AC28
	t.Parallel()
	n := New(t)
	for name, addresses := range map[string]string{"old.example": "8.8.8.8", "new.example": "2606:4700:4700::1111", "both.example": "1.1.1.1 ::1"} {
		n.Name(name, addresses)
		got, err := n.Resolver().LookupHost(context.Background(), name)
		slices.Sort(got)
		if err != nil || strings.Join(got, " ") != addresses {
			t.Errorf("%s has %q, %v, want %s", name, got, err, addresses)
		}
	}
	var unknown *net.DNSError
	if _, err := n.Resolver().LookupHost(context.Background(), "nobody.example"); !errors.As(err, &unknown) || !unknown.IsNotFound {
		t.Errorf("an unknown name gives %v", err)
	}
}
