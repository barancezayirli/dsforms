// Package plan says what an organization of the hosted service may use: the
// numbers of its plan, with its own exception, against what it uses now.
//
// It is a leaf: numbers in, an answer out. It knows no database, no clock but
// the time it is given, and no words for a page. A self-hosted install has no
// plan; there NoLimits answers.
package plan

import "time"

// Plan is what an organization gets. Each number is 0 or more, and 0 means none:
// a Plan can't say "no limit". New makes one.
type Plan struct {
	Name                          string
	Forms, Users, Messages        int // messages are for one month
	HeldDays                      int // how long a held message is kept
	Notices, WaitlistMail, Agents bool
}

// Change is some of the settings of a plan. Nil is left as it is.
type Change struct {
	Forms, Users, Messages, HeldDays *int
	Notices, WaitlistMail, Agents    *bool
}

// Check refuses a number below zero and names its setting.
func (c Change) Check() error { panic("todo") }

// New makes a plan of a change that says everything. What is left out or below
// zero is refused by name.
func New(name string, c Change) (Plan, error) { panic("todo") }

// Exception is what one organization has instead of its plan's settings, up to
// the end of the UTC day LastDay is in. Without a LastDay it never holds.
type Exception struct {
	Change
	LastDay time.Time
}

// Effective is what holds at the time now. The zero Exception changes nothing.
func Effective(p Plan, e Exception, now time.Time) Plan { panic("todo") }

// Month is the calendar month in UTC that now is in, as "2027-01": what counts
// are kept by.
func Month(now time.Time) string { panic("todo") }

// NextMonth is when the counts start again.
func NextMonth(now time.Time) time.Time { panic("todo") }

// Limit names one limit, so that a page can say which it is.
type Limit string

const (
	Forms    Limit = "forms"
	Users    Limit = "users"
	Messages Limit = "messages"
	Held     Limit = "held" // held messages that can be read: as many as the plan has messages
)

// Usage is what an organization uses: forms and people now, messages in one month.
type Usage struct {
	Forms    int
	Users    int // with the invites that wait
	Messages int // accepted, with the sign-ups to waitlists
	Held     int
}

// Room is how one limit and what is used of it stand to each other. The zero
// Room has room for nothing.
type Room struct {
	Limit     Limit
	Used, Of  int
	Unlimited bool // no limit at all; Of says nothing then
}

// Room is the answer for one limit. A limit it does not know has no room.
func (p Plan) Room(l Limit, u Usage) Room { panic("todo") }

// Full says that nothing more fits: no other form or person may be added, the
// next message waits, the next held one can't be read.
func (r Room) Full() bool { panic("todo") }

// Near says that four fifths or more are used. A limit of 0 is never near.
func (r Room) Near() bool { panic("todo") }

// Fits is how many of n more there is room for.
func (r Room) Fits(n int) int { panic("todo") }

// NoLimits answers in a self-hosted install, where there is no plan to ask.
type NoLimits struct{}

// Room has no limit, whatever is used.
func (NoLimits) Room(l Limit, u Usage) Room { panic("todo") }
