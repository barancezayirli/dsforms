package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/barancezayirli/formward/internal/dbconn"
)

// The email of a freebie (design/phase-4-after-a-submit.md E29 to E33): what it is made of, its
// keys, whether an address has it already, "Send again", and who got it.

// The box of a message's gift, m, has a freebie of the form by another message where an email of
// it went and its key still works, one is being sent, or one waits that was written before the run
// mine, or at all where mine is "", and whose message is in the inbox. With anyKey an email that
// went counts also once its key is over. This is the one place that says so.
const (
	askedByIt  = "m.freebie_id"                                            // the freebie the message asked for
	givenToday = "(SELECT id FROM freebies f WHERE f.form_id = m.form_id)" // the one the form gives now
)

// hadByAnother is that rule as a condition on a gift m, for the freebie the SQL names, with what
// it is asked with.
func hadByAnother(freebie, mine string, anyKey bool, now time.Time) (string, []any) {
	at := dbconn.Timestamp(now)
	return "EXISTS (SELECT 1 FROM gifts g JOIN runs theirs ON theirs.submission_id = g.submission_id AND theirs.step_id = ? " +
			"WHERE g.form_id = m.form_id AND g.person = m.person AND m.person <> '' AND g.freebie_id = " + freebie + " " +
			"AND g.submission_id <> m.submission_id AND (" +
			"theirs.state = 'waits' AND (theirs.claimed_until > ? OR (? = '' OR theirs.rowid < (SELECT rowid FROM runs WHERE id = ?)) " +
			"AND EXISTS (SELECT 1 FROM submissions s WHERE s.id = g.submission_id AND s.is_held = ?)) OR " +
			"theirs.state = 'done' AND (? OR EXISTS (SELECT 1 FROM gift_keys k WHERE k.submission_id = g.submission_id AND k.until > ?))))",
		[]any{StepFreebie, at, mine, mine, stateInbox, anyKey, at}
}

// hasIt says whether the box of a message's gift already has the freebie it asked for by another
// message (hadByAnother). Asked in the write that claims a run, so that of two programs one finds
// what the other did.
func hasIt(q dbconn.ExecQuerier, submissionID, mine string, anyKey bool, now time.Time) (has bool, err error) {
	had, with := hadByAnother(askedByIt, mine, anyKey, now)
	err = q.QueryRow("SELECT EXISTS (SELECT 1 FROM gifts m WHERE m.submission_id = ? AND "+had+")",
		append([]any{submissionID}, with...)...).Scan(&has)
	return has, err
}

// HasByAnother says whether the box of a message's gift had the freebie, or is about to get it,
// by another message: what the page of thanks goes by. It tells nobody that a key has run out.
func (s *Store) HasByAnother(submissionID string, now time.Time) (bool, error) {
	has, err := hasIt(s.conn(), submissionID, "", true, now)
	if err != nil {
		return false, fmt.Errorf("whether they have it: %w", err)
	}
	return has, nil
}

// GiftMail is what the email to a message is made of, as it is now: who got it, and what the form
// gives. ErrNotFound if the form gives that freebie no more.
func (s *Store) GiftMail(submissionID string) (Gift, Freebie, error) {
	g, err := s.GiftOf(submissionID)
	if err != nil {
		return Gift{}, Freebie{}, err
	}
	f, err := s.Freebie(g.FormID)
	if err == nil && f.ID != g.FreebieID {
		err = ErrNotFound
	}
	if err != nil {
		return Gift{}, Freebie{}, fmt.Errorf("what the message was given: %w", err)
	}
	return g, f, nil
}

// EmailKey is the key of the email to a message: the newest it has, so that each try of one email
// has the same link, or else a new one that works as long as its gift does.
func (s *Store) EmailKey(submissionID string) (key string, err error) {
	err = s.write("key of an email", func(tx *sql.Tx) error {
		err := tx.QueryRow("SELECT key FROM gift_keys WHERE submission_id = ? ORDER BY until DESC, rowid DESC LIMIT 1", submissionID).Scan((*text)(&key))
		if !errors.Is(err, ErrNotFound) {
			return err
		}
		var until time.Time
		if err := tx.QueryRow("SELECT until FROM gifts WHERE submission_id = ?", submissionID).Scan((*when)(&until)); err != nil {
			return err
		}
		key, err = newKey(tx, submissionID, until)
		return err
	})
	if err != nil {
		return "", err
	}
	return key, nil
}

// newKey writes a key of an email that works until then.
func newKey(tx *sql.Tx, submissionID string, until time.Time) (string, error) {
	key, err := randomKey()
	if err != nil {
		return "", err
	}
	_, err = tx.Exec("INSERT INTO gift_keys (key, submission_id, until) VALUES (?, ?, ?)", key, submissionID, dbconn.Timestamp(until))
	return key, err
}

// renewGift has a gift and its keys work from now on as long as one that is new: its message is
// let in only now.
func renewGift(tx *sql.Tx, submissionID string, now time.Time) error {
	until := dbconn.Timestamp(now.Add(GiftFor))
	if _, err := tx.Exec("UPDATE gifts SET until = ? WHERE submission_id = ?", until, submissionID); err != nil {
		return err
	}
	_, err := tx.Exec("UPDATE gift_keys SET until = ? WHERE submission_id = ?", until, submissionID)
	return err
}

// toSendAgain is, of some messages of a form, the runs that "Send again" would send, by message.
// It has none for one that is not in the inbox of that form or has no address, whose email waits or
// went, or whose box has by another message the freebie it asked for or the one that is given now.
// The buttons and the press all ask it, however many messages in one question.
func toSendAgain(q querier, formID string, messages []string, now time.Time) (send map[string]string, err error) {
	asked, err := json.Marshal(messages)
	if err != nil {
		return nil, err
	}
	own, withOwn := hadByAnother(askedByIt, "", false, now)
	today, withToday := hadByAnother(givenToday, "", false, now)
	with := []any{string(asked), StepFreebie, formID, WhyNoAddress, stateInbox}
	// CROSS JOIN has the messages looked up one by one, whatever SQLite guesses of the tables.
	rows, err := q.Query("WITH asked(id) AS (SELECT value FROM json_each(?)) "+
		"SELECT m.submission_id, r.id FROM asked CROSS JOIN gifts m ON m.submission_id = asked.id "+
		"CROSS JOIN runs r ON r.submission_id = m.submission_id AND r.step_id = ? "+
		"WHERE m.form_id = ? AND r.state IN ('failed', 'left_out') AND r.why <> ? "+
		"AND EXISTS (SELECT 1 FROM submissions s WHERE s.id = m.submission_id AND s.is_held = ?) "+
		"AND NOT "+own+" AND NOT "+today, slices.Concat(with, withOwn, withToday)...)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	send = map[string]string{}
	for rows.Next() {
		var message, run string
		if err := rows.Scan(&message, &run); err != nil {
			return nil, err
		}
		send[message] = run
	}
	return send, rows.Err()
}

// querier is a database, or a write in it, that is asked for rows.
type querier interface {
	Query(string, ...any) (*sql.Rows, error)
}

// SendFreebieAgain has the email of a message that did not get it tried once more, and no more than
// once, with a new key; the one before keeps working. run is the run to do. ok is false, and nothing
// changes, where toSendAgain has none.
func (s *Store) SendFreebieAgain(formID, submissionID string, now time.Time) (run string, ok bool, err error) {
	err = s.write("send a freebie again", func(tx *sql.Tx) error {
		send, err := toSendAgain(tx, formID, []string{submissionID}, now)
		if run = send[submissionID]; err != nil || run == "" {
			return err
		}
		// With all the tries used one more is the last, whatever becomes of it.
		if _, err := tx.Exec("UPDATE runs SET state = 'waits', why = '', said = '', ended_at = '', not_before = '', "+
			"claimed_until = '', tries = max(tries, ?) WHERE id = ?", RunTries, run); err != nil {
			return err
		}
		_, err = newKey(tx, submissionID, now.Add(GiftFor))
		ok = err == nil
		return err
	})
	if err != nil || !ok {
		return "", false, err
	}
	return run, true, nil
}

// GiftLine is one line of "Who got it": one box, however its address was typed, with what it was
// called when it was let in last. It answers two questions apart: what became of the freebie for
// this person (OnPage and Run), and whether "Send again" would send now (Again).
type GiftLine struct {
	Name, Email string
	At          time.Time // when it was let in last
	OnPage      bool      // the visitor was led to the page with it
	// Run says what became of the email, the best that happened: it went, or else it waits, or else
	// why not; among equals, of the freebie that is given now before an older one. It has no ID
	// where there is none.
	Run   Run
	Again string // the message "Send again" sends for, "" where it has no button
}

// GiftLines are the lines of "Who got it" of a form, the latest first, at most limit of them from
// the offset on, and whether there are more. A message that is held or gone has no line.
func (s *Store) GiftLines(formID string, offset, limit int, now time.Time) (list []GiftLine, more bool, err error) {
	const mine = "WITH mine AS (SELECT g.submission_id, g.freebie_id, g.name, g.email, g.on_page, g.until, " +
		"coalesce(nullif(g.person, ''), g.submission_id) AS box, g.rowid AS n FROM gifts g " +
		"JOIN submissions m ON m.id = g.submission_id AND m.is_held = ? WHERE g.form_id = ?), " +
		"page AS (SELECT box, max(until) AS latest FROM mine GROUP BY box ORDER BY latest DESC, box LIMIT ? OFFSET ?) "
	rows, err := s.conn().Query(mine+"SELECT p.box, i.name, i.email, i.on_page, i.until, i.submission_id, i.freebie_id, "+
		"EXISTS (SELECT 1 FROM freebies f WHERE f.id = i.freebie_id), "+
		"coalesce(r.id, ''), coalesce(r.state, ''), coalesce(r.why, ''), coalesce(r.said, ''), coalesce(r.tries, 0), "+
		"coalesce(r.claimed_until, ''), coalesce(r.not_before, '') "+
		"FROM page p JOIN mine i ON i.box = p.box LEFT JOIN runs r ON r.submission_id = i.submission_id AND r.step_id = ? "+
		"ORDER BY p.latest DESC, p.box, i.until DESC, i.n DESC",
		stateInbox, formID, limit+1, offset, StepFreebie)
	if err != nil {
		return nil, false, fmt.Errorf("who got the freebie of %s: %w", formID, err)
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	box := ""
	// Of each line, a run of each freebie that did not do, that of the one given now first: whether
	// one can be sent is asked of it.
	type unsent struct {
		freebie string
		given   bool
		run     Run
	}
	var left [][]unsent
	var best []int // of each line, the rank of its run
	// rank says how much a run tells of what became of the freebie for its person: that an email
	// went is more than any that did not, and then the freebie that is given now more than an older
	// one. A message that no email could be written to says least, whenever it came.
	rank := func(state RunState, why Why, given bool) (n int) {
		switch {
		case why == WhyNoAddress:
			return 0
		case state == RunIsDone:
			n = 20
		case state == RunWaits:
			n = 3
		case why != WhyHasIt:
			n = 2
		}
		if given {
			n += 10
		}
		return n
	}
	for rows.Next() {
		var next string
		var one GiftLine
		var until time.Time
		var run Run
		var why Why
		var freebie string
		var given bool // its freebie is the one that is given now
		if err := rows.Scan(&next, (*text)(&one.Name), (*text)(&one.Email), &one.OnPage, (*when)(&until), (*text)(&run.SubmissionID), (*text)(&freebie), &given,
			(*text)(&run.ID), (*text)(&run.State), (*text)(&why), (*text)(&run.Said), &run.Tries,
			(*when)(&run.ClaimedUntil), (*when)(&run.NotBefore)); err != nil {
			return nil, false, fmt.Errorf("a line of who got it: %w", err)
		}
		if next != box {
			box = next
			one.At = until.Add(-GiftFor)
			list, left, best = append(list, one), append(left, nil), append(best, 0)
		}
		last := len(list) - 1
		line := &list[last]
		line.OnPage = line.OnPage || one.OnPage
		if run.ID == "" {
			continue
		}
		run.Why = why
		// The first that is the latest of its rank.
		if n := rank(run.State, why, given); line.Run.ID == "" || n > best[last] {
			line.Run, best[last] = run, n
		}
		if (run.State == RunFails || run.State == RunIsOut) && why != WhyNoAddress &&
			!slices.ContainsFunc(left[last], func(u unsent) bool { return u.freebie == freebie }) {
			// One of each freebie is asked: the question has the same answer for the others.
			at := len(left[last])
			if given {
				at = 0
			}
			left[last] = slices.Insert(left[last], at, unsent{freebie, given, run})
		}
	}
	if err := rows.Err(); err != nil {
		return nil, false, fmt.Errorf("who got the freebie of %s: %w", formID, err)
	}
	if len(list) > limit {
		list, more = list[:limit], true
	}
	// Asked of the whole page at once, as "Send again" asks it of one when pressed.
	var unsentOnes []string
	for _, of := range left[:len(list)] {
		for _, u := range of {
			unsentOnes = append(unsentOnes, u.run.SubmissionID)
		}
	}
	send, err := toSendAgain(s.conn(), formID, unsentOnes, now)
	if err != nil {
		return nil, false, fmt.Errorf("who got the freebie of %s: %w", formID, err)
	}
	for i := range list {
		line := &list[i]
		at := slices.IndexFunc(left[i], func(u unsent) bool { return send[u.run.SubmissionID] != "" })
		if at < 0 {
			continue
		}
		line.Again = left[i][at].run.SubmissionID
		// Left out since the box had it, which it has no more: only that it was not sent holds.
		if line.Run.Why == WhyHasIt {
			line.Run.Why, line.Run.Said = "", ""
		}
	}
	return list, more, nil
}
