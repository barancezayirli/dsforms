package handler

import (
	"sync"
	"time"

	"github.com/barancezayirli/formward/internal/letter"
	"github.com/barancezayirli/formward/internal/store"
)

// mockCall records a single call to SendNotification.
type mockCall struct {
	Form store.Form
	Sub  store.Submission
}

// sentLetter records a single SendLetter call.
type sentLetter struct {
	To      string
	Subject string
	Letter  letter.Letter
}

// mockMailer records calls for testing. Use newMockMailer() or
// newFailingMockMailer() to create.
//
// sendErr makes every send fail — both SendNotification and SendLetter. Without it
// a mock that always succeeds makes any "and then the other delivery still
// happened" assertion vacuous, which is exactly how a restore that skipped its
// webhook whenever email failed stayed green.
//
// Unexported because it is read under mu: an exported field would invite a
// direct write from a test, racing the send it is meant to control.
type mockMailer struct {
	mu      sync.Mutex
	calls   []mockCall
	letters []sentLetter
	sendErr error
	ch      chan struct{}
}

// newMockMailer creates a mockMailer with a signaling channel.
func newMockMailer() *mockMailer {
	return &mockMailer{ch: make(chan struct{}, 10)}
}

// newFailingMockMailer creates a mockMailer whose sends all return err.
func newFailingMockMailer(err error) *mockMailer {
	return &mockMailer{ch: make(chan struct{}, 10), sendErr: err}
}

// SendNotification records the call and signals waiters.
func (m *mockMailer) SendNotification(form store.Form, sub store.Submission) error {
	m.mu.Lock()
	m.calls = append(m.calls, mockCall{Form: form, Sub: sub})
	err := m.sendErr
	m.mu.Unlock()
	m.ch <- struct{}{}
	return err
}

// callCount returns the number of times SendNotification was called.
func (m *mockMailer) callCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.calls)
}

// SendLetter records the call and signals waiters, honouring sendErr.
func (m *mockMailer) SendLetter(to, subject string, l letter.Letter) error {
	m.mu.Lock()
	m.letters = append(m.letters, sentLetter{To: to, Subject: subject, Letter: l})
	err := m.sendErr
	m.mu.Unlock()
	m.ch <- struct{}{}
	return err
}

// letterCount returns the number of SendLetter calls recorded.
func (m *mockMailer) letterCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.letters)
}

// Wait blocks until at least one call is recorded, or timeout elapses.
func (m *mockMailer) Wait(timeout time.Duration) bool {
	select {
	case <-m.ch:
		return true
	case <-time.After(timeout):
		return false
	}
}
