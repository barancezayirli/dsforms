// Package steps does what happens after a submit: the runs that the store has written down.
package steps

import (
	"context"
	"time"

	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/underway"
)

// Is is how a try ended.
type Is int

const (
	Failed  Is = iota // it is tried again, up to five times
	Done              // it worked, or it may have, which nobody can find out
	Refused           // no try will change the answer
	LeftOut           // it is not done here, now or later
	NotYet            // nothing was tried: not again before NotBefore, or before the next look
)

// Outcome is what came of one try.
type Outcome struct {
	Is        Is
	Why       store.Why // of one that was left out
	Said      string    // one short sentence
	NotBefore time.Time // of Failed and NotYet, where the other side named a time
}

// Message is what a step is done with.
type Message struct {
	Form store.Form
	store.Submission
}

// Doer does the steps of one kind. ctx ends when its own time is up, and at a stop.
type Doer interface {
	Do(ctx context.Context, run store.Run, m Message) Outcome
}

// Data is what a Runner needs of the data.
type Data interface {
	GetForm(id string) (store.Form, error)
	Runs(submissionID string) ([]store.Run, error)
	DueRuns(now time.Time, after int) ([]store.Run, int, error)
	ClaimRun(id string, now time.Time) (store.Run, store.Submission, bool, error)
	RunDone(id, said string, now time.Time) error
	RunFailed(id string, why store.Why, said string, now, again time.Time) error
	RunLeftOut(id string, why store.Why, said string, now time.Time) error
	RunPutBack(id string, notBefore time.Time) error
}

// Runner does the runs of one data file.
type Runner struct {
	Do   map[string]Doer // by store.StepKind
	Data Data
	Work *underway.Work
	Now  func() time.Time // nil is time.Now
	// Until ends every try that is under way, and none begins after: the program has to end.
	// What it cut off was no try. nil ends none.
	Until context.Context

	// Hosted: of what broke the log has no words of a stranger.
	Hosted bool
}

// Message begins what a message that was just let in still waits for, and returns at once.
func (r *Runner) Message(id string) { panic("todo") }

// Due begins every run that is to be done at a moment, and returns at once. The error is of
// the data.
func (r *Runner) Due(now time.Time) error { panic("todo") }
