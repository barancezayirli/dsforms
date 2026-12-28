package store

import "time"

// RunState is where a run is.
type RunState string

const (
	RunWaits  RunState = "waits" // also while it is under way
	RunIsDone RunState = "done"
	RunFails  RunState = "failed"
	RunIsOut  RunState = "left_out"
)

// Why is in one word why a run failed or was left out.
type Why string

const (
	WhySpam       Why = "spam"        // its message was marked as spam; "Not spam" has it wait again
	WhyOff        Why = "off"         // its step was switched off
	WhyRemoved    Why = "removed"     // its step was removed
	WhyPlan       Why = "plan"        // the plan has none of it
	WhyUsedUp     Why = "used_up"     // the emails of the month are used up
	WhyNotAgreed  Why = "not_agreed"  // the address has not said yes
	WhyNoServer   Why = "no_server"   // an install without a mail server
	WhyTries      Why = "tries"       // each try failed
	WhyRefused    Why = "refused"     // no try will change the answer
	WhyOld        Why = "old"         // of a message from before the update, more than a day old
	WhyCopy       Why = "copy"        // it waited in a copy that was put back
	WhyNobodyDoes Why = "nobody_does" // nobody here does a step of this kind
)

// Run is one step of one message. Kind and Place are as they were when the message was let in.
type Run struct {
	ID           string
	SubmissionID string
	StepID       string
	Kind         StepKind
	Place        int
	State        RunState
	Why          Why
	Tries        int       // that were begun
	NotBefore    time.Time // when it is tried again
	ClaimedUntil time.Time // zero while nobody is at it
	Said         string    // what came of it, in one short sentence
	At           time.Time // when it ended
	// Target is what the step says now. Only ClaimRun fills it, and Kind with what the step
	// is now.
	Target string
}

const (
	// ClaimedFor is how long a run is one worker's alone.
	ClaimedFor = 10 * time.Minute
	// RunTries is how often a run is tried by itself.
	RunTries = 5
)

// Runs is what each step did of a message, in the order of the list as it was.
func (s *Store) Runs(submissionID string) ([]Run, error) { panic("todo") }

// DueRuns is a Piece of the runs that are to be done at a moment, those after the row after in
// the order they were written, and the row of the last. One whose claim ended is among them.
func (s *Store) DueRuns(now time.Time, after int) (runs []Run, last int, err error) { panic("todo") }

// NextRun is when the next of the runs that wait is to be tried, which may be over, or when the
// claim on it ends. waits is false when there is none.
func (s *Store) NextRun() (at time.Time, waits bool, err error) { panic("todo") }

// ClaimRun has one worker do a run that is due, and counts the try. It gives the run with what
// its step says now, and the message. mine is false where another has it, it is not due, or it
// was left out right here since its step is off or gone.
func (s *Store) ClaimRun(id string, now time.Time) (run Run, sub Submission, mine bool, err error) {
	panic("todo")
}

// RunDone notes that a claimed run worked, whatever became of its message.
func (s *Store) RunDone(id, said string, now time.Time) error { panic("todo") }

// RunFailed notes that a claimed run failed. again is when it is tried once more; zero is never.
// Of a message that was marked as spam meanwhile it is left out.
func (s *Store) RunFailed(id string, why Why, said string, now, again time.Time) error {
	panic("todo")
}

// RunLeftOut notes that a claimed run is not done, for good.
func (s *Store) RunLeftOut(id string, why Why, said string, now time.Time) error { panic("todo") }

// RunPutBack gives a claim back: nothing was tried, and the try of the claim is not counted.
func (s *Store) RunPutBack(id string, notBefore time.Time) error { panic("todo") }

// AgainRun has a run that failed tried once more, and no other. mine is false where it did not
// fail, or somebody else asked first.
func (s *Store) AgainRun(id string, now time.Time) (mine bool, err error) { panic("todo") }
