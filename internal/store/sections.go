package store

import (
	"database/sql"
	"errors"
	"fmt"

	"github.com/barancezayirli/formward/internal/dbconn"
)

// Each section of a form's settings has a write of its own, so that saving one changes nothing
// of another. The fields and the trap are SaveFields. Each returns ErrNotFound if no form with the
// given ID exists.

// SaveBasics names a form and says whom its new messages are sent to.
func (s *Store) SaveBasics(form, name, emailTo string) error {
	return s.write("save basics", func(tx *sql.Tx) error {
		res, err := tx.Exec("UPDATE forms SET name = ? WHERE id = ?", name, form)
		if err := dbconn.Reached(res, err, ErrNotFound); err != nil {
			return err
		}
		f := Form{ID: form, EmailTo: emailTo}
		if err := saveSetting(tx, settingsOf(f)[0], mailKinds); err != nil {
			return err
		}
		return noteForBefore(tx, form)
	})
}

// ErrAddressChanged says that the first email step has another address by now than was shown.
var ErrAddressChanged = errors.New("the address was changed in the meantime")

// SaveBasicsSeen is SaveBasics by somebody who was shown an address. The steps are changed only where
// emailTo is another than shown, and only while the first email step that is on still has the one shown
// ("" where there was none): else it is ErrAddressChanged, and nothing is saved.
func (s *Store) SaveBasicsSeen(form, name, emailTo, shown string) error { panic("todo") }

// SaveStrictness sets the score at which a form holds a message, or 0 for the instance's.
func (s *Store) SaveStrictness(form string, threshold int) error {
	return s.saveSection("save strictness", "UPDATE forms SET spam_threshold = ? WHERE id = ?", threshold, form)
}

// SaveAfterSubmit says where a visitor is led, and which chat is told.
func (s *Store) SaveAfterSubmit(form, redirect, webhookURL, webhookFormat string) error {
	return s.write("save what follows a submit", func(tx *sql.Tx) error {
		var there bool
		if err := tx.QueryRow("SELECT EXISTS (SELECT 1 FROM forms WHERE id = ?)", form).Scan(&there); err != nil {
			return err
		}
		if !there {
			return ErrNotFound
		}
		want := settingsOf(Form{ID: form, Redirect: redirect, WebhookURL: webhookURL, WebhookFormat: webhookFormat})
		if err := saveSetting(tx, want[1], chatKinds); err != nil {
			return err
		}
		if err := saveSetting(tx, want[2], pageKinds); err != nil {
			return err
		}
		return noteForBefore(tx, form)
	})
}

func (s *Store) saveSection(what, statement string, args ...any) error {
	res, err := s.conn().Exec(statement, args...)
	if err := dbconn.Reached(res, err, ErrNotFound); err != nil {
		return fmt.Errorf("%s: %w", what, err)
	}
	return nil
}
