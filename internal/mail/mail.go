package mail

import (
	"fmt"
	"net"
	"net/smtp"
	"strings"
	"sync"
	"time"

	"github.com/barancezayirli/formward/internal/letter"
	"github.com/barancezayirli/formward/internal/store"
)

// Mailer sends email over SMTP. It implements every consumer interface main.go
// wires it into — see the var _ block there, which is the list that stays
// correct.
type Mailer struct {
	Host    string
	Port    int
	User    string
	Pass    string
	From    string
	BaseURL string
}

// SendNotification sends an email notification for a new submission.
func (m *Mailer) SendNotification(form store.Form, sub store.Submission) error {
	msg := m.buildMessage(form, sub)
	addr := net.JoinHostPort(m.Host, fmt.Sprintf("%d", m.Port))

	// Skip auth if no credentials (e.g., Mailpit for development)
	var auth smtp.Auth
	if m.User != "" && m.Pass != "" {
		auth = smtp.PlainAuth("", m.User, m.Pass, m.Host)
	}

	from := m.User
	if from == "" {
		from = m.From
	}

	if err := smtp.SendMail(addr, auth, from, []string{form.EmailTo}, []byte(msg)); err != nil {
		return fmt.Errorf("send notification: %w", err)
	}
	return nil
}

func (m *Mailer) buildMessage(form store.Form, sub store.Submission) string {
	var b strings.Builder

	b.WriteString(fmt.Sprintf("From: %s\r\n", m.From))
	b.WriteString(fmt.Sprintf("To: %s\r\n", form.EmailTo))
	b.WriteString(fmt.Sprintf("Subject: [Formward] New submission: %s\r\n", form.Name))
	b.WriteString(fmt.Sprintf("Date: %s\r\n", sub.CreatedAt.Format(time.RFC1123Z)))
	b.WriteString("MIME-Version: 1.0\r\n")
	b.WriteString("Content-Type: text/plain; charset=utf-8\r\n")
	b.WriteString("\r\n")

	b.WriteString(fmt.Sprintf("Form:      %s\r\n", form.Name))
	b.WriteString(fmt.Sprintf("Submitted: %s\r\n", sub.CreatedAt.Format(time.RFC1123Z)))
	b.WriteString(fmt.Sprintf("IP:        %s\r\n", sub.IP))
	b.WriteString("\r\n--- Fields ---\r\n")

	for key, val := range sub.Data {
		b.WriteString(fmt.Sprintf("%-8s %s\r\n", key+":", val))
	}

	b.WriteString("\r\n---\r\n")
	b.WriteString(fmt.Sprintf("View all submissions: %s/admin/forms/%s\r\n", m.BaseURL, form.ID))

	return b.String()
}

// stripHeaderChars removes CR and LF to prevent SMTP header injection when a
// value is interpolated into an email header. Confirmation subjects can contain
// untrusted signup input via template variables.
func stripHeaderChars(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "\r", ""), "\n", "")
}

// SendMail sends a plain-text email to a single recipient. Used for waitlist
// confirmation and broadcast emails (sends to the subscriber, not the admin).
func (m *Mailer) SendMail(to, subject, body string) error {
	to = stripHeaderChars(to)
	subject = stripHeaderChars(subject)
	addr := net.JoinHostPort(m.Host, fmt.Sprintf("%d", m.Port))

	var auth smtp.Auth
	if m.User != "" && m.Pass != "" {
		auth = smtp.PlainAuth("", m.User, m.Pass, m.Host)
	}
	from := m.User
	if from == "" {
		from = m.From
	}

	msg := m.buildMail(to, subject, body, time.Now())

	if err := smtp.SendMail(addr, auth, from, []string{to}, []byte(msg)); err != nil {
		return fmt.Errorf("send mail: %w", err)
	}
	return nil
}

// buildMail assembles a plain-text message. Callers pass to/subject unsanitized;
// stripHeaderChars runs here so no call path can skip it. sent stamps the Date
// header — a message without one is scored as more spam-like by some receivers.
func (m *Mailer) buildMail(to, subject, body string, sent time.Time) string {
	var b strings.Builder
	b.WriteString(fmt.Sprintf("From: %s\r\n", stripHeaderChars(m.From)))
	b.WriteString(fmt.Sprintf("To: %s\r\n", stripHeaderChars(to)))
	b.WriteString(fmt.Sprintf("Subject: %s\r\n", stripHeaderChars(subject)))
	b.WriteString(fmt.Sprintf("Date: %s\r\n", sent.Format(time.RFC1123Z)))
	b.WriteString("MIME-Version: 1.0\r\n")
	b.WriteString("Content-Type: text/plain; charset=utf-8\r\n")
	b.WriteString("\r\n")
	b.WriteString(body)
	return b.String()
}

// SendLetter sends one email, styled and as plain text, to one person.
func (m *Mailer) SendLetter(to, subject string, l letter.Letter) error { panic("todo") }

// MockCall records a single call to SendNotification.
type MockCall struct {
	Form store.Form
	Sub  store.Submission
}

// SentMail records a single SendLetter call.
type SentMail struct {
	To      string
	Subject string
	Letter  letter.Letter
}

// MockMailer records calls for testing. Use NewMockMailer() or
// NewFailingMockMailer() to create.
//
// sendErr makes every send fail — both SendNotification and SendLetter. Without it
// a mock that always succeeds makes any "and then the other delivery still
// happened" assertion vacuous, which is exactly how a restore that skipped its
// webhook whenever email failed stayed green.
//
// Unexported because it is read under mu: an exported field would invite a
// direct write from a test, racing the send it is meant to control.
type MockMailer struct {
	mu        sync.Mutex
	Calls     []MockCall
	SentMails []SentMail
	sendErr   error
	ch        chan struct{}
}

// NewMockMailer creates a MockMailer with a signaling channel.
func NewMockMailer() *MockMailer {
	return &MockMailer{ch: make(chan struct{}, 10)}
}

// NewFailingMockMailer creates a MockMailer whose sends all return err.
func NewFailingMockMailer(err error) *MockMailer {
	return &MockMailer{ch: make(chan struct{}, 10), sendErr: err}
}

// SendNotification records the call and signals waiters.
func (m *MockMailer) SendNotification(form store.Form, sub store.Submission) error {
	m.mu.Lock()
	m.Calls = append(m.Calls, MockCall{Form: form, Sub: sub})
	err := m.sendErr
	m.mu.Unlock()
	m.ch <- struct{}{}
	return err
}

// CallCount returns the number of times SendNotification was called.
func (m *MockMailer) CallCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.Calls)
}

// SendLetter records the call and signals waiters, honouring sendErr.
//
// It ignored sendErr until round 3, while the type's doc said "every send
// fails" — so anyone writing "and the other thing still happens when email
// fails" against the digest, the broadcaster or a waitlist confirmation (all of
// which send through here, not SendNotification) would have got a green test
// against a mailer that quietly succeeded. That is the vacuous assertion this
// field was added to make impossible.
func (m *MockMailer) SendLetter(to, subject string, l letter.Letter) error {
	m.mu.Lock()
	m.SentMails = append(m.SentMails, SentMail{To: to, Subject: subject, Letter: l})
	err := m.sendErr
	m.mu.Unlock()
	m.ch <- struct{}{}
	return err
}

// SendMailCount returns the number of SendLetter calls recorded.
func (m *MockMailer) SendMailCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.SentMails)
}

// Wait blocks until at least one call is recorded, or timeout elapses.
func (m *MockMailer) Wait(timeout time.Duration) bool {
	select {
	case <-m.ch:
		return true
	case <-time.After(timeout):
		return false
	}
}
