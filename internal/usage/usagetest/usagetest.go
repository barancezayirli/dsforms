// Package usagetest is an OpenPanel that is made up: a server that keeps every byte it is sent, and says
// what of it may not be there. It answers as 2.3.0 did when it was tried
// (planning/research/phase-6-openpanel.md). It exists only for tests.
package usagetest

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
)

// What the service is known by there. Both are made up.
const (
	ID     = "zz-client-Kq7vWx9"
	Secret = "zz-secret-Hj2dGb8yUc4s"
)

// At is where the events are sent, the one address that is open to the outside.
const At = "/api/track"

// StandIn is the browser that every step names: the one that was tried. With the name of a program
// OpenPanel throws the visitor's number away.
const StandIn = "Mozilla/5 (X11; Linux x86_64) Chrome/1"

// Program is what the report of an install names in its place: tried too, and OpenPanel takes it for a server. It keeps the event,
// and counts no visitor, no session and no profile for it.
const Program = "formward/1.0"

// InstallReport is that event.
const InstallReport = "install_report"

// Came is one request.
type Came struct {
	Method, Path string // with its query
	Header       http.Header
	Body         string

	// Of an event, as it reads it.
	Name       string // "screen_view", or a step
	Number     string // the visitor's
	Page, From string // of a visit
	Plan       string // of a step
	Version    string // of the report of an install, as the three below
	Forms      string
	Messages   string
	Features   string // parted by commas
	wrong      string // why it can't be read
}

// Browser and Address are who it says that the visitor is.
func (c Came) Browser() string { return c.Header.Get("User-Agent") }
func (c Came) Address() string { return c.Header.Get("Openpanel-Client-Ip") }

// IsVisit says that a page was opened. Every other event is a step.
func (c Came) IsVisit() bool { return c.Name == "screen_view" }

func (c Came) String() string {
	return fmt.Sprintf("%s number=%.8s page=%s from=%s plan=%s", c.Name, c.Number, c.Page, c.From, c.Plan)
}

// Panel is the server. Every request is answered as OpenPanel answers one that it takes, until the test
// says something else.
type Panel struct {
	*httptest.Server
	mu          sync.Mutex
	all         []Came
	raw         bytes.Buffer
	connections int
	open, most  int
	gone        int
	says        http.HandlerFunc
}

// New opens one.
func New(t testing.TB) *Panel {
	t.Helper()
	p := &Panel{}
	p.Server = httptest.NewUnstartedServer(http.HandlerFunc(p.hears))
	p.Listener = listener{p.Listener, p}
	p.Start()
	t.Cleanup(func() {
		p.CloseClientConnections() // or one that is held up holds up the end
		p.Close()
	})
	return p
}

// listener keeps all that is read of a connection, before anything makes sense of it.
type listener struct {
	net.Listener
	p *Panel
}

func (l listener) Accept() (net.Conn, error) {
	c, err := l.Listener.Accept()
	if err != nil {
		return nil, err
	}
	l.p.mu.Lock()
	defer l.p.mu.Unlock()
	l.p.connections++
	return conn{c, l.p}, nil
}

type conn struct {
	net.Conn
	p *Panel
}

func (c conn) Read(b []byte) (int, error) {
	n, err := c.Conn.Read(b)
	c.p.mu.Lock()
	defer c.p.mu.Unlock()
	c.p.raw.Write(b[:n])
	return n, err
}

func (p *Panel) hears(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	c := Came{Method: r.Method, Path: r.URL.RequestURI(), Header: r.Header.Clone(), Body: string(body)}
	c.read()
	p.mu.Lock()
	p.all = append(p.all, c)
	p.open++
	p.most = max(p.most, p.open)
	says := p.says
	p.mu.Unlock()
	defer func() {
		p.mu.Lock()
		defer p.mu.Unlock()
		p.open--
		p.gone++
	}()
	if says != nil {
		says(w, r)
		return
	}
	if c.Name == InstallReport {
		Takes(w, "zz-made-up-there") // of an event without a number it may say what it likes
		return
	}
	Takes(w, c.Number)
}

// Takes answers as OpenPanel does to an event that it takes, with the number that it uses.
func Takes(w http.ResponseWriter, number string) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{"deviceId": number, "sessionId": "zz-session"})
}

// Answers has it answer so from now on, and as at first with nil.
func (p *Panel) Answers(how http.HandlerFunc) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.says = how
}

// Holds has it answer nothing from now on, until letGo is called. Whoever asked goes when they like.
func (p *Panel) Holds(t testing.TB) (letGo func()) {
	open := make(chan struct{})
	p.Answers(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-open:
			w.WriteHeader(http.StatusOK)
		case <-r.Context().Done():
		}
	})
	letGo = sync.OnceFunc(func() {
		p.Answers(nil)
		close(open)
	})
	t.Cleanup(letGo)
	return letGo
}

// All is every request until now, in the order in which they came.
func (p *Panel) All() []Came {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.all)
}

// Forget has it begin anew, with nothing that came until now.
func (p *Panel) Forget() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.all = nil
	p.raw.Reset()
}

// Bytes is all that was sent, as it was sent.
func (p *Panel) Bytes() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.raw.String()
}

// Connections is how often somebody connected.
func (p *Panel) Connections() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.connections
}

// AtOnce is how many requests were open at one moment, at most.
func (p *Panel) AtOnce() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.most
}

// Over is how many requests have ended: they were answered, or whoever asked has gone.
func (p *Panel) Over() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.gone
}

// ---- what may be in it ----

// aNumber is one that nobody can guess, and that OpenPanel uses: a longer one it ignores.
var aNumber = regexp.MustCompile(`^[A-Za-z0-9_-]{16,64}$`)

// mayStand are the heads of a request. Every other one fails, whatever is in it.
var mayStand = []string{"Accept", "Accept-Encoding", "Connection", "Content-Length", "Content-Type", "User-Agent", "Openpanel-Client-Id", "Openpanel-Client-Secret", "Openpanel-Client-Ip"}

// read takes an event apart, and notes where it is none or has more in it than an event may have.
func (c *Came) read() {
	fail := func(form string, a ...any) { c.wrong += fmt.Sprintf(form, a...) + "; " }
	// only gives what stands in an object, where it has these keys and no other.
	only := func(what string, raw json.RawMessage, keys ...string) map[string]json.RawMessage {
		var in map[string]json.RawMessage
		if err := json.Unmarshal(raw, &in); err != nil {
			fail("%s is no object: %v", what, err)
		}
		for key := range in {
			if !slices.Contains(keys, key) {
				fail("%s has %q in it", what, key)
			}
		}
		return in
	}
	whole := only("the body", json.RawMessage(c.Body), "type", "payload")
	if string(whole["type"]) != `"track"` {
		fail("its type is %.40q", whole["type"])
	}
	payload := only("the payload", whole["payload"], "name", "properties")
	if err := json.Unmarshal(payload["name"], &c.Name); err != nil {
		fail("its name can't be read: %v", err)
	}
	may := map[string]*string{"__deviceId": &c.Number}
	switch c.Name {
	case "screen_view":
		may["__path"], may["__referrer"] = &c.Page, &c.From
	case "first_form", "first_message", "plan_started", "plan_changed", "plan_ended":
		may["plan"] = &c.Plan
	case "signed_up":
	case InstallReport: // no number: each would be one more visitor
		delete(may, "__deviceId")
		may["version"], may["forms"], may["messages"], may["features"] = &c.Version, &c.Forms, &c.Messages, &c.Features
	default:
		fail("there is no event %q", c.Name)
	}
	for key, raw := range only("what it says of itself", payload["properties"], slices.Collect(maps.Keys(may))...) {
		if into := may[key]; into != nil && json.Unmarshal(raw, into) != nil {
			fail("%s is no text: %.60q", key, raw)
		}
	}
}

// Wrong is what is wrong with a request, "" where all of it may be sent (E14, E15). site is the address
// of the service, which every page begins with.
func (c Came) Wrong(site string) string {
	said := c.wrong
	fail := func(form string, a ...any) { said += fmt.Sprintf(form, a...) + "; " }
	if c.Method != http.MethodPost || c.Path != At {
		fail("it is a %s to %.200q, want a POST to %s and nothing else", c.Method, c.Path, At)
	}
	for name := range c.Header {
		if !slices.Contains(mayStand, name) {
			fail("it has the head %s: %.200q", name, c.Header[name])
		}
	}
	if c.Header.Get("Openpanel-Client-Id") != ID || c.Header.Get("Openpanel-Client-Secret") != Secret {
		fail("it isn't known by the id and the secret of the settings")
	}
	if kind := c.Header.Get("Content-Type"); !strings.HasPrefix(kind, "application/json") {
		fail("its kind is %q", kind)
	}
	if c.Name != InstallReport && !aNumber.MatchString(c.Number) {
		fail("the visitor's number is %.100q (%d signs)", c.Number, len(c.Number))
	}
	if long := len(c.Body) + len(fmt.Sprint(c.Header)); long > 4096 {
		fail("it is %d bytes long", long)
	}
	if !c.IsVisit() {
		if c.Name == InstallReport {
			if c.Browser() != Program {
				fail("a report names %q, want %s, which OpenPanel takes for a server", c.Browser(), Program)
			}
		} else if c.Browser() != StandIn {
			fail("a step names the browser %q, want the made-up one that OpenPanel takes", c.Browser())
		}
		if len(c.Header["Openpanel-Client-Ip"]) != 0 {
			fail("a step has the address %q", c.Address())
		}
		return said
	}
	if path, is := strings.CutPrefix(c.Page, site); !is || !strings.HasPrefix(path, "/") || strings.ContainsAny(path, "?#&=@ ") {
		fail("the page is %.200q", c.Page)
	}
	if c.From != "" {
		from, err := url.Parse(c.From)
		if err != nil || from.Scheme != "https" && from.Scheme != "http" || from.Host == "" || strings.Trim(from.Path, "/") != "" || from.RawQuery != "" || from.ForceQuery || from.Fragment != "" || from.User != nil || strings.Contains(c.From, "#") {
			fail("where they came from is %.200q, want a host alone", c.From)
		}
	}
	return said
}
