package store

import (
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/barancezayirli/formward/internal/dbconn"
	"github.com/barancezayirli/formward/internal/logline"
	"github.com/barancezayirli/formward/internal/sqlfile"
	"github.com/barancezayirli/formward/internal/tags"
)

// The tags on messages, and what they have a step do (designs/phase-5-tags-and-agents.md §2, E1 to E7).

// MaxTags is how many tags a message has at most.
const MaxTags = 10

// What a tag is refused for, beside what internal/tags says of its name. Each is a sentence for
// whoever put it there. A message that is not there, or waits, is ErrSubmissionGone.
var (
	ErrTagHeld  = tags.Refusal("A message that is held as spam takes no tag.")
	ErrTagsFull = tags.Refusal(fmt.Sprintf("A message has %d tags at most.", MaxTags))
)

// Tagged is a tag on a message, in the spelling that the form had first.
type Tagged struct {
	Key, Name string
	ByAgent   bool
	At        time.Time
}

// TagCount is how many messages in the inbox of a form have a tag.
type TagCount struct {
	Key, Name string
	Count     int
}

// TagFilter is which messages a list has, by their tags: AnyTag, one with a Key or one with None.
// The zero one names no tag and is refused, so that a name lost on the way does not show every
// message.
type TagFilter struct {
	Key   string // those with this tag
	None  bool   // those without any
	every bool
}

// AnyTag is the filter that has every message, whatever tags it has or has not.
func AnyTag() TagFilter { return TagFilter{every: true} }

// errNoTag refuses a filter by a tag that has no name.
var errNoTag = errors.New("the filter names no tag")

// clause is what the filter adds to a statement on submissions, with the values of its marks.
// formID narrows the look for the tag to one form, "" is every form.
func (f TagFilter) clause(formID string) (string, []any, error) {
	switch {
	case f == AnyTag():
		return "", nil, nil
	case f.None:
		// Asked of each message by itself: a list of all that have a tag is as long as the inbox.
		return " AND NOT EXISTS (SELECT 1 FROM tags WHERE tags.submission_id = submissions.id)", nil, nil
	case tags.Key(f.Key) == "":
		return "", nil, errNoTag
	case formID == "":
		return " AND id IN (SELECT submission_id FROM tags WHERE key = ?)", []any{f.Key}, nil
	}
	return " AND id IN (SELECT submission_id FROM tags WHERE form_id = ? AND key = ?)", []any{formID, f.Key}, nil
}

// taggable is the form of a message that takes a tag or gives one up: one in the inbox.
func taggable(tx *sql.Tx, id string) (formID string, err error) {
	var state int
	err = tx.QueryRow("SELECT is_held, form_id FROM submissions WHERE id = ? AND "+arrived, id).Scan(&state, &formID)
	switch {
	case errors.Is(err, ErrNotFound):
		return "", fmt.Errorf("submission %s: %w", logline.ID(id), ErrSubmissionGone)
	case err != nil:
		return "", err
	case state != stateInbox:
		return "", ErrTagHeld
	}
	return formID, nil
}

// Tag puts a tag on a message in the inbox, and has the steps for it wait, in one write. added is
// false where it was there already, and then nothing changes. Whoever calls it notes that a step
// waits before, and tells the runner afterwards.
func (s *Store) Tag(submissionID, name string, byAgent bool, now time.Time) (added bool, err error) {
	tag, err := tags.Clean(name)
	if err != nil {
		return false, err
	}
	err = s.write("tag", func(tx *sql.Tx) error {
		formID, err := taggable(tx, submissionID)
		if err != nil {
			return err
		}
		var there bool
		var count int
		if err := tx.QueryRow("SELECT COALESCE(MAX(key = ?), 0), COUNT(*) FROM tags WHERE submission_id = ?",
			tag.Key, submissionID).Scan(&there, &count); err != nil {
			return err
		}
		switch {
		case there:
			return nil
		case count >= MaxTags:
			return ErrTagsFull
		}
		// The spelling is that of the form, as long as a message of it has the tag.
		shown := tag.Name
		err = tx.QueryRow("SELECT name FROM tags WHERE form_id = ? AND key = ? LIMIT 1", formID, tag.Key).Scan(&shown)
		if err != nil && !errors.Is(err, ErrNotFound) {
			return err
		}
		if _, err := tx.Exec("INSERT INTO tags (submission_id, form_id, key, name, by_agent, tagged_at) VALUES (?, ?, ?, ?, ?, ?)",
			submissionID, formID, tag.Key, shown, byAgent, dbconn.Timestamp(now)); err != nil {
			return err
		}
		added = true
		return addTagRuns(tx, submissionID, tag.Key)
	})
	if err != nil {
		return false, err
	}
	return added, nil
}

// addTagRuns has the steps for a tag that are on wait for a message that just got it, but for
// those made after the message came. A run that was left out as the tag was taken off waits
// again, and one that is under way is no longer marked. None is written twice.
func addTagRuns(tx *sql.Tx, submissionID, key string) error {
	if _, err := tx.Exec("INSERT INTO runs (id, submission_id, step_id, kind, place, for_tag) "+
		"SELECT "+newRunID+", m.id, s.id, s.kind, s.place, 1 FROM submissions m JOIN steps s ON s.form_id = m.form_id "+
		"WHERE m.id = ? AND m.is_held = ? AND s.only_tag = ? AND s.on_for_tag = 1 AND s.waits = 0 AND s.kind <> 'page' "+
		"AND s.added_at <= m.created_at ORDER BY s.place, s.rowid "+
		"ON CONFLICT (submission_id, step_id) DO UPDATE SET state = 'waits', "+unmarked+" "+
		"WHERE runs.state = 'left_out' AND runs.why = ?", submissionID, stateInbox, key, pauseSaid, WhyPutOff, pauseSaid, pauseSaid, WhyUntagged); err != nil {
		return fmt.Errorf("write its runs: %w", err)
	}
	_, err := tx.Exec("UPDATE runs SET "+unmarked+" WHERE submission_id = ? AND state = 'waits' AND why = ? "+
		"AND step_id IN (SELECT id FROM steps WHERE only_tag = ?)", pauseSaid, WhyPutOff, pauseSaid, pauseSaid, submissionID, WhyUntagged, key)
	return err
}

// Untag takes a tag off a message in the inbox. What still waits because of it is left out.
func (s *Store) Untag(submissionID, name string, now time.Time) (gone bool, err error) {
	key := tags.Key(name)
	err = s.write("untag", func(tx *sql.Tx) error {
		if _, err := taggable(tx, submissionID); err != nil {
			return err
		}
		n, err := dbconn.Changed(tx.Exec("DELETE FROM tags WHERE submission_id = ? AND key = ?", submissionID, key))
		if err != nil || n == 0 {
			return err
		}
		gone = true
		return leaveOutOfTag(tx, submissionID, key, now)
	})
	if err != nil {
		return false, err
	}
	return gone, nil
}

// What a run keeps while its tag is gone, so that the tag put there again changes nothing: its
// tries and when the next may come. Of one that was put off, ended_at stays the first time that
// it was (RunFailed), and said is pauseSaid, by which it is known once why says untagged.
const pauseSaid = "It was put off"

// unmarked has a run that its tag was taken from be as it was. Its marks are bound to pauseSaid,
// WhyPutOff, pauseSaid and pauseSaid.
const unmarked = "why = CASE said WHEN ? THEN ? ELSE '' END, ended_at = CASE said WHEN ? THEN ended_at ELSE '' END, " +
	"said = CASE said WHEN ? THEN '' ELSE said END"

// leaveOutOfTag has what waits of a message's steps for a tag left out. A run that somebody is
// at says what came of it, and is marked so that it is not tried once more. One whose last try
// ended without anybody saying so fails as any other.
func leaveOutOfTag(tx *sql.Tx, submissionID, key string, now time.Time) error {
	const of = " AND for_tag = 1 AND step_id IN (SELECT id FROM steps WHERE only_tag = ?)"
	at, far := moment(now)
	runs, err := dbconn.All(tx, func(row dbconn.RowScanner) (Run, error) { return scanRun(row) },
		"SELECT "+runColumns+" FROM runs WHERE submission_id = ? AND state = 'waits' AND "+unclaimed+of, submissionID, at, far, key)
	if err != nil {
		return err
	}
	for _, r := range runs {
		if err := endTagless(tx, r, now); err != nil {
			return err
		}
	}
	// A step that was switched off, or got another tag, meanwhile stays marked so.
	_, err = tx.Exec("UPDATE runs SET why = ?, said = CASE why WHEN ? THEN ? ELSE said END, ended_at = CASE why WHEN ? THEN ended_at ELSE '' END "+
		"WHERE submission_id = ? AND state = 'waits' AND why NOT IN (?, ?, ?)"+of,
		WhyUntagged, WhyPutOff, pauseSaid, WhyPutOff, submissionID, WhyOff, WhyRemoved, WhyOtherTag, key)
	return err
}

// endUntagged leaves out a run whose tag is gone.
func endUntagged(tx *sql.Tx, id string, now time.Time) error {
	var paused bool
	var since string
	if err := tx.QueryRow("SELECT why = ? OR why = ? AND said = ?, CAST(ended_at AS TEXT) FROM runs WHERE id = ?",
		WhyPutOff, WhyUntagged, pauseSaid, id).Scan(&paused, &since); err != nil {
		return err
	}
	if !paused {
		return endRun(tx, id, RunIsOut, WhyUntagged, "", now)
	}
	if err := endRun(tx, id, RunIsOut, WhyUntagged, pauseSaid, now); err != nil {
		return err
	}
	_, err := tx.Exec("UPDATE runs SET ended_at = ? WHERE id = ?", since, id)
	return err
}

// unmark takes the mark of a gone tag off a run that somebody was at, so that what came of it is
// noted as of any other, before it is left out.
func unmark(tx *sql.Tx, id string) error {
	_, err := tx.Exec("UPDATE runs SET "+unmarked+" WHERE id = ?", pauseSaid, WhyPutOff, pauseSaid, pauseSaid, id)
	return err
}

// TagsOf is the tags of each of these messages that has any, in the order they were put there.
func (s *Store) TagsOf(ids []string) (map[string][]Tagged, error) {
	all, err := tagsOf(s.conn(), ids)
	if err != nil {
		return nil, fmt.Errorf("tags of messages: %w", err)
	}
	return all, nil
}

func tagsOf(q dbconn.Querier, ids []string) (map[string][]Tagged, error) {
	out := map[string][]Tagged{}
	if len(ids) == 0 {
		return out, nil
	}
	type row struct {
		id string
		Tagged
	}
	all, err := dbconn.All(q, func(sc dbconn.RowScanner) (r row, err error) {
		return r, sc.Scan(&r.id, (*text)(&r.Key), (*text)(&r.Name), &r.ByAgent, (*when)(&r.At))
	}, "SELECT submission_id, key, name, by_agent, tagged_at FROM tags WHERE submission_id"+dbconn.InList+
		" ORDER BY submission_id, tagged_at, rowid", dbconn.List(ids))
	if err != nil {
		return nil, err
	}
	for _, r := range all {
		out[r.id] = append(out[r.id], r.Tagged)
	}
	return out, nil
}

// HowManyTags is how many different tags are in the inbox of a form, however many TagCounts gives.
func (s *Store) HowManyTags(formID string) (n int, err error) {
	err = s.conn().QueryRow("SELECT COUNT(*) FROM ("+inboxTags+")", formID, formID, stateHeld).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("how many tags: %w", err)
	}
	return n, nil
}

// inboxTags is each tag in the inbox of a form with the number of messages that have it, as
// (key, n). It takes the form twice and then the state of a held message.
//
// All are counted by their index, and those of held messages are taken off again: to ask each
// tag for its message is too slow for a long inbox.
const inboxTags = `SELECT a.key, a.n - COALESCE(h.n, 0) AS n
	FROM (SELECT key, COUNT(*) AS n FROM tags WHERE form_id = ? GROUP BY key) a
	LEFT JOIN (SELECT t.key, COUNT(*) AS n FROM submissions m JOIN tags t ON t.submission_id = m.id
		WHERE m.form_id = ? AND m.is_held = ? GROUP BY t.key) h ON h.key = a.key
	WHERE a.n > COALESCE(h.n, 0)`

// mostCounted is how many tags TagCounts gives at most.
const mostCounted = 200

// TagCounts is the tags in the inbox of a form, the one on the most messages first, and then by key:
// the most used alone, and more says that there are others.
func (s *Store) TagCounts(formID string) (counts []TagCount, more bool, err error) {
	counts, err = dbconn.All(s.conn(), func(row dbconn.RowScanner) (c TagCount, err error) {
		return c, row.Scan(&c.Key, &c.Name, &c.Count)
	}, `SELECT g.key, (SELECT name FROM tags WHERE form_id = ? AND key = g.key LIMIT 1), g.n
		FROM (`+inboxTags+`
			ORDER BY n DESC, a.key LIMIT ?) g
		ORDER BY g.n DESC, g.key`, formID, formID, formID, stateHeld, mostCounted+1)
	if err != nil {
		return nil, false, fmt.Errorf("tag counts: %w", err)
	}
	if len(counts) > mostCounted {
		return counts[:mostCounted], true, nil
	}
	return counts, false, nil
}

// What is said of a step that waits for a person.
var (
	// ErrStepWaits says that only TurnOn turns it on.
	ErrStepWaits = errors.New("the step waits until a person turns it on")
	// ErrStepChanged says that the step is another by now than the one that was shown.
	ErrStepChanged = errors.New("the step was changed in the meantime")
)

// TurnOn is a person who turns on a step that waits, as it was shown to them: ErrStepChanged where
// it does something else by now. turned is false where it waits no more, and nothing changes.
// It runs for no message from before now.
func (s *Store) TurnOn(shown Step) (turned bool, err error) {
	err = s.write("turn step on", func(tx *sql.Tx) error {
		now, err := scanStep(tx.QueryRow("SELECT "+stepColumns+" FROM steps WHERE id = ? AND form_id = ?", shown.ID, shown.FormID))
		if err != nil || !now.Waits {
			return err
		}
		if now.Kind != shown.Kind || now.Target != shown.Target || now.OnlyTag != shown.OnlyTag || now.Fields.column() != shown.Fields.column() {
			return ErrStepChanged
		}
		if _, err := tx.Exec("UPDATE steps SET "+switchedOn+", added_at = ? WHERE id = ?",
			dbconn.Timestamp(time.Now()), now.ID); err != nil {
			return err
		}
		turned = true
		return noteForBefore(tx, now.FormID)
	})
	if err != nil {
		return false, err
	}
	return turned, nil
}

// soundTags refuses a database, attached to ours as theirs, with a tag, or a step for one, that
// this version would not have written.
func soundTags(ours *sql.DB) error {
	bad := fmt.Errorf("%w: in the tags", sqlfile.ErrWrongValue)
	err := dbconn.Each(ours, func(row dbconn.RowScanner) (t tags.Tag, err error) { return t, row.Scan(&t.Name, &t.Key) },
		func(t tags.Tag) error {
			if clean, err := tags.Clean(t.Name); err != nil || clean != t {
				return bad
			}
			return nil
		}, "SELECT COALESCE(name, ''), COALESCE(key, '') FROM theirs.tags")
	if err != nil {
		return fmt.Errorf("the tags of its messages: %w", err)
	}
	err = dbconn.Each(ours, func(row dbconn.RowScanner) (key string, err error) { return key, row.Scan(&key) },
		func(key string) error {
			if clean, err := tags.Clean(key); err != nil || clean.Key != key {
				return bad
			}
			return nil
		}, "SELECT only_tag FROM theirs.steps WHERE only_tag <> ''")
	if err != nil {
		return fmt.Errorf("the tags of its steps: %w", err)
	}
	var wrong bool
	// A blob reads as the text that its bytes are, and no statement finds it by that text.
	if err := ours.QueryRow(`SELECT EXISTS (SELECT 1 FROM theirs.tags WHERE typeof(key) <> 'text' OR typeof(name) <> 'text')
		OR EXISTS (SELECT 1 FROM theirs.steps WHERE typeof(only_tag) <> 'text')
		OR EXISTS (SELECT 1 FROM theirs.tags t LEFT JOIN theirs.submissions m ON m.id = t.submission_id
			WHERE m.form_id IS NOT t.form_id)
		OR EXISTS (SELECT 1 FROM theirs.tags GROUP BY submission_id HAVING COUNT(*) > ?)
		OR EXISTS (SELECT 1 FROM theirs.steps WHERE only_tag <> '' AND kind = ?)`, MaxTags, StepPage).Scan(&wrong); err != nil {
		return fmt.Errorf("the tags of its messages: %w", err)
	}
	if wrong {
		return bad
	}
	return nil
}

// CountFiltered is how many messages the inbox of a form has with this filter, also by a tag that
// is not among the most used.
func (s *Store) CountFiltered(formID string, tag TagFilter) (int, error) {
	clause, args, err := tag.clause(formID)
	if err != nil {
		return 0, fmt.Errorf("count submissions: %w", err)
	}
	var count int
	err = s.conn().QueryRow("SELECT COUNT(*) FROM submissions WHERE form_id = ? AND is_held = 0"+clause,
		append([]any{formID}, args...)...).Scan(&count)
	if err != nil {
		return 0, fmt.Errorf("count submissions: %w", err)
	}
	return count, nil
}

// MarkFilteredRead marks as read what the inbox of a form has with this filter.
func (s *Store) MarkFilteredRead(formID string, tag TagFilter) error {
	clause, args, err := tag.clause(formID)
	if err != nil {
		return fmt.Errorf("mark all read: %w", err)
	}
	_, err = s.conn().Exec("UPDATE submissions SET read = 1 WHERE form_id = ? AND is_held = 0"+clause,
		append([]any{formID}, args...)...)
	if err != nil {
		return fmt.Errorf("mark all read: %w", err)
	}
	return nil
}
