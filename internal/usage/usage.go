// Package usage is what the hosted service tells OpenPanel of what people do: which page of the
// website was opened, and that an account signed up, made its first form, got its first message, or
// began, changed or ended a plan. It is the only package that knows OpenPanel. An install has none
// of it (planning/designs/phase-6-ready-to-launch.md, E14 to E17).
package usage

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base32"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/barancezayirli/formward/internal/underway"
	"github.com/barancezayirli/formward/internal/weekly"
)

// PauseCookie is kept by the browser of somebody who pressed "Don't count my visits". It says the same
// in every browser.
const PauseCookie = "formward_pause"

// The steps of use, by the names that they have at OpenPanel. A visit is a "screen_view" there.
const (
	SignedUp     = "signed_up"
	FirstForm    = "first_form"
	FirstMessage = "first_message"
	PlanStarted  = "plan_started"
	PlanChanged  = "plan_changed"
	PlanEnded    = "plan_ended"
)

// InstallReport is what an install told of itself (internal/weekly), by its name at OpenPanel.
const InstallReport = "install_report"

// Options is what a Counter is made of.
type Options struct {
	Address    string // OPENPANEL_URL, a scheme and a host
	ID, Secret string
	Work       *underway.Work
	Now        func() time.Time
}

// Visitor is who opens a page, as the request has them: the address and the browser's name, both uncut.
type Visitor struct{ Address, Browser string }

// mostSeen is how many visitors of one day are known again. One who comes after them is counted
// all the same, and is new at their sign-up.
const mostSeen = 100_000

// Counter tells OpenPanel, one event after another, in the order in which they came. Nobody waits for
// it: what it is told goes into a short queue in memory, and what doesn't fit is dropped. The log says
// how many were, "usage: 17 events were dropped". A nil Counter counts nothing.
type Counter struct {
	o Options
	queue

	mu     sync.Mutex // of what is below: whom it has seen today
	day    string
	secret []byte
	seen   map[[8]byte]struct{}
}

// New is a Counter that begins to send with the first event. The secret of its day is in memory alone.
func New(o Options) *Counter {
	c := &Counter{o: o, queue: newQueue()}
	// At midnight also where nobody comes then: with the secret and an address it could be found
	// out who was here.
	o.Work.At("usage midnight", nextMidnight, c.forget)
	// What was lost since the log was last told of it: after a stop nothing more would say it.
	o.Work.AtStop("", func() {
		c.held.Lock()
		defer c.held.Unlock()
		c.sayLost()
	})
	return c
}

// nextMidnight is the first midnight in UTC after a moment.
func nextMidnight(after time.Time) time.Time {
	return after.UTC().Truncate(24 * time.Hour).Add(24 * time.Hour)
}

// forget throws away the secret of a day that is over, and whom it has seen. Whoever comes after midnight and
// before this has the new day's already, and that one stays.
func (c *Counter) forget() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.day == c.o.Now().UTC().Format(time.DateOnly) {
		return
	}
	c.day, c.secret, c.seen = "", nil, nil
}

// visitor is who Visit and NumberOf are about, cut. number is theirs today, and short stands for it
// among those who were seen. The caller holds mu.
func (c *Counter) visitor(v Visitor) (address, browser, number string, short [8]byte) {
	// A day is one in UTC, and its secret is thrown away with it.
	if day := c.o.Now().UTC().Format(time.DateOnly); day != c.day {
		c.day, c.secret, c.seen = day, make([]byte, 32), map[[8]byte]struct{}{}
		// Read gives no error: where the system has no chance to give, it ends the program.
		_, _ = rand.Read(c.secret)
	}
	address, browser = CutAddress(v.Address), CutBrowser(plain(v.Browser))
	sum := sha256.Sum256([]byte(string(c.secret) + address + "\x00" + browser))
	return address, browser, base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(sum[:]), [8]byte(sum[:8])
}

// aHost is one that may be named: a name or an address, with a port or without.
var aHost = regexp.MustCompile(`^[A-Za-z0-9._\-:\[\]]{1,253}$`)

// cameFrom is the scheme and host of what a browser says of where it came from, "" for none.
func cameFrom(from string) string {
	at, err := url.Parse(from)
	if err != nil || at.Scheme != "https" && at.Scheme != "http" || at.User != nil || !aHost.MatchString(at.Host) {
		return ""
	}
	return at.Scheme + "://" + at.Host
}

// Visit is one page that was opened. page is its whole address and from is what the browser says of
// where it came from: whatever stands there, nothing goes out but a path of ours and the other's host.
func (c *Counter) Visit(v Visitor, page, from string) {
	if c == nil || IsRobot(v.Browser) {
		return
	}
	at, err := url.Parse(page)
	if err != nil {
		return // no page of ours is written so
	}
	c.mu.Lock()
	address, browser, number, short := c.visitor(v)
	if len(c.seen) < mostSeen {
		c.seen[short] = struct{}{}
	}
	c.mu.Unlock()
	c.add(event{name: "screen_view", number: number, browser: browser, address: address,
		page: at.Scheme + "://" + at.Host + at.EscapedPath(), from: cameFrom(from)})
}

// NumberOf is the number that a visitor has today, and "" for one of whom no visit was counted today.
func (c *Counter) NumberOf(v Visitor) string {
	if c == nil {
		return ""
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	_, _, number, short := c.visitor(v)
	if _, seen := c.seen[short]; !seen {
		return ""
	}
	return number
}

// standIn is the browser that every step names: OpenPanel throws the number of a program away.
const standIn = "Mozilla/5 (X11; Linux x86_64) Chrome/1"

// asAServer is what the report of an install names in its place. OpenPanel takes it for a server: it keeps the event,
// and counts no visitor, no session and no profile for it.
const asAServer = "formward/1.0"

// Step is a step of whoever has this number. "" is somebody who isn't counted. plan is "" where the step
// is about none.
func (c *Counter) Step(step, number, plan string) {
	if c == nil || number == "" {
		return
	}
	c.add(event{name: step, number: number, browser: standIn, plan: plan})
}

// Install is the report of an install, which goes without a number, as an event of nobody: whose it is, isn't known here, and two
// of one install are not known to be of one. Reports have a small share of the queue for themselves, so that however many come, there is room for visits and steps.
// taken is false where that share is full. A nil Counter takes each, and tells nobody.
func (c *Counter) Install(r weekly.Report) (taken bool) {
	if c == nil {
		return true
	}
	features := make([]string, len(r.Features))
	for i, one := range r.Features {
		features[i] = string(one)
	}
	return c.add(event{name: InstallReport, browser: asAServer, more: map[string]string{
		"version": r.Version, "forms": strconv.FormatInt(r.Forms, 10), "messages": strconv.FormatInt(r.Messages, 10),
		"features": strings.Join(features, ",")}})
}
