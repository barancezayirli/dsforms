package handler

import (
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/store"
)

// Limits is what an organization may do now. Every handler that lets something in, gives it
// back or has it made asks here, at each request, and so does an agent's tool
// (mcpserver.Limits). Whoever makes the program says which it is: a handler without one is
// broken, and never without limits.
type Limits interface {
	// Allowance is what holds for a message or a sign-up that comes in now, or is given back.
	// Where that can't be read it is the zero one: it takes nothing in and loses nothing.
	Allowance() store.Allowance
	// Now is the moment by the clock that the plan is read by: the one that claims of what
	// is to be sent go by.
	Now() time.Time
	// Counted is told after a message or a sign-up was stored or given back, so that what
	// was counted is copied to whoever else needs it. It holds up nobody.
	Counted()
	// HeldDays is for how many days a message that is held now is kept, where usual is
	// what an install keeps it. known is false where that can't be read.
	HeldDays(usual int) (days int, known bool)
	// Make has write make a form, or a waitlist, with this id, once it has its place.
	// Where the plan has no room for it write is not asked, and the error is a
	// *plan.FullError. An error of write gives the place back.
	Make(waitlist bool, id string, write func() error) error
	// Delete has remove delete the form or waitlist with this id, and then gives its
	// place back. Its error is remove's alone.
	Delete(id string, remove func() error) error
}

// FirstMessages is a Limits that is told of each message that was let in, by its id. It is
// asked for of Limits, and where they have none nothing is told: an install has none.
type FirstMessages interface {
	Arrived(submissionID string)
}

// NoLimits is an install's: nothing waits, nothing is hidden, and all that is asked for is made.
type NoLimits struct{}

// Allowance has no limit.
func (NoLimits) Allowance() store.Allowance { return store.NoLimit() }

// Now is the computer's clock.
func (NoLimits) Now() time.Time { return time.Now() }

// Counted copies nothing: nobody else needs an install's counts.
func (NoLimits) Counted() {}

// HeldDays is what an install keeps them.
func (NoLimits) HeldDays(usual int) (int, bool) { return usual, true }

// Make makes it.
func (NoLimits) Make(_ bool, _ string, write func() error) error { return write() }

// Delete deletes it.
func (NoLimits) Delete(_ string, remove func() error) error { return remove() }

const (
	// waitingNotice is the kind of the notice that says something waits.
	waitingNotice = "waits"
	// clockIcon marks it: it is not done, so it has no tick.
	clockIcon = "clock"
)

// whatWaits asks what waits, on the hosted service alone: nothing does on an install.
func (b *Base) whatWaits(ask func(access.FormScope) ([]store.WaitingDay, error), of access.FormScope) ([]store.WaitingDay, error) {
	if !b.Hosted {
		return nil, nil
	}
	return ask(of)
}

// waitingOf is how many of days wait for one form, or for one waitlist: the other id is "".
func waitingOf(days []store.WaitingDay, formID, waitlistID string) (n int) {
	for _, day := range days {
		if day.FormID == formID && day.WaitlistID == waitlistID {
			n += day.Count
		}
	}
	return n
}

// waitingFor are the days of one form, or of one waitlist: the other id is "".
func waitingFor(days []store.WaitingDay, formID, waitlistID string) (its []store.WaitingDay) {
	for _, day := range days {
		if day.FormID == formID && day.WaitlistID == waitlistID {
			its = append(its, day)
		}
	}
	return its
}
