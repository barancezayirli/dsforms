package handler

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/auth"
	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
	"github.com/go-chi/chi/v5"
)

// theStepPages are the kinds of steps as they are drawn (form.action.pick), and which of them have
// "Send a test": what one says is in form_steps_tried_test.go of the root package.
var theStepPages = []KindPage{
	{store.StepEmail, "Send an email", "to you or a colleague", true},
	{store.StepTwenty, "Save in Twenty", "the person, as a contact", true},
	{store.StepSlack, "Post to Slack", "in a channel", true},
	{store.StepDiscord, "Post to Discord", "in a channel", true},
	{store.StepWaitlist, "Add to a waitlist", "one of yours", false},
	{store.StepWebhook, "Send to a webhook", "as JSON, to any address", true},
	{store.StepPage, "Show a page", "where the visitor lands", false},
}

// TestEachKindOfAStepHasOnePage: one that the store knows and no page does could be neither seen
// nor changed.
func TestEachKindOfAStepHasOnePage(t *testing.T) { // ACT-R3, T34 one list of kinds
	t.Parallel()
	want := map[store.StepKind]KindPage{}
	for _, one := range theStepPages {
		want[one.Kind] = one
	}
	for _, kind := range store.StepKinds {
		if page, there := StepPage(kind); !there || page != want[kind] {
			t.Errorf("ACT-R3 the page of %q is %+v (%v), want %+v", kind, page, there, want[kind])
		}
	}
	for _, kind := range []store.StepKind{"", "generic", "sheet", "Email"} {
		if page, there := StepPage(kind); there {
			t.Errorf("ACT-R3 %q, which is no kind, has the page %+v", kind, page)
		}
	}
}

// muteMail is a mail server that takes the connection and says nothing, until the send is ended.
type muteMail struct {
	mu    sync.Mutex
	ctx   context.Context // of the send
	leave func()          // whoever asked goes away
}

func (m *muteMail) Within(ctx context.Context) Notifier {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ctx = ctx
	return m
}

// noWord is that the server never said whether it took the email.
type noWord struct{ error }

func (noWord) Unconfirmed() string { return "it took all of it, and did not answer" }

func (m *muteMail) SendNotification(store.Form, store.Submission) error {
	m.mu.Lock()
	ctx := m.ctx
	m.mu.Unlock()
	if ctx == nil {
		return errors.New("nothing ends this send")
	}
	m.leave()
	select {
	case <-ctx.Done():
	case <-time.After(support.Hangs):
		return errors.New("whoever asked has gone, and the send goes on")
	}
	return noWord{ctx.Err()}
}

// TestATestEmailHoldsNobodyUp: it has half a minute, and ends with the request that asked for it.
func TestATestEmailHoldsNobodyUp(t *testing.T) { // ACT-R3, E60
	t.Parallel()
	o := anOrganization(t, nil)
	o.has(store.Form{ID: "f", Name: "Contact"})
	ctx, leave := context.WithCancel(t.Context())
	defer leave()
	mail := &muteMail{leave: leave}
	o.h.Mailer = mail
	r := chi.NewRouter()
	r.Post("/admin/forms/{id}/after/new/{kind}", o.h.CreateStep)
	req := httptest.NewRequest(http.MethodPost, "/admin/forms/f/after/new/email", strings.NewReader("target=ada%40example.com&do=test"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	began, w := time.Now(), httptest.NewRecorder()
	r.ServeHTTP(w, req.WithContext(roles.With(auth.WithUser(ctx, access.User{ID: "ada"}), roles.As(roles.Owner))))
	if mail.ctx == nil {
		t.Fatal("ACT-R3 a test email is sent with nothing that ends it")
	}
	if until, there := mail.ctx.Deadline(); !there || until.Sub(began) > time.Since(began)+30*time.Second {
		t.Errorf("ACT-R3 a test email has until %v, from %v; want half a minute at most", until, began)
	}
	if err := mail.ctx.Err(); !errors.Is(err, context.Canceled) {
		t.Errorf("ACT-R3 whoever tried it is gone, and the email ends by %v; want it to end with them", err)
	}
	if page := w.Body.String(); w.Code != http.StatusOK || !strings.Contains(page, mailUnsure) {
		t.Errorf("E60 where the mail server did not say whether it took it, the answer is %d, want that it says so: %.300s", w.Code, page)
	}
}
