package main

import (
	"bufio"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/underway"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// Whoever is refused before anything of their body is read (T20 of phase 3). net/http by itself
// waits for the rest of a body before it sends the answer, and again before it lets go of the
// connection. All but the last test have the program's server on a clock that stands, so that a
// second is one however busy the computer is; the last has real connections.

// How long the answer may take, "within about a second", and the end of the connection, for which
// net/http takes half a second more.
const (
	refusedWithin = 2 * time.Second
	endedWithin   = 3 * time.Second
	never         = 8 * time.Minute // more than the time for any post
)

// overPipes serves these routes as the program does, in a test on a clock that stands, and gives
// what connects to it.
func overPipes(t *testing.T, routes http.Handler) (connect func() net.Conn) {
	t.Helper()
	srv := newServer(routes)
	l := pipes{make(chan net.Conn), make(chan struct{})}
	served := make(chan error, 1)
	go func() { served <- srv.Serve(paced{l, howLong(pieceWithin)}) }()
	t.Cleanup(func() {
		srv.Close()
		if err := <-served; !errors.Is(err, http.ErrServerClosed) {
			t.Error(err)
		}
		support.Passes(2 * time.Second) // until whoever still sends has seen that nobody reads any more
	})
	return func() net.Conn {
		mine, its := net.Pipe()
		l.come <- its
		return mine
	}
}

// wasTold is what came of a post. A status of 0 is that the connection ended without an answer.
type wasTold struct {
	status          int
	text            string
	err             error
	answered, ended time.Duration // since it was begun
}

// slowPost is one that sends its body piece by piece.
type slowPost struct {
	path, kind string
	says       []string // headers
	body       []string
	pause      time.Duration // before each piece but the first
	stops      bool          // and then says nothing, with more to come
	chunked    bool          // without saying how long it will be
}

func (p slowPost) head() string {
	head := []string{"POST " + p.path + " HTTP/1.1", "Host: example.com", "Content-Type: " + p.kind}
	if p.chunked {
		head = append(head, "Transfer-Encoding: chunked")
	} else {
		long := len(strings.Join(p.body, ""))
		if p.stops {
			long += 5000
		}
		head = append(head, fmt.Sprint("Content-Length: ", long))
	}
	return strings.Join(append(head, p.says...), "\r\n") + "\r\n\r\n"
}

// sends sends it. What is heard comes once the connection has ended, or with the answer where all
// of the body went out: then the connection may be kept.
func (p slowPost) sends(conn net.Conn) <-chan wasTold {
	came, began := make(chan wasTold, 1), time.Now()
	go func() { // a write ends with an error once nobody reads any more
		first := p.head()
		for n, piece := range p.body {
			if n > 0 {
				time.Sleep(p.pause)
			}
			if p.chunked {
				piece = fmt.Sprintf("%x\r\n%s\r\n", len(piece), piece)
			}
			if _, err := io.WriteString(conn, first+piece); err != nil {
				return
			}
			first = ""
		}
		if p.chunked && !p.stops {
			_, _ = io.WriteString(conn, "0\r\n\r\n")
		}
	}()
	go func() {
		defer conn.Close()
		in, got := bufio.NewReader(conn), wasTold{}
		defer func() { came <- got }()
		resp, err := http.ReadResponse(in, nil)
		if err != nil {
			got.err, got.ended = err, time.Since(began)
			return
		}
		text, err := io.ReadAll(resp.Body)
		got = wasTold{status: resp.StatusCode, text: string(text), err: err, answered: time.Since(began)}
		if p.stops || p.pause >= time.Second {
			_, _ = io.Copy(io.Discard, in)
			got.ended = time.Since(began)
		}
	}()
	return came
}

// cookies are what the browser sends with each request, as a header.
func (v *visitor) cookies() string {
	var all []string
	for _, c := range v.jar.Cookies(&url.URL{Scheme: "https", Host: "example.com", Path: "/"}) {
		all = append(all, c.Name+"="+c.Value)
	}
	return "Cookie: " + strings.Join(all, "; ")
}

// refusal is a post that a program refuses without a look at its body.
type refusal struct {
	path   string
	says   []string
	status int
	kind   string // of the body, a form as always where it is empty
	before func() // what is done ahead of each, or nil
}

// areToldAtOnce sends each in the ways of whoever keeps a connection, and once with all of its
// body: that is heard as ever, and is what the others are to hear too.
func areToldAtOnce(t *testing.T, connect func() net.Conn, all map[string]refusal) {
	t.Helper()
	const byOne = 600
	bytes := strings.Split(strings.Repeat("x", byOne), "")
	for what, one := range all {
		post := func(p slowPost) wasTold {
			t.Helper()
			p.path, p.says, p.kind = one.path, one.says, cmp.Or(one.kind, urlencoded)
			if one.before != nil {
				one.before()
			}
			conn := connect()
			came := p.sends(conn)
			select {
			case got := <-came:
				return got
			case <-time.After(never):
				conn.Close() // or it is waited for without an end
				got := <-came
				got.answered, got.ended = never, never
				return got
			}
		}
		whole := post(slowPost{body: []string{"message=", strings.Repeat("zz", 20<<10)}, pause: 500 * time.Millisecond})
		if whole.status != one.status || whole.err != nil {
			t.Errorf("PAY-AC31 %s, with all of the body, hears %d, %v; want %d", what, whole.status, whole.err, one.status)
			continue
		}
		for how, p := range map[string]slowPost{
			"one byte and no more":                     {body: bytes[:1], stops: true},
			"one byte of a body without a length":      {body: bytes[:1], stops: true, chunked: true},
			"a byte each second":                       {body: bytes, pause: time.Second},
			"a byte each second, and no length at all": {body: bytes, pause: time.Second, chunked: true},
		} {
			got := post(p)
			if got.status != whole.status || got.text != whole.text || got.err != nil {
				t.Errorf("PAY-AC31 %s, %s: hears %d with %d bytes, %v; want %d with %d", what, how, got.status, len(got.text), got.err, whole.status, len(whole.text))
			}
			if got.answered > refusedWithin || got.ended > endedWithin {
				t.Errorf("PAY-AC31 %s, %s: the answer came after %v and the end of the connection after %v, want about a second", what, how, got.answered, got.ended)
			}
		}
	}
}

// TestWhoeverIsRefusedUnreadHearsItAtOnce: on the service, and on an install, whichever address it
// was and however long the answer is, from a word to a whole page.
func TestWhoeverIsRefusedUnreadHearsItAtOnce(t *testing.T) { // PAY-AC31, PAY-R14, F7
	t.Parallel()
	t.Run("the service", func(t *testing.T) {
		t.Parallel()
		aFolderOfTwo(t, t.TempDir()) // what every test shares is made by the real clock
		onAClockThatStands(t, func(t *testing.T) {
			s, _ := aStripe(t)
			h := theService(t, func(d *hostedDeps) {
				d.paidAt(t, s)
				d.cfg.MCPEnabled = true
			})
			areToldAtOnce(t, overPipes(t, h), map[string]refusal{
				"news without a proof":              {newsAt, nil, http.StatusBadRequest, "", nil},
				"a form that nobody has":            {"/f/nobody-has-it", []string{"Accept: text/html"}, http.StatusNotFound, "", nil},
				"a post from another site":          {"/admin/login", []string{"Origin: https://shop.example"}, http.StatusForbidden, "", nil},
				"an address that never was":         {"/no/such/page", nil, http.StatusNotFound, "", nil},
				"an agent without a token":          {"/mcp", nil, http.StatusUnauthorized, "", nil},
				"a page of whoever isn't signed in": {rootOf(h.acme) + "/admin/forms/new", nil, http.StatusFound, "", nil},
			})
		})
	})
	t.Run("the fifth news of one place", func(t *testing.T) {
		t.Parallel()
		aFolderOfTwo(t, t.TempDir())
		onAClockThatStands(t, func(t *testing.T) {
			s, _ := aStripe(t)
			h := theService(t, func(d *hostedDeps) { d.paidAt(t, s) })
			connect := overPipes(t, h)
			slow := slowPost{path: newsAt, kind: "application/json", says: []string{"X-Forwarded-For: 203.0.113.7", "Stripe-Signature: " + h.looksLikeNews()}, body: []string{"{"}, stops: true}
			for range newsFromOnePlace {
				slow.sends(connect())
				support.Passes(10 * time.Millisecond)
			}
			got := <-slow.sends(connect())
			if got.status != http.StatusServiceUnavailable || got.err != nil || got.answered > refusedWithin || got.ended > endedWithin {
				t.Errorf("PAY-AC31 the fifth hears %d, %v after %v, and the connection ends after %v; want 503 and the end within about a second", got.status, got.err, got.answered, got.ended)
			}
		})
	})
	t.Run("an install", func(t *testing.T) {
		t.Parallel()
		onAClockThatStands(t, func(t *testing.T) {
			r, s := testRouterWith(t, func(d *serverDeps) {
				d.cfg.MCPEnabled = true
				d.cfg.RateBurst, d.cfg.RatePerMinute = 1, 1
			})
			if _, err := s.DB().Exec("INSERT INTO forms (id, name) VALUES ('often', 'Often')"); err != nil {
				t.Fatal(err)
			}
			owner := admin(t, r)
			// often leaves the sender no post for the next minute, whether this is their first or not.
			often := func() {
				_ = newVisitor(t, r).sendsFrom("203.0.113.9", "/f/often", chrome, urlencoded, strings.NewReader("message=zz"))
			}
			areToldAtOnce(t, overPipes(t, r), map[string]refusal{
				"a form that is asked too often, in a browser": {"/f/often", []string{"X-Forwarded-For: 203.0.113.9", "Accept: text/html"}, http.StatusTooManyRequests, "", often},
				"a form that is asked too often, by a program": {"/f/often", []string{"X-Forwarded-For: 203.0.113.9", "Accept: application/json"}, http.StatusTooManyRequests, "", often},
				"an address that never was":                    {"/no/such/page", nil, http.StatusNotFound, "", nil},
				"an address that takes no post":                {"/success", nil, http.StatusMethodNotAllowed, "", nil},
				"a restore by whoever isn't signed in":         {"/admin/backups/import", nil, http.StatusFound, "", nil},
				// Behind the sign-in the time for a body is lifted, and this one has no file.
				"a restore that is none": {"/admin/backups/import", []string{owner.cookies()}, http.StatusFound, "text/plain", nil},
			})
		})
	})
}

// TestWhoeverSendsTheirBodySlowlyIsServed: a post that is taken has the time it had. So has a
// restore, which may take longer than any other.
func TestWhoeverSendsTheirBodySlowlyIsServed(t *testing.T) { // PAY-R14, F7
	t.Parallel()
	file := t.TempDir() + "/backup.db"
	dataFile(t, file, "eve")
	content, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	kind, upload := uploadOf(t, content)
	onAClockThatStands(t, func(t *testing.T) {
		r, s := testRouter(t)
		if _, err := s.DB().Exec("INSERT INTO forms (id, name) VALUES ('slow', 'Slow')"); err != nil {
			t.Fatal(err)
		}
		connect, owner := overPipes(t, r), admin(t, r)
		served := func(what string, p slowPost, to string, long time.Duration) {
			t.Helper()
			got := <-p.sends(connect())
			if got.status != http.StatusFound || got.err != nil || got.answered < long {
				t.Errorf("F7 %s hears %d, %v after %v: %.200s; want 302 once all of it came, after %v", what, got.status, got.err, got.answered, got.text, long)
			}
		}
		// The last pause is short: the answer is heard without waiting for the end.
		pieces := func(body string, n int) (out []string) {
			for i := range n {
				out = append(out, body[i*len(body)/n:(i+1)*len(body)/n])
			}
			return out
		}
		message := slowPost{path: "/f/slow", kind: urlencoded, says: []string{"Accept: text/html"}, body: pieces("message=slowly", 14), pause: 10 * time.Second}
		served("a message that takes two minutes", message, "/f/slow/thanks", 130*time.Second)
		message.chunked = true
		served("one that doesn't say how long it is", message, "/f/slow/thanks", 130*time.Second)
		restore := slowPost{path: "/admin/backups/import", kind: kind, says: []string{owner.cookies()}, body: pieces(upload.String(), 40), pause: time.Minute}
		served("a restore that takes 39 minutes", restore, "", 39*time.Minute)
		var n int
		if err := s.DB().QueryRow("SELECT count(*) FROM forms WHERE id = 'eve'").Scan(&n); err != nil || n != 1 {
			t.Errorf("F7 after the restore there are %d forms of the backup, %v", n, err)
		}
	})
}

// TestALongAnswerIsNotCutShort: the time of whoever is refused is none for an answer that takes
// long, once what was sent has been read. It goes on while somebody listens.
func TestALongAnswerIsNotCutShort(t *testing.T) { // F7
	t.Parallel()
	onAClockThatStands(t, func(t *testing.T) {
		const long = 10 * time.Minute
		connect := overPipes(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var asked struct{ Q string }
			if err := json.NewDecoder(r.Body).Decode(&asked); err != nil {
				t.Error(err)
			}
			_, _ = io.WriteString(w, "it begins, ")
			_ = http.NewResponseController(w).Flush()
			select {
			case <-r.Context().Done():
				return
			case <-time.After(long):
			}
			_, _ = io.WriteString(w, "and ends")
		}))
		for _, chunked := range []bool{false, true} {
			got := <-slowPost{path: "/", kind: "application/json", body: []string{`{"q":`, `"zz"}`}, pause: 500 * time.Millisecond, chunked: chunked}.sends(connect())
			if got.text != "it begins, and ends" || got.err != nil || got.answered < long {
				t.Errorf("F7 of an answer of ten minutes (without a length: %v) %q came, %v after %v", chunked, got.text, got.err, got.answered)
			}
		}
	})
}

// TestAStopIsNotHeldUpByWhoeverIsRefusedUnread: over real connections, with the program's server
// and its stop, which may take a minute here and is over long before that. It stops once the
// routes have each of them: a stop resets a connection whose request it hasn't read yet, as it may.
func TestAStopIsNotHeldUpByWhoeverIsRefusedUnread(t *testing.T) { // PAY-AC31, F7
	// Not beside others, which would have this time too.
	was := stopWithin
	stopWithin = "1m"
	t.Cleanup(func() { stopWithin = was })
	s, _ := aStripe(t)
	h := theService(t, func(d *hostedDeps) { d.paidAt(t, s) })
	want := map[string]int{newsAt: http.StatusBadRequest, "/f/nobody-has-it": http.StatusNotFound, "/admin/login": http.StatusForbidden, "/no/such/page": http.StatusNotFound}
	read := make(chan string, len(want))
	routes := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			read <- r.URL.Path
		}
		h.ServeHTTP(w, r)
	})
	site, stops, ended := isServed(t, routes)

	all := map[string]*begun{}
	for path := range want {
		var from []string
		if path == "/admin/login" {
			from = []string{"Origin: https://shop.example"}
		}
		b := asks(t, site, path, urlencoded, strings.Repeat("x", 5000), from...)
		if _, err := io.WriteString(b.conn, "x"); err != nil {
			t.Fatal(err)
		}
		all[path] = b
	}
	for n := range len(want) {
		support.Within(t, longest, read, fmt.Sprintf("the routes to have the post number %d of %d", n+1, len(want)))
	}
	stops()
	if err := support.Within(t, longest, ended, "the stop to be over, with four that are refused and don't end"); err != nil {
		t.Errorf("PAY-AC31 the stop: %v", err)
	}
	for path, b := range all {
		if status, _, err := b.hears(longest); status != want[path] || err != nil {
			t.Errorf("PAY-AC31 whoever posts to %s hears %d, %v; want %d", path, status, err, want[path])
		}
	}
}

// isServed serves these routes at a free port as the program does, until stops is called; ended
// has how that went.
func isServed(t *testing.T, routes http.Handler) (site string, stops func(), ended chan error) {
	t.Helper()
	work, began := new(underway.Work), make(chan time.Time, 1)
	stops = sync.OnceFunc(func() {
		work.Stop()
		began <- time.Now()
	})
	t.Cleanup(stops)
	if said := support.AgainIfTaken(func() string {
		addr, err := support.FreeAddr()
		if err != nil {
			t.Fatal(err)
		}
		srv := newServer(countRequests(work, routes))
		srv.Addr, site, ended = addr, "http://"+addr, make(chan error, 1)
		go func(ended chan<- error) { ended <- listenUntilAsked(srv, work, began, func() {}) }(ended)
		said := ""
		if err := support.Until(site+" to be served", func() (bool, string, error) {
			select {
			case err := <-ended:
				said = fmt.Sprint(err)
				return true, said, nil
			default:
			}
			conn, err := net.Dial("tcp", addr)
			if err != nil {
				return false, err.Error(), nil
			}
			return true, "", conn.Close()
		}); err != nil {
			t.Fatal(err)
		}
		return said
	}); said != "" {
		t.Fatalf("the server ended instead of serving: %s", said)
	}
	return site, stops, ended
}
