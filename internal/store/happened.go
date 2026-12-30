package store

import (
	"fmt"
	"time"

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
	// TagGone says that a tag made it and its message has that tag no more, so that it can't be
	// tried (canBeAgain).
	TagGone bool
}

// RunsOf is what each step did of a message, in the order of the list as it was, for whoever
// reads the message.
func (s *Store) RunsOf(submissionID string) ([]RunNow, error) {
	runs, err := s.Runs(submissionID)
	if err != nil {
		return nil, err
	}
	// What its step is now, and whether the run's person was taken off a waitlist since.
	type now struct {
		id                      string
		there, on, off, tagGone bool
	}
	found, err := dbconn.All(s.conn(), func(row dbconn.RowScanner) (one now, err error) {
		return one, row.Scan(&one.id, &one.there, &one.on, &one.off, &one.tagGone)
	}, "SELECT r.id, s.id IS NOT NULL, COALESCE("+stepOn+", 0), "+runIsTakenOff+
		", NOT EXISTS (SELECT 1 FROM runs WHERE runs.id = r.id AND "+tagThere+")"+
		" FROM runs r LEFT JOIN steps s ON s.id = r.step_id WHERE r.submission_id = ?", submissionID)
	if err != nil {
		return nil, fmt.Errorf("the steps of its runs: %w", err)
	}
	of := map[string]now{}
	for _, one := range found {
		of[one.id] = one
	}
	all := make([]RunNow, 0, len(runs))
	for _, one := range runs {
		n := RunNow{Run: one, TagGone: of[one.ID].tagGone}
		switch is := of[one.ID]; {
		case one.StepID == string(StepFreebie): // it is of no step that could be off or gone
		case !is.there:
			n.Step = StepIsGone
		case !is.on:
			n.Step = StepIsOff
		}
		// Whatever became of it since, it ends as this, but where it had been done.
		if of[one.ID].off && n.State != RunIsDone {
			n.State, n.Why, n.Said, n.ClaimedUntil = RunIsOut, WhyTakenOff, "", time.Time{}
		}
		all = append(all, n)
	}
	return all, nil
}
