package store

import (
	"testing"

	"golang.org/x/crypto/bcrypt"
)

func mustNew(t *testing.T) *Store {
	t.Helper()
	s, err := New(":memory:")
	if err != nil {
		t.Fatalf("New(:memory:) failed: %v", err)
	}
	return s
}

func TestNew(t *testing.T) {
	t.Parallel()
	s, err := New(":memory:")
	if err != nil {
		t.Fatalf("New(:memory:) error = %v", err)
	}
	if s == nil {
		t.Fatal("New(:memory:) returned nil Store")
	}
}

func TestMigrationsIdempotent(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := dir + "/test.db"
	s1, err := New(path)
	if err != nil {
		t.Fatalf("first New() error = %v", err)
	}
	_ = s1
	s2, err := New(path)
	if err != nil {
		t.Fatalf("second New() error = %v", err)
	}
	_ = s2
}

func TestDefaultUserSeeded(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	u, err := s.GetUserByUsername("admin")
	if err != nil {
		t.Fatalf("GetUserByUsername(admin) error = %v", err)
	}
	if u.Username != "admin" {
		t.Errorf("Username = %q, want %q", u.Username, "admin")
	}
	if !u.IsDefaultPassword {
		t.Error("IsDefaultPassword = false, want true")
	}
}

func TestDefaultUserNotReseeded(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := dir + "/test.db"
	s1, err := New(path)
	if err != nil {
		t.Fatalf("first New() error = %v", err)
	}
	u, _ := s1.GetUserByUsername("admin")
	_ = s1.UpdatePassword(u.ID, "newpassphrase")

	s2, err := New(path)
	if err != nil {
		t.Fatalf("second New() error = %v", err)
	}
	u2, _ := s2.GetUserByUsername("admin")
	err = bcrypt.CompareHashAndPassword([]byte(u2.passwordHash), []byte("newpassphrase"))
	if err != nil {
		t.Error("admin password was re-seeded, expected it to remain changed")
	}
}

func TestCreateFormGetFormRoundTrip(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	f := Form{
		ID:      "form-1",
		Name:    "Contact",
		EmailTo: "me@example.com",
	}
	if err := s.CreateForm(f); err != nil {
		t.Fatalf("CreateForm error = %v", err)
	}
	got, err := s.GetForm("form-1")
	if err != nil {
		t.Fatalf("GetForm error = %v", err)
	}
	if got.Name != "Contact" {
		t.Errorf("Name = %q, want %q", got.Name, "Contact")
	}
	if got.EmailTo != "me@example.com" {
		t.Errorf("EmailTo = %q, want %q", got.EmailTo, "me@example.com")
	}
}

func TestListFormsWithUnreadCount(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	f := Form{ID: "form-1", Name: "Contact", EmailTo: "me@example.com"}
	_ = s.CreateForm(f)
	_ = s.CreateSubmission(Submission{ID: "sub-1", FormID: "form-1", RawData: `{"name":"Alice"}`})
	_ = s.CreateSubmission(Submission{ID: "sub-2", FormID: "form-1", RawData: `{"name":"Bob"}`})
	_ = s.MarkRead("sub-1")

	forms, err := s.ListForms(AllForms())
	if err != nil {
		t.Fatalf("error = %v", err)
	}
	if len(forms) != 1 {
		t.Fatalf("len = %d, want 1", len(forms))
	}
	if forms[0].UnreadCount != 1 {
		t.Errorf("UnreadCount = %d, want 1", forms[0].UnreadCount)
	}
}

func TestUpdateForm(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	f := Form{ID: "form-1", Name: "Old", EmailTo: "old@example.com"}
	_ = s.CreateForm(f)
	f.Name = "New"
	f.EmailTo = "new@example.com"
	f.Redirect = "https://example.com/thanks"
	if err := s.UpdateForm(f); err != nil {
		t.Fatalf("error = %v", err)
	}
	got, _ := s.GetForm("form-1")
	if got.Name != "New" {
		t.Errorf("Name = %q, want %q", got.Name, "New")
	}
	if got.Redirect != "https://example.com/thanks" {
		t.Errorf("Redirect = %q, want %q", got.Redirect, "https://example.com/thanks")
	}
}

func TestDeleteFormCascades(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	f := Form{ID: "form-1", Name: "Contact", EmailTo: "me@example.com"}
	_ = s.CreateForm(f)
	_ = s.CreateSubmission(Submission{ID: "sub-1", FormID: "form-1", RawData: `{"a":"b"}`})
	if err := s.DeleteForm("form-1"); err != nil {
		t.Fatalf("error = %v", err)
	}
	subs, _ := s.ListSubmissions("form-1")
	if len(subs) != 0 {
		t.Errorf("submissions len = %d, want 0 after cascade delete", len(subs))
	}
}

func TestGetFormNotFound(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	_, err := s.GetForm("nonexistent-id")
	if err == nil {
		t.Fatal("expected error for nonexistent form ID, got nil")
	}
}

func TestDB(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	if s.DB() == nil {
		t.Fatal("DB() returned nil")
	}
}

func TestCreateFormWithWebhook(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	f := Form{
		ID:            "form-wh",
		Name:          "Webhook Form",
		EmailTo:       "me@example.com",
		WebhookURL:    "https://hooks.slack.com/services/T00/B00/xxx",
		WebhookFormat: "slack",
	}
	if err := s.CreateForm(f); err != nil {
		t.Fatalf("CreateForm error = %v", err)
	}
	got, err := s.GetForm("form-wh")
	if err != nil {
		t.Fatalf("GetForm error = %v", err)
	}
	if got.WebhookURL != "https://hooks.slack.com/services/T00/B00/xxx" {
		t.Errorf("WebhookURL = %q, want webhook URL", got.WebhookURL)
	}
	if got.WebhookFormat != "slack" {
		t.Errorf("WebhookFormat = %q, want slack", got.WebhookFormat)
	}
}

func TestUpdateFormWebhookFields(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	f := Form{ID: "form-wh2", Name: "Test", EmailTo: "a@b.com"}
	_ = s.CreateForm(f)
	f.WebhookURL = "https://discord.com/api/webhooks/123/abc"
	f.WebhookFormat = "discord"
	if err := s.UpdateForm(f); err != nil {
		t.Fatalf("UpdateForm error = %v", err)
	}
	got, _ := s.GetForm("form-wh2")
	if got.WebhookURL != "https://discord.com/api/webhooks/123/abc" {
		t.Errorf("WebhookURL = %q, want discord URL", got.WebhookURL)
	}
	if got.WebhookFormat != "discord" {
		t.Errorf("WebhookFormat = %q, want discord", got.WebhookFormat)
	}
}

func TestGetFormDefaultWebhookEmpty(t *testing.T) {
	t.Parallel()
	s := mustNew(t)
	f := Form{ID: "form-no-wh", Name: "NoWH", EmailTo: "a@b.com"}
	_ = s.CreateForm(f)
	got, _ := s.GetForm("form-no-wh")
	if got.WebhookURL != "" {
		t.Errorf("WebhookURL = %q, want empty", got.WebhookURL)
	}
	if got.WebhookFormat != "" {
		t.Errorf("WebhookFormat = %q, want empty", got.WebhookFormat)
	}
}

// TestInMemoryStoreIsOneDatabase guards a trap that made the whole test suite
// quietly fragile: database/sql pools connections, and each new connection to
// an in-memory database gets its own private, empty one. Any concurrent access
// could therefore hit "no such table", and nothing noticed until a handler
// under test started a goroutine.
func TestInMemoryStoreIsOneDatabase(t *testing.T) {
	t.Parallel()
	s := mustNew(t)

	if err := s.CreateForm(Form{ID: "f1", Name: "Contact"}); err != nil {
		t.Fatalf("CreateForm: %v", err)
	}

	// Hammer it from several goroutines; a second connection would surface as
	// a missing table rather than as a race.
	errs := make(chan error, 16)
	for i := 0; i < 16; i++ {
		go func() {
			_, err := s.GetForm("f1")
			errs <- err
		}()
	}
	for i := 0; i < 16; i++ {
		if err := <-errs; err != nil {
			t.Fatalf("concurrent read hit a different database: %v", err)
		}
	}
}
