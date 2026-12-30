// Package usage is what the hosted service tells OpenPanel of what people do: which page of the
// website was opened, and that an account signed up, made its first form, got its first message, or
// began, changed or ended a plan. It is the only package that knows OpenPanel. An install has none
// of it (planning/designs/phase-6-ready-to-launch.md, E14 to E17).
package usage

import (
	"net/http"
	"time"

	"github.com/barancezayirli/formward/internal/underway"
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

// Options is what a Counter is made of.
type Options struct {
	Address    string // OPENPANEL_URL, a scheme and a host
	ID, Secret string
	Work       *underway.Work
	Now        func() time.Time
}

// Visitor is who opens a page, as the request has them: the address and the browser's name, both uncut.
type Visitor struct{ Address, Browser string }

// Counter tells OpenPanel, one event after another, in the order in which they came. Nobody waits for
// it: what it is told goes into a short queue in memory, and what doesn't fit is dropped. The log says
// how many were, "usage: 17 events were dropped".
type Counter struct{}

// New is a Counter that begins to send with the first event. The secret of its day is in memory alone.
func New(o Options) *Counter { panic("todo") }

// Visit is one page that was opened. page is its whole address and from is what the browser says of
// where it came from: whatever stands there, nothing goes out but a path of ours and the other's host.
func (c *Counter) Visit(v Visitor, page, from string) { panic("todo") }

// NumberOf is the number that a visitor has today, and "" for one of whom no visit was counted today.
func (c *Counter) NumberOf(v Visitor) string { panic("todo") }

// Step is a step of whoever has this number. "" is somebody who isn't counted. plan is "" where the step
// is about none.
func (c *Counter) Step(step, number, plan string) { panic("todo") }

// CutAddress is an address without its last part: of an old one the last number, of a new one all but
// the first three groups. It is "" for what is no address.
func CutAddress(address string) string { panic("todo") }

// CutBrowser is a browser's name with each version cut to its first number.
func CutBrowser(name string) string { panic("todo") }

// IsRobot says that a browser's name is that of a known crawler, or of no browser.
func IsRobot(name string) bool { panic("todo") }

// AsksNotToBeCounted says that a browser asks not to be tracked, or keeps PauseCookie.
func AsksNotToBeCounted(r *http.Request) bool { panic("todo") }
