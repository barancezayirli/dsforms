package store

// StepNow is what became of the step of a run since the message was let in.
type StepNow string

const (
	StepIsOn   StepNow = "" // also where it was moved, or says something else now
	StepIsOff  StepNow = "off"
	StepIsGone StepNow = "removed"
)

// RunNow is a run beside what became of its step. The rest is as it was, and Target is empty.
type RunNow struct {
	Run
	Step StepNow
}

// RunsOf is what each step did of a message, in the order of the list as it was, for whoever
// reads the message.
func (s *Store) RunsOf(submissionID string) ([]RunNow, error) { panic("todo") }
