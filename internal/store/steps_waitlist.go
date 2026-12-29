package store

import (
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/barancezayirli/formward/internal/dbconn"
)

// What the data file does for the step "Add to a waitlist".

// mostNamed is how many forms the question before a waitlist is deleted names at most.
const mostNamed = 100

// FormsOfWaitlist is the names of the forms that have a step for a waitlist, on or off, each
// once, by name.
func (s *Store) FormsOfWaitlist(waitlistID string) ([]string, error) {
	names, err := dbconn.All(s.conn(), func(row dbconn.RowScanner) (name string, err error) {
		return name, row.Scan(&name)
	}, "SELECT name FROM forms WHERE id IN (SELECT form_id FROM steps WHERE kind = ? AND target = ?) "+
		"ORDER BY name, id LIMIT ?", StepWaitlist, waitlistID, mostNamed)
	if err != nil {
		return nil, fmt.Errorf("forms of a waitlist: %w", err)
	}
	return names, nil
}

// joinedBy is the run whose step put a person on a waitlist, by the id of their line, which
// is the id of the run and then that of the list.
func joinedBy(entryID, waitlistID string) (runID string, ok bool) {
	runID, ok = strings.CutSuffix(entryID, "."+waitlistID)
	return runID, ok && runID != ""
}

// EntryByRun is the id of the line that the step of a run makes on a waitlist, so that a later
// try knows it again, and so does the removal of it.
func EntryByRun(runID, waitlistID string) string { return runID + "." + waitlistID }

// takenOff ends the run that put somebody on a waitlist, where it is not done: the owner
// removes them, and no later try puts them back.
func takenOff(tx *sql.Tx, entryID, waitlistID string, now time.Time) error {
	runID, ok := joinedBy(entryID, waitlistID)
	if !ok {
		return nil
	}
	_, err := tx.Exec("UPDATE runs SET state = ?, why = ?, said = '', ended_at = ?, claimed_until = '' "+
		"WHERE id = ? AND kind = ? AND state IN (?, ?)",
		RunIsOut, WhyTakenOff, dbconn.Timestamp(now), runID, StepWaitlist, RunWaits, RunFails)
	return err
}
