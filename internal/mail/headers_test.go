package mail_test

import (
	netmail "net/mail"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/letter"
	"github.com/barancezayirli/formward/internal/mail"
	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/store"
)

const sender = "Formward <noreply@example.com>"

// mailer sends to a mail server on this computer, which says what as says.
func mailer(t *testing.T, as ...*postbox.Box) (*mail.Mailer, *postbox.Box) {
	t.Helper()
	box := postbox.Open(t, as...)
	return &mail.Mailer{Host: box.Host, Port: box.Port, From: sender, BaseURL: "https://forms.example.com"}, box
}

// kinds are the two ways an email leaves: about a new message, and any other.
// Each is given what a person can type into a header of it.
var kinds = map[string]func(m *mail.Mailer, to, typed string) error{
	"new message": func(m *mail.Mailer, to, typed string) error {
		return m.SendNotification(store.Form{ID: "f1", Name: typed, EmailTo: to}, ada)
	},
	"letter": func(m *mail.Mailer, to, typed string) error {
		return m.SendLetter(to, "[Formward] New submission: "+typed, letter.Letter{Brand: "Formward", Title: "Hello"})
	},
}

var ada = store.Submission{
	ID: "s1", FormID: "f1", IP: "1.2.3.4",
	Data:      map[string]string{"name": "Ada", "message": "Hello"},
	CreatedAt: time.Date(2025, 1, 15, 10, 30, 0, 0, time.UTC),
}

func send(t *testing.T, kind string, change func(*mail.Mailer), to, typed string) postbox.Email {
	t.Helper()
	m, box := mailer(t)
	if change != nil {
		change(m)
	}
	if err := kinds[kind](m, to, typed); err != nil {
		t.Fatalf("%s: %v", kind, err)
	}
	return box.Only(t)
}

func eachKind(t *testing.T, do func(t *testing.T, kind string)) {
	for kind := range kinds {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()
			do(t, kind)
		})
	}
}

// T10-AC1, design E7
func TestALineBreakTypedIntoAHeaderAddsNothing(t *testing.T) {
	t.Parallel()
	eachKind(t, func(t *testing.T, kind string) {
		harmless := send(t, kind, nil, "me@example.com", "Contact")
		for _, br := range postbox.Breaks {
			const more = "Bcc: eve@evil.example"
			typed := send(t, kind, nil, "me@example.com", "Contact"+br+more)
			postbox.SameHeaders(t, typed, harmless)
			postbox.Unbroken(t, "the subject", typed.Subject)
			if got, want := strings.ReplaceAll(typed.Subject, " ", ""), strings.ReplaceAll("[Formward] New submission: Contact"+more, " ", ""); got != want {
				t.Errorf("T10-AC1 with %q the subject is %q, want %q", br, got, want)
			}

			// The one who runs the server can paste a line end too.
			from := send(t, kind, func(m *mail.Mailer) { m.From = "Acme" + br + "Bcc: eve <noreply@example.com>" }, "me@example.com", "Contact")
			postbox.SameHeaders(t, from, harmless)
			postbox.Unbroken(t, "the sender", from.From.Name)
			if from.From.Address != "noreply@example.com" || !strings.HasPrefix(from.From.Name, "Acme") {
				t.Errorf("T10-AC1 with %q the sender is %v", br, from.From)
			}
		}
	})
}

// T10-AC1, design E7: an address with a line break at its end is that address. One
// with more behind it may be refused, and reaches nobody else.
func TestALineBreakInTheAddressAnEmailGoesTo(t *testing.T) {
	t.Parallel()
	eachKind(t, func(t *testing.T, kind string) {
		for _, br := range postbox.Breaks {
			e := send(t, kind, nil, "me@example.com"+br, "Contact")
			if e.To.Address != "me@example.com" {
				t.Errorf("T10-AC1 with %q the email went to %v", br, e.To)
			}
			m, box := mailer(t)
			err := kinds[kind](m, "me@example.com"+br+"Bcc: eve@evil.example", "Contact")
			got := box.Got()
			if err == nil && len(got) != 1 {
				t.Errorf("T10-AC1 with %q nothing was sent, and nothing was said", br)
			}
			for _, one := range got {
				if slices.Contains(one.To, "eve@evil.example") || len(one.To) != 1 || strings.Contains(strings.ToLower(one.Raw), "\r\nbcc:") {
					t.Errorf("T10-AC1 with %q the email went to %q:\n%.500s", br, one.To, one.Raw)
				}
			}
		}
	})
}

// T10-AC1: an address can hold a comma or a bracket in quotes. It is one person all the same.
func TestAnOddAddressIsOnePerson(t *testing.T) {
	t.Parallel()
	for _, address := range []string{`ada, eve@evil.example, x@example.com`, `ada> <eve@evil.example`, `a b@example.com`} {
		m, box := mailer(t)
		if err := m.SendLetter(address, "Hello", letter.Letter{Title: "Hello"}); err != nil {
			continue // refused is fine
		}
		if e := box.Only(t); e.To.Address != address {
			t.Errorf("T10-AC1 the email to %q says it is to %q", address, e.To.Address)
		}
		for _, told := range box.Got()[0].To {
			if to, err := netmail.ParseAddress("<" + told + ">"); err != nil || to.Address != address {
				t.Errorf("T10-AC1 for %q the server was told %q, which is not that address (%v)", address, told, err)
			}
		}
	}
}

// T10-AC1, design E7
func TestNamesReadRightInTheHeaders(t *testing.T) {
	t.Parallel()
	eachKind(t, func(t *testing.T, kind string) {
		for _, typed := range []string{
			"Contact",
			"Yılmaz & Söhne",
			"Büro \"Süd\", Raum 3; <b>",
			"株式会社フォーム 📮",
			"=?utf-8?q?Gr=C3=BC=C3=9Fe=0D=0ABcc:_eve@evil.example?=",
			strings.Repeat("Größe", 200),
		} {
			e := send(t, kind, nil, "me@example.com", typed)
			if want := "[Formward] New submission: " + typed; e.Subject != want {
				t.Errorf("T10-AC1 the subject is %.300q, want %.300q", e.Subject, want)
			}
		}
		// As SMTP_FROM is written: with quotes, without, and with what needs them.
		for typed, want := range map[string][2]string{
			`Yılmaz & Söhne <hello@acme.example>`:              {"Yılmaz & Söhne", "hello@acme.example"},
			`Acme <hello@acme.example>`:                        {"Acme", "hello@acme.example"},
			`"Acme, Inc." <hello@acme.example>`:                {"Acme, Inc.", "hello@acme.example"},
			`Acme, Inc. <hello@acme.example>`:                  {"Acme, Inc.", "hello@acme.example"},
			`=?utf-8?q?S=C3=B6hne?= <hello@acme.example>`:      {"Söhne", "hello@acme.example"},
			`hello@acme.example`:                               {"", "hello@acme.example"},
			`<hello@acme.example>`:                             {"", "hello@acme.example"},
			strings.Repeat("ö", 300) + ` <hello@acme.example>`: {strings.Repeat("ö", 300), "hello@acme.example"},
		} {
			e := send(t, kind, func(m *mail.Mailer) { m.From = typed }, "me@example.com", "Contact")
			if e.From.Name != want[0] || e.From.Address != want[1] {
				t.Errorf("T10-AC1 SMTP_FROM %.200q reads as %.200q <%s>", typed, e.From.Name, e.From.Address)
			}
		}
	})
}

// T10-AC1: no line is longer than email allows, in the headers too.
func TestAHeaderOf64KBCanBeSentAndRead(t *testing.T) {
	t.Parallel()
	eachKind(t, func(t *testing.T, kind string) {
		for _, char := range []string{"a", "ü"} {
			typed := strings.Repeat(char, 60<<10/len(char))
			if e := send(t, kind, nil, "me@example.com", typed); e.Subject != "[Formward] New submission: "+typed {
				t.Errorf("T10-AC1 a subject of 60 KB came out as %d bytes: %.200q…", len(e.Subject), e.Subject)
			}
		}
	})
}

// T10-AC1: "the sender's address still works". The server is told an address
// alone; with a login it is told the login, as today.
func TestTheServerIsToldWhoSendsAndWhoGetsIt(t *testing.T) {
	t.Parallel()
	eachKind(t, func(t *testing.T, kind string) {
		for user, want := range map[string]string{"": "hello@acme.example", "login@acme.example": "login@acme.example"} {
			m, box := mailer(t)
			m.From, m.User, m.Pass = "Yılmaz & Söhne <hello@acme.example>", user, "secret"
			if err := kinds[kind](m, "me@example.com", "Contact"); err != nil {
				t.Fatal(err)
			}
			got := box.Got()[0]
			if got.From != want || !slices.Equal(got.To, []string{"me@example.com"}) || (got.Login != "") != (user != "") {
				t.Errorf("T10-AC1 with the login %q the server was told from %q to %q, login %q", user, got.From, got.To, got.Login)
			}
		}
	})
}

// A message without a date is taken for spam more often.
func TestEveryEmailHasTheDateItIsAbout(t *testing.T) {
	t.Parallel()
	before := time.Now().Add(-time.Second)
	for kind := range kinds {
		e := send(t, kind, nil, "me@example.com", "Hi\r\nDate: bogus")
		got, err := e.Header.Date()
		if err != nil {
			t.Fatal(err)
		}
		if kind == "new message" && !got.Equal(ada.CreatedAt) {
			t.Errorf("the date is %v, want when the message came in, %v", got, ada.CreatedAt)
		}
		if kind == "letter" && (got.Before(before.Truncate(time.Second)) || got.After(time.Now().Add(time.Second))) {
			t.Errorf("the date is %v, want now", got)
		}
	}
}

func TestAnEmailThatIsNotTakenIsAnErrorWithItsReason(t *testing.T) {
	t.Parallel()
	eachKind(t, func(t *testing.T, kind string) {
		m, box := mailer(t, &postbox.Box{Answer: func(postbox.Mail) string { return "550 no such person" }})
		if err := kinds[kind](m, "me@example.com", "Contact"); err == nil || !strings.Contains(err.Error(), "no such person") {
			t.Errorf("the error is %v", err)
		}
		if n := len(box.Got()); n != 0 {
			t.Errorf("%d emails were taken", n)
		}
	})
}
