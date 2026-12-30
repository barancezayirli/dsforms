package store

import (
	"database/sql"
	"errors"
	"fmt"
	"slices"

	"github.com/barancezayirli/formward/internal/dbconn"
)

// Each section of a form's settings has a write of its own, so that saving one changes nothing
// of another. The fields and the trap are SaveFields. Each returns ErrNotFound if no form with the
// given ID exists.

// SaveBasics names a form and says whom its new messages are sent to.
func (s *Store) SaveBasics(form, name, emailTo string) error {
	return s.saveBasics(form, name, emailTo, nil)
}

// ErrAddressChanged says that the first email step has another address by now than was shown.
var ErrAddressChanged = errors.New("the address was changed in the meantime")

// SaveBasicsSeen is SaveBasics by somebody who was shown an address. The steps are changed only where
// emailTo is another than shown, and only while the first email step that is on still has the one shown
// ("" where there was none): else it is ErrAddressChanged, and nothing is saved.
func (s *Store) SaveBasicsSeen(form, name, emailTo, shown string) error {
	return s.saveBasics(form, name, emailTo, &shown)
}

// saveBasics is SaveBasics where shown is nil, and else SaveBasicsSeen.
func (s *Store) saveBasics(form, name, emailTo string, shown *string) error {
	return s.write("save basics", func(tx *sql.Tx) error {
		res, err := tx.Exec("UPDATE forms SET name = ? WHERE id = ?", name, form)
		if err := dbconn.Reached(res, err, ErrNotFound); err != nil {
			return err
		}
		want := settingsOf(Form{ID: form, EmailTo: emailTo})[0]
		if shown != nil {
			if kept(StepEmail, emailTo) == kept(StepEmail, *shown) {
				return noteForBefore(tx, form)
			}
			now, err := firstAddress(tx, form)
			if err != nil {
				return err
			}
			if now != kept(StepEmail, *shown) {
				return ErrAddressChanged
			}
		}
		if err := saveSetting(tx, want, mailKinds); err != nil {
			return err
		}
		return noteForBefore(tx, form)
	})
}

// firstAddress is that of the first email step of a form that is on, for every message, "" where
// there is none.
func firstAddress(tx *sql.Tx, form string) (string, error) {
	all, err := stepsOf(tx, form)
	if err != nil {
		return "", err
	}
	if at := slices.IndexFunc(all, func(o Step) bool { return ofForm(o) && o.Kind == StepEmail }); at >= 0 {
		return all[at].Target, nil
	}
	return "", nil
}

// SaveStrictness sets the score at which a form holds a message, or 0 for the instance's.
func (s *Store) SaveStrictness(form string, threshold int) error {
	return s.saveSection("save strictness", "UPDATE forms SET spam_threshold = ? WHERE id = ?", threshold, form)
}

// SaveReady sets the words and the colours of a form's ready-made form. "" for the colours keeps them.
func (s *Store) SaveReady(form, title, button, thanks, colours string) error {
	return s.saveSection("save ready-made form",
		"UPDATE forms SET ready_title = ?, ready_button = ?, ready_thanks = ?, ready_colours = coalesce(NULLIF(?, ''), ready_colours) WHERE id = ?",
		title, button, thanks, colours, form)
}

func (s *Store) saveSection(what, statement string, args ...any) error {
	res, err := s.conn().Exec(statement, args...)
	if err := dbconn.Reached(res, err, ErrNotFound); err != nil {
		return fmt.Errorf("%s: %w", what, err)
	}
	return nil
}
