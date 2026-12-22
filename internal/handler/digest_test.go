package handler

import (
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/oldname"
	"github.com/barancezayirli/formward/internal/store"
)

type stubMailer struct {
	to, subject, body string
	calls             int
	err               error
}

func (m *stubMailer) SendMail(to, subject, body string) error {
	m.calls++
	m.to, m.subject, m.body = to, subject, body
	return m.err
}

func digestFixture(t *testing.T) (*store.Store, *stubMailer, *Digest) {
	t.Helper()
	s, err := store.New(":memory:")
	if err != nil {
		t.Fatalf("store.New: %v", err)
	}
	if err := s.CreateForm(store.Form{ID: "f1", Name: "Contact"}); err != nil {
		t.Fatalf("CreateForm: %v", err)
	}
	m := &stubMailer{}
	return s, m, &Digest{
		Store: s, Mailer: m, To: "ops@example.com",
		BaseURL: "https://forms.example.com/", Retention: 30,
	}
}

// An empty daily email trains people to ignore the ones that matter.
func TestDigestSaysNothingWhenNothingIsHeld(t *testing.T) {
	t.Parallel()
	_, m, d := digestFixture(t)

	sent, err := d.Run()
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if sent {
		t.Error("a digest was sent with nothing held")
	}
	if m.calls != 0 {
		t.Errorf("mailer called %d times, want 0", m.calls)
	}
}

func TestDigestSummarisesHeldSubmissions(t *testing.T) {
	t.Parallel()
	s, m, d := digestFixture(t)

	for i, id := range []string{"h1", "h2"} {
		if err := s.CreateHeldSubmission(store.Submission{
			ID: id, FormID: "f1",
			Data:      map[string]string{"name": "Bot " + id, "message": "buy cheap pills at evil.example"},
			RawData:   `{"name":"Bot ` + id + `","message":"buy cheap pills at evil.example"}`,
			CreatedAt: time.Now().UTC(),
		}, 6+i, 6, []store.SpamSignal{{Check: "markup", Field: "message", Match: "[url=", Weight: 6}}); err != nil {
			t.Fatalf("CreateHeldSubmission: %v", err)
		}
	}

	sent, err := d.Run()
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if !sent || m.calls != 1 {
		t.Fatalf("sent = %v, calls = %d, want one digest", sent, m.calls)
	}
	if m.to != "ops@example.com" {
		t.Errorf("to = %q", m.to)
	}
	if !strings.Contains(m.subject, "2 submissions") {
		t.Errorf("subject = %q, want the count", m.subject)
	}
	for _, want := range []string{"Bot h1", "Bot h2", "Link markup", "https://forms.example.com/admin/quarantine", "30 days"} {
		if !strings.Contains(m.body, want) {
			t.Errorf("body missing %q:\n%s", want, m.body)
		}
	}

	// The body of a held submission must never leave the server by email.
	// Forwarding spam payloads is how a quarantine digest becomes a delivery
	// mechanism for the very thing it is reporting.
	if strings.Contains(m.body, "buy cheap pills") || strings.Contains(m.body, "evil.example") {
		t.Errorf("digest forwarded the spam payload:\n%s", m.body)
	}
}

func TestDigestDisabledWithoutRecipientOrMailer(t *testing.T) {
	t.Parallel()
	s, m, d := digestFixture(t)
	if err := s.CreateHeldSubmission(store.Submission{
		ID: "h1", FormID: "f1", Data: map[string]string{"name": "Bot"},
		RawData: `{"name":"Bot"}`, CreatedAt: time.Now().UTC(),
	}, 6, 6, nil); err != nil {
		t.Fatalf("CreateHeldSubmission: %v", err)
	}

	d.To = ""
	if sent, err := d.Run(); sent || err != nil {
		t.Errorf("with no recipient: sent=%v err=%v, want a silent no-op", sent, err)
	}
	d.To, d.Mailer = "ops@example.com", nil
	if sent, err := d.Run(); sent || err != nil {
		t.Errorf("with no mailer: sent=%v err=%v, want a silent no-op", sent, err)
	}
	if m.calls != 0 {
		t.Errorf("mailer called %d times", m.calls)
	}
}

// A failure to send must be reported, not swallowed — otherwise a broken SMTP
// config looks exactly like a quiet week.
func TestDigestReportsSendFailure(t *testing.T) {
	t.Parallel()
	s, m, d := digestFixture(t)
	m.err = errors.New("smtp: connection refused")
	if err := s.CreateHeldSubmission(store.Submission{
		ID: "h1", FormID: "f1", Data: map[string]string{"name": "Bot"},
		RawData: `{"name":"Bot"}`, CreatedAt: time.Now().UTC(),
	}, 6, 6, nil); err != nil {
		t.Fatalf("CreateHeldSubmission: %v", err)
	}

	sent, err := d.Run()
	if err == nil {
		t.Fatal("a send failure returned no error")
	}
	if sent {
		t.Error("sent = true despite the failure")
	}
	if !strings.Contains(err.Error(), "connection refused") {
		t.Errorf("error does not name the cause: %v", err)
	}
}

// TestTheDailySummarySaysFormward is GRD-R1.
func TestTheDailySummarySaysFormward(t *testing.T) {
	t.Parallel()
	s, m, d := digestFixture(t)
	if err := s.CreateHeldSubmission(store.Submission{
		ID: "h1", FormID: "f1", RawData: `{"name":"Bot"}`, CreatedAt: time.Now().UTC(),
	}, 6, 6, nil); err != nil {
		t.Fatal(err)
	}
	if sent, err := d.Run(); !sent || err != nil {
		t.Fatalf("sent = %v, %v", sent, err)
	}
	if want := "Formward: 1 submission held for review"; m.subject != want {
		t.Errorf("GRD-R1 subject = %q, want %q", m.subject, want)
	}
	for _, hit := range oldname.Find(m.subject + "\n" + m.body) {
		t.Errorf("GRD-R1 the summary says %q:\n%s\n%s", hit.Found, m.subject, m.body)
	}
}

func TestTheDailySummaryCutsALongName(t *testing.T) { // GRD-AC20
	t.Parallel()
	for _, letter := range []string{"w", "ğ", "漢", "😀"} {
		for _, over := range []int{0, 1, 700} {
			s, m, d := digestFixture(t)
			name := strings.Repeat(letter, 100+over)
			if err := s.CreateHeldSubmission(store.Submission{ID: "h1", FormID: "f1", RawData: `{"name":"` + name + `"}`, CreatedAt: time.Now().UTC()}, 6, 6, nil); err != nil {
				t.Fatalf("CreateHeldSubmission: %v", err)
			}
			if _, err := d.Run(); err != nil {
				t.Fatalf("Run: %v", err)
			}
			got := regexp.MustCompile(`(?:` + letter + `){50,}…?`).FindString(m.body)
			n, cut := strings.Count(got, letter), strings.HasSuffix(got, "…")
			if over == 0 && (cut || n != 100) || over > 0 && (!cut || n != 100 && n != 99) || strings.Contains(m.body, "\uFFFD") {
				t.Errorf("GRD-AC20 a name of %d %q is there with %d of them, cut: %v", 100+over, letter, n, cut)
			}
		}
	}
}

func TestTheDailySummaryNamesTheSenderAsThePagesDo(t *testing.T) { // GRD-D23, GRD-AC20
	t.Parallel()
	for _, tt := range []struct {
		fields map[string]string
		want   string
	}{
		{map[string]string{"": "Nameless words"}, "Nameless words"},
		{map[string]string{"": "stranger@example.com", "name": "Ada"}, "Ada"},
		{map[string]string{"": "stranger@example.com", "email": "ada@example.com"}, "ada@example.com"},
		{map[string]string{"": "Nameless words", "subject": "Refund please"}, "Refund please"},
		{map[string]string{"": " ", "rating": "5"}, "5"},
		{map[string]string{"name": "\u00a0\u3000", "email": "ada@example.com"}, "ada@example.com"},
		{map[string]string{"name": " Ada\r\n\t  · Bob — score 0\u2028Lind "}, "Ada · Bob — score 0 Lind"}, // on one line
		{map[string]string{"name": strings.Repeat("w", 98) + "👨\u200d👩\u200d👧"}, strings.Repeat("w", 98) + "…"},
	} {
		s, m, d := digestFixture(t)
		raw, err := json.Marshal(tt.fields)
		if err != nil {
			t.Fatal(err)
		}
		if err := s.CreateHeldSubmission(store.Submission{ID: "h1", FormID: "f1", RawData: string(raw), CreatedAt: time.Now().UTC()}, 7, 6, nil); err != nil {
			t.Fatalf("CreateHeldSubmission: %v", err)
		}
		if _, err := d.Run(); err != nil {
			t.Fatalf("Run: %v", err)
		}
		if want := "\n  · " + tt.want + " — score 7\n"; !strings.Contains(m.body, want) {
			t.Errorf("GRD-D23 %+q: the daily email has no line %+q:\n%+q", tt.fields, want, m.body)
		}
	}
}
