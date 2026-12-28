package store

import (
	"fmt"

	"github.com/barancezayirli/formward/internal/dbconn"
	"github.com/barancezayirli/formward/internal/sender"
)

// Each section of a form's settings has a write of its own, so that saving one changes nothing
// of another. The fields and the trap are SaveFields. Each returns ErrNotFound if no form with the
// given ID exists.

// SaveBasics names a form and says whom its new messages are sent to.
func (s *Store) SaveBasics(form, name, emailTo string) error {
	return s.saveSection("save basics", "UPDATE forms SET name = ?, email_to = ? WHERE id = ?", name, sender.WithoutDot(emailTo), form)
}

// SaveStrictness sets the score at which a form holds a message, or 0 for the instance's.
func (s *Store) SaveStrictness(form string, threshold int) error {
	return s.saveSection("save strictness", "UPDATE forms SET spam_threshold = ? WHERE id = ?", threshold, form)
}

// SaveAfterSubmit says where a visitor is led, and which chat is told.
func (s *Store) SaveAfterSubmit(form, redirect, webhookURL, webhookFormat string) error {
	return s.saveSection("save what follows a submit", "UPDATE forms SET redirect = ?, webhook_url = ?, webhook_format = ? WHERE id = ?",
		redirect, webhookURL, webhookFormat, form)
}

func (s *Store) saveSection(what, statement string, args ...any) error {
	res, err := s.conn().Exec(statement, args...)
	if err := dbconn.Reached(res, err, ErrNotFound); err != nil {
		return fmt.Errorf("%s: %w", what, err)
	}
	return nil
}
