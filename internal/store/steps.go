package store

import (
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/barancezayirli/formward/internal/dbconn"
	"github.com/barancezayirli/formward/internal/sender"
)

// What happens after a submit (design/phase-4-after-a-submit.md §2). A form has a list of
// steps, and a message that is let in has one run of each that is on at that moment, written
// in the write that lets it in.

// StepKind is what a step does.
type StepKind string

const (
	StepEmail    StepKind = "email"
	StepTwenty   StepKind = "twenty" // the person who wrote, as a contact there
	StepSlack    StepKind = "slack"
	StepDiscord  StepKind = "discord"
	StepWaitlist StepKind = "waitlist" // its target is the id of the waitlist
	StepWebhook  StepKind = "webhook"
	StepPage     StepKind = "page" // where the visitor lands: it has no run
)

// StepKinds is every kind there is. One that nobody does fails
// TestEveryKindOfAStepHasSomebodyWhoDoesIt.
var StepKinds = []StepKind{StepEmail, StepTwenty, StepSlack, StepDiscord, StepWaitlist, StepWebhook, StepPage}

// MaxSteps is how many steps a form has at most, those that are off among them.
const MaxSteps = 10

// What a list of steps refuses.
var (
	ErrStepsFull = errors.New("the form has as many steps as it can have")
	ErrStepTwice = errors.New("the form has a step of this kind, and can have one")
)

// Step is one thing that happens after a submit. Its id stays when it is saved or moved.
type Step struct {
	ID     string
	FormID string
	Place  int // from 1, from top to bottom
	Kind   StepKind
	On     bool
	Target string  // the address, or the page
	Fields Mapping // what goes where, of a step to Twenty (mapped.go)

	OnlyTag string    // the key of the tag it runs for, "" for every message
	Waits   bool      // an agent set it up, and no person has turned it on: it is not On
	AddedBy string    // the agent that did, "" for a person
	AddedAt time.Time // it runs for no message from before; zero for one from before there were tags
}

// stepOrder is the order of the steps of a form, which its index gives.
const stepOrder = " ORDER BY place, rowid"

const stepColumns = "id, form_id, place, kind, is_on, target, fields"

func scanStep(row dbconn.RowScanner) (one Step, err error) {
	var fields text
	if err := row.Scan(&one.ID, &one.FormID, &one.Place, (*text)(&one.Kind), &one.On, (*text)(&one.Target), &fields); err != nil {
		return one, err
	}
	one.Fields = readMapping(string(fields))
	return one, nil
}

func stepsOf(q dbconn.Querier, formID string) ([]Step, error) {
	return dbconn.All(q, scanStep, "SELECT "+stepColumns+" FROM steps WHERE form_id = ?"+stepOrder, formID)
}

// Steps is the steps of a form from top to bottom, those that are off too.
func (s *Store) Steps(formID string) ([]Step, error) {
	all, err := stepsOf(s.conn(), formID)
	if err != nil {
		return nil, fmt.Errorf("steps: %w", err)
	}
	return all, nil
}

// kept is a step's target as it is stored: an address without the dot at its end.
func kept(kind StepKind, target string) string {
	if kind == StepEmail {
		return sender.WithoutDot(target)
	}
	return target
}

// Single says whether a form has one step of a kind at most.
func Single(kind StepKind) bool { return kind == StepPage || kind == StepTwenty }

// room says whether a list has room for a step of a kind: a form has so many, and of some
// kinds one (Single).
func room(all []Step, kind StepKind) error {
	if Single(kind) && slices.ContainsFunc(all, func(o Step) bool { return o.Kind == kind }) {
		return ErrStepTwice
	}
	if len(all) >= MaxSteps {
		return ErrStepsFull
	}
	return nil
}

// appendStep puts a step at the end of the list of its form.
func appendStep(tx *sql.Tx, one Step) (Step, error) {
	var there bool
	if err := tx.QueryRow("SELECT EXISTS (SELECT 1 FROM forms WHERE id = ?)", one.FormID).Scan(&there); err != nil {
		return one, err
	}
	if !there {
		return one, ErrNotFound
	}
	all, err := stepsOf(tx, one.FormID)
	if err != nil {
		return one, err
	}
	if err := room(all, one.Kind); err != nil {
		return one, err
	}
	one.ID, one.Target = uuid.NewString(), kept(one.Kind, one.Target)
	err = tx.QueryRow("INSERT INTO steps (id, form_id, place, kind, is_on, target, fields) "+
		"VALUES (?, ?, (SELECT COALESCE(MAX(place), 0) + 1 FROM steps WHERE form_id = ?), ?, ?, ?, ?) RETURNING place",
		one.ID, one.FormID, one.FormID, one.Kind, one.On, one.Target, one.Fields.column()).Scan(&one.Place)
	return one, err
}

// AddStep puts a step at the end of the list of its form, and gives it with its id and place.
func (s *Store) AddStep(one Step) (made Step, err error) {
	err = s.write("add step", func(tx *sql.Tx) (err error) {
		if made, err = appendStep(tx, one); err != nil {
			return err
		}
		return noteForBefore(tx, one.FormID)
	})
	if err != nil {
		return Step{}, err
	}
	return made, nil
}

// SaveStep changes the kind, the target, what goes where and whether it is on of the step with
// this id, and no other. ErrNotFound says that there is none.
func (s *Store) SaveStep(one Step) error {
	return s.write("save step", func(tx *sql.Tx) error {
		form, err := formOfStep(tx, one.ID)
		if err != nil {
			return err
		}
		if Single(one.Kind) {
			all, err := stepsOf(tx, form)
			if err != nil {
				return err
			}
			if slices.ContainsFunc(all, func(o Step) bool { return o.Kind == one.Kind && o.ID != one.ID }) {
				return ErrStepTwice
			}
		}
		if _, err := tx.Exec("UPDATE steps SET kind = ?, is_on = ?, target = ?, fields = ? WHERE id = ?",
			one.Kind, one.On, kept(one.Kind, one.Target), one.Fields.column(), one.ID); err != nil {
			return err
		}
		if !one.On {
			if err := leaveOutOfStep(tx, one.ID, time.Now()); err != nil {
				return err
			}
		}
		return noteForBefore(tx, form)
	})
}

// MoveStep puts a step at a place of its list, and the others around it.
func (s *Store) MoveStep(id string, place int) error {
	return s.write("move step", func(tx *sql.Tx) error {
		form, err := formOfStep(tx, id)
		if err != nil {
			return err
		}
		all, err := stepsOf(tx, form)
		if err != nil {
			return err
		}
		at := slices.IndexFunc(all, func(o Step) bool { return o.ID == id })
		moved := all[at]
		all = slices.Delete(all, at, at+1)
		all = slices.Insert(all, max(0, min(place-1, len(all))), moved)
		if err := number(tx, all); err != nil {
			return err
		}
		return noteForBefore(tx, form)
	})
}

// RemoveStep takes a step out of its list. Its runs stay.
func (s *Store) RemoveStep(id string) error {
	return s.write("remove step", func(tx *sql.Tx) error {
		form, err := formOfStep(tx, id)
		if err != nil {
			return err
		}
		if err := removeStep(tx, form, id); err != nil {
			return err
		}
		return noteForBefore(tx, form)
	})
}

func formOfStep(tx *sql.Tx, id string) (form string, err error) {
	return form, tx.QueryRow("SELECT form_id FROM steps WHERE id = ?", id).Scan(&form)
}

// removeStep takes one step out, and closes the gap in the places.
func removeStep(tx *sql.Tx, form, id string) error {
	if _, err := tx.Exec("DELETE FROM steps WHERE id = ?", id); err != nil {
		return err
	}
	all, err := stepsOf(tx, form)
	if err != nil {
		return err
	}
	return number(tx, all)
}

// number gives the steps of a form the places they stand at in all.
func number(tx *sql.Tx, all []Step) error {
	for i, one := range all {
		if _, err := tx.Exec("UPDATE steps SET place = ? WHERE id = ?", i+1, one.ID); err != nil {
			return err
		}
	}
	return nil
}

// The kinds that one of the old settings of a form each stands for.
var (
	mailKinds = []StepKind{StepEmail}
	chatKinds = []StepKind{StepSlack, StepDiscord, StepWebhook}
	pageKinds = []StepKind{StepPage}
)

// The kind and the target that the old settings of a form have, as they were typed.
func settingsOf(f Form) []Step {
	chat := StepWebhook
	if as := f.SentAs(); as != "generic" {
		chat = StepKind(as)
	}
	return []Step{
		{FormID: f.ID, Kind: StepEmail, On: true, Target: f.EmailTo},
		{FormID: f.ID, Kind: chat, On: true, Target: f.WebhookURL},
		{FormID: f.ID, Kind: StepPage, On: true, Target: f.Redirect},
	}
}

// addSettings gives a form that has no steps one for each of its settings that says something.
func addSettings(tx *sql.Tx, f Form) error {
	for _, one := range settingsOf(f) {
		if one.Target == "" {
			continue
		}
		if _, err := appendStep(tx, one); err != nil {
			return err
		}
	}
	return nil
}

// saveSetting changes the first step that is on of the kinds of one old setting of a form to what
// want says, keeping its id, adds one where there is none, and takes it out where want says nothing.
func saveSetting(tx *sql.Tx, want Step, kinds []StepKind) error {
	want.Target = kept(want.Kind, want.Target)
	all, err := stepsOf(tx, want.FormID)
	if err != nil {
		return err
	}
	at := slices.IndexFunc(all, func(o Step) bool { return o.On && slices.Contains(kinds, o.Kind) })
	switch {
	case at < 0 && want.Target == "":
	case at < 0:
		var made Step
		// The address of Basics is that of the first email step, which is so the first of the list.
		if made, err = appendStep(tx, want); err == nil && want.Kind == StepEmail {
			err = number(tx, append([]Step{made}, all...))
		}
	case want.Target == "":
		err = removeStep(tx, want.FormID, all[at].ID)
	case all[at].Kind != want.Kind || all[at].Target != want.Target:
		_, err = tx.Exec("UPDATE steps SET kind = ?, target = ? WHERE id = ?", want.Kind, want.Target, all[at].ID)
	}
	return err
}
