package store

import (
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/barancezayirli/formward/internal/dbconn"
	"github.com/barancezayirli/formward/internal/logline"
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

// errNotBuilt is what the stubs answered. tags_test.go asks that no refusal is it, so it stays
// until that line of the test is gone.
var errNotBuilt = errors.New("tags are not built yet")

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

// TagFilter is which messages a list has, by their tags. The zero one has every message.
type TagFilter struct {
	Key  string // those with this tag
	None bool   // those without any
}

// clause is what the filter adds to a statement on submissions, with the values of its marks.
// formID narrows the look for the tag to one form, "" is every form.
func (f TagFilter) clause(formID string) (string, []any) {
	if f == (TagFilter{}) {
		return "", nil
	}
	in, of, args := " AND id IN (SELECT submission_id FROM tags WHERE ", "", []any(nil)
	if f.None {
		in = " AND id NOT IN (SELECT submission_id FROM tags WHERE "
	}
	if formID != "" {
		of, args = "form_id = ?", []any{formID}
	}
	if !f.None {
		if of != "" {
			of += " AND "
		}
		of, args = of+"key = ?", append(args, f.Key)
	}
	if of == "" {
		of = "1 = 1"
	}
	return in + of + ")", args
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
	if _, err := tx.Exec("INSERT INTO runs (id, submission_id, step_id, kind, place) "+
		"SELECT "+newRunID+", m.id, s.id, s.kind, s.place FROM submissions m JOIN steps s ON s.form_id = m.form_id "+
		"WHERE m.id = ? AND m.is_held = ? AND s.only_tag = ? AND s.on_for_tag = 1 AND s.waits = 0 AND s.kind <> 'page' "+
		"AND s.added_at <= m.created_at ORDER BY s.place, s.rowid "+
		"ON CONFLICT (submission_id, step_id) DO UPDATE SET state = 'waits', why = '', said = '', ended_at = '', not_before = '' "+
		"WHERE runs.state = 'left_out' AND runs.why = ?", submissionID, stateInbox, key, WhyUntagged); err != nil {
		return fmt.Errorf("write its runs: %w", err)
	}
	_, err := tx.Exec("UPDATE runs SET why = '' WHERE submission_id = ? AND state = 'waits' AND why = ? "+
		"AND step_id IN (SELECT id FROM steps WHERE only_tag = ?)", submissionID, WhyUntagged, key)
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

// leaveOutOfTag has what waits of a message's steps for a tag left out. A run that somebody is
// at says what came of it, and is marked so that it is not tried once more.
func leaveOutOfTag(tx *sql.Tx, submissionID, key string, now time.Time) error {
	const of = " AND step_id IN (SELECT id FROM steps WHERE only_tag = ?)"
	at, far := moment(now)
	ids, err := dbconn.All(tx, func(row dbconn.RowScanner) (id string, err error) { return id, row.Scan(&id) },
		"SELECT id FROM runs WHERE submission_id = ? AND state = 'waits' AND "+unclaimed+of, submissionID, at, far, key)
	if err != nil {
		return err
	}
	for _, id := range ids {
		if err := endRun(tx, id, RunIsOut, WhyUntagged, "", now); err != nil {
			return err
		}
	}
	// A step that was switched off meanwhile stays marked so.
	_, err = tx.Exec("UPDATE runs SET why = ?, ended_at = '' WHERE submission_id = ? AND state = 'waits' AND why <> ?"+of,
		WhyUntagged, submissionID, WhyOff, key)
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

// TagCounts is the tags in the inbox of a form, the one on the most messages first, and then by key.
//
// All are counted by their index, and those of held messages are taken off again: to ask each
// tag for its message is too slow for a long inbox.
func (s *Store) TagCounts(formID string) ([]TagCount, error) {
	all, err := dbconn.All(s.conn(), func(row dbconn.RowScanner) (c TagCount, err error) {
		return c, row.Scan(&c.Key, &c.Name, &c.Count)
	}, `SELECT a.key, (SELECT name FROM tags WHERE form_id = ? AND key = a.key LIMIT 1), a.n - COALESCE(h.n, 0)
		FROM (SELECT key, COUNT(*) AS n FROM tags WHERE form_id = ? GROUP BY key) a
		LEFT JOIN (SELECT t.key, COUNT(*) AS n FROM submissions m JOIN tags t ON t.submission_id = m.id
			WHERE m.form_id = ? AND m.is_held = ? GROUP BY t.key) h ON h.key = a.key
		WHERE a.n > COALESCE(h.n, 0)
		ORDER BY 3 DESC, a.key`, formID, formID, formID, stateHeld)
	if err != nil {
		return nil, fmt.Errorf("tag counts: %w", err)
	}
	return all, nil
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
func (s *Store) TurnOn(shown Step) (turned bool, err error) {
	err = s.write("turn step on", func(tx *sql.Tx) error {
		now, err := scanStep(tx.QueryRow("SELECT "+stepColumns+" FROM steps WHERE id = ? AND form_id = ?", shown.ID, shown.FormID))
		if err != nil || !now.Waits {
			return err
		}
		if now.Kind != shown.Kind || now.Target != shown.Target || now.OnlyTag != shown.OnlyTag || now.Fields.column() != shown.Fields.column() {
			return ErrStepChanged
		}
		if _, err := tx.Exec("UPDATE steps SET waits = 0, is_on = (only_tag = ''), on_for_tag = (only_tag <> '') WHERE id = ?", now.ID); err != nil {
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
