package store

import (
	"database/sql"
	"fmt"
	"strings"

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

// EntryByRun is the id of the line that the step of a run makes on a waitlist, so that a later
// try knows it again, and so does whoever takes it off.
func EntryByRun(runID, waitlistID string) string { return runID + "." + waitlistID }

// noteTakenOff notes, of the lines of a waitlist that where picks and that a step made, that
// the person of each run was taken off. It is part of the write that takes the lines away, and
// every write that does so calls it, whatever state the run is in.
func noteTakenOff(tx *sql.Tx, where string, args ...any) error {
	_, err := tx.Exec("INSERT OR IGNORE INTO runs_taken_off (run_id, waitlist_id) "+
		"SELECT r.id, e.waitlist_id FROM waitlist_entries e JOIN runs r "+
		"ON r.id = substr(e.id, 1, length(e.id) - length(e.waitlist_id) - 1) AND e.id = r.id || '.' || e.waitlist_id "+
		"WHERE "+where, args...)
	if err != nil {
		return fmt.Errorf("that a step's person was taken off: %w", err)
	}
	return nil
}

// takenOffBefore says whether the person was taken off, that the step of a run made this line
// for.
func takenOffBefore(tx *sql.Tx, e WaitlistEntry) (off bool, err error) {
	runID, ok := strings.CutSuffix(e.ID, "."+e.WaitlistID)
	if !ok {
		return false, nil
	}
	err = tx.QueryRow("SELECT EXISTS (SELECT 1 FROM runs_taken_off WHERE run_id = ? AND waitlist_id = ?)",
		runID, e.WaitlistID).Scan(&off)
	if err != nil {
		return false, fmt.Errorf("whether they were taken off: %w", err)
	}
	return off, nil
}

// runIsTakenOff is true of a run, "r", whose person was taken off the list that its step is
// for, or was for where the step is gone. It says so only while that list exists: of one that
// was deleted the step says that it is gone. TakeEntry asks the note whatever is there.
const runIsTakenOff = "EXISTS (SELECT 1 FROM runs_taken_off t WHERE t.run_id = r.id " +
	"AND EXISTS (SELECT 1 FROM waitlists w WHERE w.id = t.waitlist_id) " +
	"AND NOT EXISTS (SELECT 1 FROM steps p WHERE p.id = r.step_id AND p.target <> t.waitlist_id))"
