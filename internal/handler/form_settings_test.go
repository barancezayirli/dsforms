package handler

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/store"
)

func TestNewFormPage(t *testing.T) {
	t.Parallel()
	s, r := setupAdmin(t)
	w := doAdminRequest(t, s, r, "GET", "/admin/forms/new", "")
	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want 200", w.Code)
	}
}

func TestCreateFormValid(t *testing.T) {
	t.Parallel()
	s, r := setupAdmin(t)
	form := url.Values{"name": {"Contact"}, "email_to": {"me@example.com"}}
	w := doAdminRequest(t, s, r, "POST", "/admin/forms/new", form.Encode())
	if w.Code != http.StatusFound {
		t.Errorf("status = %d, want 302", w.Code)
	}
	forms, _ := s.ListForms(access.AllForms())
	if len(forms) != 1 {
		t.Fatalf("forms = %d, want 1", len(forms))
	}
	if forms[0].Name != "Contact" {
		t.Errorf("Name = %q, want Contact", forms[0].Name)
	}
}

func TestCreateFormEmptyName(t *testing.T) {
	t.Parallel()
	s, r := setupAdmin(t)
	form := url.Values{"name": {""}, "email_to": {"me@example.com"}}
	w := doAdminRequest(t, s, r, "POST", "/admin/forms/new", form.Encode())
	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want 200 (re-render)", w.Code)
	}
	if !strings.Contains(w.Body.String(), "error") {
		t.Error("error message not shown")
	}
}

func TestCreateFormEmptyEmail(t *testing.T) {
	t.Parallel()
	s, r := setupAdmin(t)
	form := url.Values{"name": {"Contact"}, "email_to": {""}}
	w := doAdminRequest(t, s, r, "POST", "/admin/forms/new", form.Encode())
	if w.Code != http.StatusFound {
		t.Errorf("status = %d, want 302", w.Code)
	}
}

func TestEditFormPage(t *testing.T) {
	t.Parallel()
	s, r := setupAdmin(t)
	_ = s.CreateForm(store.Form{ID: "f1", Name: "Contact", EmailTo: "me@example.com"})
	w := doAdminRequest(t, s, r, "GET", "/admin/forms/f1/edit", "")
	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want 200", w.Code)
	}
	if !strings.Contains(w.Body.String(), "Contact") {
		t.Error("form name not pre-filled")
	}
}

func TestEditFormPost(t *testing.T) {
	t.Parallel()
	s, r := setupAdmin(t)
	_ = s.CreateForm(store.Form{ID: "f1", Name: "Old", EmailTo: "old@example.com"})
	form := url.Values{"name": {"New"}, "email_to": {"new@example.com"}, "redirect": {"https://x.com"}}
	w := doAdminRequest(t, s, r, "POST", "/admin/forms/f1/edit", form.Encode())
	if w.Code != http.StatusFound {
		t.Errorf("status = %d, want 302", w.Code)
	}
	f, _ := s.GetForm("f1")
	if f.Name != "New" {
		t.Errorf("Name = %q, want New", f.Name)
	}
}

func TestEditFormEmptyName(t *testing.T) {
	t.Parallel()
	s, r := setupAdmin(t)
	_ = s.CreateForm(store.Form{ID: "f1", Name: "Old", EmailTo: "old@example.com"})
	form := url.Values{"name": {""}, "email_to": {"new@example.com"}}
	w := doAdminRequest(t, s, r, "POST", "/admin/forms/f1/edit", form.Encode())
	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want 200 (re-render)", w.Code)
	}
	if !strings.Contains(w.Body.String(), "error") {
		t.Error("error message not shown")
	}
	// Ensure the form was NOT updated.
	f, _ := s.GetForm("f1")
	if f.Name != "Old" {
		t.Errorf("Name = %q, want Old (should not have been updated)", f.Name)
	}
}

func TestEditFormEmptyEmail(t *testing.T) {
	t.Parallel()
	s, r := setupAdmin(t)
	_ = s.CreateForm(store.Form{ID: "f1", Name: "Old", EmailTo: "old@example.com"})
	form := url.Values{"name": {"New"}, "email_to": {""}}
	w := doAdminRequest(t, s, r, "POST", "/admin/forms/f1/edit", form.Encode())
	if w.Code != http.StatusFound {
		t.Errorf("status = %d, want 302", w.Code)
	}
	f, _ := s.GetForm("f1")
	if f.EmailTo != "" {
		t.Errorf("EmailTo = %q, want empty", f.EmailTo)
	}
}

func TestEditFormNotFound(t *testing.T) {
	t.Parallel()
	s, r := setupAdmin(t)
	w := doAdminRequest(t, s, r, "GET", "/admin/forms/nonexistent/edit", "")
	if w.Code != http.StatusNotFound {
		t.Errorf("status = %d, want 404", w.Code)
	}
}

func TestDeleteForm(t *testing.T) {
	t.Parallel()
	s, r := setupAdmin(t)
	_ = s.CreateForm(store.Form{ID: "f1", Name: "Contact", EmailTo: "me@example.com"})
	_, _ = s.TakeSubmission(store.Submission{ID: "s1", FormID: "f1", RawData: `{}`}, store.NoLimit())
	w := doAdminRequest(t, s, r, "POST", "/admin/forms/f1/delete", "")
	if w.Code != http.StatusFound {
		t.Errorf("status = %d, want 302", w.Code)
	}
	_, err := s.GetForm("f1")
	if err == nil {
		t.Error("form still exists after delete")
	}
	subs, _ := s.ListSubmissions("f1")
	if len(subs) != 0 {
		t.Errorf("submissions = %d, want 0 (cascade)", len(subs))
	}
}

func TestDeleteFormNotFound(t *testing.T) {
	t.Parallel()
	s, r := setupAdmin(t)
	w := doAdminRequest(t, s, r, "POST", "/admin/forms/nonexistent/delete", "")
	if w.Code != http.StatusNotFound {
		t.Errorf("status = %d, want 404", w.Code)
	}
}

func TestCreateFormWebhookFields(t *testing.T) {
	t.Parallel()
	s, r := setupAdmin(t)
	form := url.Values{
		"name":           {"Contact"},
		"email_to":       {"me@example.com"},
		"webhook_url":    {"https://hooks.slack.com/services/T00/B00/xxx"},
		"webhook_format": {"slack"},
	}
	w := doAdminRequest(t, s, r, "POST", "/admin/forms/new", form.Encode())
	if w.Code != http.StatusFound {
		t.Errorf("status = %d, want 302", w.Code)
	}
	forms, _ := s.ListForms(access.AllForms())
	if len(forms) != 1 {
		t.Fatalf("forms = %d, want 1", len(forms))
	}
	if forms[0].WebhookURL != "https://hooks.slack.com/services/T00/B00/xxx" {
		t.Errorf("WebhookURL = %q", forms[0].WebhookURL)
	}
	if forms[0].WebhookFormat != "slack" {
		t.Errorf("WebhookFormat = %q", forms[0].WebhookFormat)
	}
}

func TestEditFormWebhookFields(t *testing.T) {
	t.Parallel()
	s, r := setupAdmin(t)
	_ = s.CreateForm(store.Form{ID: "f1", Name: "Old", EmailTo: "old@example.com"})
	form := url.Values{
		"name":           {"New"},
		"email_to":       {"new@example.com"},
		"webhook_url":    {"https://discord.com/api/webhooks/123/abc"},
		"webhook_format": {"discord"},
	}
	w := doAdminRequest(t, s, r, "POST", "/admin/forms/f1/edit", form.Encode())
	if w.Code != http.StatusFound {
		t.Errorf("status = %d, want 302", w.Code)
	}
	f, _ := s.GetForm("f1")
	if f.WebhookURL != "https://discord.com/api/webhooks/123/abc" {
		t.Errorf("WebhookURL = %q", f.WebhookURL)
	}
	if f.WebhookFormat != "discord" {
		t.Errorf("WebhookFormat = %q", f.WebhookFormat)
	}
}

func TestCreateFormEmailOptional(t *testing.T) {
	t.Parallel()
	s, r := setupAdmin(t)
	form := url.Values{
		"name":           {"WebhookOnly"},
		"webhook_url":    {"https://hooks.slack.com/services/T00/B00/xxx"},
		"webhook_format": {"slack"},
	}
	w := doAdminRequest(t, s, r, "POST", "/admin/forms/new", form.Encode())
	if w.Code != http.StatusFound {
		t.Errorf("status = %d, want 302 (email should be optional now)", w.Code)
	}
	forms, _ := s.ListForms(access.AllForms())
	if len(forms) != 1 {
		t.Fatalf("forms = %d, want 1", len(forms))
	}
}

func TestEditFormEmailOptional(t *testing.T) {
	t.Parallel()
	s, r := setupAdmin(t)
	_ = s.CreateForm(store.Form{ID: "f1", Name: "Test", EmailTo: "old@example.com"})
	form := url.Values{"name": {"Test"}, "email_to": {""}}
	w := doAdminRequest(t, s, r, "POST", "/admin/forms/f1/edit", form.Encode())
	if w.Code != http.StatusFound {
		t.Errorf("status = %d, want 302 (email should be optional)", w.Code)
	}
	f, _ := s.GetForm("f1")
	if f.EmailTo != "" {
		t.Errorf("EmailTo = %q, want empty", f.EmailTo)
	}
}

func TestTestWebhookSuccess(t *testing.T) {
	t.Parallel()
	s, r := setupAdmin(t)
	_ = s.CreateForm(store.Form{
		ID: "f1", Name: "Test", EmailTo: "a@b.com",
		WebhookURL: "https://hooks.example.com", WebhookFormat: "generic",
	})
	w := doAdminRequest(t, s, r, "POST", "/admin/forms/f1/test-webhook", "")
	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want 200", w.Code)
	}
	var resp map[string]interface{}
	json.NewDecoder(w.Body).Decode(&resp)
	// noopWebhookSender always succeeds, so we should get success: true
	if resp["success"] != true {
		t.Errorf("success = %v, want true", resp["success"])
	}
}

func TestTestWebhookNoWebhook(t *testing.T) {
	t.Parallel()
	s, r := setupAdmin(t)
	_ = s.CreateForm(store.Form{ID: "f1", Name: "Test", EmailTo: "a@b.com"})
	w := doAdminRequest(t, s, r, "POST", "/admin/forms/f1/test-webhook", "")
	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want 200", w.Code)
	}
	var resp map[string]interface{}
	json.NewDecoder(w.Body).Decode(&resp)
	if resp["success"] != false {
		t.Error("expected success=false for form without webhook")
	}
}

func TestCreateFormWebhookFormatDefaulting(t *testing.T) {
	t.Parallel()
	s, r := setupAdmin(t)
	form := url.Values{
		"name":           {"Test"},
		"webhook_url":    {"https://example.com/hook"},
		"webhook_format": {"teams"}, // invalid format
	}
	w := doAdminRequest(t, s, r, "POST", "/admin/forms/new", form.Encode())
	if w.Code != http.StatusFound {
		t.Errorf("status = %d, want 302", w.Code)
	}
	forms, _ := s.ListForms(access.AllForms())
	if len(forms) != 1 {
		t.Fatalf("forms = %d, want 1", len(forms))
	}
	if forms[0].WebhookFormat != "generic" {
		t.Errorf("WebhookFormat = %q, want generic (default)", forms[0].WebhookFormat)
	}
}

func TestCreateFormWebhookFormatClearedWhenNoURL(t *testing.T) {
	t.Parallel()
	s, r := setupAdmin(t)
	form := url.Values{
		"name":           {"Test"},
		"webhook_url":    {""},
		"webhook_format": {"slack"},
	}
	w := doAdminRequest(t, s, r, "POST", "/admin/forms/new", form.Encode())
	if w.Code != http.StatusFound {
		t.Errorf("status = %d, want 302", w.Code)
	}
	forms, _ := s.ListForms(access.AllForms())
	if forms[0].WebhookFormat != "" {
		t.Errorf("WebhookFormat = %q, want empty (URL is empty)", forms[0].WebhookFormat)
	}
}

func TestCreateFormWebhookInvalidURL(t *testing.T) {
	t.Parallel()
	s, r := setupAdmin(t)
	form := url.Values{
		"name":           {"Test"},
		"webhook_url":    {"not-a-url"},
		"webhook_format": {"generic"},
	}
	w := doAdminRequest(t, s, r, "POST", "/admin/forms/new", form.Encode())
	// Should re-render with error (200), not redirect (302)
	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want 200 (validation error)", w.Code)
	}
	if !strings.Contains(w.Body.String(), "error") {
		t.Error("expected validation error message")
	}
}

// The Redirect field is stored with no validation at all, and a typo in it is
// silent twice over: the redirect itself stops working, and — since it is the
// allowlist for _redirect — every _redirect on that form starts falling back
// with no visible cause. These reject the shapes that cannot be a destination.
//
// Deliberately not a check on which origin: the operator is the trust anchor,
// and an instance that second-guesses its own administrator has no anchor left.

func TestCreateFormRejectsUnusableRedirect(t *testing.T) {
	t.Parallel()
	for _, bad := range []string{"htp://customer.example/thanks", "customer.example/thanks", "javascript:alert(1)"} {
		t.Run(bad, func(t *testing.T) {
			t.Parallel()
			s, r := setupAdmin(t)
			form := url.Values{"name": {"Test"}, "redirect": {bad}}
			w := doAdminRequest(t, s, r, "POST", "/admin/forms/new", form.Encode())
			if w.Code != http.StatusOK {
				t.Errorf("status = %d, want 200 (re-render with the reason)", w.Code)
			}
			if !strings.Contains(w.Body.String(), "Redirect must be") {
				t.Errorf("page did not explain the redirect problem; got:\n%s", w.Body.String())
			}
			if forms, _ := s.ListForms(access.AllForms()); len(forms) != 0 {
				t.Errorf("stored %d forms, want 0 — nothing should be created", len(forms))
			}
		})
	}
}

func TestCreateFormAcceptsUsableRedirects(t *testing.T) {
	t.Parallel()
	for _, ok := range []string{"", "/thanks", "https://customer.example/thanks", "http://customer.example/thanks"} {
		t.Run(ok, func(t *testing.T) {
			t.Parallel()
			s, r := setupAdmin(t)
			form := url.Values{"name": {"Test"}, "redirect": {ok}}
			w := doAdminRequest(t, s, r, "POST", "/admin/forms/new", form.Encode())
			if w.Code != http.StatusFound {
				t.Errorf("status = %d, want 302 — %q is a usable redirect", w.Code, ok)
			}
		})
	}
}

func TestEditFormRejectsUnusableRedirect(t *testing.T) {
	t.Parallel()
	s, r := setupAdmin(t)
	_ = s.CreateForm(store.Form{ID: "f1", Name: "Test", EmailTo: "t@example.com", Redirect: "https://customer.example/thanks"})

	form := url.Values{"name": {"Test"}, "redirect": {"htp://customer.example/thanks"}}
	w := doAdminRequest(t, s, r, "POST", "/admin/forms/f1/edit", form.Encode())
	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want 200 (re-render with the reason)", w.Code)
	}
	// The stored value must be untouched, not half-written.
	got, err := s.GetForm("f1")
	if err != nil {
		t.Fatalf("GetForm: %v", err)
	}
	if got.Redirect != "https://customer.example/thanks" {
		t.Errorf("stored redirect = %q, want the original — a rejected edit must not "+
			"overwrite the working value", got.Redirect)
	}
}
