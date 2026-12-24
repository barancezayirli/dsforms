package handler

import (
	"sync"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/letter"
	"github.com/barancezayirli/formward/internal/store"
)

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

func TestMockMailerRecordsCalls(t *testing.T) {
	t.Parallel()
	m := NewMockMailer()
	form := store.Form{ID: "f1", Name: "Contact", EmailTo: "me@example.com"}
	sub := store.Submission{ID: "s1", FormID: "f1", Data: map[string]string{"name": "Alice"}}
	err := m.SendNotification(form, sub)
	if err != nil {
		t.Fatalf("error = %v", err)
	}
	if m.CallCount() != 1 {
		t.Errorf("CallCount = %d, want 1", m.CallCount())
	}
}

func TestMockMailerWait(t *testing.T) {
	t.Parallel()
	m := NewMockMailer()
	form := store.Form{ID: "f1", Name: "Contact", EmailTo: "me@example.com"}
	sub := store.Submission{ID: "s1", FormID: "f1"}
	go func() {
		m.SendNotification(form, sub)
	}()
	if !m.Wait(time.Second) {
		t.Fatal("Wait timed out")
	}
}

func TestMockMailerSendLetter(t *testing.T) {
	t.Parallel()
	m := NewMockMailer()
	if err := m.SendLetter("to@x.com", "Subj", letter.Letter{Title: "Title"}); err != nil {
		t.Fatalf("SendLetter error = %v", err)
	}
	if !m.Wait(time.Second) {
		t.Fatal("expected SendLetter call to be signaled")
	}
	if got := m.SendMailCount(); got != 1 {
		t.Errorf("SendMailCount = %d, want 1", got)
	}
	if m.SentMails[0].To != "to@x.com" || m.SentMails[0].Subject != "Subj" || m.SentMails[0].Letter.Title != "Title" {
		t.Errorf("recorded mail = %+v, want To/Subject/Letter set", m.SentMails[0])
	}
}
