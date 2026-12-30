package store

import (
	"database/sql"
	"errors"
	"fmt"
	"slices"

	"github.com/barancezayirli/formward/internal/dbconn"
	"github.com/barancezayirli/formward/internal/fields"
	"github.com/barancezayirli/formward/internal/sender"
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
	err = q.QueryRow("SELECT EXISTS (SELECT 1 FROM submissions WHERE form_id = ?) OR EXISTS (SELECT 1 FROM forms WHERE id = ? AND had_messages = 1)",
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
// It has no step.
func (s *Store) MakeForm(f Form, rules fields.Rules) error {
	return s.write("make form", func(tx *sql.Tx) error {
		if _, err := tx.Exec("INSERT INTO forms (id, name, steps_made) VALUES (?, ?, 1)", f.ID, f.Name); err != nil {
			return err
		}
		return saveShape(tx, f, rules)
	})
}

// saveShape saves what a form's sections say, but for where its messages go.
func saveShape(tx *sql.Tx, f Form, rules fields.Rules) error {
	res, err := tx.Exec("UPDATE forms SET name = ?, spam_threshold = ?, ready_title = ?, ready_button = ?, ready_thanks = ?, ready_colours = ? WHERE id = ?",
		f.Name, f.SpamThreshold, f.ReadyTitle, f.ReadyButton, f.ReadyThanks, f.ReadyColours, f.ID)
	if err := dbconn.Reached(res, err, ErrNotFound); err != nil {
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
		if fieldsToo {
			return saveShape(tx, f, rules)
		}
		res, err := tx.Exec("UPDATE forms SET name = ?, spam_threshold = ?, ready_title = ?, ready_button = ?, ready_thanks = ?, ready_colours = ? WHERE id = ?",
			f.Name, f.SpamThreshold, f.ReadyTitle, f.ReadyButton, f.ReadyThanks, f.ReadyColours, id)
		return dbconn.Reached(res, err, ErrNotFound)
	})
}

// sameAction says whether two steps of a form do the same for the same messages.
func sameAction(a, b Step) bool {
	if a.Kind != b.Kind || a.OnlyTag != b.OnlyTag {
		return false
	}
	if a.Kind == StepEmail {
		return sender.Folded(a.Target) == sender.Folded(b.Target)
	}
	return a.Target == b.Target
}

// AddAgentStep adds a step that an agent set up, unless the form has one that does the same for
// the same messages: that one is given back, and there is true. judge is asked, inside the write,
// how it is stored, with the steps of every form and whether a Twenty is connected: it says
// whether it waits, and may spell the target as it is known. One that waits is not on until a person turns it on. one.OnlyTag is a key.
func (s *Store) AddAgentStep(one Step, judge func(one Step, every []Step, connected bool) Step) (made Step, there bool, err error) {
	err = s.write("add an agent's step", func(tx *sql.Tx) error {
		all, err := stepsOf(tx, one.FormID)
		if err != nil {
			return err
		}
		one.Target = kept(one.Kind, one.Target)
		if at := slices.IndexFunc(all, func(o Step) bool { return sameAction(o, one) }); at >= 0 {
			made, there = all[at], true
			return nil
		}
		every, err := dbconn.All(tx, scanStep, "SELECT "+stepColumns+" FROM steps")
		if err != nil {
			return err
		}
		var connected bool
		if err := tx.QueryRow("SELECT EXISTS (SELECT 1 FROM connections WHERE kind = ?)", StepTwenty).Scan(&connected); err != nil {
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

// SetWaitingLink is an agent that sets what a form gives: the words of its email hold at once,
// and the link, f.Link called f.Name, waits for a person beside what the form gives, with who
// set it (f.LinkBy) and when (f.LinkAt). A link that is given already waits for nothing. may is
// asked inside the write. Returns the freebie as it is then.
func (s *Store) SetWaitingLink(f Freebie, may func(hasMessages bool, was Freebie) error) (now Freebie, err error) {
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
		has, err := hasMessages(tx, f.FormID)
		if err != nil {
			return err
		}
		if err := may(has, was); err != nil {
			return err
		}
		link, name, by, at := f.Link, f.Name, f.LinkBy, stamp(f.LinkAt)
		if was.Link != "" && f.Link == was.Link {
			link, name, by, at = "", "", "", ""
		}
		if _, err := tx.Exec("INSERT INTO freebies (form_id, id, subject, body, link_waits, link_name, link_by, link_at) "+
			"VALUES (?, "+newRunID+", ?, ?, ?, ?, ?, ?) ON CONFLICT (form_id) DO UPDATE SET subject = excluded.subject, body = excluded.body, "+
			"link_waits = excluded.link_waits, link_name = excluded.link_name, link_by = excluded.link_by, link_at = excluded.link_at",
			f.FormID, f.Subject, f.Text, link, name, by, at); err != nil {
			return err
		}
		// What the page calls the link that is given already is words, which hold at once.
		if was.Link != "" && f.Link == was.Link {
			if _, err := tx.Exec("UPDATE freebies SET name = ? WHERE form_id = ?", f.Name, f.FormID); err != nil {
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

// LastMessages are the newest accepted and held messages of every form, limit at most, but for
// those whose text is kept back.
func (s *Store) LastMessages(limit int) ([]Submission, error) {
	return s.querySubmissions("last messages",
		"SELECT "+heldColumns+" FROM submissions WHERE is_held IN (?, ?) AND unread_text = 0 ORDER BY created_at DESC, id LIMIT ?",
		stateInbox, stateHeld, limit)
}
