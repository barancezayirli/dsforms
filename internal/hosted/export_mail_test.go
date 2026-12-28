package hosted

import (
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/letter"
)

// The email about the file with everything of an organization (T28 of phase 3, PAY-AC41, drawn
// in planning/design/batch-2 as email.account.export). In light and in dark it looks as every
// letter does (internal/letter).

// TestTheEmailAboutAnExportSaysWhatItIsAndUntilWhen, in its text what its page says.
func TestTheEmailAboutAnExportSaysWhatItIsAndUntilWhen(t *testing.T) { // PAY-AC41, PAY-AC33
	t.Parallel()
	a := &Accounts{Options: Options{BaseURL: "https://forms.example/"}}
	last := time.Date(2031, time.December, 28, 23, 59, 59, 0, time.UTC)
	e := a.exportReady("Boxworks", "zz-id", 4404019, last) // 4.2 times 1024 times 1024
	if e.subject != "Your export is ready" || e.Title != "Your export is ready" {
		t.Errorf("PAY-AC41 the email is called %q, and says %q above; want what is drawn", e.subject, e.Title)
	}
	SaysTheSame(t, "the export", e.Letter)
	text, _, err := letter.Render(e.Letter)
	if err != nil {
		t.Fatal(err)
	}
	if plain, want := strings.NewReplacer("“", "", "”", "", "\u2068", "", "\u2069", "").Replace(text), "Everything from Boxworks is in one file, 4.2 MB. The link works until December 28."; !strings.Contains(strings.Join(strings.Fields(plain), " "), want) {
		t.Errorf("PAY-AC41 the email says %q, want %q", plain, want)
	}
	// The page asks who opens it: an email is sent on, and read by others.
	if e.Button == nil || e.Button.Text != "Download" || e.Button.URL != "https://forms.example/o/zz-id/admin/organization/data" {
		t.Errorf("PAY-AC41 the button is %+v, want \"Download\", to the page of the export", e.Button)
	}
	if strings.Contains(text, ".zip") || strings.Contains(text, "/file") {
		t.Errorf("PAY-AC41 the email says where the file is: %q", text)
	}
}

// TestAHostileNameInTheEmailAboutAnExport is a name in quotes, and nothing else; a long one from
// the right too.
func TestAHostileNameInTheEmailAboutAnExport(t *testing.T) { // PAY-AC41, ORG-AC32
	t.Parallel()
	a := &Accounts{Options: Options{BaseURL: "https://forms.example"}}
	names := map[string]string{"long, from the right": "zq" + strings.Repeat("شركة الصناديق ", 4)}
	for what, name := range HostileNames {
		names[what] = name
	}
	for what, name := range names {
		e := a.exportReady(name, "an-id", 1, time.Date(2031, time.March, 4, 0, 0, 0, 0, time.UTC))
		NameIsQuoted(t, what, e.subject, e.Letter, strings.TrimSpace(name))
		SaysTheSame(t, what, e.Letter)
	}
}
