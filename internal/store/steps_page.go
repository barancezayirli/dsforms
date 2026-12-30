package store

import (
	"database/sql"
	"slices"
	"time"

	"github.com/barancezayirli/formward/internal/dbconn"
	"github.com/barancezayirli/formward/internal/tags"
)

// What the pages of a list of steps press, each a change of its own to the list as it is now,
// and which of its steps fail. ErrNotFound says that there is no step with the id.

// changeStep writes one change of the step with this id.
func (s *Store) changeStep(what, id string, change func(tx *sql.Tx, form string) error) error {
	return s.write(what, func(tx *sql.Tx) error {
		form, err := formOfStep(tx, id)
		if err != nil {
			return err
		}
		if err := change(tx, form); err != nil {
			return err
		}
		return noteForBefore(tx, form)
	})
}

// SwitchOnStep switches a step on. One that waits for a person it does not (ErrStepWaits).
func (s *Store) SwitchOnStep(id string) error {
	return s.changeStep("switch step on", id, func(tx *sql.Tx, _ string) error {
		var waits bool
		if err := tx.QueryRow("SELECT waits FROM steps WHERE id = ?", id).Scan(&waits); err != nil {
			return err
		}
		if waits {
			return ErrStepWaits
		}
		_, err := tx.Exec("UPDATE steps SET is_on = (only_tag = ''), on_for_tag = CASE only_tag WHEN '' THEN on_for_tag ELSE 1 END WHERE id = ?", id)
		return err
	})
}

// SwitchOffStep switches a step off. What waited of it is left out for good.
func (s *Store) SwitchOffStep(id string) error {
	return s.changeStep("switch step off", id, func(tx *sql.Tx, _ string) error {
		if _, err := tx.Exec("UPDATE steps SET is_on = 0, on_for_tag = CASE only_tag WHEN '' THEN on_for_tag ELSE 0 END WHERE id = ?", id); err != nil {
			return err
		}
		return leaveOutOfStep(tx, id, WhyOff, time.Now())
	})
}

// ChangeStep is a person who saves the page of a step: where it goes, what goes where, and for
// which messages it runs, in one write. An OnlyTag of "" is every message. Its kind, its place,
// whether it is on and who added it stay. ErrStepWaits is said of one that waits, ErrPageForTag of
// a page for a tag, a tags.Refusal of what is no tag, and ErrNotFound where there is no such step.
//
// Another tag is a new rule: what waits by the one before is left out, and it runs for no message
// from before now. What waits of a step for every message still goes out, whatever tag the step
// gets, and so does what waits as a step for a tag becomes one for every message.
func (s *Store) ChangeStep(one Step) error {
	return s.changeStep("save step", one.ID, func(tx *sql.Tx, _ string) error {
		was, err := scanStep(tx.QueryRow("SELECT "+stepColumns+" FROM steps WHERE id = ?", one.ID))
		switch {
		case err != nil:
			return err
		case was.Waits:
			return ErrStepWaits
		}
		tag := ""
		if one.OnlyTag != "" {
			clean, err := tags.Clean(one.OnlyTag)
			if err != nil {
				return err
			}
			if was.Kind == StepPage {
				return ErrPageForTag
			}
			tag = clean.Key
		}
		// What goes where is of a step to Twenty, which has no address.
		target, fields := kept(was.Kind, one.Target), was.Fields
		if was.Kind == StepTwenty {
			target, fields = was.Target, one.Fields
		}
		if _, err := tx.Exec("UPDATE steps SET target = ?, fields = ? WHERE id = ?", target, fields.column(), one.ID); err != nil {
			return err
		}
		if tag == was.OnlyTag {
			return nil
		}
		now := time.Now()
		if tag == "" {
			if err := oweRuns(tx, one.ID, was.OnlyTag); err != nil {
				return err
			}
		}
		if was.OnlyTag != "" && tag != "" {
			if err := leaveOutOfStep(tx, one.ID, WhyOtherTag, now); err != nil {
				return err
			}
		}
		// For every message since it was for a tag, on_for_tag says that added_at holds (addRuns).
		_, err = tx.Exec("UPDATE steps SET only_tag = ?, added_at = ?, is_on = ?, on_for_tag = ? WHERE id = ?",
			tag, dbconn.Timestamp(now), was.On && tag == "", was.On || tag == "", one.ID)
		return err
	})
}

// ShiftStep moves a step by places within its list, down where by is above 0, and leaves it at
// the end that it has reached.
func (s *Store) ShiftStep(id string, by int) error {
	return s.changeStep("move step", id, func(tx *sql.Tx, form string) error {
		all, err := stepsOf(tx, form)
		if err != nil {
			return err
		}
		at := slices.IndexFunc(all, func(o Step) bool { return o.ID == id })
		to := max(0, min(at+by, len(all)-1))
		moved := all[at]
		return number(tx, slices.Insert(slices.Delete(all, at, at+1), to, moved))
	})
}

// leaveOutOfStep has what waits of a step left out, for why: it is switched off, or it is another
// rule now (WhyOtherTag). A run that somebody is at says what came of it, and is marked so that it
// is not tried once more. The mark of another tag stays, whatever becomes of the step after it.
// Another tag is another rule for the runs that a tag made alone: what is owed for every message
// waits on.
func leaveOutOfStep(tx *sql.Tx, step string, why Why, now time.Time) error {
	at, far := moment(now)
	of := "step_id = ?"
	if why == WhyOtherTag {
		of += " AND for_tag = 1"
	}
	ids, err := dbconn.All(tx, func(row dbconn.RowScanner) (id string, err error) { return id, row.Scan(&id) },
		"SELECT id FROM runs WHERE "+of+" AND state = 'waits' AND why <> ? AND "+unclaimed, step, WhyOtherTag, at, far)
	if err != nil {
		return err
	}
	for _, id := range ids {
		if err := endOut(tx, id, why, now); err != nil {
			return err
		}
	}
	_, err = tx.Exec("UPDATE runs SET why = ? WHERE "+of+" AND state = 'waits' AND why <> ?", why, step, WhyOtherTag)
	if err != nil || why != WhyOtherTag {
		return err
	}
	// Nor does "Not spam" have one wait again that was left out or not sent before.
	_, err = tx.Exec("UPDATE runs SET why = ?, said = ? WHERE "+of+" AND (state = 'left_out' AND why = ? OR state = 'failed' AND why = ?)",
		why, stepSaid[why], step, WhySpam, WhyOld)
	return err
}

// oweRuns is for a step that was for the tag of key and is for every message now: what a tag made
// for it, and whose message has that tag, is owed from now on. Where the message has it no more,
// that was the old rule's, and nothing has it go out: not "Not spam", and not "Try again".
func oweRuns(tx *sql.Tx, step, key string) error {
	const has = "EXISTS (SELECT 1 FROM tags WHERE tags.submission_id = runs.submission_id AND tags.key = ?)"
	// One that somebody is at waits on, marked (leaveOutOfStep).
	if _, err := tx.Exec("UPDATE runs SET state = CASE state WHEN 'waits' THEN state ELSE 'left_out' END, why = ?, said = ? "+
		"WHERE step_id = ? AND for_tag = 1 AND (state IN ('waits', 'failed') OR state = 'left_out' AND why = ?) AND NOT "+has,
		WhyOtherTag, stepSaid[WhyOtherTag], step, WhySpam, key); err != nil {
		return err
	}
	_, err := tx.Exec("UPDATE runs SET for_tag = 0 WHERE step_id = ? AND why <> ? AND "+has, step, WhyOtherTag, key)
	return err
}

// Failing says of each step of a form whose newest run that ended has failed how many have
// failed since the last one that worked, and can be tried again once the step is on.
func (s *Store) Failing(formID string) (map[string]int, error) {
	type failed struct {
		step  string
		count int
	}
	all, err := dbconn.All(s.conn(), func(row dbconn.RowScanner) (f failed, err error) { return f, row.Scan(&f.step, &f.count) },
		"SELECT r.step_id, COUNT(*) FROM runs r JOIN submissions m ON m.id = r.submission_id "+
			"WHERE r.step_id IN (SELECT id FROM steps WHERE form_id = ?) "+
			"AND EXISTS (SELECT 1 FROM runs WHERE runs.id = r.id AND "+failedAsItWas+") "+
			"AND NOT "+runIsTakenOff+" "+
			// A time has no parts of a second: of two that ended in one, the newer message is newer.
			"AND NOT EXISTS (SELECT 1 FROM runs d JOIN submissions n ON n.id = d.submission_id "+
			"WHERE d.step_id = r.step_id AND d.state = 'done' AND d.ended_at >= r.ended_at "+
			"AND (d.ended_at, n.created_at, n.rowid) > (r.ended_at, m.created_at, m.rowid)) "+
			"GROUP BY r.step_id", formID, stateInbox)
	if err != nil {
		return nil, err
	}
	out := make(map[string]int, len(all))
	for _, f := range all {
		out[f.step] = f.count
	}
	return out, nil
}
