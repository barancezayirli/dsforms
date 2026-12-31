package mail_test

import (
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/store"
)

// TestTheEmailAboutAMessageReadsFromLeftToRight where the form, or whoever wrote, has a name that is written from right to left:
// our words do, and the message goes on running its own way.
func TestTheEmailAboutAMessageReadsFromLeftToRight(t *testing.T) { // T10-S1, GRD-AC36
	t.Parallel()
	const form, who, wrote = "מאפייה 24!", "נועה 7!", "כל טוב"
	for what, one := range map[string]struct {
		form   string
		fields map[string]string
		typed  []string
	}{
		"the form's name":                 {form, map[string]string{"name": "Ada"}, nil},
		"the form's, beside who wrote":    {form, map[string]string{"name": "Ada", "message": "Hello"}, nil},
		"whoever wrote":                   {"Contact", map[string]string{"name": who, "message": wrote}, []string{wrote}},
		"both":                            {form, map[string]string{"name": who, "message": wrote}, []string{wrote}},
		"a message in English, from both": {form, map[string]string{"name": who, "message": "Hello"}, nil},
	} {
		for _, outside := range []bool{false, true} {
			m, box := mailer(t)
			sub, where := ada, "T10-S1 "+what+":"
			sub.Data = one.fields
			f := store.Form{ID: "f1", Name: one.form, EmailTo: "me@example.com"}
			send := func() error { return m.SendNotification(f, sub) }
			if outside { // to an address that said yes to the messages of an organization
				where = "T10-S1 " + what + ", to an address that said yes:"
				send = func() error {
					return m.SendNotificationOutside(f, sub, "“\u2068"+form+"\u2069”", "https://forms.example.com/end")
				}
			}
			if err := send(); err != nil {
				t.Fatal(err)
			}
			box.Only(t).RunsRight(t, where, one.typed...)
		}
	}
}

// TestAnEmailAboutAMessageInEnglishIsAsItWas: no sign for the direction comes into one that needs none.
func TestAnEmailAboutAMessageInEnglishIsAsItWas(t *testing.T) { // T10-S1
	t.Parallel()
	m, box := mailer(t)
	if err := m.SendNotification(store.Form{ID: "f1", Name: "Contact", EmailTo: "me@example.com"}, ada); err != nil {
		t.Fatal(err)
	}
	asItWas(t, box.Only(t))
}

func asItWas(t *testing.T, e postbox.Email) {
	t.Helper()
	if strings.ContainsAny(e.Subject+e.Text+e.HTML, "\u200e\u200f\u2066\u2067\u2068\u2069") || strings.Contains(e.HTML, `dir="ltr"`) {
		t.Errorf("T10-S1 an email in English has signs for the direction: %q\n%s\n%s", e.Subject, e.Text, e.HTML)
	}
}
