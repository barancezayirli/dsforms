package handler

import (
	"errors"
	"html/template"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/auth"
	"github.com/barancezayirli/formward/internal/flash"
	"github.com/barancezayirli/formward/internal/mail"
	"github.com/barancezayirli/formward/internal/screen"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/go-chi/chi/v5"
)

func setupQuarantine(t *testing.T) (*store.Store, *mail.MockMailer, *chi.Mux) {
	s, m, _, r := setupQuarantineWithWebhook(t)
	return s, m, r
}

// setupQuarantineWithWebhook also exposes the webhook recorder, for the tests
// that care that a restore makes good on *both* withheld notifications.
func setupQuarantineWithWebhook(t *testing.T) (*store.Store, *mail.MockMailer, *mockWebhookSender, *chi.Mux) {
	t.Helper()
	m := mail.NewMockMailer()
	s, wh, r := setupQuarantineWithMailer(t, m)
	return s, m, wh, r
}

// setupQuarantineWithFailingMailer wires a mailer whose sends all fail, for the
// assertions about what still has to happen when the email does not.
func setupQuarantineWithFailingMailer(t *testing.T) (*store.Store, *chi.Mux, *mockWebhookSender) {
	t.Helper()
	s, wh, r := setupQuarantineWithMailer(t, mail.NewFailingMockMailer(errors.New("smtp: connection refused")))
	return s, r, wh
}

func setupQuarantineWithMailer(t *testing.T, m Notifier) (*store.Store, *mockWebhookSender, *chi.Mux) {
	t.Helper()
	s, err := store.New(":memory:")
	if err != nil {
		t.Fatalf("store.New: %v", err)
	}
	if err := s.CreateForm(store.Form{ID: "f1", Name: "Contact", EmailTo: "me@example.com"}); err != nil {
		t.Fatalf("CreateForm: %v", err)
	}

	base := template.Must(template.New("base").Parse(`{{define "base"}}{{template "content" .}}{{end}}`))
	page := template.Must(template.Must(base.Clone()).Parse(
		`{{define "content"}}{{range .Rows}}<span class="held">{{.ID}}</span>` +
			`<span class="age" data-id="{{.ID}}">{{.Age}}</span>{{end}}` +
			`{{if .Selected}}<span class="sel">{{.Selected.ID}}</span>` +
			`<span class="meter">{{$.MeterPercent}}</span>{{end}}{{end}}` +
			`{{define "held-panel"}}<span class="panel">{{if .Selected}}{{.Selected.ID}}{{end}}</span>{{end}}`))
	// The stub mirrors the real rules.html closely enough to assert on: the
	// problems block is what these tests check, and a stub that omitted it would
	// make a passing test meaningless.
	rules := template.Must(template.Must(base.Clone()).Parse(
		`{{define "content"}}{{range .Block}}<span class="block">{{.Value}}</span>{{end}}` +
			`{{range .Allow}}<span class="allow">{{.Value}}</span>{{end}}` +
			`{{if .Problems}}<div class="problems">{{len .Problems}} rule(s) can never match:` +
			`{{range .Problems}}<span class="problem">{{.Value}} — {{.Reason}}</span>{{end}}</div>{{end}}` +
			`{{if .Error}}<span class="err">{{.Error}}</span>{{end}}{{end}}`))

	wh := newMockWebhookSender()
	h := &QuarantineHandler{
		Store: s,
		Base: Base{
			Nav:       s,
			SecretKey: testSecretKey,
			BaseURL:   "https://example.com",
			Templates: map[string]*template.Template{"quarantine.html": page, "rules.html": rules},
		},
		Notifier:         m,
		Webhook:          wh,
		RetentionDays:    30,
		DefaultThreshold: screen.DefaultThreshold,
	}

	r := chi.NewRouter()
	r.Group(func(r chi.Router) {
		r.Use(auth.RequireAuth(s))
		r.Get("/admin/quarantine", h.Page)
		r.Post("/admin/quarantine/{id}/restore", h.Restore)
		r.Post("/admin/quarantine/{id}/report", h.Report)
		r.Post("/admin/quarantine/delete", h.Delete)
		r.Post("/admin/quarantine/picked", h.Picked)
		r.Get("/admin/rules", h.RulesPage)
		r.Post("/admin/rules", h.AddRule)
		r.Post("/admin/rules/{id}/delete", h.DeleteRule)
	})
	return s, wh, r
}

// flashFrom decodes the flash a response set, so a test can assert what the
// operator was actually told rather than only which status code came back. A
// redirect carries no body, so the message is the only user-visible output of
// most mutations here.
func flashFrom(t *testing.T, w *httptest.ResponseRecorder) (msgType, message string) {
	t.Helper()
	for _, c := range w.Result().Cookies() {
		if c.Name != flash.CookieName {
			continue
		}
		req := httptest.NewRequest("GET", "/", nil)
		req.AddCookie(c)
		return flash.Get(req, httptest.NewRecorder(), testSecretKey)
	}
	return "", ""
}

func seedHeld(t *testing.T, s *store.Store, id string, score int, signals []store.SpamSignal) {
	t.Helper()
	sub := store.Submission{
		ID: id, FormID: "f1",
		Data:      map[string]string{"name": "Bot", "email": "bot@spam.example"},
		RawData:   `{"name":"Bot","email":"bot@spam.example"}`,
		IP:        "203.0.113.5",
		CreatedAt: time.Now().UTC(),
	}
	if err := s.CreateHeldSubmission(sub, score, screen.DefaultThreshold, signals); err != nil {
		t.Fatalf("CreateHeldSubmission(%s): %v", id, err)
	}
}

func TestQuarantinePageListsHeld(t *testing.T) {
	t.Parallel()
	s, _, r := setupQuarantine(t)
	seedHeld(t, s, "h1", 6, []store.SpamSignal{{Check: "markup", Field: "message", Match: "[url=", Weight: 6}})
	seedHeld(t, s, "h2", 12, nil)

	w := doAdminRequest(t, s, r, "GET", "/admin/quarantine", "")
	body := w.Body.String()
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	for _, id := range []string{"h1", "h2"} {
		if !strings.Contains(body, id) {
			t.Errorf("%s not listed", id)
		}
	}
	// The panel defaults to a selection rather than sitting empty beside a full queue.
	if !strings.Contains(body, `class="sel"`) {
		t.Error("no submission selected by default")
	}
}

// The meter's scale is max(12, score), so a submission that scraped in at the
// threshold does not look identical to one that tripled it.
func TestQuarantineMeterScale(t *testing.T) {
	t.Parallel()
	s, _, r := setupQuarantine(t)
	seedHeld(t, s, "h1", 6, nil)

	body := doAdminRequest(t, s, r, "GET", "/admin/quarantine?sel=h1", "").Body.String()
	if !strings.Contains(body, `<span class="meter">50</span>`) {
		t.Errorf("meter should be 50%% for a score of 6 against a scale of 12; got %s", body)
	}
}

func TestQuarantinePanelFragment(t *testing.T) {
	t.Parallel()
	s, _, r := setupQuarantine(t)
	seedHeld(t, s, "h1", 6, nil)
	seedHeld(t, s, "h2", 9, nil)

	req := httptest.NewRequest("GET", "/admin/quarantine?sel=h2", nil)
	req.Header.Set("X-Fragment", "1")
	req.AddCookie(loginCookie(t, s))
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	body := w.Body.String()
	if !strings.Contains(body, `class="panel"`) {
		t.Fatalf("fragment did not render the panel: %q", body)
	}
	if strings.Contains(body, `class="held"`) {
		t.Error("fragment rendered the whole page, not just the panel")
	}
	if !strings.Contains(body, "h2") {
		t.Error("fragment did not honour the requested selection")
	}
}

func TestQuarantineDeletesOnlyWhatWasPicked(t *testing.T) {
	t.Parallel()
	s, _, r := setupQuarantine(t)
	for _, id := range []string{"h1", "h2", "h3"} {
		seedHeld(t, s, id, 6, nil)
	}

	form := url.Values{"ids": {"h1", "h2"}}
	if w := doAdminRequest(t, s, r, "POST", "/admin/quarantine/delete", form.Encode()); w.Code != http.StatusSeeOther {
		t.Fatalf("delete status = %d, want 303", w.Code)
	}
	held, _ := s.HeldSubmissions(store.AllForms(), 10, 0)
	if len(held) != 1 || held[0].ID != "h3" {
		t.Fatalf("after bulk delete: %v, want only h3", held)
	}
}

// A false-positive report has nowhere to go on a self-hosted instance, so it is
// logged rather than discarded. What matters here is that it does not 500 and
// does not delete anything.
func TestQuarantineReportKeepsTheSubmission(t *testing.T) {
	t.Parallel()
	s, _, r := setupQuarantine(t)
	seedHeld(t, s, "h1", 6, nil)

	w := doAdminRequest(t, s, r, "POST", "/admin/quarantine/h1/report", "")
	if w.Code != http.StatusSeeOther {
		t.Fatalf("status = %d, want 303", w.Code)
	}
	held, _ := s.HeldSubmissions(store.AllForms(), 10, 0)
	if len(held) != 1 {
		t.Error("reporting a false positive must not remove the submission")
	}
}

func TestQuarantineReportUnknownID(t *testing.T) {
	t.Parallel()
	s, _, r := setupQuarantine(t)
	if w := doAdminRequest(t, s, r, "POST", "/admin/quarantine/nope/report", ""); w.Code != http.StatusNotFound {
		t.Errorf("status = %d, want 404", w.Code)
	}
}

// A held submission must not be readable through the ordinary submission
// reader. That route auto-marks read, so opening one there would quietly change
// quarantine state from a screen that shows none of the review controls — and
// the URL is guessable from any held id.
func TestSubmissionReaderRejectsHeldSubmissions(t *testing.T) {
	t.Parallel()
	s, _, _ := setupQuarantine(t)
	seedHeld(t, s, "h1", 6, nil)

	base := template.Must(template.New("base").Parse(`{{define "base"}}{{template "content" .}}{{end}}`))
	page := template.Must(template.Must(base.Clone()).Parse(
		`{{define "content"}}<span class="read">{{.Submission.ID}}</span>{{end}}` +
			`{{define "drawer"}}<span class="drawer">{{.Submission.ID}}</span>{{end}}`))

	ah := &AdminHandler{
		Store: s,
		Base: Base{
			Nav: s, SecretKey: testSecretKey, BaseURL: "https://example.com",
			Templates: map[string]*template.Template{"submission_detail.html": page},
		}}
	r := chi.NewRouter()
	r.Group(func(r chi.Router) {
		r.Use(auth.RequireAuth(s))
		r.Get("/admin/forms/{formID}/submissions/{subID}", ah.SubmissionDetail)
	})

	w := doAdminRequest(t, s, r, "GET", "/admin/forms/f1/submissions/h1", "")
	// Pinned to the exact status rather than "not 200": a nil-map panic, a
	// template parse failure or a mis-wired route all produce a non-200 too, so
	// the loose assertion would let a crash masquerade as the guard working.
	//
	// 303 to the quarantine screen, not 404 — the submission exists and the
	// operator should land where the breakdown and the restore control are.
	if w.Code != http.StatusSeeOther {
		t.Fatalf("status = %d, want 303 to the quarantine screen", w.Code)
	}
	if loc := w.Header().Get("Location"); loc != "/admin/quarantine?sel=h1" {
		t.Errorf("Location = %q, want the quarantine screen with h1 selected", loc)
	}

	// And it must not have been marked read as a side effect.
	held, err := s.HeldSubmissions(store.AllForms(), 10, 0)
	if err != nil {
		t.Fatalf("HeldSubmissions: %v", err)
	}
	if len(held) != 1 {
		t.Fatalf("submission left quarantine: %v", held)
	}
	if held[0].Read {
		t.Error("the reader marked a held submission read")
	}
}

// senderLabel must name the same person on every render. It used to range the
// data map twice, so a submission carrying both "name" and "Name" — legal,
// since only ambiguity in the email field is rejected — showed a different
// sender each time the queue was refreshed, and a submission with none of the
// preferred keys showed a wholly arbitrary field value.
func TestSenderLabelIsDeterministic(t *testing.T) {
	t.Parallel()

	cases := []map[string]string{
		{"name": "Alpha", "Name": "Beta", "message": "hi"},
		{"From": "a@x.com", "from": "b@y.com"},
		{"zz": "last", "aa": "first", "mm": "middle"},
		{"Subject": "S", "subject": "T", "SUBJECT": "U"},
	}
	for _, data := range cases {
		first := senderLabel(data)
		for i := 0; i < 200; i++ {
			if got := senderLabel(data); got != first {
				t.Fatalf("senderLabel(%v) returned %q then %q — the queue would reshuffle per render", data, first, got)
			}
		}
	}
}

// The age on the quarantine page is time in quarantine, because it is read
// against "Auto-deleted after 30 days" beside it. A 40-day-old inbox message
// marked as spam a moment ago has 30 days left, not minus ten: showing "40d"
// there would make the sweep look broken, and it is the age the sweep uses.
func TestQuarantinePageShowsTimeInQuarantine(t *testing.T) {
	t.Parallel()
	s, _, r := setupQuarantine(t)
	now := time.Now().UTC()

	if err := s.CreateSubmission(store.Submission{ID: "marked", FormID: "f1", RawData: `{"message":"hi"}`, CreatedAt: now.Add(-40 * 24 * time.Hour)}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.MarkSpam("marked", "admin"); err != nil {
		t.Fatal(err)
	}
	// Held on arrival ten days ago: its age is unchanged by any of this.
	if err := s.CreateHeldSubmission(store.Submission{ID: "arrived", FormID: "f1", RawData: `{"message":"x"}`, CreatedAt: now.Add(-10 * 24 * time.Hour)}, 8, 6, nil); err != nil {
		t.Fatal(err)
	}

	body := doAdminRequest(t, s, r, "GET", "/admin/quarantine", "").Body.String()
	for id, want := range map[string]string{"marked": "just now", "arrived": "10d"} {
		if !strings.Contains(body, `<span class="age" data-id="`+id+`">`+want+`</span>`) {
			t.Errorf("age of %s is not %q in: %s", id, want, body)
		}
	}
}
