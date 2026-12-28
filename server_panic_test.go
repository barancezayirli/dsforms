package main

import (
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/underway"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// breaksAt is a log that breaks as it is to write a line with these words, so that whoever
// writes it does.
type breaksAt struct {
	io.Writer
	words string
	with  any
}

func (b breaksAt) Write(p []byte) (int, error) {
	if strings.Contains(string(p), b.words) {
		panic(b.with)
	}
	return b.Writer.Write(p)
}

// TestAPanicThatReachesTheServerIsSaidAsAnyOther: around the routes, with their recovery, stand
// what counts a request and what gives its body a time. The service says that something broke and
// none of its words, an install says them, and both go on.
func TestAPanicThatReachesTheServerIsSaidAsAnyOther(t *testing.T) { // ORG-AC34, ORG-AC23
	t.Parallel()
	if !ownprocess.Is(t) { // it reads the log
		return
	}
	const without, withBody = "GET / HTTP/1.1\r\nHost: x\r\n\r\n", "POST / HTTP/1.1\r\nHost: x\r\nContent-Length: 2\r\n\r\nhi"
	const forged = "zz it broke\n" + vi + "\n\ngoroutine 1 [running]:\n" + vi
	for _, hosted := range []bool{true, false} {
		t.Run(map[bool]string{true: "the service", false: "an install"}[hosted], func(t *testing.T) {
			said := ownprocess.LogOf(t)
			var answers atomic.Value // an http.HandlerFunc
			site := servedByMain(t, hosted, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { answers.Load().(http.HandlerFunc)(w, r) }))
			ends := func(request string) (answered string) {
				t.Helper()
				conn, err := net.Dial("tcp", site)
				if err != nil {
					t.Fatal(err)
				}
				defer conn.Close()
				if err := conn.SetDeadline(time.Now().Add(30 * time.Second)); err != nil {
					t.Fatal(err)
				}
				if _, err := io.WriteString(conn, request); err != nil {
					t.Fatal(err)
				}
				all, err := io.ReadAll(conn)
				if err != nil {
					t.Errorf("the connection doesn't end: %v", err)
				}
				return string(all)
			}
			goesOn := func() {
				t.Helper()
				answers.Store(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "still here") }))
				if got := ends(strings.Replace(withBody, "Host: x", "Host: x\r\nConnection: close", 1)); !strings.HasSuffix(got, "still here") {
					t.Errorf("the next one is answered %q", got)
				}
			}
			for _, one := range []struct {
				how, request string
				broke        any
				outermost    bool
			}{
				{"without a body", without, vi, false},
				{"with a body", withBody, vi, false},
				{"in several lines", without, forged, false},
				{"as an error", withBody, fmt.Errorf("zz reading %s: %w", vi, io.ErrUnexpectedEOF), false},
				{"in what gives a body its time", withBody, forged, true},
			} {
				t.Run(one.how, func(t *testing.T) {
					said.Reset()
					answers.Store(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
						if !one.outermost {
							panic(one.broke)
						}
						// With the connection gone the time can't be set, which it logs.
						conn, _, err := http.NewResponseController(w).Hijack()
						if err != nil {
							t.Error(err)
							return
						}
						conn.Close()
					}))
					if one.outermost {
						log.SetOutput(breaksAt{said, "limiting the time of a request", one.broke})
						defer log.SetOutput(said)
					}
					if got := ends(one.request); got != "" {
						t.Errorf("whoever asked is answered %q, want nothing", got)
					}
					if err := support.Until("the log to say that something broke", func() (bool, string, error) {
						return strings.Contains(said.String(), "panic"), said.String(), nil
					}); err != nil {
						t.Fatalf("ORG-AC23 %v", err)
					}
					words, now := fmt.Sprint(one.broke), said.String()
					if !hosted && !strings.Contains(now, words) {
						t.Errorf("an install doesn't say what broke, %q: %.300q", words, now)
					}
					for _, none := range []string{vi, "zz "} {
						if hosted && strings.Contains(now, none) {
							t.Errorf("ORG-AC34 the log of the service has %q of a panic: %.300q", none, now)
						}
					}
					goesOn()
				})
			}
			// A request that is given up on purpose is no trouble. The server writes before it ends
			// the connection, so by then all is said.
			said.Reset()
			answers.Store(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) }))
			if got := ends(without); got != "" || said.String() != "" {
				t.Errorf("one that is given up is answered %q, and the log has %q", got, said)
			}
			// What else the server has to say is still said.
			answers.Store(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(200); w.WriteHeader(204) }))
			ends(strings.Replace(without, "Host: x", "Host: x\r\nConnection: close", 1))
			if !strings.Contains(said.String(), "superfluous") {
				t.Errorf("the log doesn't say that a page was answered twice: %q", said)
			}
		})
	}
}

// servedByMain serves these routes as main does until the test ends, and gives the address.
func servedByMain(t *testing.T, hosted bool, routes http.Handler) (addr string) {
	t.Helper()
	addr, err := support.FreeAddr()
	if err != nil {
		t.Fatal(err)
	}
	work, stop, ended := new(underway.Work), make(chan time.Time, 1), make(chan struct{})
	if hosted {
		work.HideWords()
	}
	go func() {
		defer close(ended)
		listenAndServe(addr, routes, work, stop, func() {})
	}()
	t.Cleanup(func() {
		work.Stop()
		stop <- time.Now()
		<-ended
	})
	if err := support.Until(addr+" to be served", func() (bool, string, error) {
		conn, err := net.Dial("tcp", addr)
		if err != nil {
			return false, err.Error(), nil
		}
		return true, "", conn.Close()
	}); err != nil {
		t.Fatal(err)
	}
	return addr
}
