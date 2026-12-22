package handler

import (
	"errors"
	"net/http"
	"net/url"
	"testing"
	"testing/synctest"
	"time"

	"github.com/barancezayirli/formward/internal/store"
)

// slowMailer has every email wait until the test lets it go.
type slowMailer struct {
	started chan string
	finish  chan error
}

func (m slowMailer) SendNotification(_ store.Form, sub store.Submission) error {
	m.started <- sub.ID
	err := <-m.finish
	if errors.Is(err, errPanics) {
		panic(err)
	}
	return err
}

var errPanics = errors.New("the mailer breaks")

// The notifications of messages that are given back together go out one after
// another, whatever becomes of each, and nobody waits for them (T11's A4).
func TestNotificationsOfPickedMessagesGoOutOneAfterAnother(t *testing.T) { // spam.quarantine.9
	t.Parallel()
	ids := []string{"h1", "h2", "h3", "h4", "h5"}
	now := time.Now()
	synctest.Test(t, func(t *testing.T) {
		time.Sleep(time.Until(now)) // SQLite has the clock of outside
		m := slowMailer{started: make(chan string, len(ids)), finish: make(chan error)}
		s, _, r := setupQuarantineWithMailer(t, m)
		t.Cleanup(func() {
			close(m.finish)
			synctest.Wait()
			s.Close()
		})
		for _, id := range ids {
			seedHeld(t, s, id, 6, nil)
		}
		w := doAdminRequest(t, s, r, "POST", "/admin/quarantine/picked", url.Values{"do": {"restore"}, "ids": ids}.Encode())
		if w.Code != http.StatusSeeOther {
			t.Fatalf("status = %d, want 303, with no email sent yet", w.Code)
		}
		becomes := map[string]bool{}
		for n, result := range []error{nil, errors.New("smtp: connection refused"), errPanics, nil, nil} {
			synctest.Wait()
			if waiting := len(m.started); waiting != 1 {
				t.Fatalf("%d emails are being sent at once after %d went, want 1", waiting, n)
			}
			becomes[<-m.started] = result == nil
			m.finish <- result
		}
		synctest.Wait()
		if more := len(m.started); more != 0 || len(becomes) != len(ids) {
			t.Errorf("emails went out for %v, and %d more started; want one for each", becomes, more)
		}
		for id, went := range becomes {
			sub, err := s.GetSubmission(id)
			if err != nil {
				t.Fatalf("GetSubmission(%s): %v", id, err)
			}
			if sub.Notified != went {
				t.Errorf("%s: notified = %v, want %v", id, sub.Notified, went)
			}
		}
	})
}
