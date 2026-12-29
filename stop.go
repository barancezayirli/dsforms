package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"maps"
	"net"
	"net/http"
	"os"
	"os/signal"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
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
	idleWithin    = "3m"  // for a connection without a request; longer than a proxy keeps its own
	postWithin    = "5m"  // for the body of every post but the uploads of a backup and a freebie, and /mcp
	uploadWithin  = "10m" // for the upload of a freebie
	pieceWithin   = "2m"  // for whoever asked to take the next piece of an answer
	takenWithin   = "1m"  // for whoever downloads a freebie to take the next piece of it
	recordWithin  = "1s"  // the end of a stop, kept for writing down what was cut off
	unreadWithin  = "1s"  // for the rest of a body, once it is answered before all of it was read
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

// panicsUnsaid is the server's log where a panic's words can be a visitor's. net/http
// recovers what gets past the routes and writes its words and its stack, in one write: of
// that it says one line. All else it writes as it is.
type panicsUnsaid struct{}

func (panicsUnsaid) Write(p []byte) (int, error) {
	said := string(p)
	if strings.HasPrefix(said, "http: panic serving ") {
		said = "http: panic serving a request; what broke is not logged"
	}
	log.Print(said)
	return len(p), nil
}

// bodyInTime gives whatever sends a body so long for it, whether or not anything
// reads it: net/http reads the rest itself before it answers on a connection that is
// kept. It ends with the body, so a request that then takes long is not cut off.
// Who may take longer lifts it (noHurry). Whoever is answered before all of their body
// was read has little time for the rest, from the first word of the answer on: net/http
// reads it before it sends that word, and whoever is refused is to hear it at once.
func bodyInTime(within time.Duration, next http.Handler) http.Handler {
	rest := howLong(unreadWithin)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.ContentLength == 0 {
			next.ServeHTTP(w, r)
			return
		}
		readUntil(w, time.Now().Add(within))
		body := &tracked{ReadCloser: r.Body}
		// A copy: net/http keeps the body it knows, by which it decides whether to ask for it.
		r = r.WithContext(r.Context())
		r.Body = body
		answers := &answering{ResponseWriter: w, begins: sync.OnceFunc(func() {
			// With all of it read, net/http listens for the other side to leave, and a
			// time on that would end a long answer.
			if !body.all.Load() {
				readUntil(w, time.Now().Add(rest))
			}
		})}
		next.ServeHTTP(answers, r)
		answers.begins() // one that said nothing is answered now
	})
}

// tracked is a body that knows whether all of it was read.
type tracked struct {
	io.ReadCloser
	all atomic.Bool
}

func (b *tracked) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	if errors.Is(err, io.EOF) {
		b.all.Store(true)
	}
	return n, err
}

// answering calls begins before the first word of an answer.
type answering struct {
	http.ResponseWriter
	begins func()
}

func (a *answering) WriteHeader(status int) {
	if status >= http.StatusOK {
		a.begins()
	}
	a.ResponseWriter.WriteHeader(status)
}

func (a *answering) Write(p []byte) (int, error) {
	a.begins()
	return a.ResponseWriter.Write(p)
}

func (a *answering) FlushError() error {
	a.begins()
	return http.NewResponseController(a.ResponseWriter).Flush()
}

// Flush is for whoever asks for an http.Flusher, which has no error to give.
func (a *answering) Flush() {
	if err := a.FlushError(); err != nil {
		log.Printf("sending what there is of an answer: %v", err)
	}
}

// Unwrap lets noHurry reach the connection.
func (a *answering) Unwrap() http.ResponseWriter { return a.ResponseWriter }

// noHurry lifts the time for a body. It stands behind the check of who is asking,
// so that a stranger has no more time here than anywhere.
func noHurry(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		readUntil(w, time.Time{})
		next.ServeHTTP(w, r)
	})
}

// uploadTime gives the upload of a freebie its own time. Behind the check of who is asking, as
// noHurry is.
func uploadTime(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		readUntil(w, time.Now().Add(howLong(uploadWithin)))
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

// pieceSize is how much of an answer is handed over under one deadline.
const pieceSize = 32 << 10

// keptUnsent is how much of an answer the system may keep for a connection
// beyond what is on its way, and sendBuffer the size of the whole buffer where
// only that can be said. What is kept counts as taken, so a slow but steady
// reader is seen to read only when it is little.
const (
	keptUnsent = 128 << 10
	sendBuffer = 128 << 10
)

// paced gives whoever asked so long to take each piece of an answer. A long
// download goes on as long as something of it is read; one that nobody reads
// ends.
type paced struct {
	net.Listener
	within time.Duration
}

func (p paced) Accept() (net.Conn, error) {
	c, err := p.Listener.Accept()
	if err != nil {
		return nil, err
	}
	if tcp, ok := c.(*net.TCPConn); ok {
		if err := keepLittle(tcp); err != nil {
			log.Printf("limiting what is kept for a connection: %v", err)
		}
	}
	return &pacedConn{Conn: c, within: p.within}, nil
}

// pacedConn has no ReadFrom, so that a copy of a file is written in pieces too.
type pacedConn struct {
	net.Conn
	within time.Duration
}

// Write sets the deadline as it begins each piece, so none runs while there is
// nothing to write.
func (c *pacedConn) Write(b []byte) (n int, err error) {
	for len(b) > 0 && err == nil {
		if err = c.SetWriteDeadline(time.Now().Add(c.within)); err != nil {
			break
		}
		var m int
		m, err = c.Conn.Write(b[:min(len(b), pieceSize)])
		n, b = n+m, b[m:]
	}
	return n, err
}

// CloseWrite is what net/http ends a refusal with, so that it arrives whole.
func (c *pacedConn) CloseWrite() error {
	if half, ok := c.Conn.(interface{ CloseWrite() error }); ok {
		return half.CloseWrite()
	}
	return nil
}

// listenForStop begins a stop when the program is asked to end, however far its
// start has got, and then sends when that was.
func listenForStop(work *underway.Work) <-chan time.Time {
	asked := make(chan os.Signal, 1)
	signal.Notify(asked, syscall.SIGTERM, syscall.SIGINT)
	began := make(chan time.Time, 1)
	go func() {
		<-asked
		// From here a second signal ends the program as it ends any other.
		signal.Reset(syscall.SIGTERM, syscall.SIGINT)
		at := time.Now()
		log.Println("stopping")
		work.Stop()
		began <- at
	}()
	return began
}

// listenUntilAsked answers on the server until it cannot, which is the error, or
// until a stop begins. Then it finishes what is under way, all within stopWithin.
// cut ends the emails that are still being sent when that time is nearly up, so
// that there is time left to record what became of them.
func listenUntilAsked(srv *http.Server, work *underway.Work, began <-chan time.Time, cut func()) error {
	quiet := &silentConns{conns: map[net.Conn]bool{}}
	srv.ConnState = quiet.follow

	var at time.Time
	failed := make(chan error, 1)
	// Asked to end while it started, it takes no visitor at all.
	if !work.Stopped() {
		ln, err := net.Listen("tcp", srv.Addr)
		if err != nil {
			return err
		}
		go func() { failed <- srv.Serve(paced{ln, howLong(pieceWithin)}) }()
	}
	select {
	case err := <-failed:
		return err
	case at = <-began:
	}

	all, end := context.WithDeadline(context.Background(), at.Add(howLong(stopWithin)*7/8))
	defer end()
	quiet.end()
	// Shutdown says when the time is up before all connections have ended; what
	// is left then is counted below.
	cutShort := srv.Shutdown(all) != nil
	left := work.Wait(all)
	if len(left) == 0 && !cutShort && len(work.GivenUp()) == 0 {
		return nil
	}
	cut()
	if err := srv.Close(); err != nil {
		log.Printf("ending the connections: %v", err)
	}
	last, done := context.WithTimeout(context.Background(), howLong(recordWithin))
	defer done()
	if said := leftUnfinished(unfinishedBy(work, left, work.Wait(last))); said != "" {
		log.Printf("stopped before these were done: %s", said)
	}
	return nil
}

// unfinishedBy is what a stop did not finish: what it cut off, what is still not
// done at its end, and the requests whose connections it closed, which are those
// there were when the time was up.
func unfinishedBy(work *underway.Work, atCut, atEnd map[string]int) map[string]int {
	all := map[string]int{}
	maps.Copy(all, work.GivenUp())
	for kind, n := range atEnd {
		all[kind] += n
	}
	if n := atCut["request"]; n > 0 {
		all["request"] = n
	}
	return all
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
