package mail

import (
	netmail "net/mail"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/oldname"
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

func TestMockMailerSendMail(t *testing.T) {
	t.Parallel()
	m := NewMockMailer()
	if err := m.SendMail("to@x.com", "Subj", "Body"); err != nil {
		t.Fatalf("SendMail error = %v", err)
	}
	if !m.Wait(time.Second) {
		t.Fatal("expected SendMail call to be signaled")
	}
	if got := m.SendMailCount(); got != 1 {
		t.Errorf("SendMailCount = %d, want 1", got)
	}
	if m.SentMails[0].To != "to@x.com" || m.SentMails[0].Subject != "Subj" {
		t.Errorf("recorded mail = %+v, want To/Subject set", m.SentMails[0])
	}
}

func TestStripHeaderChars(t *testing.T) {
	t.Parallel()
	cases := map[string]string{
		"normal subject":            "normal subject",
		"inject\r\nBcc: evil@x.com": "injectBcc: evil@x.com",
		"line\nbreak":               "linebreak",
		"carriage\rreturn":          "carriagereturn",
		"":                          "",
	}
	for in, want := range cases {
		if got := stripHeaderChars(in); got != want {
			t.Errorf("stripHeaderChars(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestBuildMailHasParseableDate pins a Date header on confirmation and broadcast
// mail. Without one the relay stamps its own, and receivers that see none at all
// treat the message as more spam-like.
func TestBuildMailHasParseableDate(t *testing.T) {
	t.Parallel()
	m := &Mailer{From: "Formward <noreply@example.com>"}
	sent := time.Date(2025, 1, 15, 10, 30, 0, 0, time.UTC)
	msg := m.buildMail("to@example.com", "Confirm your signup", "Click here", sent)

	hdr, err := netmail.ReadMessage(strings.NewReader(strings.ReplaceAll(msg, "\r\n", "\n")))
	if err != nil {
		t.Fatalf("message does not parse: %v\nmessage:\n%s", err, msg)
	}
	got, err := hdr.Header.Date()
	if err != nil {
		t.Fatalf("Date header does not parse: %v (raw %q)", err, hdr.Header.Get("Date"))
	}
	if !got.Equal(sent) {
		t.Errorf("Date = %v, want %v", got, sent)
	}
}

// TestBuildMailDateNotInjectable keeps the Date header out of reach of caller
// input, alongside the To/Subject stripping.
func TestBuildMailDateNotInjectable(t *testing.T) {
	t.Parallel()
	m := &Mailer{From: "Formward <noreply@example.com>"}
	msg := m.buildMail("to@example.com", "Hi\r\nDate: bogus", "body", time.Date(2025, 1, 15, 10, 30, 0, 0, time.UTC))
	// Count header lines, not substrings: the injected text survives flattened
	// into the Subject line, which is exactly the point — it is no longer a header.
	var dateHeaders int
	for _, line := range strings.Split(msg, "\r\n") {
		if strings.HasPrefix(line, "Date:") {
			dateHeaders++
		}
	}
	if dateHeaders != 1 {
		t.Errorf("want exactly one Date header line, got %d\nmessage:\n%s", dateHeaders, msg)
	}
	if !strings.Contains(msg, "Subject: HiDate: bogus\r\n") {
		t.Errorf("injected CRLF should be stripped into the Subject line\nmessage:\n%s", msg)
	}
}

func TestBuildMessage(t *testing.T) {
	t.Parallel()
	m := &Mailer{
		From:    "Formward <noreply@example.com>",
		BaseURL: "https://forms.example.com",
	}
	form := store.Form{ID: "f1", Name: "Contact", EmailTo: "me@example.com"}
	sub := store.Submission{
		ID:        "s1",
		FormID:    "f1",
		Data:      map[string]string{"name": "Alice", "email": "alice@example.com"},
		IP:        "1.2.3.4",
		CreatedAt: time.Date(2025, 1, 15, 10, 30, 0, 0, time.UTC),
	}
	msg := m.buildMessage(form, sub)
	if msg == "" {
		t.Fatal("message is empty")
	}
	tests := []struct {
		name string
		want string
	}{
		{"subject", "Subject: [Formward] New submission: Contact"},
		{"to", "To: me@example.com"},
		{"from", "From: Formward <noreply@example.com>"},
		{"form name", "Form:      Contact"},
		{"ip", "IP:        1.2.3.4"},
		{"view link", "https://forms.example.com/admin/forms/f1"},
		{"content type", "Content-Type: text/plain; charset=utf-8"},
	}
	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if !strings.Contains(msg, tt.want) {
				t.Errorf("message does not contain %q\nmessage:\n%s", tt.want, msg)
			}
		})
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
			m := &Mailer{From: tc.from, BaseURL: "https://forms.example.com"}
			sent := m.buildMessage(
				store.Form{ID: "f1", Name: tc.form, EmailTo: "me@example.com"},
				store.Submission{ID: "s1", FormID: "f1", Data: map[string]string{"name": "Ada"}, CreatedAt: time.Date(2025, 1, 15, 10, 30, 0, 0, time.UTC)},
			)
			msg, err := netmail.ReadMessage(strings.NewReader(sent))
			if err != nil {
				t.Fatalf("the email does not parse: %v\n%s", err, sent)
			}
			if got, want := msg.Header.Get("Subject"), "[Formward] New submission: "+tc.form; got != want {
				t.Errorf("subject = %q, want %q", got, want)
			}
			if got := msg.Header.Get("From"); got != tc.from {
				t.Errorf("from = %q, want %q as it was typed", got, tc.from)
			}
			ours := strings.ReplaceAll(strings.ReplaceAll(sent, tc.form, ""), tc.from, "")
			for _, hit := range oldname.Find(ours) {
				t.Errorf("the email says %q outside what the owner typed:\n%s", hit.Found, sent)
			}
		})
	}
}
