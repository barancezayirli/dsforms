package mail

import (
	"fmt"
	"net"
	"net/smtp"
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
	Limits  Limits // left empty by the program
}

// Limits is how long a mail server may take. One that is 0 is the program's own.
type Limits struct {
	Step    time.Duration // to connect, and for each step of the talk
	Confirm time.Duration // to answer once it has the whole email
}

// limits are the ones that count for m.
func (m *Mailer) limits() Limits { panic("todo") }

// SendNotification sends the email about a new message to the form's address,
// dated when the message came in.
func (m *Mailer) SendNotification(form store.Form, sub store.Submission) error {
	subject, l := m.newMessage(form, sub)
	if err := m.send(form.EmailTo, subject, l, sub.CreatedAt); err != nil {
		return fmt.Errorf("send notification: %w", err)
	}
	return nil
}

// SendLetter sends one email, styled and as plain text, to one person.
func (m *Mailer) SendLetter(to, subject string, l letter.Letter) error {
	if err := m.send(to, subject, l, time.Now()); err != nil {
		return fmt.Errorf("send mail: %w", err)
	}
	return nil
}

// send puts an email together and hands it to the mail server.
func (m *Mailer) send(to, subject string, l letter.Letter, date time.Time) error {
	to, err := bareAddress(to)
	if err != nil {
		return fmt.Errorf("the address it goes to: %w", err)
	}
	name, from, err := senderOf(m.From)
	if err != nil {
		return fmt.Errorf("the sender's address: %w", err)
	}
	msg, err := compose(name, from, to, subject, l, date)
	if err != nil {
		return err
	}

	// Skip auth if no credentials (e.g., Mailpit for development)
	var auth smtp.Auth
	if m.User != "" && m.Pass != "" {
		auth = smtp.PlainAuth("", m.User, m.Pass, m.Host)
	}
	// The server is told an address alone.
	if m.User != "" {
		from = m.User
	}
	return smtp.SendMail(net.JoinHostPort(m.Host, fmt.Sprintf("%d", m.Port)), auth, from, []string{to}, msg)
}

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
