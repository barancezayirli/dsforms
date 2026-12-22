package main

import (
	"bufio"
	"errors"
	"go/ast"
	"go/token"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/astcheck"
	"github.com/go-chi/chi/v5"
)

// F7: how long a connection may take, and what a stop does not change. The strict
// program has times of a second and a half. When a test needs to know that a time is
// up, it waits until the program ends a connection that came later.

// TestHowLongThingsMayTake: the times the strict program does not have.
func TestHowLongThingsMayTake(t *testing.T) { // F7, decided 1 and 4, S2 and S7
	t.Parallel()
	for what, is := range map[string][2]string{
		"to finish what is under way":  {stopWithin, "8s"},
		"for the headers of a request": {headersWithin, "10s"},
		"without a request":            {idleWithin, "3m"}, // longer than a proxy in front keeps its own: Caddy 2m
		"for the body of a post":       {postWithin, "5m"},
		"to take a piece of an answer": {pieceWithin, "2m"},
		"to record what was cut off":   {recordWithin, "1s"},
	} {
		if got, err := time.ParseDuration(is[0]); err != nil || got != mustParse(t, is[1]) {
			t.Errorf("F7 %s: %q, %v; want %s", what, is[0], err, is[1])
		}
	}
	s := newServer(http.NotFoundHandler())
	if s.ReadHeaderTimeout != 10*time.Second || s.IdleTimeout != 3*time.Minute {
		t.Errorf("F7 the server waits %s for headers and %s without a request, want 10s and 3m", s.ReadHeaderTimeout, s.IdleTimeout)
	}
	// These would end an upload of a backup and a download.
	if s.ReadTimeout != 0 || s.WriteTimeout != 0 {
		t.Errorf("F7 the server gives every request %s and every answer %s, want no limit", s.ReadTimeout, s.WriteTimeout)
	}
}

func mustParse(t *testing.T, s string) time.Duration {
	t.Helper()
	d, err := time.ParseDuration(s)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// TestAConnectionThatAsksForNothingIsEnded: one that says nothing, one whose headers
// come a byte at a time and never end, and one that is kept after an answer.
func TestAConnectionThatAsksForNothingIsEnded(t *testing.T) { // F7, decided 4
	t.Parallel()
	p := installed(t, strict)
	site := p.start(t)
	for what, does := range map[string]func(t *testing.T, b *begun){
		"nothing is asked": func(*testing.T, *begun) {},
		"headers without an end": func(_ *testing.T, b *begun) {
			go trickles(b.conn, "GET /healthz HTTP/1.1\r\nHost: x\r\n"+strings.Repeat("X-More: and more\r\n", 1000))
		},
		"a post's headers without an end": func(_ *testing.T, b *begun) {
			go trickles(b.conn, "POST /f/ada HTTP/1.1\r\nHost: x\r\n"+strings.Repeat("X-More: and more\r\n", 1000))
		},
		"kept after an answer": func(t *testing.T, b *begun) {
			if _, err := io.WriteString(b.conn, "GET /healthz HTTP/1.1\r\nHost: x\r\n\r\n"); err != nil {
				t.Fatal(err)
			}
			if status, _, err := b.hears(longest); status != http.StatusOK || err != nil {
				t.Fatalf("F7 /healthz answers %d, %v", status, err)
			}
		},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			b := newBegun(dial(t, site))
			does(t, b)
			b.isEnded(t, what)
		})
	}
}

// TestAPostThatNeverEndsIsNotWaitedFor: a byte of it comes now and then. Nothing of
// it is stored, nobody is told that it is, and others post as always.
func TestAPostThatNeverEndsIsNotWaitedFor(t *testing.T) { // F7, decided 4
	t.Parallel()
	p := installed(t, strict)
	p.sql(t, "INSERT INTO waitlists (id, name) VALUES ('launch', 'Launch')")
	site := p.start(t)
	// A post whose name is there first and whose text goes on and on.
	long := []entry{text("email", "slow@example.com"), text("message", strings.Repeat("and more ", 6000))}
	t.Run("all", func(t *testing.T) {
		for path, name := range map[string]string{"/f/ada": "a message", "/w/launch": "a sign-up"} {
			for how, put := range map[string]func(...entry) (string, string){"as always": asAlways, "in parts": inParts} {
				t.Run(name+" "+how, func(t *testing.T) {
					t.Parallel()
					kind, body := put(long...)
					b := begins(t, site, path, kind, body)
					go trickles(b.conn, b.rest)
					b.isEnded(t, name+" that never ends")
				})
			}
		}
	})
	write(t, site, "ada", "from another visitor")
	p.stop()
	if got, want := messagesIn(t, p.data(newData)), []string{"from ada", "from another visitor"}; !slices.Equal(got, want) {
		t.Errorf("F7 the messages are %.200q, want %q", got, want)
	}
	if got := p.rows(t, "SELECT email FROM waitlist_entries"); len(got) != 0 {
		t.Errorf("F7 on the waitlist are %q, want nobody", got)
	}
}

// TestNoPostIsWaitedForForEver: every address of the program that takes a post, as
// the router lists them, so a new one is held to this too, and one that is none of
// them. Each gets a byte now and then. Where no post is taken net/http by itself reads
// what comes before it answers, on a connection that is to be kept.
func TestNoPostIsWaitedForForEver(t *testing.T) { // F7, decided 4 and in its second question
	t.Parallel()
	mayTakeLong := []string{"/admin/backups/import", "/mcp"} // see the next test
	var posts []string
	r, _ := oauthRouter(t, "https://example.com", true)
	if err := chi.Walk(r, func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		// /f/ and /w/ answer every other method too, and are listed with it.
		if method == http.MethodPost && !slices.Contains(posts, route) {
			posts = append(posts, route)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for _, route := range mayTakeLong {
		if !slices.Contains(posts, route) {
			t.Errorf("F7 %s takes no post, and is excepted here", route)
		}
	}
	posts = slices.DeleteFunc(posts, func(route string) bool { return slices.Contains(mayTakeLong, route) })
	// Signing out is last: the others need the sign-in until they are read.
	slices.SortFunc(posts, func(a, b string) int {
		return strings.Compare(strings.ReplaceAll(a, "/admin/logout", "~"), strings.ReplaceAll(b, "/admin/logout", "~"))
	})
	for _, known := range []string{"/f/{formID}", "/w/{waitlistID}", "/admin/login", "/admin/logout", "/admin/users/new", "/oauth/token"} {
		if !slices.Contains(posts, known) {
			t.Fatalf("F7 %s is not among %q, so this does not see every address", known, posts)
		}
	}

	p := installed(t, strict)
	p.last = []string{"MCP_ENABLED=true", "MCP_ALLOW_INSECURE=true", "MCP_OAUTH=true"}
	p.sql(t, "INSERT INTO waitlists (id, name) VALUES ('launch', 'Launch')")
	site := p.start(t)
	cookies := signIn(t, site, "ada", passphrase).cookies(t)
	kind, long := asAlways(text("text", strings.Repeat("and more ", 6000)))
	names := regexp.MustCompile(`\{\w+\}`)
	begun, reading := map[string]*begun{}, 0
	posts = append([]string{"/no/such/page"}, posts...)
	for _, route := range posts {
		path := names.ReplaceAllString(strings.NewReplacer("{formID}", "ada", "{waitlistID}", "launch").Replace(route), "nobody")
		body := long
		if route == "/oauth/register" {
			body = `{"client_name":"` + body // at another first letter it says no at once
		}
		b := asks(t, site, path, kind, body, cookies, "Expect: 100-continue")
		switch status, said, err := b.hears(longest); {
		case err == nil && status == http.StatusContinue: // it has the sign-in, and reads
			reading++
		case err == nil && (status == http.StatusNotFound || status == http.StatusMethodNotAllowed):
			b = asks(t, site, path, kind, body, cookies)
		default:
			t.Fatalf("F7 a post to %s is answered %d %.200q, %v before its body was read", path, status, said, err)
		}
		begun[route] = b
	}
	if takes := len(posts) - reading; reading < 25 || takes > 5 {
		t.Errorf("F7 %d addresses read what they are sent and %d take no post, so this tests too little", reading, takes)
	}
	for route, b := range begun {
		t.Run(route, func(t *testing.T) {
			t.Parallel()
			go trickles(b.conn, b.rest)
			b.isEnded(t, "a post to "+route+" that never ends")
		})
	}
}

// TestWhatMayTakeLongIsNotCutOff: the upload of a backup, a download and an agent's
// question outlast the time a visitor's post has, and so does a post that came whole
// and waits for its turn to be stored.
func TestWhatMayTakeLongIsNotCutOff(t *testing.T) { // F7, decided 4
	t.Parallel()
	p := installed(t, strict)
	p.last = []string{"MCP_ENABLED=true", "MCP_ALLOW_INSECURE=true"}
	p.sql(t, "INSERT INTO forms (id, name) VALUES ('big', 'Big')")
	token := p.aToken(t)
	backup := t.TempDir() + "/backup.db"
	dataFile(t, backup, "eve")
	content, err := os.ReadFile(backup)
	if err != nil {
		t.Fatal(err)
	}
	site := p.start(t)
	p.getsBig(t, site)

	download := p.downloads(t, site)
	question := begins(t, site, "/mcp", "application/json", initialize, "Authorization: Bearer "+token)
	kind, body := uploadOf(t, content)
	upload := begins(t, site, "/admin/backups/import", kind, body.String(), signIn(t, site, "ada", passphrase).cookies(t))
	letGo := aWriter(t, p.data(newData))
	urlencoded, message := asAlways(text("message", "waits for its turn"))
	waits := begins(t, site, "/f/ada", urlencoded, message)
	waits.sendsTheRest(t)

	later := begins(t, site, "/f/ada", urlencoded, message)
	if later.isEnded(t, "a post that stopped halfway"); t.Failed() {
		t.Fatal("F7 no time was up, so the rest tests nothing")
	}
	download(t, "F7 a download that takes long")
	question.sendsTheRest(t)
	if status, said, err := question.hears(longest); status != http.StatusOK || err != nil {
		t.Errorf("F7 an agent's question that takes long: %d %.200q, %v; want 200", status, said, err)
	}
	letGo()
	if status, said, err := waits.hears(longest); status != http.StatusOK || err != nil {
		t.Errorf("F7 a message that waits for its turn: %d %.200q, %v; want 200", status, said, err)
	}
	upload.sendsTheRest(t)
	if status, said, err := upload.hears(longest); status != http.StatusFound || err != nil {
		t.Errorf("F7 an upload that takes long: %d %.200q, %v; want 302", status, said, err)
	}
	p.stop()
	if got := p.rows(t, "SELECT id FROM forms"); !slices.Equal(got, []string{"eve"}) {
		t.Errorf("F7 after the upload the forms are %q, want those of the backup", got)
	}
}

// answers asks for a page as a browser that keeps little of what it has not read. It
// returns once the program has begun to answer.
func (s *session) answers(t *testing.T, path string) *begun {
	t.Helper()
	conn := dial(t, s.site)
	if err := conn.(interface{ SetReadBuffer(int) error }).SetReadBuffer(64 << 10); err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(conn, "GET "+path+" HTTP/1.1\r\nHost: x\r\nConnection: close\r\n"+s.cookies(t)+"\r\n\r\n"); err != nil {
		t.Fatal(err)
	}
	b := newBegun(conn)
	if err := b.waits(longest); err != nil {
		t.Fatal(err)
	}
	return b
}

// slowly reads a little at a time until it is told that this was enough.
type slowly struct {
	io.Reader
	enough <-chan struct{}
	pace   *time.Ticker
}

func (s slowly) Read(p []byte) (int, error) {
	select {
	case <-s.enough:
	default:
		<-s.pace.C
		p = p[:min(len(p), 2048)]
	}
	return s.Reader.Read(p)
}

// downloads are answers of more than 6 MB: one that comes from a file and one that
// is written line by line.
var downloads = []string{"/admin/backups/export", "/admin/forms/big/export"}

// TestAnAnswerThatNobodyReadsIsEnded: a stop waits for every answer that is under
// way, so it comes to a good end only when these are ended.
func TestAnAnswerThatNobodyReadsIsEnded(t *testing.T) { // F7, S2
	t.Parallel()
	p := installed(t, reading)
	p.sql(t, "INSERT INTO forms (id, name) VALUES ('big', 'Big')")
	site := p.start(t)
	p.getsBig(t, site)
	owner := signIn(t, site, "ada", passphrase)
	begun := map[string]*begun{}
	for _, path := range downloads {
		begun[path] = owner.answers(t, path)
	}
	p.stops(t, site, syscall.SIGTERM)
	p.endsWithAllDone(t)
	for path, b := range begun {
		if status, body, err := b.hears(longest); err == nil && status != 0 {
			t.Errorf("F7 nobody read %s, and all of it came, %d with %d bytes: this test does not reach what it is about", path, status, len(body))
		}
	}
}

// TestASlowReaderGetsAllOfAnAnswer: each download takes more than twice as
// long as a piece of it may, and so does a message that waits for its turn before
// there is a word of an answer.
func TestASlowReaderGetsAllOfAnAnswer(t *testing.T) { // F7, S2
	t.Parallel()
	p := installed(t, reading)
	p.sql(t, "INSERT INTO forms (id, name) VALUES ('big', 'Big')")
	site := p.start(t)
	p.getsBig(t, site)
	owner := signIn(t, site, "ada", passphrase)
	enough := make(chan struct{})
	type heard struct {
		path string
		size int
		err  error
	}
	all := make(chan heard, len(downloads))
	for _, path := range downloads {
		b := owner.answers(t, path)
		pace := time.NewTicker(10 * time.Millisecond)
		defer pace.Stop()
		if err := b.conn.SetReadDeadline(time.Time{}); err != nil {
			t.Fatal(err)
		}
		go func() {
			b.in = bufio.NewReader(slowly{b.in, enough, pace})
			resp, err := http.ReadResponse(b.in, nil)
			if err != nil {
				all <- heard{path, 0, err}
				return
			}
			defer resp.Body.Close()
			n, err := io.Copy(io.Discard, resp.Body)
			all <- heard{path, int(n), err}
		}()
	}
	letGo := aWriter(t, p.data(newData))
	kind, message := asAlways(text("message", "waits for its turn"))
	waits := begins(t, site, "/f/ada", kind, message)
	waits.sendsTheRest(t)

	// It is ended after more than twice that time, and came after the others had begun.
	if newBegun(dial(t, site)).isEnded(t, "a connection that asks for nothing"); t.Failed() {
		t.Fatal("F7 no time was up, so the rest tests nothing")
	}
	letGo()
	if status, said, err := waits.hears(longest); status != http.StatusOK || err != nil {
		t.Errorf("F7 a message that waits for its turn: %d %.200q, %v; want 200", status, said, err)
	}
	close(enough)
	for range downloads {
		select {
		case got := <-all:
			if got.err != nil || got.size < 6_000_000 {
				t.Errorf("F7 a slow reader of %s has %d bytes, %v; want all of it", got.path, got.size, got.err)
			}
		case <-time.After(longest):
			t.Fatal("F7 a download that is read does not come to an end")
		}
	}
}

// cookies are what a browser sends with each request, as a header.
func (s *session) cookies(t *testing.T) string {
	t.Helper()
	req, err := http.NewRequest("GET", s.site, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range s.client.Jar.Cookies(req.URL) {
		req.AddCookie(c)
	}
	return "Cookie: " + req.Header.Get("Cookie")
}

// TestAStartThatFailsIsNoGoodEnd: the port is taken.
func TestAStartThatFailsIsNoGoodEnd(t *testing.T) { // F7, decided 5
	t.Parallel()
	taken, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer taken.Close()
	p := installed(t, patient)
	p.last = []string{"LISTEN_ADDR=" + taken.Addr().String()}
	site, said, code := p.launch(t)
	if site != "" || code != 1 || !strings.Contains(said, "address already in use") {
		t.Errorf("F7 its port is taken, and it ends with %d, want 1 and why. It said:\n%s", code, said)
	}
}

// TestACommandEndsAsAnyProgramDoes: a signal is for the server to think about. A
// command that is stopped ends there and then, here while nobody reads its list.
func TestACommandEndsAsAnyProgramDoes(t *testing.T) { // F7, decided 5
	t.Parallel()
	p := installed(t, patient)
	p.sql(t, `WITH RECURSIVE i(n) AS (SELECT 1 UNION ALL SELECT n + 1 FROM i WHERE n < 2000)
		INSERT INTO users (id, username, password) SELECT 'u' || n, printf('%0200d', n), '' FROM i`)
	for _, how := range []syscall.Signal{syscall.SIGTERM, syscall.SIGINT} {
		cmd := p.run(nil, "user", "list")
		list, err := cmd.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		ended := make(chan error, 1)
		_, err = io.ReadFull(list, make([]byte, 1)) // it has begun to write
		go func() { ended <- cmd.Wait() }()
		if err != nil {
			t.Fatalf("F7 the list of people has nothing in it: %v", err)
		}
		if err := cmd.Process.Signal(how); err != nil {
			t.Fatal(err)
		}
		select {
		case err := <-ended:
			if exit := (*exec.ExitError)(nil); !errors.As(err, &exit) {
				t.Errorf("F7 a command that %s stopped ends with %v, as if it had been done", how, err)
			}
		case <-time.After(longest):
			_ = cmd.Process.Kill()
			<-ended
			t.Errorf("F7 a command goes on after %s", how)
		}
	}
}

// beginsAlone finds what goes on in the background without being counted.
var beginsAlone = astcheck.Detector{
	Name:  "something in the background that a stop knows nothing of",
	Match: func(f *ast.File) bool { return len(goStatements(f)) > 0 },
	Positive: map[string]string{
		"a function":      "package a\nfunc b() { go func() {}() }\n",
		"in a function":   "package a\nfunc b() { c := func() { go d() }; c() }\n",
		"after some time": "package a\nimport \"time\"\nfunc b() { time.AfterFunc(1, d) }\n",
	},
	Negative: map[string]string{
		"counted":                       "package a\nfunc b() { work.Go(\"email\", func() {}) }\n",
		"at once":                       "package a\nfunc b() { func() {}() }\n",
		"at the end of what is counted": "package a\nimport \"context\"\nfunc b() { context.AfterFunc(ctx, d) }\n",
	},
}

func goStatements(f *ast.File) (at []token.Pos) {
	ast.Inspect(f, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.GoStmt:
			at = append(at, n.Pos())
		case *ast.CallExpr:
			if to, ok := n.Fun.(*ast.SelectorExpr); ok && to.Sel.Name == "AfterFunc" {
				if from, ok := to.X.(*ast.Ident); ok && from.Name == "time" {
					at = append(at, n.Pos())
				}
			}
		}
		return true
	})
	return at
}

// TestEverythingInTheBackgroundIsCounted: whoever begins something says so to
// internal/underway.
func TestEverythingInTheBackgroundIsCounted(t *testing.T) { // F7, decided 6
	t.Parallel()
	beginsAlone.Verify(t)
	needNoCount := map[string]string{
		"stop.go":                         "it does the stopping",
		"internal/underway/underway.go":   "it does the counting",
		"internal/postbox/postbox.go":     "it is for tests alone",
		"internal/handler/tokens_made.go": "it only forgets a token that is in memory",
	}
	for _, folder := range astcheck.Folders(t, ".") {
		fset, files := astcheck.Package(t, folder)
		for path, f := range files {
			if needNoCount[path] != "" {
				continue
			}
			for _, pos := range goStatements(f) {
				t.Errorf("F7 %s begins something in the background by itself", fset.Position(pos))
			}
		}
	}
}
