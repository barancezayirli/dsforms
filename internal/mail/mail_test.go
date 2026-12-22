package mail

import (
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/letter"
	"github.com/barancezayirli/formward/internal/oldname"
	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/store"
)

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

// TestTheNewMessageEmailSaysFormward is GRD-R1 and GRD-D7. Only the brackets
// are the product's; the form's name and the sender's address are the owner's.
func TestTheNewMessageEmailSaysFormward(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, form, from string }{
		{"GRD-D7 an ordinary form", "Contact", "Acme <hello@acme.example>"},
		{"GRD-R1 GRD-D7 the owner's own words have the old name", oldname.TypedFormName, oldname.TypedSender},
		{"GRD-D7 the form's name looks like the old subject", "[DSForms] New submission: Contact", "hello@acme.example"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			box := postbox.Open(t)
			m := &Mailer{Host: box.Host, Port: box.Port, From: tc.from, BaseURL: "https://forms.example.com"}
			if err := m.SendNotification(
				store.Form{ID: "f1", Name: tc.form, EmailTo: "me@example.com"},
				store.Submission{ID: "s1", FormID: "f1", Data: map[string]string{"name": "Ada"}, CreatedAt: time.Date(2025, 1, 15, 10, 30, 0, 0, time.UTC)},
			); err != nil {
				t.Fatal(err)
			}
			e := box.Only(t)
			if want := "[Formward] New submission: " + tc.form; e.Subject != want {
				t.Errorf("subject = %q, want %q", e.Subject, want)
			}
			from := e.From.Address
			if e.From.Name != "" {
				from = e.From.Name + " <" + e.From.Address + ">"
			}
			if from != tc.from {
				t.Errorf("from = %q, want %q as it was typed", from, tc.from)
			}
			ours := strings.ReplaceAll(strings.Join([]string{e.Subject, e.Text, e.HTML}, "\n"), tc.form, "")
			for _, hit := range oldname.Find(ours) {
				t.Errorf("the email says %q outside what the owner typed:\n%s", hit.Found, e.Text)
			}
		})
	}
}

// T10-N2: the program sets no limits of its own, so these are what it has. No
// test waits for them.
func TestAMailServerHas30SecondsForAStepAnd5MinutesToConfirm(t *testing.T) {
	t.Parallel()
	for set, want := range map[Limits]Limits{
		{}:                                      {Step: 30 * time.Second, Confirm: 5 * time.Minute},
		{Step: time.Second}:                     {Step: time.Second, Confirm: 5 * time.Minute},
		{Confirm: time.Second}:                  {Step: 30 * time.Second, Confirm: time.Second},
		{Step: time.Second, Confirm: time.Hour}: {Step: time.Second, Confirm: time.Hour},
	} {
		if got := (&Mailer{Limits: set}).limits(); got != want {
			t.Errorf("T10-N2 with %+v set the limits are %+v, want %+v", set, got, want)
		}
	}
}
