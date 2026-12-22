package store

import (
	"fmt"
	"time"
)

// Form represents a form endpoint.
type Form struct {
	ID            string
	Name          string
	EmailTo       string
	Redirect      string
	WebhookURL    string
	WebhookFormat string
	CreatedAt     time.Time

	// SpamThreshold overrides the instance-wide threshold for this form.
	// 0 means inherit — not "hold everything", which is why it is not nullable.
	SpamThreshold int
}

// FormSummary is a Form with its unread submission count.
type FormSummary struct {
	Form
	UnreadCount int
}

// CreateForm creates a new form.
func (s *Store) CreateForm(f Form) error {
	_, err := s.conn().Exec(
		"INSERT INTO forms (id, name, email_to, redirect, webhook_url, webhook_format, spam_threshold) VALUES (?, ?, ?, ?, ?, ?, ?)",
		f.ID, f.Name, f.EmailTo, f.Redirect, f.WebhookURL, f.WebhookFormat, f.SpamThreshold,
	)
	if err != nil {
		return fmt.Errorf("create form: %w", err)
	}
	return nil
}

// GetForm returns a form by ID.
func (s *Store) GetForm(id string) (Form, error) {
	var f Form
	err := s.conn().QueryRow(
		"SELECT "+formColumns+" FROM forms WHERE id = ?",
		id,
	).Scan(f.columns()...)
	if err != nil {
		return Form{}, fmt.Errorf("get form: %w", err)
	}
	return f, nil
}

// ListForms returns the forms in scope, with unread counts.
//
// The scope filters forms themselves, not just their submissions: a token
// bounded to one form has no business learning that the others exist, and their
// names are often the customer's.
func (s *Store) ListForms(scope FormScope) ([]FormSummary, error) {
	scopeClause, scopeArgs := scope.clause("f.id")
	rows, err := s.conn().Query(`
		SELECT f.id, f.name, f.email_to, f.redirect, f.webhook_url, f.webhook_format, f.created_at, f.spam_threshold,
		       COUNT(CASE WHEN s.read = 0 AND s.is_held = 0 THEN 1 END) as unread_count
		FROM forms f
		LEFT JOIN submissions s ON s.form_id = f.id
		WHERE 1 = 1`+scopeClause+`
		GROUP BY f.id
		ORDER BY f.created_at DESC
	`, scopeArgs...)
	if err != nil {
		return nil, fmt.Errorf("list forms: %w", err)
	}
	defer rows.Close()

	var forms []FormSummary
	for rows.Next() {
		var fs FormSummary
		if err := rows.Scan(&fs.ID, &fs.Name, &fs.EmailTo, &fs.Redirect, &fs.WebhookURL, &fs.WebhookFormat, &fs.CreatedAt, &fs.SpamThreshold, &fs.UnreadCount); err != nil {
			return nil, fmt.Errorf("list forms: %w", err)
		}
		forms = append(forms, fs)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list forms: %w", err)
	}
	return forms, nil
}

// Forms returns the forms in scope, newest first, without counting their
// messages: the list a page can still show when the counts can't be read.
func (s *Store) Forms(scope FormScope) ([]Form, error) {
	clause, args := scope.clause("id")
	rows, err := s.conn().Query("SELECT "+formColumns+" FROM forms WHERE 1 = 1"+clause+" ORDER BY created_at DESC", args...)
	if err != nil {
		return nil, fmt.Errorf("forms: %w", err)
	}
	defer rows.Close()

	var out []Form
	for rows.Next() {
		var f Form
		if err := rows.Scan(f.columns()...); err != nil {
			return nil, fmt.Errorf("forms: %w", err)
		}
		out = append(out, f)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("forms: %w", err)
	}
	return out, nil
}

// formColumns are the columns of a form, in the order of Form.columns.
const formColumns = "id, name, email_to, redirect, webhook_url, webhook_format, created_at, spam_threshold"

// columns are where a row of formColumns is read into.
func (f *Form) columns() []any {
	return []any{&f.ID, &f.Name, &f.EmailTo, &f.Redirect, &f.WebhookURL, &f.WebhookFormat, &f.CreatedAt, &f.SpamThreshold}
}

// UpdateForm updates a form's fields.
// Returns ErrNotFound if no form with the given ID exists.
func (s *Store) UpdateForm(f Form) error {
	result, err := s.conn().Exec(
		"UPDATE forms SET name = ?, email_to = ?, redirect = ?, webhook_url = ?, webhook_format = ?, spam_threshold = ? WHERE id = ?",
		f.Name, f.EmailTo, f.Redirect, f.WebhookURL, f.WebhookFormat, f.SpamThreshold, f.ID,
	)
	if err != nil {
		return fmt.Errorf("update form: %w", err)
	}
	n, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("update form: %w", err)
	}
	if n == 0 {
		return fmt.Errorf("update form: %w", ErrNotFound)
	}
	return nil
}

// DeleteForm deletes a form and its submissions.
// Returns ErrNotFound if no form with the given ID exists.
func (s *Store) DeleteForm(id string) error {
	result, err := s.conn().Exec("DELETE FROM forms WHERE id = ?", id)
	if err != nil {
		return fmt.Errorf("delete form: %w", err)
	}
	n, _ := result.RowsAffected()
	if n == 0 {
		return fmt.Errorf("delete form: %w", ErrNotFound)
	}
	return nil
}
