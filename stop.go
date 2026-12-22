package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"maps"
	"net"
	"net/http"
	"os"
	"os/signal"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/barancezayirli/formward/internal/underway"
)

// How long things may take, as time.ParseDuration reads it. They are text, and not
// constants, only so that a test can link the program with times of its own (-X).
// No setting changes them.
var (
	stopWithin    = "8s"  // to finish what is under way; Docker waits 10
	headersWithin = "10s" // for the headers of a request
	idleWithin    = "2m"  // for a connection without a request
	postWithin    = "5m"  // for the body of every post but the upload of a backup and /mcp
	pieceWithin   = "2m"  // for whoever asked to take the next piece of an answer
	recordWithin  = "1s"  // the end of a stop, kept for writing down what was cut off
)

// howLong reads one of the times above.
func howLong(is string) time.Duration {
	d, err := time.ParseDuration(is)
	if err != nil {
		panic(err) // the program was linked wrong
	}
	return d
}

// newServer is the server for these routes, with how long a connection may take.
func newServer(routes http.Handler) *http.Server {
	return &http.Server{
		Handler:           bodyInTime(howLong(postWithin), routes),
		ReadHeaderTimeout: howLong(headersWithin),
		IdleTimeout:       howLong(idleWithin),
	}
}

// bodyInTime gives whatever sends a body so long for it, whether or not anything
// reads it: net/http reads the rest itself before it answers on a connection that is
// kept. It ends with the body, so a request that then takes long is not cut off.
// Who may take longer lifts it (noHurry).
func bodyInTime(within time.Duration, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.ContentLength != 0 {
			readUntil(w, time.Now().Add(within))
		}
		next.ServeHTTP(w, r)
	})
}

// noHurry lifts the time for a body. It stands behind the check of who is asking,
// so that a stranger has no more time here than anywhere.
func noHurry(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		readUntil(w, time.Time{})
		next.ServeHTTP(w, r)
	})
}

func readUntil(w http.ResponseWriter, at time.Time) {
	// A test's recorder has no connection, and so nothing to limit.
	if err := http.NewResponseController(w).SetReadDeadline(at); err != nil && !errors.Is(err, http.ErrNotSupported) {
		log.Printf("limiting the time of a request: %v", err)
	}
}

// countRequests has a stop wait for the requests that are under way.
func countRequests(work *underway.Work, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer work.Begin("request")()
		next.ServeHTTP(w, r)
	})
}

// silentConns are the connections that have not asked anything yet. A stop ends them at
// once; net/http by itself waits 5 seconds for each.
type silentConns struct {
	mu    sync.Mutex
	conns map[net.Conn]bool
}

func (u *silentConns) follow(c net.Conn, state http.ConnState) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if state == http.StateNew {
		u.conns[c] = true
	} else {
		delete(u.conns, c)
	}
}

// end stops waiting for their first request. One whose request has just arrived is
// answered as any other.
func (u *silentConns) end() {
	u.mu.Lock()
	defer u.mu.Unlock()
	for c := range u.conns {
		if err := c.SetReadDeadline(time.Unix(1, 0)); err != nil {
			log.Printf("ending a connection: %v", err)
		}
	}
}

// listenUntilAsked answers on the server until it cannot, which is the error, or until it is
// asked to end. Then it finishes what is under way, all within stopWithin. cut ends
// the emails that are still being sent when that time is nearly up, so that there
// is time left to record what became of them.
func listenUntilAsked(srv *http.Server, work *underway.Work, cut func()) error {
	quiet := &silentConns{conns: map[net.Conn]bool{}}
	srv.ConnState = quiet.follow

	asked := make(chan os.Signal, 1)
	signal.Notify(asked, syscall.SIGTERM, syscall.SIGINT)
	failed := make(chan error, 1)
	go func() { failed <- srv.ListenAndServe() }()
	select {
	case err := <-failed:
		return err
	case <-asked:
	}
	// From here a second signal ends the program as it ends any other.
	signal.Reset(syscall.SIGTERM, syscall.SIGINT)
	log.Println("stopping")

	all, end := context.WithTimeout(context.Background(), howLong(stopWithin)*7/8)
	defer end()
	work.Stop()
	quiet.end()
	// Shutdown says when the time is up before all connections have ended; what
	// is left then is counted below.
	cutShort := srv.Shutdown(all) != nil
	left := work.Wait(all)
	if len(left) == 0 && !cutShort {
		return nil
	}
	if said := leftUnfinished(left); said != "" {
		log.Printf("stopped before these were done: %s", said)
	}
	cut()
	if err := srv.Close(); err != nil {
		log.Printf("ending the connections: %v", err)
	}
	last, done := context.WithTimeout(context.Background(), howLong(recordWithin))
	defer done()
	work.Wait(last)
	return nil
}

// leftUnfinished says how many of each kind are left. A round of a worker is counted
// under no name: what it had begun is counted by itself.
func leftUnfinished(left map[string]int) string {
	var said []string
	for _, kind := range slices.Sorted(maps.Keys(left)) {
		if kind == "" {
			continue
		}
		plural := ""
		if left[kind] != 1 {
			plural = "s"
		}
		said = append(said, fmt.Sprintf("%d %s%s", left[kind], kind, plural))
	}
	return strings.Join(said, ", ")
}
