package handler

import (
	"fmt"
	"html/template"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/barancezayirli/formward/internal/astcheck"
	"github.com/barancezayirli/formward/internal/auth"
	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/store"
)

type noopWebhookSender struct{}

func (n *noopWebhookSender) Send(form store.Form, sub store.Submission) error {
	return nil
}

func setupAdmin(t *testing.T) (*store.Store, *chi.Mux) {
	t.Helper()
	s, err := store.New(":memory:")
	if err != nil {
		t.Fatalf("store.New error: %v", err)
	}

	// Inline templates for testing using the per-page clone strategy.
	// Each page template uses "base" as the entry point, which delegates to "content".
	baseTmpl := template.Must(template.New("base").Parse(`{{template "content" .}}`))

	dashTmpl, _ := baseTmpl.Clone()
	template.Must(dashTmpl.New("content").Parse(
		`{{range .Cards}}<span class="form-name">{{.Name}}</span><span class="unread">{{.Unread}}</span>{{end}}` +
			`{{if not .Cards}}<p>No forms yet</p>{{end}}` +
			`<span class="stat-forms">{{.TotalForms}}</span>` +
			`<span class="stat-unread">{{.TotalUnread}}</span>` +
			`<span class="stat-all">{{.TotalAll}}</span>`))

	newTmpl, _ := baseTmpl.Clone()
	template.Must(newTmpl.New("content").Parse(
		`{{with .At "name"}}<p class="error">{{.}}</p>{{end}}{{with .At "redirect"}}<p class="error">{{.}}</p>{{end}}{{with .At "webhook_url"}}<p class="error">{{.}}</p>{{end}}<form>new form</form>`))

	editTmpl, _ := baseTmpl.Clone()
	template.Must(editTmpl.New("content").Parse(
		`{{with .At "name"}}<p class="error">{{.}}</p>{{end}}{{with .At "redirect"}}<p class="error">{{.}}</p>{{end}}{{with .At "webhook_url"}}<p class="error">{{.}}</p>{{end}}` +
			`<input value="{{.Form.Name}}"><input value="{{.Form.EmailTo}}">` +
			`<span class="base-url">{{.BaseURL}}</span>`))

	successTmpl := template.Must(template.New("success.html").Parse(`<p>Your message has been sent.</p>`))

	// form_detail template
	detailBase := template.Must(template.New("base").Parse(`{{define "base"}}{{template "content" .}}{{end}}`))
	detailTmpl, _ := detailBase.Clone()
	template.Must(detailTmpl.New("content").Parse(
		`{{if .Submissions}}` +
			`{{range .Submissions}}<span class="sub-id">{{.ID}}</span>{{end}}` +
			`<span class="total">{{.TotalCount}}</span>` +
			`<span class="unread">{{.UnreadCount}}</span>` +
			`<span class="page">{{.Pager.Page}}</span>` +
			`{{if .Pager.HasPrev}}<span class="has-prev">true</span>{{end}}` +
			`{{if .Pager.HasNext}}<span class="has-next">true</span>{{end}}` +
			`{{else}}<p>No submissions yet</p>{{end}}`))

	// submission_detail template
	subDetailBase := template.Must(template.New("base").Parse(`{{define "base"}}{{template "content" .}}{{end}}`))
	subDetailTmpl, _ := subDetailBase.Clone()
	template.Must(subDetailTmpl.New("content").Parse(
		`<span class="sub-id">{{.Submission.ID}}</span>` +
			`<span class="sub-read">{{.Submission.Read}}</span>` +
			`<span class="form-id">{{.Form.ID}}</span>` +
			`{{range $key, $val := .Submission.Data}}<span class="field-{{$key}}">{{$val}}</span>{{end}}`))

	templates := map[string]*template.Template{
		"dashboard.html":         dashTmpl,
		"form_new.html":          newTmpl,
		"form_edit.html":         editTmpl,
		"success.html":           successTmpl,
		"form_detail.html":       detailTmpl,
		"submission_detail.html": subDetailTmpl,
	}

	ah := &AdminHandler{
		Limits: NoLimits{},
		Store:  s,
		Base: Base{
			Nav:       s,
			Everyone:  roles.Everything(),
			SecretKey: testSecretKey,
			BaseURL:   "https://example.com",
			Templates: templates,
		},
		Webhook: &noopWebhookSender{},
	}

	r := chi.NewRouter()
	r.Group(func(r chi.Router) {
		r.Use(auth.RequireAuth(s, "", nil))
		r.Get("/admin/forms", ah.Dashboard)
		r.Get("/admin/forms/new", ah.NewFormPage)
		r.Post("/admin/forms/new", ah.CreateForm)
		r.Get("/admin/forms/{id}/edit", ah.EditFormPage)
		r.Post("/admin/forms/{id}/edit", ah.EditForm)
		r.Post("/admin/forms/{id}/delete", ah.DeleteForm)
		r.Get("/admin/forms/{id}", ah.FormDetail)
		r.Post("/admin/forms/{id}/read-all", ah.MarkAllRead)
		r.Post("/admin/forms/{id}/submissions/bulk-delete", ah.BulkDeleteSubmissions)
		r.Get("/admin/forms/{id}/export", ah.ExportCSV)
		r.Get("/admin/forms/{formID}/submissions/{subID}", ah.SubmissionDetail)
		r.Post("/admin/submissions/{id}/delete", ah.DeleteSubmission)
		r.Post("/admin/forms/{id}/test-webhook", ah.TestWebhook)
	})
	r.Get("/success", ah.Success)

	return s, r
}

// cookieOf signs a person in, by user name.
func cookieOf(t *testing.T, s *store.Store, username string) *http.Cookie {
	t.Helper()
	person, err := s.GetUserByUsername(username)
	if err != nil {
		t.Fatalf("read the user %s: %v", username, err)
	}
	token, err := s.CreateSession(person, 30*24*time.Hour)
	if err != nil {
		t.Fatalf("sign %s in: %v", username, err)
	}
	return auth.CreateSessionCookie(token, "https://example.com")
}

// loginCookie is the cookie of the first user, whom every install has.
func loginCookie(t *testing.T, s *store.Store) *http.Cookie {
	t.Helper()
	return cookieOf(t, s, "admin")
}

func doAdminRequest(t *testing.T, s *store.Store, r *chi.Mux, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	return doAdminRequestAs(t, loginCookie(t, s), r, method, path, body)
}

// doAdminRequestAs takes the session cookie rather than minting one, for tests
// that must authenticate *before* they break the database — a login attempt
// against a broken store never reaches the handler under test.
func doAdminRequestAs(t *testing.T, cookie *http.Cookie, r *chi.Mux, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	kind := ""
	if body != "" {
		kind = "application/x-www-form-urlencoded"
	}
	return sendAs(t, cookie, r, method, path, strings.NewReader(body), kind)
}

// sendAs is doAdminRequestAs with a body of any kind, such as a file.
func sendAs(t *testing.T, cookie *http.Cookie, r http.Handler, method, path string, body io.Reader, kind string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, body)
	if kind != "" {
		req.Header.Set("Content-Type", kind)
	}
	req.AddCookie(cookie)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	astcheck.Seen(t, 0, method+" "+path, wentWrong(w.Code, w.Header().Get("Location")))
	return w
}

// wentWrong says in what an answer is not the one that somebody who takes a step waits for, or "".
func wentWrong(code int, to string) string {
	switch {
	case code >= 400:
		return fmt.Sprintf("is answered %d", code)
	case strings.HasPrefix(to, "/admin/login"):
		return "is asked to sign in"
	}
	return ""
}

func TestDashboardReturns200(t *testing.T) {
	t.Parallel()
	s, r := setupAdmin(t)
	w := doAdminRequest(t, s, r, "GET", "/admin/forms", "")
	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want 200", w.Code)
	}
}

func TestDashboardListsForms(t *testing.T) {
	t.Parallel()
	s, r := setupAdmin(t)
	_ = s.CreateForm(store.Form{ID: "f1", Name: "Contact", EmailTo: "a@b.com"})
	_ = s.CreateForm(store.Form{ID: "f2", Name: "Support", EmailTo: "c@d.com"})
	w := doAdminRequest(t, s, r, "GET", "/admin/forms", "")
	body := w.Body.String()
	if !strings.Contains(body, "Contact") {
		t.Error("Contact not in body")
	}
	if !strings.Contains(body, "Support") {
		t.Error("Support not in body")
	}
}

func TestDashboardUnreadCounts(t *testing.T) {
	t.Parallel()
	s, r := setupAdmin(t)
	_ = s.CreateForm(store.Form{ID: "f1", Name: "Contact", EmailTo: "a@b.com"})
	_, _ = s.TakeSubmission(store.Submission{ID: "s1", FormID: "f1", RawData: `{"a":"b"}`}, store.NoLimit())
	_, _ = s.TakeSubmission(store.Submission{ID: "s2", FormID: "f1", RawData: `{"a":"b"}`}, store.NoLimit())
	_ = s.MarkRead("s1")
	w := doAdminRequest(t, s, r, "GET", "/admin/forms", "")
	// Unread count should be 1
	if !strings.Contains(w.Body.String(), ">1<") {
		t.Error("unread count 1 not found")
	}
}

func TestDashboardStatStrip(t *testing.T) {
	t.Parallel()
	s, r := setupAdmin(t)
	_ = s.CreateForm(store.Form{ID: "f1", Name: "Contact", EmailTo: "a@b.com"})
	_, _ = s.TakeSubmission(store.Submission{ID: "s1", FormID: "f1", RawData: `{}`}, store.NoLimit())
	_, _ = s.TakeSubmission(store.Submission{ID: "s2", FormID: "f1", RawData: `{}`}, store.NoLimit())
	w := doAdminRequest(t, s, r, "GET", "/admin/forms", "")
	body := w.Body.String()
	if !strings.Contains(body, ">1<") {
		t.Error("total forms 1 not found")
	} // TotalForms
	if !strings.Contains(body, ">2<") {
		t.Error("stats 2 not found")
	} // TotalUnread or TotalAll
}

func TestDashboardEmptyState(t *testing.T) {
	t.Parallel()
	s, r := setupAdmin(t)
	w := doAdminRequest(t, s, r, "GET", "/admin/forms", "")
	if !strings.Contains(w.Body.String(), "No forms yet") {
		t.Error("empty state not shown")
	}
}

func TestSuccess(t *testing.T) {
	t.Parallel()
	_, r := setupAdmin(t)
	req := httptest.NewRequest("GET", "/success", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want 200", w.Code)
	}
	if !strings.Contains(w.Body.String(), "message has been sent") {
		t.Error("success message not in body")
	}
}

func TestFormDetailReturns200(t *testing.T) {
	t.Parallel()
	s, r := setupAdmin(t)
	_ = s.CreateForm(store.Form{ID: "f1", Name: "Contact", EmailTo: "a@b.com"})
	_, _ = s.TakeSubmission(store.Submission{ID: "s1", FormID: "f1", RawData: `{"name":"Alice"}`}, store.NoLimit())
	w := doAdminRequest(t, s, r, "GET", "/admin/forms/f1", "")
	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want 200", w.Code)
	}
}

func TestFormDetailEmptyState(t *testing.T) {
	t.Parallel()
	s, r := setupAdmin(t)
	_ = s.CreateForm(store.Form{ID: "f1", Name: "C", EmailTo: "a@b.com"})
	w := doAdminRequest(t, s, r, "GET", "/admin/forms/f1", "")
	if !strings.Contains(w.Body.String(), "No submissions") {
		t.Error("empty state not shown")
	}
}

func TestFormDetailPagination(t *testing.T) {
	t.Parallel()
	s, r := setupAdmin(t)
	_ = s.CreateForm(store.Form{ID: "f1", Name: "C", EmailTo: "a@b.com"})
	// More than one page. The default page size is 25 (the design's Rows
	// selector offers 25/50/100), so 30 rows spill onto a second page.
	for i := 1; i <= 30; i++ {
		_, _ = s.TakeSubmission(store.Submission{
			ID:      fmt.Sprintf("s%02d", i),
			FormID:  "f1",
			RawData: `{"name":"Test"}`,
		}, store.NoLimit())
	}
	// Page 1 should show has-next but not has-prev
	w := doAdminRequest(t, s, r, "GET", "/admin/forms/f1", "")
	body := w.Body.String()
	if !strings.Contains(body, `has-next`) {
		t.Error("page 1 should show has-next")
	}
	if strings.Contains(body, `has-prev`) {
		t.Error("page 1 should not show has-prev")
	}

	// Page 2 should show has-prev but not has-next
	w = doAdminRequest(t, s, r, "GET", "/admin/forms/f1?page=2", "")
	body = w.Body.String()
	if !strings.Contains(body, `has-prev`) {
		t.Error("page 2 should show has-prev")
	}
	if strings.Contains(body, `has-next`) {
		t.Error("page 2 should not show has-next")
	}
}

func TestSubmissionDetailReturns200(t *testing.T) {
	t.Parallel()
	s, r := setupAdmin(t)
	_ = s.CreateForm(store.Form{ID: "f1", Name: "Contact", EmailTo: "a@b.com"})
	_, _ = s.TakeSubmission(store.Submission{ID: "s1", FormID: "f1", RawData: `{"name":"Alice"}`}, store.NoLimit())
	w := doAdminRequest(t, s, r, "GET", "/admin/forms/f1/submissions/s1", "")
	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want 200", w.Code)
	}
	body := w.Body.String()
	if !strings.Contains(body, "s1") {
		t.Error("submission ID not in body")
	}
}

func TestSubmissionDetailAutoMarksRead(t *testing.T) {
	t.Parallel()
	s, r := setupAdmin(t)
	_ = s.CreateForm(store.Form{ID: "f1", Name: "C", EmailTo: "a@b.com"})
	_, _ = s.TakeSubmission(store.Submission{ID: "s1", FormID: "f1", RawData: `{"name":"Alice"}`}, store.NoLimit())
	// Before viewing, s1 is unread
	sub, _ := s.GetSubmission("s1")
	if sub.Read {
		t.Fatal("submission should be unread before viewing")
	}
	// View the submission detail (auto-marks as read)
	doAdminRequest(t, s, r, "GET", "/admin/forms/f1/submissions/s1", "")
	// After viewing, s1 should be read
	sub, _ = s.GetSubmission("s1")
	if !sub.Read {
		t.Error("submission should be marked read after viewing detail page")
	}
}

func TestSubmissionDetailNotFound(t *testing.T) {
	t.Parallel()
	s, r := setupAdmin(t)
	_ = s.CreateForm(store.Form{ID: "f1", Name: "C", EmailTo: "a@b.com"})
	w := doAdminRequest(t, s, r, "GET", "/admin/forms/f1/submissions/nonexistent", "")
	if w.Code != http.StatusNotFound {
		t.Errorf("status = %d, want 404", w.Code)
	}
}

func TestMarkAllReadPost(t *testing.T) {
	t.Parallel()
	s, r := setupAdmin(t)
	_ = s.CreateForm(store.Form{ID: "f1", Name: "C", EmailTo: "a@b.com"})
	_, _ = s.TakeSubmission(store.Submission{ID: "s1", FormID: "f1", RawData: `{}`}, store.NoLimit())
	_, _ = s.TakeSubmission(store.Submission{ID: "s2", FormID: "f1", RawData: `{}`}, store.NoLimit())
	w := doAdminRequest(t, s, r, "POST", "/admin/forms/f1/read-all", "")
	if w.Code != http.StatusFound {
		t.Errorf("status = %d, want 302", w.Code)
	}
	count, _ := s.UnreadCount("f1")
	if count != 0 {
		t.Errorf("unread = %d, want 0", count)
	}
}

func TestDeleteSubmissionPost(t *testing.T) {
	t.Parallel()
	s, r := setupAdmin(t)
	_ = s.CreateForm(store.Form{ID: "f1", Name: "C", EmailTo: "a@b.com"})
	_, _ = s.TakeSubmission(store.Submission{ID: "s1", FormID: "f1", RawData: `{}`}, store.NoLimit())
	w := doAdminRequest(t, s, r, "POST", "/admin/submissions/s1/delete", "")
	if w.Code != http.StatusFound {
		t.Errorf("status = %d, want 302", w.Code)
	}
	subs, _ := s.ListSubmissions("f1")
	if len(subs) != 0 {
		t.Errorf("submissions = %d, want 0", len(subs))
	}
}

func TestBulkDeleteSubmissionsPost(t *testing.T) {
	t.Parallel()
	s, r := setupAdmin(t)
	_ = s.CreateForm(store.Form{ID: "f1", Name: "C", EmailTo: "a@b.com"})
	_, _ = s.TakeSubmission(store.Submission{ID: "s1", FormID: "f1", RawData: `{}`}, store.NoLimit())
	_, _ = s.TakeSubmission(store.Submission{ID: "s2", FormID: "f1", RawData: `{}`}, store.NoLimit())
	_, _ = s.TakeSubmission(store.Submission{ID: "s3", FormID: "f1", RawData: `{}`}, store.NoLimit())
	w := doAdminRequest(t, s, r, "POST", "/admin/forms/f1/submissions/bulk-delete", "ids=s1&ids=s3")
	if w.Code != http.StatusFound {
		t.Errorf("status = %d, want 302", w.Code)
	}
	subs, _ := s.ListSubmissions("f1")
	if len(subs) != 1 || subs[0].ID != "s2" {
		t.Errorf("subs = %+v, want only s2 remaining", subs)
	}
}

func TestBulkDeleteSubmissionsScopedToForm(t *testing.T) {
	t.Parallel()
	s, r := setupAdmin(t)
	_ = s.CreateForm(store.Form{ID: "f1", Name: "C", EmailTo: "a@b.com"})
	_ = s.CreateForm(store.Form{ID: "f2", Name: "D", EmailTo: "a@b.com"})
	_, _ = s.TakeSubmission(store.Submission{ID: "s1", FormID: "f1", RawData: `{}`}, store.NoLimit())
	_, _ = s.TakeSubmission(store.Submission{ID: "s2", FormID: "f2", RawData: `{}`}, store.NoLimit())
	w := doAdminRequest(t, s, r, "POST", "/admin/forms/f1/submissions/bulk-delete", "ids=s1&ids=s2")
	if w.Code != http.StatusFound {
		t.Errorf("status = %d, want 302", w.Code)
	}
	subs, _ := s.ListSubmissions("f2")
	if len(subs) != 1 {
		t.Errorf("f2 submissions = %d, want 1 (cross-form bulk delete must not happen)", len(subs))
	}
}

func TestBulkDeleteSubmissionsNoIDs(t *testing.T) {
	t.Parallel()
	s, r := setupAdmin(t)
	_ = s.CreateForm(store.Form{ID: "f1", Name: "C", EmailTo: "a@b.com"})
	_, _ = s.TakeSubmission(store.Submission{ID: "s1", FormID: "f1", RawData: `{}`}, store.NoLimit())
	w := doAdminRequest(t, s, r, "POST", "/admin/forms/f1/submissions/bulk-delete", "")
	if w.Code != http.StatusFound {
		t.Errorf("status = %d, want 302", w.Code)
	}
	subs, _ := s.ListSubmissions("f1")
	if len(subs) != 1 {
		t.Errorf("submissions = %d, want 1 (no ids must delete nothing)", len(subs))
	}
}

func TestDeleteSubmissionNotFound(t *testing.T) {
	t.Parallel()
	s, r := setupAdmin(t)
	w := doAdminRequest(t, s, r, "POST", "/admin/submissions/nonexistent/delete", "")
	if w.Code != http.StatusNotFound {
		t.Errorf("status = %d, want 404", w.Code)
	}
}
