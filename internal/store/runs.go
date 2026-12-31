package store

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/barancezayirli/formward/internal/dbconn"
	"github.com/barancezayirli/formward/internal/sender"
)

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
	WhySaidNo     Why = "said_no"     // the address ended these emails itself
	WhyNoServer   Why = "no_server"   // an install without a mail server
	WhyTries      Why = "tries"       // each try failed
	WhyWaited     Why = "waited"      // its organization was suspended past its last try; asked again, it has them all
	WhyPutOff     Why = "put_off"     // the other program asked for a pause; see RunFailed
	WhyRefused    Why = "refused"     // no try will change the answer
	WhyOld        Why = "old"         // of a message from before the update, more than a day old
	WhyCopy       Why = "copy"        // it waited in a copy that was put back
	WhyNobodyDoes Why = "nobody_does" // nobody here does a step of this kind
	WhyDay        Why = "day"         // the address has had its emails of the day
	WhyHasIt      Why = "has_it"      // the address has the freebie by another message
	WhyGone       Why = "gone"        // what was to be given is given no more
	WhyNoAddress  Why = "no_address"  // there is no address that it can be sent to, or that a waitlist takes
	WhyLeft       Why = "left"        // they left the waitlist
	WhyTakenOff   Why = "taken_off"   // the owner removed them from the waitlist
	WhyUntagged   Why = "untagged"    // the tag it was for was taken off its message; the tag has it wait again
	WhyOtherTag   Why = "other_tag"   // its step got another tag; nothing has it wait again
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
	// PutOff is when the other program first asked for a pause over it, zero where it has not,
	// or a try has failed since.
	PutOff time.Time
	// Target is what the step says now. Only ClaimRun fills it, and Kind with what the step
	// is now.
	Target string
}

// NotAsked is why as RunFailed takes it of a try that asked nobody: the try of the claim is given back with it.
func (w Why) NotAsked() Why { return notAsked + w }

// read is why without that mark, and whether somebody was asked.
func (w Why) read() (why Why, asked bool) {
	rest, not := strings.CutPrefix(string(w), notAsked)
	return Why(rest), !not
}

const notAsked = "-"

const (
	// ClaimedFor is how long a run is one worker's alone.
	ClaimedFor = 10 * time.Minute
	// RunTries is how often a run is tried by itself.
	RunTries = sender.RunTries
	// CutOff is said of a run whose last try ended without anybody saying what came of it.
	CutOff = "It was cut off, so it may have arrived"
	// FarAhead is how far ahead of a clock a time of a run can rightly be. One that is farther
	// off was written by a clock that was wrong, and puts nothing off.
	FarAhead = dbconn.FarAhead
	// pauseRow is how late after a pause a try may come and be of the same row of pauses
	// (RunFailed). Later than that, nobody was asking: the program was off.
	pauseRow = 15 * time.Minute
)

// Due says whether a run that waits is to be tried at a moment: its time has come and nobody
// is at it. ClaimRun asks the same of the database.
func (r Run) Due(now time.Time) bool {
	return !dbconn.PutOff(r.NotBefore, now) && !r.Claimed(now)
}

// Claimed says that somebody is at a run at a moment: a claim that ran out is nobody's, and so is one of a
// clock that was wrong.
func (r Run) Claimed(now time.Time) bool { return dbconn.PutOff(r.ClaimedUntil, now) }

// The statements about the moment at which a run is. Their marks are bound to ago and far: the
// moment, and the farthest that a right clock can have named.
var (
	unclaimed = dbconn.Unclaimed("claimed_until")
	dueNow    = "(not_before <= ? OR not_before > ?) AND " + unclaimed
)

const runColumns = "id, submission_id, step_id, kind, place, state, why, tries, not_before, claimed_until, said, ended_at"

func scanRun(row dbconn.RowScanner, extra ...any) (Run, error) {
	var r Run
	err := row.Scan(append([]any{&r.ID, &r.SubmissionID, &r.StepID, (*text)(&r.Kind), &r.Place, (*text)(&r.State), (*text)(&r.Why),
		&r.Tries, (*when)(&r.NotBefore), (*when)(&r.ClaimedUntil), (*text)(&r.Said), (*when)(&r.At)}, extra...)...)
	// Of one that waits and was put off, that column holds since when (RunFailed).
	if r.State == RunWaits && r.Why == WhyPutOff {
		r.PutOff, r.At = r.At, time.Time{}
	}
	return r, err
}

// text is a column that holds a text and nothing else: the driver would take bytes as one.
type text string

func (t *text) Scan(src any) error {
	s, ok := src.(string)
	if !ok {
		return fmt.Errorf("a %T, not a text", src)
	}
	*t = text(s)
	return nil
}

// when is a date column that holds a date or nothing.
type when time.Time

func (w *when) Scan(src any) error {
	t := dbconn.TimeValue(src)
	if t.IsZero() && src != nil && src != "" {
		return fmt.Errorf("a %T that is no date", src)
	}
	*w = when(t)
	return nil
}

// moment is now and the farthest time a right clock names, as the statements take them.
func moment(now time.Time) (at, far string) { return dbconn.Moment(now) }

// stamp is a time as it is stored, "" for none.
func stamp(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return dbconn.Timestamp(t)
}

// Runs is what each step did of a message, in the order of the list as it was.
func (s *Store) Runs(submissionID string) ([]Run, error) {
	all, err := runsOf(s.conn(), submissionID)
	if err != nil {
		return nil, fmt.Errorf("runs: %w", err)
	}
	return all, nil
}

func runsOf(q dbconn.Querier, submissionID string) ([]Run, error) {
	return dbconn.All(q, func(row dbconn.RowScanner) (Run, error) { return scanRun(row) },
		"SELECT "+runColumns+" FROM runs WHERE submission_id = ? ORDER BY place, rowid", submissionID)
}

// DueRuns is a Piece of the runs that are to be done at a moment, those after the row after in
// the order they were written, and the row of the last. One whose claim ended is among them.
func (s *Store) DueRuns(now time.Time, after int) (runs []Run, last int, err error) {
	at, far := moment(now)
	last = after
	runs, err = dbconn.All(s.conn(), func(row dbconn.RowScanner) (Run, error) { return scanRun(row, &last) },
		// By the index of those that wait: the others are all that was ever done.
		"SELECT "+runColumns+", rowid FROM runs INDEXED BY idx_runs_waiting WHERE state = 'waits' AND rowid > ? AND "+
			dueNow+" ORDER BY rowid LIMIT ?", after, at, far, at, far, Piece)
	if err != nil {
		return nil, after, fmt.Errorf("due runs: %w", err)
	}
	return runs, last, nil
}

// NextRun is when the next of the runs that wait is to be tried, which may be over, or when the
// claim on it ends. A confirmation of a sign-up that is owed and was never tried counts as such a
// run; one that failed is the night's. waits is false when there is none.
func (s *Store) NextRun() (at time.Time, waits bool, err error) {
	var next sql.NullString
	err = s.conn().QueryRow("SELECT MIN(at) FROM (SELECT max(not_before, claimed_until) AS at FROM runs INDEXED BY idx_runs_waiting WHERE state = 'waits'" +
		" UNION ALL SELECT sending_until FROM waitlist_entries WHERE " + entryOwed + " AND send_tries = 0)").Scan(&next)
	if err != nil {
		return time.Time{}, false, fmt.Errorf("next run: %w", err)
	}
	return dbconn.TimeValue(next.String), next.Valid, nil
}

// ClaimRun has one worker do a run that is due, and counts the try. It gives the run with what
// its step says now, and the message. mine is false where another has it, it is not due, or it
// was left out right here since its step is off or gone.
func (s *Store) ClaimRun(id string, now time.Time) (run Run, sub Submission, mine bool, err error) {
	at, far := moment(now)
	err = s.write("claim run", func(tx *sql.Tx) error {
		r, err := scanRun(tx.QueryRow("SELECT "+runColumns+" FROM runs WHERE id = ? AND state = 'waits' AND "+dueNow,
			id, at, far, at, far))
		if errors.Is(err, ErrNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		m, err := scanHeld(tx.QueryRow("SELECT "+heldColumns+" FROM submissions WHERE id = ? AND "+arrived, r.SubmissionID))
		if errors.Is(err, ErrNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		// A claim that ended is that of a worker that did not live to say what came of it.
		spent := !r.ClaimedUntil.IsZero() && r.Tries >= RunTries
		// Its step was off or another, or its tag gone, while somebody was at it, and may be as
		// before since. Without its tag, the last try is the last all the same.
		if r.Why == WhyOff || r.Why == WhyRemoved || r.Why == WhyOtherTag || r.Why == WhyUntagged && !spent {
			return endOut(tx, id, r.Why, now)
		}
		if spent {
			return endRun(tx, id, RunFails, WhyTries, CutOff, now)
		}
		if m.IsHeld {
			return endRun(tx, id, RunIsOut, WhySpam, "", now)
		}
		kind, on, target := r.Kind, true, ""
		// The email of a freebie is of no step.
		if r.StepID != string(StepFreebie) {
			err = tx.QueryRow("SELECT kind, "+stepOn+", target FROM steps WHERE id = ?", r.StepID).Scan(&kind, &on, &target)
		}
		switch {
		case errors.Is(err, ErrNotFound):
			return endRun(tx, id, RunIsOut, WhyRemoved, "The step was removed", now)
		case err != nil:
			return err
		case !on:
			return endRun(tx, id, RunIsOut, WhyOff, "The step is switched off", now)
		}
		if r.StepID == string(StepFreebie) {
			has, err := hasIt(tx, r.SubmissionID, id, false, now)
			if err != nil {
				return err
			}
			if has {
				return endRun(tx, id, RunIsOut, WhyHasIt, "They have it already", now)
			}
		}
		if !r.PutOff.IsZero() && now.Sub(r.NotBefore) > pauseRow {
			// The row of pauses is broken: the day of them begins anew with the next one.
			if _, err := tx.Exec("UPDATE runs SET why = '', ended_at = '' WHERE id = ?", id); err != nil {
				return err
			}
			r.Why, r.PutOff = "", time.Time{}
		}
		until := now.Add(ClaimedFor)
		if _, err := tx.Exec("UPDATE runs SET claimed_until = ?, tries = tries + 1, kind = ? WHERE id = ?", dbconn.Timestamp(until), kind, id); err != nil {
			return err
		}
		r.Kind, r.Target, r.Tries, r.ClaimedUntil = kind, target, r.Tries+1, until
		run, sub, mine = r, m, true
		return nil
	})
	if err != nil {
		return Run{}, Submission{}, false, err
	}
	return run, sub, mine, nil
}

// endRun notes that a run is over, or waits no more. One that is gone is no error.
func endRun(q dbconn.ExecQuerier, id string, state RunState, why Why, said string, now time.Time) error {
	if _, err := q.Exec("UPDATE runs SET state = ?, why = ?, said = ?, ended_at = ?, claimed_until = '' WHERE id = ?",
		state, why, said, dbconn.Timestamp(now), id); err != nil {
		return err
	}
	if why == WhySpam {
		return nil
	}
	// What is over is not to be told again, by a version from before the steps either
	// (docs/upgrading.md).
	_, err := q.Exec("UPDATE submissions SET "+
		"notified = CASE WHEN r.kind = 'email' THEN 1 ELSE notified END, "+
		"chat_notice = CASE WHEN r.kind NOT IN ('email', 'freebie') THEN ? ELSE chat_notice END "+
		"FROM (SELECT submission_id, kind FROM runs WHERE id = ?) r WHERE submissions.id = r.submission_id AND "+arrived,
		chatTold, id)
	return err
}

// endTagless ends a run that no worker has, whose message has lost the tag of its step.
func endTagless(tx *sql.Tx, r Run, now time.Time) error {
	switch {
	case r.Why == WhyOff || r.Why == WhyRemoved || r.Why == WhyOtherTag:
		return endOut(tx, r.ID, r.Why, now)
	case !r.ClaimedUntil.IsZero() && r.Tries >= RunTries:
		return endRun(tx, r.ID, RunFails, WhyTries, CutOff, now)
	}
	return endUntagged(tx, r.ID, now)
}

// stepSaid is what is said of a run that its step no longer has done.
var stepSaid = map[Why]string{WhyOff: "The step is switched off", WhyRemoved: "The step was removed",
	WhyOtherTag: "The step is for another tag now"}

// endOut leaves out a run for what it was marked with.
func endOut(tx *sql.Tx, id string, why Why, now time.Time) error {
	if why == WhyUntagged {
		return endUntagged(tx, id, now)
	}
	return endRun(tx, id, RunIsOut, why, stepSaid[why], now)
}

// ofSpam says whether the message of a run that waits was marked as spam.
func ofSpam(q dbconn.ExecQuerier, id string) (waits, spam bool, err error) {
	err = q.QueryRow("SELECT EXISTS (SELECT 1 FROM submissions WHERE id = r.submission_id AND is_held = ?) "+
		"FROM runs r WHERE r.id = ? AND r.state = 'waits'", stateHeld, id).Scan(&spam)
	if errors.Is(err, ErrNotFound) {
		return false, false, nil
	}
	return err == nil, spam, err
}

// RunDone notes that a claimed run worked, whatever became of its message.
func (s *Store) RunDone(id, said string, now time.Time) error {
	return s.write("run done", func(tx *sql.Tx) error { return endRun(tx, id, RunIsDone, "", said, now) })
}

// RunFailed notes that a claimed run failed. again is when it is tried once more; zero is never.
// Of a message that was marked as spam meanwhile it is left out, and so is one whose step was
// switched off, or whose tag was taken off. With WhyPutOff it has not
// failed: it waits until again, as the other program asked, its claim was no try, and PutOff
// keeps the first time that this was so. A run that waits has not ended, so ended_at holds it.
func (s *Store) RunFailed(id string, why Why, said string, now, again time.Time) error {
	why, asked := why.read()
	return s.write("run failed", func(tx *sql.Tx) error {
		waits, spam, err := ofSpam(tx, id)
		if err != nil || !waits {
			return err
		}
		mark, err := markedOut(tx, id)
		if err != nil {
			return err
		}
		if mark == WhyUntagged {
			if err := unmark(tx, id); err != nil {
				return err
			}
		}
		// Nobody was asked: the try of the claim is given back, in this one write, so that no other look
		// claims it in between.
		if !asked {
			if _, err := tx.Exec("UPDATE runs SET tries = max(tries - 1, 0) WHERE id = ?", id); err != nil {
				return err
			}
		}
		switch {
		// Not as spam: "Not spam" would have it wait again, without its tag.
		case spam && mark != WhyUntagged && mark != WhyOtherTag:
			return endRun(tx, id, RunIsOut, WhySpam, said, now)
		case !asked && mark != "":
			return endOut(tx, id, mark, now)
		case again.IsZero():
			if why == "" {
				why = WhyTries
			}
			return endRun(tx, id, RunFails, why, said, now)
		}
		if mark == WhyOff || mark == WhyRemoved || mark == WhyOtherTag {
			return endOut(tx, id, mark, now)
		}
		if why == WhyPutOff {
			// The try of its claim is given back, and the first time stays.
			_, err = tx.Exec("UPDATE runs SET tries = max(tries - 1, 0), not_before = ?, claimed_until = '', "+
				"why = ?, ended_at = CASE why WHEN ? THEN ended_at ELSE ? END WHERE id = ?",
				dbconn.Timestamp(again), why, why, dbconn.Timestamp(now), id)
		} else {
			_, err = tx.Exec("UPDATE runs SET said = ?, not_before = ?, claimed_until = '', why = '', ended_at = '' WHERE id = ?",
				said, dbconn.Timestamp(again), id)
		}
		if err != nil || mark != WhyUntagged {
			return err
		}
		return endUntagged(tx, id, now)
	})
}

// markedOut is why a run is not tried again, where its step was switched off or got another tag,
// or its tag was taken off, while somebody was at it, else "".
func markedOut(q dbconn.ExecQuerier, id string) (why Why, err error) {
	err = q.QueryRow("SELECT why FROM runs WHERE id = ? AND why IN (?, ?, ?, ?)", id, WhyOff, WhyRemoved, WhyOtherTag, WhyUntagged).Scan((*text)(&why))
	if errors.Is(err, ErrNotFound) {
		return "", nil
	}
	return why, err
}

// RunLeftOut notes that a claimed run is not done, for good.
func (s *Store) RunLeftOut(id string, why Why, said string, now time.Time) error {
	return s.write("run left out", func(tx *sql.Tx) error {
		waits, _, err := ofSpam(tx, id)
		if err != nil || !waits {
			return err
		}
		return endRun(tx, id, RunIsOut, why, said, now)
	})
}

// RunPutBack gives a claim back: nothing was tried, and the try of the claim is not counted.
func (s *Store) RunPutBack(id string, notBefore time.Time) error {
	return s.write("run put back", func(tx *sql.Tx) error {
		waits, spam, err := ofSpam(tx, id)
		if err != nil || !waits {
			return err
		}
		mark, err := markedOut(tx, id)
		if err != nil {
			return err
		}
		if mark == WhyUntagged {
			if err := unmark(tx, id); err != nil {
				return err
			}
		}
		// One that was put off keeps its time and its row of pauses, which ClaimRun alone ends:
		// being put back says nothing of whether the other program still asks for one.
		if _, err := tx.Exec("UPDATE runs SET tries = max(tries - 1, 0), claimed_until = '', "+
			"not_before = CASE why WHEN ? THEN not_before ELSE ? END WHERE id = ?",
			WhyPutOff, stamp(notBefore), id); err != nil {
			return err
		}
		switch {
		case spam && mark != WhyUntagged && mark != WhyOtherTag:
			return endRun(tx, id, RunIsOut, WhySpam, "", time.Now())
		case mark != "":
			return endOut(tx, id, mark, time.Now())
		}
		return nil
	})
}

// tagThere is true of a run whose message has the tag, where a tag made it and its step is for
// one. One that is owed for every message asks for none (runs.for_tag).
const tagThere = "NOT EXISTS (SELECT 1 FROM steps WHERE steps.id = runs.step_id AND only_tag <> '' AND runs.for_tag = 1 " +
	"AND NOT EXISTS (SELECT 1 FROM tags WHERE tags.submission_id = runs.submission_id AND tags.key = steps.only_tag))"

// failedAsItWas is a run that failed, of a message in the inbox, which is its one argument, and
// that has the tag where the step is for one. Whether its step is on it does not ask.
const failedAsItWas = "state = 'failed' AND " + tagThere + " " +
	"AND EXISTS (SELECT 1 FROM submissions WHERE submissions.id = runs.submission_id AND is_held = ?)"

// canBeAgain is which runs can be tried once more: those of failedAsItWas whose step is on.
const canBeAgain = failedAsItWas +
	" AND EXISTS (SELECT 1 FROM steps WHERE steps.id = runs.step_id AND " + stepOn + " = 1)"

// again has the runs that which picks, and that failed, tried once more each, in one write:
// those alone whose step is on and whose message is in the inbox.
func (s *Store) again(which string, with any) (int, error) {
	return dbconn.Changed(s.conn().Exec("UPDATE runs SET state = 'waits', why = '', said = '', ended_at = '', not_before = '', "+
		"claimed_until = '', tries = CASE why WHEN ? THEN 0 ELSE max(tries, ?) END WHERE "+which+" AND "+canBeAgain,
		WhyWaited, RunTries, with, stateInbox))
}

// AgainRun has a run that failed tried once more, and no other. mine is false, and nothing of
// the run changes, where it did not fail, somebody else asked first, its step is off or gone,
// or its message is not in the inbox. All of that is asked in the one write.
func (s *Store) AgainRun(id string, now time.Time) (mine bool, err error) {
	// With all the tries used one more is the last, whatever becomes of it.
	n, err := s.again("id = ?", id)
	if err != nil {
		return false, fmt.Errorf("try a run again: %w", err)
	}
	return n == 1, nil
}

// newRunID is an id of the form that every other one has, made where a write makes many at once.
const newRunID = "lower(hex(randomblob(4))||'-'||hex(randomblob(2))||'-4'||substr(hex(randomblob(2)),2)||'-a'||substr(hex(randomblob(2)),2)||'-'||hex(randomblob(6)))"

// addRuns writes a run of each step of a form that is on, for a message that is let in: of
// those that send an email where email says so, and of the others where others does. It is
// part of the write that lets the message in. A step for every message that was for a tag, or
// waited for a person, runs for no message from before that changed, by "Not spam" neither: its
// on_for_tag says so.
func addRuns(tx *sql.Tx, formID, submissionID string, email, others bool) error {
	_, err := tx.Exec("INSERT INTO runs (id, submission_id, step_id, kind, place) "+
		"SELECT "+newRunID+", ?, id, kind, place FROM steps "+
		"WHERE form_id = ? AND "+forEvery+" AND kind <> 'page' AND CASE kind WHEN 'email' THEN ? ELSE ? END "+
		"AND (on_for_tag = 0 OR added_at <= (SELECT created_at FROM submissions WHERE id = ?))"+stepOrder,
		submissionID, formID, email, others, submissionID)
	if err != nil {
		return fmt.Errorf("write its runs: %w", err)
	}
	return nil
}

// leaveOutRuns leaves out the runs of a message that was marked as spam, but for those that
// are under way: they end as they end.
func leaveOutRuns(tx *sql.Tx, submissionID string, now time.Time) error {
	at, far := moment(now)
	// One whose tag was taken off, or whose step got another, stays so: "Not spam" must not have
	// it wait again.
	_, err := tx.Exec("UPDATE runs SET state = 'left_out', why = CASE WHEN why IN (?, ?) THEN why ELSE ? END, said = '', ended_at = ?, claimed_until = '' "+
		"WHERE submission_id = ? AND state = 'waits' AND "+unclaimed, WhyUntagged, WhyOtherTag, WhySpam, at, submissionID, at, far)
	return err
}

// takeUpRuns has the runs that were left out because of the mark wait again, due at once, but
// for those that a tag made and whose message has not the tag of the step, and
// so those of a message that was too old to be sent at the update: somebody asks for it now.
// What it was given works from now on, where its email was one of those.
func takeUpRuns(tx *sql.Tx, submissionID string, now time.Time) error {
	var freebie bool
	if err := tx.QueryRow("SELECT EXISTS (SELECT 1 FROM runs WHERE submission_id = ? AND step_id = ? AND state = 'left_out' AND why = ?)",
		submissionID, StepFreebie, WhySpam).Scan(&freebie); err != nil {
		return err
	}
	if freebie {
		if err := renewGift(tx, submissionID, now); err != nil {
			return err
		}
	}
	_, err := tx.Exec("UPDATE runs SET state = 'waits', why = '', said = '', ended_at = '', not_before = '' "+
		"WHERE submission_id = ? AND (state = 'left_out' AND why = ? OR state = 'failed' AND why = ?) AND "+tagThere,
		submissionID, WhySpam, WhyOld)
	return err
}

// endWaitingRuns ends, in the database at path, which is not the one in service, every run that
// waits: a copy does not know what went out since. Those of a message that is held are as if it
// was marked, and are taken up when somebody says it is no spam.
func endWaitingRuns(path string) error {
	return inStaged(path, func(db *sql.DB) error {
		if _, err := db.Exec("UPDATE runs SET state = 'left_out', said = '', not_before = '', claimed_until = '', ended_at = datetime('now') "+
			"WHERE state = 'waits' AND why IN (?, ?)", WhyUntagged, WhyOtherTag); err != nil {
			return fmt.Errorf("end the steps whose tag is gone: %w", err)
		}
		if _, err := db.Exec("UPDATE runs SET state = 'left_out', why = ?, said = '', not_before = '', claimed_until = '', ended_at = datetime('now') "+
			"WHERE state = 'waits' AND submission_id IN (SELECT id FROM submissions WHERE is_held = ?)", WhySpam, stateHeld); err != nil {
			return fmt.Errorf("end the steps of what is held: %w", err)
		}
		if _, err := db.Exec("UPDATE runs SET state = 'failed', why = ?, said = '', not_before = '', claimed_until = '', ended_at = datetime('now') "+
			"WHERE state = 'waits'", WhyCopy); err != nil {
			return fmt.Errorf("end the steps that wait: %w", err)
		}
		return nil
	})
}
