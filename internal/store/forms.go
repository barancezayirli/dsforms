package store

import (
	"database/sql"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/sender"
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

// WithoutAddresses is the form as somebody sees it who may not change it: the addresses
// of its chat and of its notifications work like passwords.
func (f Form) WithoutAddresses() Form {
	f.EmailTo, f.WebhookURL = "", ""
	return f
}

// SentAs is the format a notice to the form's webhook goes out in: "slack",
// "discord" or "generic", which is what every other stored value means.
func (f Form) SentAs() string {
	switch f.WebhookFormat {
	case "slack", "discord":
		return f.WebhookFormat
	}
	return "generic"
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
		f.ID, f.Name, sender.WithoutDot(f.EmailTo), f.Redirect, f.WebhookURL, f.WebhookFormat, f.SpamThreshold,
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

// FormNames is the name of each of these forms, by its id, for a list that spans
// forms. Only the forms of a scope that ListForms was asked for are in it.
func FormNames(forms []FormSummary) map[string]string {
	names := make(map[string]string, len(forms))
	for _, f := range forms {
		names[f.ID] = f.Name
	}
	return names
}

// ListForms returns the forms in scope, with unread counts.
//
// The scope filters forms themselves, not just their submissions: a token
// bounded to one form has no business learning that the others exist, and their
// names are often the customer's.
func (s *Store) ListForms(scope access.FormScope) ([]FormSummary, error) {
	scopeClause, scopeArgs := scope.Clause("f.id")
	rows, err := s.conn().Query(`
		SELECT `+formColumns+`,
		       (SELECT COUNT(*) FROM submissions WHERE form_id = f.id AND read = 0 AND is_held = 0)
		FROM forms f
		WHERE 1 = 1`+scopeClause+newestFirst, scopeArgs...)
	if err != nil {
		return nil, fmt.Errorf("list forms: %w", err)
	}
	defer rows.Close()

	var forms []FormSummary
	for rows.Next() {
		var fs FormSummary
		if err := rows.Scan(append(fs.columns(), &fs.UnreadCount)...); err != nil {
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
func (s *Store) Forms(scope access.FormScope) ([]Form, error) {
	clause, args := scope.Clause("id")
	out, err := formRows(s.conn(), clause, args...)
	if err != nil {
		return nil, fmt.Errorf("forms: %w", err)
	}
	return out, nil
}

// formRows is the forms of a database, or of a write, in the order of Forms. clause narrows
// them, as access.FormScope gives one.
func formRows(db interface {
	Query(string, ...any) (*sql.Rows, error)
}, clause string, args ...any) (out []Form, err error) {
	rows, err := db.Query("SELECT "+formColumns+" FROM forms f WHERE 1 = 1"+clause+newestFirst, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var f Form
		if err := rows.Scan(f.columns()...); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// newestFirst is the order forms are listed in, over "forms f". The id settles
// which of two made in the same second comes first.
const newestFirst = " ORDER BY f.created_at DESC, f.id"

// formColumns are the columns of a form, in the order of Form.columns.
const formColumns = "id, name, email_to, redirect, webhook_url, webhook_format, created_at, spam_threshold"

// columns are where a row of formColumns is read into.
func (f *Form) columns() []any {
	return []any{&f.ID, &f.Name, (*address)(&f.EmailTo), &f.Redirect, &f.WebhookURL, &f.WebhookFormat, &f.CreatedAt, &f.SpamThreshold}
}

// address is a form's address as it is read: an older version saved one with the
// dot at the end of its domain, which stays in the database and nowhere else.
type address string

// Scan reads the column, which is never NULL.
func (a *address) Scan(src any) error {
	text, ok := src.(string)
	if !ok {
		return fmt.Errorf("an address that is %T, not a text", src)
	}
	*a = address(sender.WithoutDot(text))
	return nil
}

// UpdateForm updates a form's fields.
// Returns ErrNotFound if no form with the given ID exists.
func (s *Store) UpdateForm(f Form) error {
	result, err := s.conn().Exec(
		"UPDATE forms SET name = ?, email_to = ?, redirect = ?, webhook_url = ?, webhook_format = ?, spam_threshold = ? WHERE id = ?",
		f.Name, sender.WithoutDot(f.EmailTo), f.Redirect, f.WebhookURL, f.WebhookFormat, f.SpamThreshold, f.ID,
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

// FormsTelling is the forms whose new messages go to a mailbox, however its address is typed
// there, in the order of Forms.
func (s *Store) FormsTelling(email string) ([]Form, error) {
	return s.FormsTellingAny([]string{email})
}

// FormsTellingAny is that for several mailboxes: the forms that write to one of them.
func (s *Store) FormsTellingAny(emails []string) ([]Form, error) {
	all, err := formRows(s.conn(), "")
	if err != nil {
		return nil, fmt.Errorf("forms that write to an address: %w", err)
	}
	return telling(all, emails...), nil
}

// StopTelling takes an address off every form whose new messages go to it, and gives those
// forms, as FormsTelling did. They send no email from then on.
func (s *Store) StopTelling(email string) (stopped []Form, err error) {
	err = s.write("stop writing to an address", func(tx *sql.Tx) (err error) {
		stopped, err = stopTelling(tx, email)
		return err
	})
	if err != nil {
		return nil, err
	}
	return stopped, nil
}

// stopTelling is StopTelling of several addresses, in a write that is there.
func stopTelling(tx *sql.Tx, emails ...string) ([]Form, error) {
	all, err := formRows(tx, "")
	if err != nil {
		return nil, err
	}
	stopped := telling(all, emails...)
	for _, f := range stopped {
		if _, err := tx.Exec("UPDATE forms SET email_to = '' WHERE id = ?", f.ID); err != nil {
			return nil, err
		}
	}
	return stopped, nil
}

// telling is those of some forms that write to the mailbox of one of emails. An email that
// names no mailbox has none.
func telling(forms []Form, emails ...string) (out []Form) {
	for _, f := range forms {
		to := mailbox(f.EmailTo)
		if to != "" && slices.ContainsFunc(emails, func(email string) bool { return sender.Folded(to) == sender.Folded(mailbox(email)) }) {
			out = append(out, f)
		}
	}
	return out
}

// mailbox is the address that an email to typed goes to, as whoever sends it reads it, or "".
func mailbox(typed string) string {
	_, address, err := sender.ReadAddress(sender.WithoutDot(sender.TrimBlank(typed)))
	if err != nil || !strings.Contains(address, "@") {
		return ""
	}
	return address
}
