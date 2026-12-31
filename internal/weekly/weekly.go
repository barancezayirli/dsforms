// Package weekly is the usage data of an install: what one tells the hosted service once a week, where its owner
// turned that on, and nothing else (planning/designs/phase-6-ready-to-launch.md, E18). Both ends have it from here:
// an install, which sends it, and the hosted service, which takes it.
package weekly

import (
	"time"

	"github.com/barancezayirli/formward/internal/reach"
	"github.com/barancezayirli/formward/internal/underway"
)

// Path is where the hosted service takes a report.
const Path = "/usage/weekly"

// Address is where an install sends its report: the one place that names the domain of the service. The owner has not
// said yet which that is, and nothing is found under this name.
const Address = "https://formward.invalid" + Path

// MostBytes is how long a report may be.
const MostBytes = 4 << 10

// Most is the highest number that a report has. An install with more says this one.
const Most = 1_000_000_000

// Feature is something that an install has on, by the name that a report has for it.
type Feature string

const (
	Waitlists Feature = "waitlists" // there is one
	Freebies  Feature = "freebies"  // a form gives one
	Fields    Feature = "fields"    // a form takes only the fields that its owner chose
	Tags      Feature = "tags"      // a message has one
	Rules     Feature = "rules"     // there is a filter rule
	Chats     Feature = "chats"     // a step to Slack or Discord is on
	Webhooks  Feature = "webhooks"  // a step to a webhook is on
	Twenty    Feature = "twenty"    // it is connected
	Email     Feature = "email"     // a mail server is set
	Digest    Feature = "digest"    // the daily email about the quarantine is sent
	Agents    Feature = "agents"    // agents may come in
)

// Features is every feature there is, in the order in which a report has them.
var Features = []Feature{Waitlists, Freebies, Fields, Tags, Rules, Chats, Webhooks, Twenty, Email, Digest, Agents}

// Report is what is sent.
type Report struct {
	Version  string
	Forms    int64
	Messages int64 // that were let in
	Features []Feature
}

// Body is the report as it goes out and as the page shows it. Whatever r holds, Read takes it: a version of no plain
// shape, which a build of one's own can have, is "dev", a number is within 0 and Most, and each feature that there is
// stands there once, in the order of Features.
func (r Report) Body() string { panic("todo") }

// Read is the report in body. Its error says what is wrong in words of ours and repeats nothing of body.
func Read(body []byte) (Report, error) { panic("todo") }

// State is how the usage data of an install stands.
type State struct {
	On     bool
	Sent   string    // the last report that was taken since it was turned on, byte for byte
	SentAt time.Time // when that was
	Tried  time.Time // when the last one went on its way, whatever became of it
	Failed bool      // that one was not taken
}

// Due says whether a report is to go now: at once where none went since it was turned on, a week after one that was
// taken, and a day after any other. A clock that was set back doesn't keep one away for longer than two weeks.
func (s State) Due(now time.Time) bool { panic("todo") }

// Data is the data of an install (internal/store).
type Data interface {
	UsageData() (State, error)
	// TakeWeekly takes the turn to send: it notes that one goes on its way now, where State.Due says so. mine is false
	// where it is not due, or somebody else had the turn.
	TakeWeekly(now time.Time) (mine bool, err error)
	// InUse is the report of today, but for its version and for what the settings turn on.
	InUse() (Report, error)
	// KeepWeekly notes that the report on its way was taken, FailWeekly that it was not. Neither turns anything on.
	KeepWeekly(body string, at time.Time) error
	FailWeekly() error
}

// Options is what a Sender is made of.
type Options struct {
	Address string // Address, but in tests
	Version string
	Also    []Feature // what the settings turn on
	Data    Data
	Work    *underway.Work
	Now     func() time.Time
	Guard   reach.Guard // how the address is found and reached; its zero value is the system's way
}

// Sender sends the report of an install.
type Sender struct{ o Options }

// New is one that has not begun.
func New(o Options) *Sender { panic("todo") }

// Start looks at once, and then once an hour until the program ends, whether a report is to go.
func (s *Sender) Start() { panic("todo") }

// Look is one such look. It sends a report where one is due, and is over once that was answered.
func (s *Sender) Look() { panic("todo") }
