package store

import (
	"fmt"

	"github.com/barancezayirli/formward/internal/dbconn"
)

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
func (s *Store) RunsOf(submissionID string) ([]RunNow, error) {
	runs, err := s.Runs(submissionID)
	if err != nil {
		return nil, err
	}
	type step struct {
		id string
		on bool
	}
	steps, err := dbconn.All(s.conn(), func(row dbconn.RowScanner) (one step, err error) {
		return one, row.Scan(&one.id, &one.on)
	}, "SELECT id, is_on FROM steps WHERE id IN (SELECT step_id FROM runs WHERE submission_id = ?)", submissionID)
	if err != nil {
		return nil, fmt.Errorf("the steps of its runs: %w", err)
	}
	on := map[string]bool{}
	for _, one := range steps {
		on[one.id] = one.on
	}
	all := make([]RunNow, 0, len(runs))
	for _, one := range runs {
		// Until somebody sends the email of a freebie (T42), its run is left out as one that
		// nobody does, which is no news of the message.
		if one.StepID == string(StepFreebie) && one.State == RunIsOut && one.Why == WhyNobodyDoes {
			continue
		}
		now := RunNow{Run: one}
		switch is, there := on[one.StepID]; {
		case one.StepID == string(StepFreebie): // it is of no step that could be off or gone
		case !there:
			now.Step = StepIsGone
		case !is:
			now.Step = StepIsOff
		}
		all = append(all, now)
	}
	return all, nil
}
