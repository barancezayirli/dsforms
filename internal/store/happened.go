package store

import "fmt"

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
	rows, err := s.conn().Query("SELECT id, is_on FROM steps WHERE id IN (SELECT step_id FROM runs WHERE submission_id = ?)", submissionID)
	if err != nil {
		return nil, fmt.Errorf("the steps of its runs: %w", err)
	}
	defer rows.Close()
	on := map[string]bool{}
	for rows.Next() {
		var id string
		var is bool
		if err := rows.Scan(&id, &is); err != nil {
			return nil, fmt.Errorf("the steps of its runs: %w", err)
		}
		on[id] = is
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("the steps of its runs: %w", err)
	}
	all := make([]RunNow, 0, len(runs))
	for _, one := range runs {
		now := RunNow{Run: one}
		switch is, there := on[one.StepID]; {
		case !there:
			now.Step = StepIsGone
		case !is:
			now.Step = StepIsOff
		}
		all = append(all, now)
	}
	return all, nil
}
