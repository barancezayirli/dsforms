//go:build ignore

// Shows that T2 changed nothing on a self-hosted install. From the repository's root:
//
//	go run planning/progress/phase-2/T2-same.go <before> <after>
//
// It builds the program of both commits and starts each on the same data: the old
// install of testdata/upgrade, brought up to date by the first, with messages added
// that are held. Both are then asked the same, in the same order: every link of every
// page, as a page and as a piece for the side panel; every button, with what its form
// holds; what goes wrong; what a visitor sends; and what an agent is told of the program,
// of its tools and of the quarantine, for each token of the old install. Status, headers, cookies and the whole
// answer have to be the same, byte for byte, and so do the emails. Every address of the
// route table has to be among what was asked.
//
// What is no difference: an id, a token, a session or a time that the program made up
// just now, each side its own; the size of the data file; the Date header; and the "?v=" of a script or stylesheet,
// which says only that the file is another one. The daily email is not sent here: its
// tests have its address in full.
//
// What may differ too: the texts on the list `+"`reworded`"+`, which T12 changed in what an
// agent is told. A text that is not on it is still a difference.
//
// Exit 0: the same. 1: it prints what is not, or was not asked. 2: it could not tell.
// A minute that ends between two answers can show in an age such as "3 h": run it again.
package main

import (
	"archive/tar"
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	_ "modernc.org/sqlite"

	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

const (
	site   = "https://forms.example.com"
	folder = "testdata/upgrade"
	html   = "text/html,application/xhtml+xml,*/*;q=0.8"
	typed  = "application/x-www-form-urlencoded"
)

// reworded are the texts of an install that were changed on purpose, old and new: a tool
// has one text for an install and the hosted service, which names nothing only whoever runs
// it could use.
var reworded = strings.NewReplacer(
	"held by a self-hosted Formward instance.", "held in Formward.",
	"removed where this server recognises them", "removed where they are recognised",
	"omitted unless this instance is configured to share it", "omitted unless addresses are shared here",
	"either this instance does not share addresses", "either addresses are not shared here",
	"either it was an address this instance does not share", "either it was an address and addresses are not shared here",
	"this form inherits the instance-wide threshold", "this form has no threshold of its own and the default holds",
	"because this instance does not share them", "because addresses are not shared here",
	"Database statistics", "Statistics",
	"Overall counts for this Formward instance: ", "Overall counts: ",
	"which the operator can still see in the admin", "which can still be seen in the admin",
	"List the operator's allow and block rules", "List the allow and block rules",
)

// The length of an answer follows its words.
var length = regexp.MustCompile(`(?m)^Content-Length: .*\n`)

// side is the program of one commit, running, and the browser that asks it.
type side struct {
	addr   string
	db     string
	box    *postbox.Box
	client *http.Client
	known  map[string]bool   // the ids both had from the start
	made   map[string]string // what it made up since, and the name of that in the comparison
	stop   func() error
}

// request is one thing asked of both. path is that of each side.
type request struct {
	method string
	path   [2]string
	form   [2]url.Values
	body   string // in place of a form
	head   map[string]string
}

type checker struct {
	sides  [2]*side
	asked  map[string]bool // "GET /admin/forms"
	differ int
	sent   int
}

func main() {
	if len(os.Args) != 3 {
		stop(errors.New("usage: go run T2-same.go <before> <after>"))
	}
	work, err := os.MkdirTemp("", "t2-same-")
	stop(err)
	defer os.RemoveAll(work)
	var programs [2]string
	for i, commit := range os.Args[1:] {
		programs[i] = build(work, strconv.Itoa(i), commit)
	}
	data := prepare(work, programs[0])

	c := &checker{asked: map[string]bool{}}
	for i := range c.sides {
		own := filepath.Join(work, fmt.Sprint("data-", i))
		stop(os.Mkdir(own, 0o755))
		content, err := os.ReadFile(data)
		stop(err)
		stop(os.WriteFile(filepath.Join(own, "formward.db"), content, 0o600))
		c.sides[i] = start(programs[i], filepath.Join(own, "formward.db"))
		c.sides[i].known = map[string]bool{}
		for _, id := range madeUp.FindAllString(string(content), -1) {
			c.sides[i].known[id] = true
		}
	}
	c.settle()
	c.agents()
	c.run()
	c.emails()
	for _, route := range routesOf(os.Args[1]) {
		if !c.wasAsked(route) {
			c.differ++
			fmt.Printf("NOT ASKED %s\n", route)
		}
	}
	for _, s := range c.sides {
		stop(s.stop())
	}
	fmt.Printf("%d answers compared, %d not the same or not asked\n", c.sent, c.differ)
	if c.differ > 0 {
		os.RemoveAll(work)
		os.Exit(1)
	}
}

// wasAsked says whether an address of a route, such as "GET /admin/forms/{id}", was.
func (c *checker) wasAsked(route string) bool {
	like := regexp.MustCompile("^" + regexp.MustCompile(`\\\{\w+\\\}`).ReplaceAllString(regexp.QuoteMeta(route), "[^/]+") + "$")
	return slices.ContainsFunc(slices.Collect(maps.Keys(c.asked)), like.MatchString)
}

func stop(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, "T2-same:", err)
		os.Exit(2)
	}
}

// build unpacks a commit and builds its program, under one version for both.
func build(work, name, commit string) string {
	src := filepath.Join(work, "src-"+name)
	archive, err := exec.Command("git", "archive", commit).Output()
	stop(err)
	for in := tar.NewReader(bytes.NewReader(archive)); ; {
		h, err := in.Next()
		if err == io.EOF {
			break
		}
		stop(err)
		if h.Typeflag != tar.TypeReg {
			continue
		}
		to := filepath.Join(src, filepath.FromSlash(h.Name))
		stop(os.MkdirAll(filepath.Dir(to), 0o755))
		content, err := io.ReadAll(in)
		stop(err)
		stop(os.WriteFile(to, content, 0o644))
	}
	out := filepath.Join(work, "program-"+name)
	cmd := exec.Command("go", "build", "-ldflags=-X main.version=same", "-o", out, ".")
	cmd.Dir, cmd.Env = src, append(os.Environ(), "CGO_ENABLED=0")
	if said, err := cmd.CombinedOutput(); err != nil {
		stop(fmt.Errorf("building %s: %w: %s", commit, err, said))
	}
	return out
}

// prepare brings the old data up to date, adds what is held and unread, and points
// every chat address at this computer, where nobody answers.
func prepare(work, program string) string {
	content, err := os.ReadFile(folder + "/v1.3.0.db")
	stop(err)
	path := filepath.Join(work, "prepared.db")
	stop(os.WriteFile(path, content, 0o600))
	s := start(program, path)
	forms := idsIn(path, "SELECT id FROM forms ORDER BY id")
	for i := range 60 {
		message := fmt.Sprintf("Please call me about order %d", i)
		if i%2 == 0 {
			message = `<a href="http://example.com/offer">look</a> [url=http://example.com]x[/url]`
		}
		answer, body := s.do(ask("POST", "/f/"+forms[i%len(forms)], url.Values{"name": {fmt.Sprint("Person ", i)}, "email": {fmt.Sprintf("p%d@example.com", i)}, "message": {message}}))
		if answer.StatusCode != http.StatusFound {
			stop(fmt.Errorf("a message was not taken: %s: %.200s", answer.Status, body))
		}
	}
	stop(s.stop())
	db, err := sql.Open("sqlite", path)
	stop(err)
	defer db.Close()
	for _, q := range []string{
		"UPDATE forms SET webhook_url = 'http://127.0.0.1:9/chat' WHERE webhook_url <> ''",
		"UPDATE submissions SET created_at = datetime(created_at, '-90 minutes') WHERE created_at > datetime('now', '-1 hour')",
		"UPDATE api_tokens SET expires_at = ''", // the old install is from a day long ago
	} {
		_, err := db.Exec(q)
		stop(err)
	}
	out := filepath.Join(work, "same.db")
	_, err = db.Exec("VACUUM INTO ?", out)
	stop(err)
	return out
}

func idsIn(path, query string) (ids []string) {
	db, err := sql.Open("sqlite", "file:"+path+"?mode=ro")
	stop(err)
	defer db.Close()
	stop(support.Each(db, query, func(row []string) error { ids = append(ids, row[0]); return nil }))
	if len(ids) == 0 {
		stop(fmt.Errorf("%s: nothing", query))
	}
	return ids
}

func start(program, db string) *side {
	box, err := postbox.Listen(nil)
	stop(err)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	stop(err)
	addr := l.Addr().String()
	stop(l.Close())
	env, err := support.Settings(folder + "/v1.3.0.env")
	stop(err)
	cmd := exec.Command(program)
	cmd.Dir = filepath.Dir(db)
	cmd.Env = append(env, "DB_PATH="+db, "BACKUP_LOCAL_DIR="+cmd.Dir, "LISTEN_ADDR="+addr, "SMTP_PORT="+strconv.Itoa(box.Port),
		"RATE_BURST=100000", "RATE_PER_MINUTE=600000", "TZ=UTC", "SMTP_USER=", "SMTP_PASS=", "PATH="+os.Getenv("PATH"))
	var said bytes.Buffer
	cmd.Stdout, cmd.Stderr = &said, &said
	stop(cmd.Start())
	ended := make(chan error, 1)
	go func() { ended <- cmd.Wait() }()
	stop(support.Until(addr+"/healthz to answer 200", func() (bool, string, error) {
		select {
		case <-ended:
			return false, "", fmt.Errorf("the program ended: %s", said.String())
		default:
		}
		resp, err := http.Get("http://" + addr + "/healthz")
		if err != nil {
			return false, err.Error(), nil
		}
		resp.Body.Close()
		return resp.StatusCode == http.StatusOK, resp.Status, nil
	}))
	s := &side{addr: addr, db: db, box: box, made: map[string]string{}}
	s.anew()
	s.stop = func() error {
		if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
			return err
		}
		select {
		case <-ended:
		case <-time.After(time.Minute):
			return errors.New("the program did not end in a minute")
		}
		return box.Close()
	}
	return s
}

// anew gives the side a browser that nobody has used.
func (s *side) anew() {
	jar, err := cookiejar.New(nil)
	stop(err)
	s.client = &http.Client{Jar: jar, Transport: support.Through(s.addr), Timeout: time.Minute,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

func ask(method, path string, form url.Values) *http.Request {
	r, err := http.NewRequest(method, site+path, strings.NewReader(form.Encode()))
	stop(err)
	r.Header.Set("Accept", html)
	if method == "POST" {
		r.Header.Set("Content-Type", typed)
	}
	return r
}

func (s *side) do(r *http.Request) (*http.Response, string) {
	answer, err := s.client.Do(r)
	stop(err)
	defer answer.Body.Close()
	body, err := io.ReadAll(answer.Body)
	stop(err)
	return answer, string(body)
}

var (
	madeUp = regexp.MustCompile(`[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}|(?:dsf|fwd)_[0-9a-f]{64}|formward_session=[^;]+|name="(?:sig|signature|expires|issued)[^"]*" value="[^"]*"`)
	moment = regexp.MustCompile(`[A-Z][a-z]{2} \d{1,2}, \d{4}(?: at)? \d\d:\d\d|\d{4}-\d\d-\d\d[T ]\d\d:\d\d:\d\d|\d{4}-\d\d-\d\d-?\d{4,6}|\?v=[0-9a-f]+|\b\d+\.\d [KM]B`)
)

// plain is a text of the side with everything it made up under a name of ours, in the
// order it was first seen: what one side calls another id than the other is a difference.
func (s *side) plain(text string) string {
	text = strings.ReplaceAll(text, s.addr, "<its address>")
	text = madeUp.ReplaceAllStringFunc(text, func(own string) string {
		if s.known[own] {
			return own
		}
		if s.made[own] == "" {
			s.made[own] = fmt.Sprintf("<made up %d>", len(s.made)+1)
		}
		return s.made[own]
	})
	return moment.ReplaceAllString(text, "<then>")
}

// both asks the two sides the same and compares. It returns the two answers' bodies and
// where they lead.
func (c *checker) both(q request) (bodies, to [2]string) {
	var seen [2]string
	for i, s := range c.sides {
		r := ask(q.method, q.path[i], q.form[i])
		if q.body != "" {
			r.Body, r.ContentLength = io.NopCloser(strings.NewReader(q.body)), int64(len(q.body))
		}
		for name, value := range q.head {
			r.Header.Set(name, value)
		}
		answer, body := s.do(r)
		bodies[i], to[i] = body, answer.Header.Get("Location")
		shown := body
		if strings.Contains(answer.Header.Get("Content-Type"), "octet-stream") {
			shown = "a file"
			answer.Header.Del("Content-Length")
		}
		var head strings.Builder
		for _, name := range slices.Sorted(maps.Keys(answer.Header)) {
			if name != "Date" {
				fmt.Fprintf(&head, "%s: %q\n", name, answer.Header[name])
			}
		}
		seen[i] = s.plain(q.path[i] + "\n" + answer.Status + "\n" + head.String() + "\n" + shown)
	}
	c.sent++
	path, _, _ := strings.Cut(q.path[0], "?")
	c.asked[q.method+" "+path] = true
	if now := reworded.Replace(seen[0]); now != seen[0] {
		seen[0], seen[1] = length.ReplaceAllString(now, ""), length.ReplaceAllString(seen[1], "")
	}
	if seen[0] != seen[1] {
		c.differ++
		before, after := lines(seen[0], seen[1])
		fmt.Printf("DIFFERS %s %s %v\n  before: %s\n  after:  %s\n", q.method, q.path[0], q.head, before, after)
	}
	return bodies, to
}

// lines are the first two that differ, from a little before where they do.
func lines(a, b string) (string, string) {
	at := 0
	for at < min(len(a), len(b)) && a[at] == b[at] {
		at++
	}
	cut := func(s string) string { return fmt.Sprintf("%.160q", s[max(0, at-60):]) }
	return cut(a), cut(b)
}

func twice(path string) [2]string { return [2]string{path, path} }

func (c *checker) get(path string) (bodies, to [2]string) {
	return c.both(request{method: "GET", path: twice(path)})
}

func (c *checker) post(path string, form url.Values) (bodies, to [2]string) {
	return c.both(request{method: "POST", path: twice(path), form: [2]url.Values{form, form}})
}

func (c *checker) signIn(password string) {
	_, to := c.post("/admin/login", url.Values{"username": {"admin"}, "password": {password}})
	if to[0] != "/admin/forms" {
		stop(fmt.Errorf("signing in leads to %q", to[0]))
	}
}

// button is a form on a page, as each side has it.
type button struct {
	to   [2]string
	form [2]url.Values
}

// crawl asks for every address that a page links to, from the first, and returns the
// forms it saw, by where they send to.
func (c *checker) crawl(from ...string) map[string]button {
	buttons := map[string]button{}
	next := [][2]string{}
	seen := map[string]bool{}
	add := func(at [2]string) {
		if !seen[at[0]] {
			seen[at[0]] = true
			next = append(next, at)
		}
	}
	for _, path := range from {
		add(twice(path))
	}
	for ; len(next) > 0; next = next[1:] {
		at := next[0]
		bodies, to := c.both(request{method: "GET", path: at})
		if to[0] != "" {
			if strings.HasPrefix(to[0], "/") {
				add(to)
			}
			continue
		}
		if strings.HasPrefix(at[0], "/admin") {
			c.both(request{method: "GET", path: at, head: map[string]string{"X-Fragment": "1"}})
		}
		links, forms := read(bodies[0])
		others, theirs := read(bodies[1])
		if len(links) != len(others) || len(forms) != len(theirs) {
			continue // said already
		}
		for i, link := range links {
			add([2]string{link, others[i]})
		}
		for i, f := range forms {
			key := f.to + "?" + strings.Join(slices.Sorted(maps.Keys(f.fields)), "&")
			buttons[key] = button{[2]string{f.to, theirs[i].to}, [2]url.Values{f.fields, theirs[i].fields}}
		}
	}
	return buttons
}

type form struct {
	to     string
	fields url.Values
}

var noMarkup = regexp.MustCompile(`(?s)<script.*?</script>|<svg.*?</svg>|<wbr>|<!--.*?-->`)

// read is every address on this site that a page links to, and every form that posts.
func read(body string) (links []string, forms []form) {
	if !strings.Contains(body, "</html>") {
		return nil, nil
	}
	page, err := postbox.Parse(noMarkup.ReplaceAllString(body, ""))
	stop(err)
	byID := map[string]url.Values{}
	for _, f := range page.All("form") {
		if !strings.EqualFold(f.Attrs["method"], "post") {
			links = append(links, f.Attrs["action"]+"?q=order")
			continue
		}
		fields := url.Values{}
		for _, el := range f.All("input", "textarea", "select", "button") {
			fill(fields, el)
		}
		byID[f.Attrs["id"]] = fields
		forms = append(forms, form{f.Attrs["action"], fields})
	}
	for _, el := range page.All("input", "button") { // that stand outside their form
		if fields := byID[el.Attrs["form"]]; el.Attrs["form"] != "" && fields != nil && len(fields[el.Attrs["name"]]) < 2 {
			el.Attrs["checked"] = "checked"
			fill(fields, el)
		}
	}
	for _, el := range page.All("a", "link") {
		if to, _, _ := strings.Cut(el.Attrs["href"], "#"); strings.HasPrefix(to, "/") {
			links = append(links, to)
		}
	}
	return links, forms
}

func fill(fields url.Values, el *postbox.Page) {
	name, value := el.Attrs["name"], el.Attrs["value"]
	if name == "" {
		return
	}
	switch kind := el.Attrs["type"]; {
	case el.Name == "textarea":
		value = el.Text()
	case el.Name == "select":
		for _, o := range el.All("option") {
			if _, picked := o.Attrs["selected"]; picked || value == "" {
				value = o.Attrs["value"]
			}
		}
	case kind == "file":
		return
	case kind == "checkbox" || kind == "radio":
		if _, on := el.Attrs["checked"]; !on {
			return
		}
	}
	fields.Add(name, value)
}

// run is what is asked, in its order: what takes something away comes late.
func (c *checker) run() {
	start := []string{"/", "/admin", "/admin/login", "/success", "/healthz", "/static/app.css"}
	for _, path := range append(start, "/admin/forms/x/edit", "/no/such", "/o/acme/admin", "/.well-known/oauth-protected-resource",
		"/.well-known/oauth-protected-resource/mcp", "/.well-known/oauth-authorization-server", "/oauth/authorize?client_id=x", "/mcp", "/f/x", "/w/x",
		"/admin/login?error=1&next=%2Fadmin%2Ftokens", "/admin/login?next=%2F%2Fevil.example", "/admin/login?password=changed", "/admin/login?logout=incomplete") {
		c.get(path)
	}
	piece := map[string]string{"X-Fragment": "1"}
	c.both(request{method: "GET", path: twice("/admin/forms"), head: piece})
	c.post("/admin/logout", nil)
	c.post("/admin/login", url.Values{"username": {"admin"}, "password": {"wrong"}, "next": {"/admin/rules"}})
	c.post("/admin/login", url.Values{"username": {"admin"}, "password": {"admin"}, "next": {"/admin/rules?x=1"}})
	c.signIn("admin")

	buttons := c.crawl(start...)
	c.get("/admin/no-such")
	c.get("/admin/forms/gone")
	c.post("/admin/forms/new", url.Values{"name": {strings.Repeat("a", 70<<10)}})
	c.both(request{method: "POST", path: twice("/admin/forms/new"), body: "name=%zz"})
	for _, route := range []string{"/oauth/token", "/oauth/register", "/oauth/revoke"} {
		c.both(request{method: "POST", path: twice(route), body: "{}"})
	}
	c.both(request{method: "POST", path: twice("/oauth/authorize"), form: [2]url.Values{{"action": {"approve"}}, {"action": {"approve"}}}})
	c.visitors()

	// What a person types into the forms that come empty.
	words := map[string]string{"name": "Made now", "subject": "News", "body": "We open soon.", "value": "one@example.com", "username": "mia",
		"password": "a long password", "confirm_password": "a long password", "scopes": "read", "reach": "all", "current_password": "wrong", "new_password": "another password"}
	press := func(b button) {
		for _, fields := range b.form {
			for name, word := range words {
				if fields.Has(name) && fields.Get(name) == "" {
					fields.Set(name, word)
				}
			}
			if b.to[0] == "/admin/tokens" {
				fields.Set("scopes", "read")
			}
		}
		for _, f := range [][2]url.Values{{}, b.form} { // with nothing filled in, and as it is
			if len(f[0]) == 0 && takesAway(b.to[0]) && len(b.form[0]) > 0 {
				continue
			}
			_, to := c.both(request{method: "POST", path: b.to, form: f})
			if strings.Contains(to[0], "/broadcasts/") {
				c.settle()
			}
			if strings.HasPrefix(to[0], "/") {
				c.both(request{method: "GET", path: to})
				c.both(request{method: "GET", path: to}) // what was said is said once
			}
		}
	}
	keys := slices.Sorted(maps.Keys(buttons))
	many := map[string]int{}
	for _, late := range []bool{false, true} {
		for _, key := range keys {
			b := buttons[key]
			kind := shape(b.to[0])
			if takesAway(b.to[0]) != late || kind == "/admin/login" || kind == "/admin/logout" || kind == "/admin/backups/import" || many[kind] == 4 {
				continue
			}
			many[kind]++ // four of a kind are enough
			press(b)
		}
		c.crawl("/admin") // the pages afterwards
	}

	const upload = "multipart/form-data; boundary=here"
	c.both(request{method: "POST", path: twice("/admin/backups/import"), head: map[string]string{"Content-Type": upload}, body: "--here--\r\n"})
	c.get("/admin/backups")
	c.both(request{method: "POST", path: twice("/admin/backups/import"), head: map[string]string{"Content-Type": upload},
		body: "--here\r\nContent-Disposition: form-data; name=\"file\"; filename=\"a.db\"\r\n\r\n" + strings.Repeat("no copy ", 20<<10) + "\r\n--here--\r\n"})
	c.get("/admin/backups")
	c.post("/admin/account/password", url.Values{"current_password": {"admin"}, "new_password": {"another password"}, "confirm_password": {"another password"}})
	c.get("/admin/account")
	c.post("/admin/logout", nil)
	c.get("/admin/forms")
	c.signIn("another password")
	c.post("/admin/logout", nil)
	for range 6 {
		c.post("/admin/login", url.Values{"username": {"admin"}, "password": {"wrong"}}) // until it is locked
	}
}

// agents asks as the agent of each token of the old install. An install has agents on, and
// what they are told is as much its own as a page is.
func (c *checker) agents() {
	content, err := os.ReadFile(folder + "/made-up.json")
	stop(err)
	var old support.MadeUp
	stop(json.Unmarshal(content, &old))
	told := 0
	for _, name := range slices.Sorted(maps.Keys(old.Token)) {
		for _, body := range []string{
			`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"same","version":"1"}}}`,
			`{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}`,
			`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"list_quarantine","arguments":{}}}`,
		} {
			bodies, _ := c.both(request{method: "POST", path: twice("/mcp"), body: body, head: map[string]string{"Authorization": "Bearer " + old.Token[name],
				"Content-Type": "application/json", "Accept": "application/json, text/event-stream", "MCP-Protocol-Version": "2025-06-18"}})
			if strings.Contains(bodies[0], `"serverInfo"`) || strings.Contains(bodies[0], `"inputSchema"`) || strings.Contains(bodies[0], `"structuredContent"`) {
				told++
			}
		}
	}
	if told < 9 { // three tokens at the least that read
		stop(fmt.Errorf("the agents of the old install were told %d things, so this compares little", told))
	}
}

var takes = regexp.MustCompile(`/(?:delete|bulk-delete|empty|picked)(?:\?|$)`)

func takesAway(path string) bool { return takes.MatchString(path) }

var anID = regexp.MustCompile(`[0-9a-f]{8}-[0-9a-f-]{27}`)

func shape(path string) string {
	path, _, _ = strings.Cut(path, "?")
	return anID.ReplaceAllString(path, "*")
}

// nextSecond waits for one: messages of the same second stand in no order.
func nextSecond() {
	now := time.Now().Unix()
	stop(support.Until("the next second", func() (bool, string, error) { return time.Now().Unix() > now, "", nil }))
}

// settle waits until the emails to a waitlist have gone out, which a page counts.
func (c *checker) settle() {
	for _, s := range c.sides {
		stop(support.Until("every email to a waitlist to be sent or given up", func() (bool, string, error) {
			left := idsIn(s.db, "SELECT count(*) FROM deliveries WHERE status = 'pending'")[0]
			open := idsIn(s.db, "SELECT count(*) FROM broadcasts WHERE status <> 'done'")[0]
			return left == "0" && open == "0", left + " emails, " + open + " letters", nil
		}))
	}
}

const marker = "zz-this-one"

// visitors send to a form with an email address and to a waitlist.
func (c *checker) visitors() {
	links, _ := c.get("/admin/waitlists")
	list := regexp.MustCompile(`/admin/waitlists/([0-9a-f-]{36})"`).FindStringSubmatch(links[0])
	if list == nil {
		stop(errors.New("there is no waitlist"))
	}
	links, _ = c.get("/admin/forms")
	for _, id := range regexp.MustCompile(`/admin/forms/([0-9a-f-]{36})/edit"`).FindAllStringSubmatch(links[0], -1) {
		page, _ := c.get("/admin/forms/" + id[1] + "/edit")
		if !regexp.MustCompile(`name="email_to"[^>]*value="[^"]|value="[^"]+@[^"]*"[^>]*name="email_to"`).MatchString(page[0]) {
			continue
		}
		c.post("/f/"+id[1], url.Values{"name": {"Ada"}, "message": {marker}})
		nextSecond()
	}
	c.post("/f/gone", url.Values{"message": {"hello"}})
	c.post("/w/"+list[1], url.Values{"email": {"new@example.com"}})
	c.post("/w/gone", url.Values{"email": {"new@example.com"}})
}

// emails compares the one about each message of visitors, which had time to come: it
// waits for as many as the first side was given of them, and one at the least.
func (c *checker) emails() {
	about := func(s *side) (out []string) {
		for _, m := range s.box.Got() {
			e, err := postbox.Read(m.Raw)
			stop(err)
			if strings.Contains(e.Text, marker) {
				out = append(out, s.plain(strings.Join([]string{e.To.String(), e.From.String(), e.Subject, e.Text, e.HTML}, "\n")))
			}
		}
		slices.Sort(out)
		return out
	}
	const least = 2 // the forms of the old data that have an email address and take a message
	stop(support.Until(fmt.Sprintf("%d emails on both sides", least), func() (bool, string, error) {
		a, b := len(about(c.sides[0])), len(about(c.sides[1]))
		return a >= least && b >= least, fmt.Sprintf("%d and %d", a, b), nil
	}))
	before, after := about(c.sides[0]), about(c.sides[1])
	c.sent += len(before)
	if !slices.Equal(before, after) {
		c.differ++
		a, b := lines(strings.Join(before, "\n"), strings.Join(after, "\n"))
		fmt.Printf("DIFFERS the emails, %d and %d\n  before: %s\n  after:  %s\n", len(before), len(after), a, b)
	}
}

// routesOf is the route table of a commit, as it is written down.
func routesOf(commit string) (routes []string) {
	for _, file := range []string{"routes.go", "router.go"} {
		text, err := exec.Command("git", "show", commit+":"+file).Output()
		stop(err)
		for _, m := range regexp.MustCompile(`\.(Get|Post)\("(/[^"]*)"`).FindAllStringSubmatch(string(text), -1) {
			routes = append(routes, strings.ToUpper(m[1])+" "+m[2])
		}
	}
	if len(routes) < 50 {
		stop(fmt.Errorf("only %d routes are written in %s", len(routes), commit))
	}
	return routes
}
