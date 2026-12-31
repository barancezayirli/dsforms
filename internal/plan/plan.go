// Package plan says what an organization of the hosted service may use: the
// numbers of its plan, with its own exception, against what it uses now.
//
// It is a leaf: numbers in, an answer out. It knows no database, no clock but
// the time it is given, and no words for a page. A self-hosted install has no
// plan; there NoLimits answers.
package plan

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
)

// Plan is what an organization gets. Each number is 0 or more, and 0 means none:
// a Plan can't say "no limit". HeldDays has a maximum too. New makes one.
type Plan struct {
	Name                   string
	Forms, Users, Messages int // messages are for one month
	HeldDays               int // how long a held message is kept
	Emails                 int // for one month, about messages and to waitlists, each to one address
	Agents                 bool
	// Twenty is sending people to Twenty, Freebie giving one, and OwnName showing no name but
	// the organization's own.
	Twenty, Freebie, OwnName bool
}

// Feature names one thing that a plan has or has not: as Stripe's setting of a product is called.
type Feature string

const (
	Agents  Feature = "agents"
	Twenty  Feature = "twenty"
	Freebie Feature = "freebie"
	OwnName Feature = "own_name"
)

// AllFeatures is every Feature there is.
var AllFeatures = []Feature{Agents, Twenty, Freebie, OwnName}

// Has says whether the plan has a feature. One that it does not know it has not.
func (p InForce) Has(f Feature) bool {
	switch f {
	case Agents:
		return p.Agents
	case Twenty:
		return p.Twenty
	case Freebie:
		return p.Freebie
	case OwnName:
		return p.OwnName
	}
	return false
}

// Change is some of the settings of a plan. Nil is left as it is.
type Change struct {
	Forms, Users, Messages, HeldDays *int
	Emails                           *int
	Agents                           *bool
	Twenty, Freebie, OwnName         *bool
}

// MostHeldDays is the longest a held message may be kept: ten years.
const MostHeldDays = 3650

// Check refuses a number below zero, or more days than MostHeldDays, and names
// its setting.
func (c Change) Check() error {
	for _, s := range c.settings() {
		if s.number != nil && *s.number < 0 {
			return fmt.Errorf("%s: below zero", s.name)
		}
	}
	if c.HeldDays != nil && *c.HeldDays > MostHeldDays {
		return fmt.Errorf("held days: more than %d", MostHeldDays)
	}
	return nil
}

// setting is one of a Change: its name, whether it is said, its number if it
// is one that is said, and else its yes or no.
type setting struct {
	name   string
	said   bool
	number *int
	is     *bool
}

// settings is every setting of a Change, always in the same order.
func (c Change) settings() []setting {
	number := func(name string, n *int) setting { return setting{name: name, said: n != nil, number: n} }
	yes := func(name string, is *bool) setting { return setting{name: name, said: is != nil, is: is} }
	return []setting{
		number("forms", c.Forms),
		number("users", c.Users),
		number("messages", c.Messages),
		number("held days", c.HeldDays),
		number("emails", c.Emails),
		yes("agents", c.Agents),
		yes("twenty", c.Twenty),
		yes("freebie", c.Freebie),
		yes("own name", c.OwnName),
	}
}

// Named is each setting that c says, by the name that it is given under, as "12 forms" or "agents false".
func (c Change) Named() (all []string) {
	for _, s := range c.settings() {
		name := strings.ReplaceAll(s.name, " ", "_")
		switch {
		case s.number != nil:
			all = append(all, strconv.Itoa(*s.number)+" "+name)
		case s.is != nil:
			all = append(all, name+" "+strconv.FormatBool(*s.is))
		}
	}
	return all
}

// Without is what c says and other doesn't.
func (c Change) Without(other Change) Change {
	drop(&c.Forms, other.Forms)
	drop(&c.Users, other.Users)
	drop(&c.Messages, other.Messages)
	drop(&c.HeldDays, other.HeldDays)
	drop(&c.Emails, other.Emails)
	drop(&c.Agents, other.Agents)
	drop(&c.Twenty, other.Twenty)
	drop(&c.Freebie, other.Freebie)
	drop(&c.OwnName, other.OwnName)
	return c
}

func drop[T any](from **T, said *T) {
	if said != nil {
		*from = nil
	}
}

// Over is p with what c says in place of what p has.
func (c Change) Over(p Plan) Plan {
	take(&p.Forms, c.Forms)
	take(&p.Users, c.Users)
	take(&p.Messages, c.Messages)
	take(&p.HeldDays, c.HeldDays)
	take(&p.Emails, c.Emails)
	take(&p.Agents, c.Agents)
	take(&p.Twenty, c.Twenty)
	take(&p.Freebie, c.Freebie)
	take(&p.OwnName, c.OwnName)
	return p
}

func take[T any](to, from *T) {
	if from != nil {
		*to = *from
	}
}

// New makes a plan of a change that says everything. What is left out, or what
// Check refuses, is refused by name, all that is left out at once.
func New(name string, c Change) (Plan, error) {
	if err := c.Check(); err != nil {
		return Plan{}, err
	}
	var left []string
	for _, s := range c.settings() {
		if !s.said {
			left = append(left, s.name)
		}
	}
	if len(left) > 0 {
		return Plan{}, fmt.Errorf("%s: left out", strings.Join(left, ", "))
	}
	return c.Over(Plan{Name: name}), nil
}

// Exception is what one organization has instead of its plan's settings, up to
// the end of the UTC day LastDay is in. Without a LastDay it never holds.
type Exception struct {
	Change
	LastDay time.Time
}

// NewException makes one of a change that Check takes and of a last day; without
// either it is refused by name. What is read from where it is kept comes through
// here too, so a broken one is an error and never a silent one.
func NewException(c Change, lastDay time.Time) (Exception, error) {
	if err := c.Check(); err != nil {
		return Exception{}, err
	}
	if lastDay.IsZero() {
		return Exception{}, errors.New("last day: left out")
	}
	return Exception{Change: c, LastDay: lastDay}, nil
}

// Extra is what something that is paid beside a plan adds to it. Each number is 0 or more.
type Extra struct {
	Forms, Users, Messages, Emails int
}

// Check refuses a number below zero, and names it.
func (x Extra) Check() error {
	return Change{Forms: &x.Forms, Users: &x.Users, Messages: &x.Messages, Emails: &x.Emails}.Check()
}

// with is p with what x adds. A sum stops at the greatest number there is.
func (x Extra) with(p Plan) Plan {
	add := func(to *int, more int) { *to += min(more, math.MaxInt-*to) }
	add(&p.Forms, x.Forms)
	add(&p.Users, x.Users)
	add(&p.Messages, x.Messages)
	add(&p.Emails, x.Emails)
	return p
}

// InForce is what an organization has now: its plan with its exception. Only it
// answers, so nobody can ask the plan and forget the exception.
type InForce struct{ Plan }

// Holds says whether the exception holds at the time now.
func (e Exception) Holds(now time.Time) bool {
	year, month, day := e.LastDay.UTC().Date()
	over := time.Date(year, month, day+1, 0, 0, 0, 0, time.UTC)
	return !e.LastDay.IsZero() && now.Before(over)
}

// Effective is what holds at the time now: what the plan and the extras give together, and in
// its place each number that the exception names. The zero Exception changes nothing.
func Effective(p Plan, extras []Extra, e Exception, now time.Time) InForce {
	for _, x := range extras {
		p = x.with(p)
	}
	if !e.Holds(now) {
		return InForce{p}
	}
	return InForce{e.Over(p)}
}

// Month is the calendar month in UTC that now is in, as "2027-01": what counts
// are kept by.
func Month(now time.Time) string { return now.UTC().Format("2006-01") }

// NextMonth is when the counts start again.
func NextMonth(now time.Time) time.Time {
	year, month, _ := now.UTC().Date()
	return time.Date(year, month+1, 1, 0, 0, 0, 0, time.UTC)
}

// Limit names one limit, so that a page can say which it is.
type Limit string

const (
	Forms    Limit = "forms"
	Users    Limit = "users"
	Messages Limit = "messages"
	Held     Limit = "held" // held messages that can be read: as many as the plan has messages
	Emails   Limit = "emails"
)

// AllLimits is every Limit there is.
var AllLimits = []Limit{Forms, Users, Messages, Held, Emails}

// Usage is what an organization uses: forms and people now, messages in one month.
type Usage struct {
	Forms    int
	Users    int // with the invites that wait
	Messages int // accepted, with the sign-ups to waitlists
	// Held is this month's held messages that came within the allowance.
	// Deleting one never lowers it (ORG-R14, E8).
	Held int
	// Emails is how many of this month are counted.
	Emails int
}

// Room is how one limit and what is used of it stand to each other. The zero
// Room has room for nothing.
type Room struct {
	Limit     Limit
	Used, Of  int
	unlimited bool // only NoLimits sets it. Of says nothing then
}

// Room is the answer for one limit. A limit it does not know has no room.
func (p InForce) Room(l Limit, u Usage) Room {
	switch l {
	case Forms:
		return Room{Limit: l, Used: u.Forms, Of: p.Forms}
	case Users:
		return Room{Limit: l, Used: u.Users, Of: p.Users}
	case Messages:
		return Room{Limit: l, Used: u.Messages, Of: p.Messages}
	case Held:
		return Room{Limit: l, Used: u.Held, Of: p.Messages}
	case Emails:
		return Room{Limit: l, Used: u.Emails, Of: p.Emails}
	default:
		return Room{Limit: l}
	}
}

// Full says that nothing more fits: no other form or person may be added, the
// next message waits, the next held one can't be read.
func (r Room) Full() bool { return !r.unlimited && r.Used >= r.Of }

// Near says that four fifths or more are used. A limit of 0 is never near.
func (r Room) Near() bool {
	// Of-Of/5 is four fifths of Of, rounded up, and no number is too big for it.
	return !r.unlimited && r.Of > 0 && r.Used >= r.Of-r.Of/5
}

// HiddenWhy is why the text and the sender of a held message are kept back, as a person
// and an agent are told.
const HiddenWhy = `It was kept this way to stay within your plan. "Not spam" moves it to the inbox ` +
	`if a place is left this month. If not, it waits.`

// FullError is why one more can't be made: there is no room for it.
type FullError struct{ Room Room }

func (e *FullError) Error() string {
	return fmt.Sprintf("the limit of %s is reached: %d of %d", e.Room.Limit, e.Room.Used, e.Room.Of)
}

// Fits is how many of n more there is room for.
func (r Room) Fits(n int) int {
	switch {
	case n <= 0:
		return 0
	case r.unlimited:
		return n
	case r.Full():
		return 0
	}
	return min(n, r.Of-r.Used)
}

// NoLimits answers in a self-hosted install, where there is no plan to ask.
type NoLimits struct{}

// Has is yes for every feature.
func (NoLimits) Has(f Feature) bool { return true }

// Room has no limit, whatever is used.
func (NoLimits) Room(l Limit, u Usage) Room {
	return Room{Limit: l, Used: InForce{}.Room(l, u).Used, unlimited: true}
}
