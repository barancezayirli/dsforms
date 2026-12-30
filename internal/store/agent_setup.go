package store

import (
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/barancezayirli/formward/internal/dbconn"
	"github.com/barancezayirli/formward/internal/fields"
)

// The writes by which an agent sets up a form. What one may depends on what there is, so each is
// judged inside its write, by the function that it is handed: nothing comes between, no message
// and no person's click. Such a function reads nothing of the store.

// noteHadMessages has a form keep that it had a message once one of them is deleted, however.
func noteHadMessages(db *sql.DB) error {
	if _, err := db.Exec("CREATE TRIGGER IF NOT EXISTS forms_had_messages AFTER DELETE ON submissions BEGIN " +
		"UPDATE forms SET had_messages = 1 WHERE id = old.form_id AND had_messages = 0; END"); err != nil {
		return fmt.Errorf("note that a form had messages: %w", err)
	}
	return nil
}

// hasMessages says whether a form has a message, accepted, held or waiting, or had one that was
// deleted since this is noted.
func hasMessages(q dbconn.ExecQuerier, form string) (has bool, err error) {
	err = q.QueryRow("SELECT EXISTS (SELECT 1 FROM submissions WHERE form_id = ?) OR EXISTS (SELECT 1 FROM forms WHERE id = ? AND had_messages <> 0)",
		form, form).Scan(&has)
	return has, err
}

// HasMessages says whether a form has, or had, a message.
func (s *Store) HasMessages(form string) (bool, error) {
	has, err := hasMessages(s.conn(), form)
	if err != nil {
		return false, fmt.Errorf("whether a form has messages: %w", err)
	}
	return has, nil
}

// MakeForm creates a form with everything of its sections that f and rules say, in one write:
// its name, the words and colours of its ready-made form, its filter, its fields and its trap.
// It has no step. by is the token of the agent that makes it, and at when (MadeBy).
func (s *Store) MakeForm(f Form, rules fields.Rules, by string, at time.Time) error {
	return s.write("make form", func(tx *sql.Tx) error {
		if _, err := tx.Exec("INSERT INTO forms (id, name, steps_made, made_by, made_at) VALUES (?, ?, 1, ?, ?)",
			f.ID, f.Name, by, dbconn.Timestamp(at)); err != nil {
			return err
		}
		return saveShape(tx, f, rules)
	})
}

// MadeBy is the id of the form that the agent of this token made under this name since then,
// "" where there is none.
func (s *Store) MadeBy(token, name string, since time.Time) (id string, err error) {
	err = s.conn().QueryRow("SELECT id FROM forms WHERE made_by = ? AND name = ? AND made_at >= ? ORDER BY made_at LIMIT 1",
		token, name, dbconn.Timestamp(since)).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("the form that an agent made: %w", err)
	}
	return id, nil
}

// saveWords saves what a form's sections say, but for its fields and where its messages go.
func saveWords(tx *sql.Tx, f Form) error {
	res, err := tx.Exec("UPDATE forms SET name = ?, spam_threshold = ?, ready_title = ?, ready_button = ?, ready_thanks = ?, ready_colours = ? WHERE id = ?",
		f.Name, f.SpamThreshold, f.ReadyTitle, f.ReadyButton, f.ReadyThanks, f.ReadyColours, f.ID)
	return dbconn.Reached(res, err, ErrNotFound)
}

// saveShape is saveWords with the fields and the trap.
func saveShape(tx *sql.Tx, f Form, rules fields.Rules) error {
	if err := saveWords(tx, f); err != nil {
		return err
	}
	return saveFields(tx, f.ID, rules, f.Trap)
}

// FormNow is a form as it stands in the write that changes it.
type FormNow struct {
	Form        Form
	Rules       fields.Rules
	HasMessages bool
}

// Change is what ChangeForm is to do.
type Change struct {
	// Shape gives the form as it is to be, or why nothing is saved. nil leaves it. fieldsToo says
	// that the list or the trap is another, which are else not touched.
	Shape func(now FormNow) (f Form, rules fields.Rules, fieldsToo bool, err error)
	// TakeBack is the id of a step to take out, "" for none, and May says whether it may be.
	TakeBack string
	May      func(Step) error
}

// ChangeForm does a Change in one write. ErrNotFound says that there is no such form, or no
// step of it with the id TakeBack.
func (s *Store) ChangeForm(id string, change Change) error {
	return s.write("change form", func(tx *sql.Tx) error {
		if change.TakeBack != "" {
			all, err := stepsOf(tx, id)
			if err != nil {
				return err
			}
			at := slices.IndexFunc(all, func(o Step) bool { return o.ID == change.TakeBack })
			if at < 0 {
				return ErrNotFound
			}
			if err := change.May(all[at]); err != nil {
				return err
			}
			if err := removeStep(tx, id, change.TakeBack); err != nil {
				return err
			}
			if err := noteForBefore(tx, id); err != nil {
				return err
			}
		}
		if change.Shape == nil {
			return nil
		}
		all, err := formRows(tx, " AND id = ?", id)
		if err != nil {
			return err
		}
		if len(all) == 0 {
			return ErrNotFound
		}
		now := FormNow{Form: all[0]}
		if now.Rules, _, err = accepting(tx, id); err != nil {
			return err
		}
		if now.HasMessages, err = hasMessages(tx, id); err != nil {
			return err
		}
		f, rules, fieldsToo, err := change.Shape(now)
		if err != nil {
			return err
		}
		f.ID = id
		if fieldsToo {
			return saveShape(tx, f, rules)
		}
		return saveWords(tx, f)
	})
}

// AddAgentStep adds a step that an agent set up, unless the form has one that does the same for
// the same messages, as same says: that one is given back, and there is true. judge is asked, inside the write,
// how it is stored, with the steps of every form and whether a Twenty is connected: it says
// whether it waits, and may spell the target as it is known. One that waits is not on until a person turns it on. one.OnlyTag is a key.
func (s *Store) AddAgentStep(one Step, same func(has, asked Step) bool, judge func(one Step, every []Step, connected bool) Step) (made Step, there bool, err error) {
	err = s.write("add an agent's step", func(tx *sql.Tx) error {
		all, err := stepsOf(tx, one.FormID)
		if err != nil {
			return err
		}
		one.Target = kept(one.Kind, one.Target)
		if at := slices.IndexFunc(all, func(o Step) bool { return same(o, one) }); at >= 0 {
			made, there = all[at], true
			return nil
		}
		every, connected, err := placesFor(tx)
		if err != nil {
			return err
		}
		one = judge(one, every, connected)
		one.On = true // appendStep leaves one that waits off
		if made, err = appendStep(tx, one); err != nil {
			return err
		}
		return noteForBefore(tx, one.FormID)
	})
	if err != nil {
		return Step{}, false, err
	}
	return made, there, nil
}

// SwitchOnAgentStep turns on a step of an agent that was stored as waiting, if known says so
// with the steps of every form as they are inside the write, and says whether it did.
func (s *Store) SwitchOnAgentStep(form, step string, known func(every []Step, connected bool) bool) (on bool, err error) {
	err = s.write("switch on an agent's step", func(tx *sql.Tx) error {
		every, connected, err := placesFor(tx)
		if err != nil || !known(every, connected) {
			return err
		}
		res, err := tx.Exec("UPDATE steps SET waits = 0, is_on = (only_tag = ''), on_for_tag = 1 WHERE id = ? AND form_id = ? AND waits = 1", step, form)
		if err != nil {
			return err
		}
		// Whoever turned it on meanwhile, or took it out, left nothing to do.
		turned, err := res.RowsAffected()
		if err != nil || turned == 0 {
			return err
		}
		on = true
		return noteForBefore(tx, form)
	})
	if err != nil {
		return false, err
	}
	return on, nil
}

// placesFor is what says where messages go already: the steps of every form, and whether a
// Twenty is connected.
func placesFor(tx *sql.Tx) (every []Step, connected bool, err error) {
	if every, err = dbconn.All(tx, scanStep, "SELECT "+stepColumns+" FROM steps"); err != nil {
		return nil, false, err
	}
	err = tx.QueryRow("SELECT EXISTS (SELECT 1 FROM connections WHERE kind = ?)", StepTwenty).Scan(&connected)
	return every, connected, err
}

// SetWaitingLink is an agent that sets what a form gives: the words of its email hold at once,
// and the link, f.Link called f.Name, waits for a person beside what the form gives, with who
// set it (f.LinkBy) and when (f.LinkAt). A link that is given already waits for nothing. keep
// is asked inside the write, with what the form has, and gives what is to be stored of f.
// Returns the freebie as it is then.
func (s *Store) SetWaitingLink(f Freebie, keep func(was, asked Freebie) Freebie) (now Freebie, err error) {
	err = s.write("set a link that waits", func(tx *sql.Tx) error {
		var there bool
		if err := tx.QueryRow("SELECT EXISTS (SELECT 1 FROM forms WHERE id = ?)", f.FormID).Scan(&there); err != nil {
			return err
		}
		if !there {
			return ErrNotFound
		}
		was, err := scanFreebie(tx.QueryRow("SELECT "+freebieColumns+" FROM freebies WHERE form_id = ?", f.FormID))
		if errors.Is(err, ErrNotFound) {
			was = Freebie{}
		} else if err != nil {
			return err
		}
		is := keep(was, f)
		given := was.Link != "" && is.Link == was.Link
		link, name, by, at := is.Link, is.Name, is.LinkBy, stamp(is.LinkAt)
		if given {
			link, name, by, at = "", "", "", ""
		}
		if _, err := tx.Exec("INSERT INTO freebies (form_id, id, subject, body, link_waits, link_name, link_by, link_at) "+
			"VALUES (?, "+newRunID+", ?, ?, ?, ?, ?, ?) ON CONFLICT (form_id) DO UPDATE SET subject = excluded.subject, body = excluded.body, "+
			"link_waits = excluded.link_waits, link_name = excluded.link_name, link_by = excluded.link_by, link_at = excluded.link_at",
			is.FormID, is.Subject, is.Text, link, name, by, at); err != nil {
			return err
		}
		// What the page calls the link that is given is written only where it says nothing.
		if given {
			if _, err := tx.Exec("UPDATE freebies SET name = ? WHERE form_id = ? AND name = ''", is.Name, is.FormID); err != nil {
				return err
			}
		}
		now, err = scanFreebie(tx.QueryRow("SELECT "+freebieColumns+" FROM freebies WHERE form_id = ?", f.FormID))
		return err
	})
	if err != nil {
		return Freebie{}, fmt.Errorf("set a link that waits: %w", err)
	}
	return now, nil
}

// LastMessages are the accepted and held messages of every form from behind after on, the newest
// first and limit at most, but for those whose text is kept back. The zero Place is the start.
func (s *Store) LastMessages(after Place, limit int) ([]Submission, error) {
	query, args := "SELECT "+heldColumns+" FROM submissions WHERE is_held IN (?, ?) AND unread_text = 0", []any{stateInbox, stateHeld}
	if after != (Place{}) {
		at := dbconn.Timestamp(after.At)
		query, args = query+" AND created_at <= ? AND (created_at < ? OR id > ?)", append(args, at, at, after.ID)
	}
	return s.querySubmissions("last messages", query+" ORDER BY created_at DESC, id LIMIT ?", append(args, limit)...)
}
