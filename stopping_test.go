package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// F7: a server that is stopped. This is what its tests drive the built program
// with: real signals, and a mail server and other services that answer when a test
// lets them. A test waits for things that happen; a time only ends one that would
// never end.

// The program with times of a test's own. A test in which all can be finished gives
// a stop more time than it needs, so that a busy computer changes nothing.
var (
	patient = &build{name: "patient", set: map[string]string{"stopWithin": "1m"}}
	hasty   = &build{name: "hasty", set: map[string]string{"stopWithin": "500ms"}}
	// Cuts emails off as soon, and has more time than it needs to write down what became of them.
	// In the second that the others have for it a busy computer may not get there: the program then
	// ends as it is to, with the data in the log beside the file.
	cutting = &build{name: "cutting", set: map[string]string{"stopWithin": "500ms", "recordWithin": "1m"}}
	// Is the hosted service, which may call this computer (program_guard_test.go).
	cuttingService = &build{name: "cutting-service", set: cutting.set, callsHere: true}
	late           = &build{name: "late", set: map[string]string{"stopWithin": "500ms", "recordWithin": "2s"}} // less than a webhook is waited for
	reading        = &build{name: "reading", set: map[string]string{"stopWithin": "1m", "pieceWithin": "1500ms"}}
	// Each of these has one short time and the others as they are, so that whatever a test wants
	// answered beside what is cut off needs to be no quicker than for the program itself.
	noHeaders = &build{name: "no-headers", set: map[string]string{"headersWithin": "1500ms"}}
	idle      = &build{name: "idle", set: map[string]string{"idleWithin": "1500ms"}}
	strict    = &build{name: "strict", set: map[string]string{"postWithin": "1500ms"}}
)

// longest is less than a patient stop and than a pause of the program's own.
const longest = 30 * time.Second

// installed is the program with a data folder that has the person ada in it, and
// the form ada with one message.
func installed(t *testing.T, as *build) *program {
	t.Helper()
	p := newProgram(t, as.path(t))
	dataFile(t, p.data(newData), "ada")
	return p
}

// sql changes the data while the program does not run.
func (p *program) sql(t *testing.T, statements ...string) {
	t.Helper()
	changesFile(t, p.data(newData), statements...)
}

// changesFile changes a data file that no program has open.
func changesFile(t *testing.T, path string, statements ...string) {
	t.Helper()
	db, err := support.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, statement := range statements {
		if _, err := db.Exec(statement); err != nil {
			t.Fatalf("%s: %v", statement, err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
}

// rows reads the data once the program has ended, each row as one text.
func (p *program) rows(t *testing.T, query string) (out []string) {
	t.Helper()
	return readsFile(t, p.data(newData), query)
}

func readsFile(t *testing.T, path, query string) (out []string) {
	t.Helper()
	db := openRead(t, path)
	defer db.Close() // whoever has it open keeps the log beside it
	if err := support.Each(db, query, func(row []string) error {
		out = append(out, strings.Join(row, " "))
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return out
}

// mailingBy are the settings of a program that sends its emails to this server.
func mailingBy(box *postbox.Box) []string {
	return []string{"SMTP_HOST=" + box.Host, "SMTP_PORT=" + strconv.Itoa(box.Port), "SMTP_FROM=hello@boxworks.example"}
}

// until waits for something the program does, and no longer than it runs.
func (p *program) until(t *testing.T, what string, holds func() (ok bool, last string)) {
	t.Helper()
	if err := support.Until(what, func() (bool, string, error) {
		_, runs := p.ended(0) // an error is that it does; asked first, so that what it did last counts
		ok, last := holds()
		if !ok && runs == nil {
			return false, last, errors.New("the program has ended, and it was " + last)
		}
		return ok, last, nil
	}); err != nil {
		t.Fatalf("F7 %v\nThe program said:\n%s", err, p.logged())
	}
}

// asked waits until so many have come to a gate.
func (p *program) asked(t *testing.T, g *gate, n int32, by string) {
	t.Helper()
	p.until(t, fmt.Sprintf("%d of the program's %s to be asked for an answer", n, by), func() (bool, string) {
		return g.came.Load() >= n, fmt.Sprintf("%d came", g.came.Load())
	})
}

// stops asks the program to end, and returns once it takes no new visitor.
func (p *program) stops(t *testing.T, site string, how os.Signal) {
	t.Helper()
	if err := p.signal(how); err != nil {
		t.Fatal(err)
	}
	p.until(t, "the program to take no new visitor", func() (bool, string) {
		conn, err := net.DialTimeout("tcp", strings.TrimPrefix(site, "http://"), longest)
		if err != nil {
			return errors.Is(err, syscall.ECONNREFUSED), err.Error()
		}
		conn.Close()
		// The port of one that has ended may be another program's by now, and that one takes visitors.
		_, runs := p.ended(0)
		return runs == nil, "one was taken"
	})
}

// holdsTheTurn keeps the one turn there is to write from the program, as dbfail.HoldTurn does,
// with no connection of its own. SQLite removes its two files when the last connection
// closes, and when two close in the same instant each takes the other for one that
// stays: then both files are left, with all the data in them. So a test that lets go
// as the program ends, and then looks for those files, must not close one too.
func (p *program) holdsTheTurn(t *testing.T) (letGo func()) {
	t.Helper()
	f, err := os.OpenFile(p.data(newData)+"-shm", os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close() })
	// The byte that whoever writes has locked (WAL_WRITE_LOCK in SQLite's file format).
	if err := syscall.FcntlFlock(f.Fd(), syscall.F_SETLK, &syscall.Flock_t{Type: syscall.F_WRLCK, Whence: io.SeekStart, Start: 120, Len: 1}); err != nil {
		t.Fatalf("the turn to write is not free: %v", err)
	}
	return func() { f.Close() }
}

// ends waits until the program has ended by itself, which must look like an end
// and not like an accident, and returns what it said.
func (p *program) ends(t *testing.T) string {
	t.Helper()
	code, err := p.ended(longest)
	said := p.logged()
	if err != nil {
		t.Fatalf("F7 %v. It said:\n%s", err, said)
	}
	if code != 0 {
		t.Errorf("F7 it ended with %d, want 0 (-1 is by force). It said:\n%s", code, said)
	}
	for _, bad := range []string{"panic", "goroutine ", "database is closed"} {
		if strings.Contains(said, bad) {
			t.Errorf("F7 while it stopped it said %q:\n%s", bad, said)
		}
	}
	for _, left := range []string{"-wal", "-shm"} {
		if _, err := os.Stat(p.data(newData) + left); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("F7 the data file was not closed: %s is beside it (%v). It said:\n%s", newData+left, err, said)
		}
	}
	return said
}

// endsWithAllDone is ends for a stop in which everything could be finished.
func (p *program) endsWithAllDone(t *testing.T) {
	t.Helper()
	if lines, _ := unfinished(p.ends(t)); len(lines) > 0 {
		t.Errorf("F7 all is finished, and it says %q", lines)
	}
}

var (
	logDate = regexp.MustCompile(`(?m)^\d{4}/\d\d/\d\d \d\d:\d\d:\d\d `)
	counted = regexp.MustCompile(`\b(\d+) (?:[a-z]+ ){0,3}?(request|email|webhook|notice)s?\b`)
)

// unfinished is what a program says it did not finish: "1 request, 3 emails and 2
// webhooks". A chat notice counts as a webhook.
func unfinished(said string) (lines []string, n map[string]int) {
	n = map[string]int{}
	for _, line := range strings.Split(logDate.ReplaceAllString(said, ""), "\n") {
		found := counted.FindAllStringSubmatch(line, -1)
		if found == nil {
			continue
		}
		lines = append(lines, line)
		for _, f := range found {
			many, _ := strconv.Atoi(f[1]) // digits
			if f[2] == "notice" {
				f[2] = "webhook"
			}
			n[f[2]] += many
		}
	}
	return lines, n
}

func TestWhatWasNotFinishedIsReadAsAPersonReadsIt(t *testing.T) { // the helper above
	t.Parallel()
	for said, want := range map[string]string{
		"2026/12/22 11:24:01 email notifications enabled (SMTP: 127.0.0.1)\n":                          "map[]",
		"2026/12/22 11:24:01 quarantine: purged 2 submission(s)\n":                                     "map[]",
		"2026/12/22 11:24:01 stopped before these were done: 1 request, 3 emails, 2 webhooks\n":        "map[email:3 request:1 webhook:2]",
		"2026/12/22 11:24:01 not finished: 2 emails, 1 waitlist email, 1 webhook and 12 chat notices.": "map[email:3 webhook:13]",
	} {
		if _, n := unfinished(said); fmt.Sprint(n) != want {
			t.Errorf("%q is read as %v, want %s", said, n, want)
		}
	}
}

// gate keeps everyone who comes to it until the test lets them go.
type gate struct {
	came  atomic.Int32
	open  chan struct{}
	letGo func()
}

func newGate(t *testing.T) *gate {
	t.Helper()
	g := &gate{open: make(chan struct{})}
	g.letGo = sync.OnceFunc(func() { close(g.open) })
	t.Cleanup(g.letGo)
	return g
}

func (g *gate) wait() {
	g.came.Add(1)
	<-g.open
}

// slowToGreet is a mail server that says its first word when it is let go. Of who
// has hung up by then it gets no email.
func slowToGreet(t *testing.T) (*postbox.Box, *gate) {
	t.Helper()
	g := newGate(t)
	return postbox.Start(t, &postbox.Box{Step: func(step string) string {
		if step == "" {
			g.wait()
		}
		return ""
	}}), g
}

// receiver is somebody's own, which a form sends its messages to. When it is let go
// it answers that the address is another one now, and there it takes them. So a
// message of a program that has ended by then doesn't arrive.
type receiver struct {
	*gate
	url string

	mu  sync.Mutex
	got []string
}

func newService(t *testing.T) *receiver {
	t.Helper()
	s := &receiver{}
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if _, err := io.Copy(io.Discard, r.Body); err != nil {
			return // it has hung up
		}
		s.wait()
		http.Redirect(w, r, "/there", http.StatusTemporaryRedirect)
	})
	mux.HandleFunc("/there", func(_ http.ResponseWriter, r *http.Request) {
		if body, err := io.ReadAll(r.Body); err == nil {
			s.mu.Lock()
			defer s.mu.Unlock()
			s.got = append(s.got, string(body))
		}
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	s.gate, s.url = newGate(t), srv.URL
	return s
}

func (s *receiver) arrived() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.got...)
}

// begun is a request that the program has begun to answer: it has read the headers
// and asked for the body, and has a half of it.
type begun struct {
	conn net.Conn
	in   *bufio.Reader
	rest string
}

// begins sends that much of a post.
func begins(t *testing.T, site, path, kind, body string, headers ...string) *begun {
	t.Helper()
	b := isAskedFor(t, site, path, kind, body, headers...)
	b.sendsHalf(t)
	return b
}

// isAskedFor sends the headers of a post, and nothing of the body that the program then asks for
// ("100 Continue"), which is how the test knows that it reads.
func isAskedFor(t *testing.T, site, path, kind, body string, headers ...string) *begun {
	t.Helper()
	b := asks(t, site, path, kind, body, append(headers, "Connection: close", "Expect: 100-continue")...)
	if status, _, err := b.hears(longest); err != nil || status != http.StatusContinue {
		t.Fatalf("F7 POST %s: the program answers the headers with %d, %v; want that it asks for the body", path, status, err)
	}
	return b
}

// asks sends the headers of a post and nothing of its body.
func asks(t *testing.T, site, path, kind, body string, headers ...string) *begun {
	t.Helper()
	b := newBegun(dial(t, site))
	b.rest = body
	if _, err := io.WriteString(b.conn, headOf(site, path, kind, body, headers)); err != nil {
		t.Fatal(err)
	}
	return b
}

// comesWhole sends a short post in one piece, so that the program has the body with the headers
// and no time for it can be over.
func comesWhole(t *testing.T, site, path, kind, body string, headers ...string) *begun {
	t.Helper()
	b := newBegun(dial(t, site))
	if _, err := io.WriteString(b.conn, headOf(site, path, kind, body, headers)+body); err != nil {
		t.Fatal(err)
	}
	return b
}

func headOf(site, path, kind, body string, headers []string) string {
	head := []string{"POST " + path + " HTTP/1.1", "Host: " + strings.TrimPrefix(site, "http://"), "Content-Type: " + kind,
		fmt.Sprintf("Content-Length: %d", len(body)), "Accept: application/json, text/event-stream"}
	return strings.Join(append(head, headers...), "\r\n") + "\r\n\r\n"
}

// sendsHalf sends a half of the body.
func (b *begun) sendsHalf(t *testing.T) {
	t.Helper()
	half := len(b.rest) / 2
	if _, err := io.WriteString(b.conn, b.rest[:half]); err != nil {
		t.Fatal(err)
	}
	b.rest = b.rest[half:]
}

func newBegun(conn net.Conn) *begun { return &begun{conn: conn, in: bufio.NewReader(conn)} }

func dial(t *testing.T, site string) net.Conn {
	t.Helper()
	conn, err := net.DialTimeout("tcp", strings.TrimPrefix(site, "http://"), longest)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	return conn
}

// sendsTheRest sends the other half.
func (b *begun) sendsTheRest(t *testing.T) {
	t.Helper()
	if _, err := io.WriteString(b.conn, b.rest); err != nil {
		t.Errorf("F7 the rest of a request is not taken: %v", err)
	}
}

// trickles goes on with a byte now and then, as long as somebody takes them.
func trickles(conn net.Conn, text string) {
	pace := time.NewTicker(20 * time.Millisecond)
	defer pace.Stop()
	for i := range len(text) {
		if _, err := io.WriteString(conn, text[i:i+1]); err != nil {
			return
		}
		<-pace.C
	}
}

// errSilent: the connection is open, and nothing comes.
var errSilent = errors.New("there is no answer, and the connection is open")

// waits waits until something comes or the connection has ended, which is io.EOF or
// another error of a connection.
func (b *begun) waits(within time.Duration) error {
	if err := b.conn.SetReadDeadline(time.Now().Add(within)); err != nil {
		return err
	}
	_, err := b.in.Peek(1)
	if slow := net.Error(nil); errors.As(err, &slow) && slow.Timeout() {
		return fmt.Errorf("after %s %w", within, errSilent)
	}
	return err
}

// hears waits for an answer. A status of 0 is a connection that has ended without
// one; an error is one that is still open with nothing said, or half an answer.
func (b *begun) hears(within time.Duration) (status int, body string, err error) {
	if err := b.waits(within); errors.Is(err, errSilent) {
		return 0, "", err
	} else if err != nil {
		return 0, "", nil
	}
	resp, err := http.ReadResponse(b.in, nil)
	if err != nil {
		return 0, "", fmt.Errorf("half an answer: %w", err)
	}
	defer resp.Body.Close()
	said, err := io.ReadAll(resp.Body)
	if err != nil {
		return 0, "", fmt.Errorf("half an answer, %d %q: %w", resp.StatusCode, said, err)
	}
	return resp.StatusCode, string(said), nil
}

// isEnded fails unless the program ends the connection, with a refusal or without a
// word. What arrives of a refusal can be cut short: the system does that when the
// other side goes on sending.
func (b *begun) isEnded(t *testing.T, what string) {
	t.Helper()
	if err := b.waits(longest); errors.Is(err, errSilent) {
		t.Errorf("F7 %s: %v; want that the connection is ended", what, err)
		return
	} else if err != nil {
		return
	}
	resp, err := http.ReadResponse(b.in, nil)
	if err == nil {
		defer resp.Body.Close()
		if resp.StatusCode < 400 {
			t.Errorf("F7 %s: it is answered %s, want a refusal or nothing", what, resp.Status)
		}
	}
	var slow net.Error
	if _, err := io.Copy(io.Discard, b.in); errors.As(err, &slow) && slow.Timeout() {
		t.Errorf("F7 %s: it has an answer, and the connection is still open", what)
	}
}
