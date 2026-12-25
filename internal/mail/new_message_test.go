package mail_test

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/barancezayirli/formward/internal/oldname"
	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/store"
)

const (
	open      = "https://forms.example.com/admin/forms/f1/submissions/s1"
	change    = "https://forms.example.com/admin/forms/f1/edit"
	moreText  = "The message goes on. Open it to read all of it."
	moreField = "Open the message to see all of them."
)

// about is the email about a message with these fields, in the form "Quote request".
func about(t *testing.T, fields map[string]string) postbox.Email {
	t.Helper()
	m, box := mailer(t)
	sub := ada
	sub.Data = fields
	if err := m.SendNotification(store.Form{ID: "f1", Name: "Quote request", EmailTo: "me@example.com"}, sub); err != nil {
		t.Fatal(err)
	}
	return box.Only(t)
}

// numbered is n fields, f01 and so on, each with a value of its own.
func numbered(n int) map[string]string {
	fields := map[string]string{}
	for i := 1; i <= n; i++ {
		fields[fmt.Sprintf("f%02d", i)] = fmt.Sprintf("value-%02d", i)
	}
	return fields
}

func with(fields map[string]string, more ...string) map[string]string {
	fields = maps.Clone(fields)
	for i := 0; i < len(more); i += 2 {
		fields[more[i]] = more[i+1]
	}
	return fields
}

// GRD-R14, GRD-AC36, GRD-D7: email.message, few
func TestTheEmailAboutANewMessage(t *testing.T) {
	t.Parallel()
	e := about(t, map[string]string{
		"name": "Mehmet Yılmaz", "email": "mehmet@example.net", "quantity": "400",
		"message": "We need about 400 printed boxes by the end of March. Can you send a price for two sizes?",
	})
	if e.Subject != "[Formward] New submission: Quote request" || e.To.Address != "me@example.com" {
		t.Errorf("the subject is %q, to %v", e.Subject, e.To)
	}
	e.Says(t, "Formward", "Mehmet Yılmaz wrote to you", "in Quote request", "email", "mehmet@example.net", "quantity", "400",
		"We need about 400 printed boxes by the end of March. Can you send a price for two sizes?", "Read and answer",
		"You get this because you asked for an email for each new message in Quote request.", "Change it")
	e.NeverSays(t, moreText, moreField, "Made with", "Leave the list")
	for version, text := range map[string]string{"plain": e.Text, "styled": e.Page.Text()} {
		if n := strings.Count(text, "Mehmet Yılmaz"); n != 1 {
			t.Errorf("GRD-AC36 the %s version has the name %d times, want 1:\n%s", version, n, text)
		}
	}
	// GRD-AC36, GRD-AC37: the button and the link in the foot, and their addresses
	// in full
	e.LoadsNothing(t, open, change)
	if !slices.Equal(e.Page.Links(), []string{open, change}) || !strings.Contains(e.Text, open) || !strings.Contains(e.Text, change) {
		t.Errorf("GRD-AC37 the links lead to %q, plain:\n%s", e.Page.Links(), e.Text)
	}
	for _, hit := range oldname.Find(e.Text + e.HTML) {
		t.Errorf("GRD-R1 the email says %q", hit.Found)
	}
}

// ORG-AC36, ORG-R20: whoever is nobody in the organization can open none of its pages, so the
// email leads to none and says what is not in it.
func TestTheEmailToAnAddressOutside(t *testing.T) {
	t.Parallel()
	const why, rest = "You get this because you said yes to the messages of “Acme”.", "The rest is in Formward."
	for what, c := range map[string]struct {
		fields map[string]string
		says   []string // after the title, in this order
		rests  int
	}{
		"few":             {map[string]string{"name": "Ada", "city": "Berlin", "message": "Hello"}, []string{"city", "Berlin", "Hello"}, 0},
		"many fields":     {with(numbered(11), "message", "Hello"), []string{"value-10", "And 1 more field. " + rest, "Hello"}, 1},
		"a long text":     {map[string]string{"message": strings.Repeat("word ", 300)}, []string{"word…", "The message goes on. " + rest}, 1},
		"both":            {with(numbered(13), "message", strings.Repeat("word ", 300)), []string{"value-10", "And 3 more fields. " + rest, "The message goes on. " + rest}, 2},
		"nothing in it":   {map[string]string{}, []string{"A new message in Quote request"}, 0},
		"text to the end": {map[string]string{"message": strings.Repeat("a", 1000)}, []string{strings.Repeat("a", 1000)}, 0},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			m, box := mailer(t)
			sub := ada
			sub.Data = c.fields
			if err := m.SendNotificationOutside(store.Form{ID: "f1", Name: "Quote request", EmailTo: "sales@lind.example"}, sub, "“Acme”"); err != nil {
				t.Fatal(err)
			}
			e := box.Only(t)
			if e.To.Address != "sales@lind.example" || e.Subject != "[Formward] New submission: Quote request" {
				t.Errorf("it goes to %v with the subject %q", e.To, e.Subject)
			}
			e.Says(t, append(append([]string{"Formward"}, c.says...), "Received on", why)...)
			e.NeverSays(t, "Read and answer", "Change it", "Open it", "Open the message", "you asked for an email", "/admin")
			for version, text := range map[string]string{"plain": e.Text, "styled": e.Page.Text()} {
				if n := strings.Count(text, rest); n != c.rests {
					t.Errorf("ORG-AC36 the %s version says %d times that there is more, want %d:\n%s", version, n, c.rests, text)
				}
			}
			e.LoadsNothing(t)
			if links := e.Page.Links(); len(links) > 0 {
				t.Errorf("ORG-AC36 it leads to %q, want nowhere", links)
			}
		})
	}
}

// GRD-D14, GRD-AC36: who is named in the title
func TestTheTitleOfTheEmailAboutANewMessage(t *testing.T) {
	t.Parallel()
	const none = "A new message in Quote request"
	for name, tc := range map[string]struct {
		fields map[string]string
		title  string
		says   []string // what is below the title, in order
	}{
		"a name and a text":              {map[string]string{"name": "Ada", "message": "Hello"}, "Ada wrote to you", []string{"in Quote request", "Hello"}},
		"in capitals":                    {map[string]string{"NAME": "Ada", "Message": "Hello"}, "Ada wrote to you", []string{"Hello"}},
		"a full name":                    {map[string]string{"Full Name": "Ada Byron", "body": "Hello"}, "Ada Byron wrote to you", []string{"Hello"}},
		"no name":                        {map[string]string{"email": "ada@example.com", "message": "Hello"}, none, []string{"ada@example.com", "Hello"}},
		"no text":                        {map[string]string{"name": "Ada", "city": "Berlin"}, none, []string{"name", "Ada", "city", "Berlin"}},
		"an empty name":                  {map[string]string{"name": " ", "message": "Hello"}, none, []string{"Hello"}},
		"an empty text":                  {map[string]string{"name": "Ada", "message": " \r\n"}, none, []string{"Ada"}},
		"a name that is not a sender":    {map[string]string{"company name": "Acme", "message": "Hello"}, none, []string{"company name", "Acme", "Hello"}},
		"two names, and none is lost":    {map[string]string{"Name": "Ada", "name": "Grace", "message": "Hello"}, "Ada wrote to you", []string{"Grace", "Hello"}},
		"two texts, and none is lost":    {map[string]string{"name": "Ada", "body": "One", "message": "Two"}, "Ada wrote to you", []string{"body", "One", "Two"}},
		"a field without a name":         {map[string]string{"": "Nameless", "name": "Ada", "message": "Hello"}, "Ada wrote to you", []string{"Nameless", "Hello"}},
		"only a field without a name":    {map[string]string{"": "Nameless", "message": "Hello"}, none, []string{"Nameless", "Hello"}},
		"a name of blanks that look so":  {map[string]string{"name": "\u00a0\u3000", "message": "Hello"}, none, []string{"Hello"}},
		"a name before a full name":      {map[string]string{"Full Name": "Ada Byron", "name": "Ada", "message": "Hello"}, "Ada wrote to you", []string{"Ada Byron", "Hello"}},
		"a name that looks like headers": {map[string]string{"name": "Subject: Bcc: eve@evil.example", "message": "Hello"}, "Subject: Bcc: eve@evil.example wrote to you", []string{"Hello"}},
		"nothing":                        {map[string]string{}, none, nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e := about(t, tc.fields)
			e.Says(t, append([]string{"Formward", tc.title}, tc.says...)...)
			if h := e.Page.All("h1"); len(h) != 1 || strings.TrimSpace(h[0].Text()) != tc.title {
				t.Errorf("GRD-D14 the styled title is not %q:\n%s", tc.title, e.Page.Text())
			}
			if e.Subject != "[Formward] New submission: Quote request" {
				t.Errorf("T10-AC1 the subject is %q", e.Subject)
			}
		})
	}
}

// GRD-D14, GRD-AC36: the same order every time. Go's maps have none, so many tries.
func TestTheFieldsComeInOneOrder(t *testing.T) {
	t.Parallel()
	fields := map[string]string{"zone": "Z", "Name": "Ada", "budget": "B", "EMAIL": "ada@example.com", "age": "A", "phone": "P", "city": "C"}
	first := about(t, fields)
	first.Says(t, "Name", "Ada", "EMAIL", "ada@example.com", "age", "A", "budget", "B", "city", "C", "phone", "P", "zone", "Z", "Read and answer")
	m, box := mailer(t)
	sub := ada
	sub.Data = fields
	for range 20 {
		if err := m.SendNotification(store.Form{ID: "f1", Name: "Quote request", EmailTo: "me@example.com"}, sub); err != nil {
			t.Fatal(err)
		}
	}
	for _, one := range box.Got() {
		if again := one.Open(t); again.Text != first.Text || again.HTML != first.HTML {
			t.Fatalf("GRD-AC36 the same message gave another email:\n%s\n%s", first.Text, again.Text)
		}
	}
}

// GRD-D15, GRD-AC36: email.message, many
func TestTenFieldsAreShownAndTheRestIsCounted(t *testing.T) {
	t.Parallel()
	for n, more := range map[int]string{0: "", 1: "", 10: "", 11: "And 1 more field. " + moreField, 12: "And 2 more fields. " + moreField, 24: "And 14 more fields. " + moreField} {
		e := about(t, numbered(n))
		for i := 1; i <= n; i++ {
			field := []string{fmt.Sprintf("f%02d", i), fmt.Sprintf("value-%02d", i)}
			if i <= 10 {
				e.Says(t, field...)
			} else {
				e.NeverSays(t, field[1])
			}
		}
		if more != "" {
			e.Says(t, "value-10 "+more+" Read and answer") // T10-S3: right after the last field
		} else {
			e.NeverSays(t, "more field", moreField)
		}
	}
}

// GRD-D15: the name in the title is not one of the ten.
func TestTheNameInTheTitleIsNotCountedAsAField(t *testing.T) {
	t.Parallel()
	e := about(t, with(numbered(10), "name", "Ada", "message", "Hello"))
	e.Says(t, "Ada wrote to you", "value-01", "value-10", "Hello")
	e.NeverSays(t, "more field")
}

// T10-6: the title has a name as every list has it, on one line and cut after 100
// characters. One that was cut is whole among the fields, and nothing is said
// twice otherwise.
func TestALongNameIsCutInTheTitleAndWholeAmongTheFields(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		typed, title string
		field        bool
	}{
		"100 characters":       {strings.Repeat("ğ", 100), strings.Repeat("ğ", 100), false},
		"101":                  {strings.Repeat("ğ", 101), strings.Repeat("ğ", 100) + "…", true},
		"a letter for a name":  {strings.Repeat("Ada Lovelace ", 400), strings.TrimSpace(strings.Repeat("Ada Lovelace ", 7)) + " Ada Lovel…", true},
		"a sign that is cut":   {strings.Repeat("w", 99) + "👩‍👩‍👧 Ada", strings.Repeat("w", 99) + "…", true},
		"two lines":            {"Ada\r\n\tLovelace", "Ada Lovelace", false},
		"blanks around it":     {"  Ada  ", "Ada", false},
		"100 and a line break": {strings.Repeat("ğ", 100) + "\n", strings.Repeat("ğ", 100), false},
		"characters of an URL": {"https://evil.example/" + strings.Repeat("a", 90), "https://evil.example/" + strings.Repeat("a", 79) + "…", true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			for _, key := range []string{"name", "Full Name"} {
				e := about(t, with(numbered(10), key, tc.typed, "message", "Hello"))
				if h := e.Page.All("h1"); len(h) != 1 || strings.TrimSpace(h[0].Text()) != tc.title+" wrote to you" {
					t.Errorf("T10-6 the title is %q, want %q", h[0].Text(), tc.title+" wrote to you")
				}
				e.Says(t, tc.title+" wrote to you in Quote request")
				if tc.field {
					// The first of the ten fields, so one more is left out.
					e.Says(t, "in Quote request "+key, tc.typed, "f01", "value-01", "f09", "value-09 And 1 more field.", "Hello")
				} else {
					e.Says(t, "in Quote request f01", "value-01", "f10", "value-10 Hello")
				}
				if e.Subject != "[Formward] New submission: Quote request" {
					t.Errorf("T10-6 the subject is %q", e.Subject)
				}
			}
		})
	}
}

// T10-S4: "Change it" is a link at the end of the sentence it belongs to.
func TestChangeItStandsInItsSentence(t *testing.T) {
	t.Parallel()
	const sentence = "You get this because you asked for an email for each new message in Quote request. Change it"
	e := about(t, map[string]string{"name": "Ada", "message": "Hello"})
	if !slices.Contains(strings.Split(e.Page.Text(), "\n"), sentence) {
		t.Errorf("T10-S4 no line of the styled version is %q:\n%s", sentence, e.Page.Text())
	}
	links := e.Page.All("a")
	if last := links[len(links)-1]; strings.TrimSpace(last.Text()) != "Change it" || last.Attrs["href"] != change {
		t.Errorf("T10-S4 the last link is %q to %q", last.Text(), last.Attrs["href"])
	}
}

// GRD-D15, GRD-AC36: email.message, long
func TestTheFirstThousandCharactersAreShown(t *testing.T) {
	t.Parallel()
	ten := strings.Repeat("abcdefghi ", 100)                              // 1,000 characters
	accents := strings.TrimSpace(strings.Repeat("ığüşöç ıı ", 100)) + "ı" // 1,000 of them
	for name, tc := range map[string]struct{ typed, shown string }{
		"1,000":                  {ten[:999] + "j", ten[:999] + "j"},
		"1,001, inside a word":   {ten[:990] + "abcdefghijk", strings.TrimSpace(ten[:990])},
		"cut between two words":  {ten + "next", strings.TrimSpace(ten)},
		"1,000 with accents":     {accents, accents},
		"1,001 with emoji":       {strings.Repeat("👋👋👋👋 ", 200) + "👋", strings.TrimSpace(strings.Repeat("👋👋👋👋 ", 200))},
		"cut at the end of line": {ten[:995] + "\nlastly, more", ten[:995]},
		// T10-5: blanks at the end are nothing to read.
		"1,000 and a line break":        {ten[:999] + "j\r\n", ten[:999] + "j"},
		"1,000 and many blanks":         {ten[:999] + "j" + strings.Repeat(" \t\n\u00a0\u3000", 100), ten[:999] + "j"},
		"990 and blanks past the limit": {ten[:989] + strings.Repeat("\n", 50), ten[:989]},
		"1,000, blanks and a word":      {ten[:999] + "j\n\n\n\nend", ten[:999] + "j"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e := about(t, map[string]string{"name": "Ada", "message": tc.typed})
			cut := strings.TrimSpace(tc.typed) != strings.TrimSpace(tc.shown)
			for version, text := range map[string]string{"plain": e.Text, "styled": e.Page.Text()} {
				said := strings.Join(strings.Fields(text), " ")
				_, after, found := strings.Cut(said, strings.Join(strings.Fields(tc.shown), " "))
				next := "Read and answer"
				if cut {
					next = "… " + moreText + " " + next // T10-S3: right after the text
				}
				if !found || !strings.HasPrefix(strings.TrimSpace(after), next) {
					t.Errorf("GRD-AC36 the %s version does not end its text where it should; after it comes %.120q", version, after)
				}
				if strings.Contains(said, moreText) != cut {
					t.Errorf("GRD-AC36 the %s version says that there is more: %v, want %v", version, !cut, cut)
				}
			}
		})
	}
}

// GRD-AC37, GRD-D15
func TestBothVersionsAreCutAlike(t *testing.T) {
	t.Parallel()
	e := about(t, with(numbered(24), "message", strings.Repeat("abcdefghi ", 150)))
	// T10-S3: what is left out is said where it was, and before the button.
	e.Says(t, "A new message in Quote request", "f01", "value-01", "f10", "value-10 And 14 more fields. "+moreField+" abcdefghi abcdefghi", "abcdefghi… "+moreText+" Read and answer", "1.2.3.4")
	e.NeverSays(t, "value-11", strings.Repeat("abcdefghi ", 101))
}

// GRD-AC37
func TestTheTextIsShownAsItWasWritten(t *testing.T) {
	t.Parallel()
	const typed = "Dear team,\r\n\r\nmy grandmother's Çeyiz box 👵\r\n.\r\n\r\n\r\n  indented – ok"
	e := about(t, map[string]string{"name": "Maria", "message": typed})
	if !strings.Contains(e.Text, postbox.Newlines(typed)) {
		t.Errorf("GRD-AC37 the plain text changed what was written:\n%q", e.Text)
	}
	if want := "Dear team,\n\nmy grandmother's Çeyiz box 👵\n.\n\n\nindented – ok"; !strings.Contains(e.Page.Text(), want) {
		t.Errorf("GRD-AC37 the styled version changed what was written:\n%q", e.Page.Text())
	}
}

// GRD-D15
func TestTheTimeAndTheAddressAreOnOneQuietLine(t *testing.T) {
	t.Parallel()
	e := about(t, map[string]string{"name": "Ada", "message": "Hello"})
	for version, text := range map[string]string{"plain": e.Text, "styled": e.Page.Text()} {
		n := 0
		for _, line := range strings.Split(text, "\n") {
			if strings.Contains(line, "1.2.3.4") && strings.Contains(line, "2025") && strings.Contains(line, "10:30") {
				n++
			}
		}
		if n != 1 {
			t.Errorf("GRD-D15 %d lines of the %s version have the time and the IP address, want 1:\n%s", n, version, text)
		}
	}
}

// parts are what a visitor types to add a version or a header, or to end the email.
func parts(boundary string) []string {
	return []string{
		"\r\n--" + boundary + "\r\nContent-Type: text/html; charset=utf-8\r\n\r\n<b>eve</b>\r\n",
		"\r\n--" + boundary + "--\r\n",
		"\n--" + boundary + "\n\nx",
		"Content-Type: multipart/mixed; boundary=" + boundary,
		"\r\n.\r\nMAIL FROM:<eve@evil.example>\r\nRCPT TO:<ada@example.com>\r\nDATA\r\n",
		"\r\n\r\nSubject: eve\r\nBcc: eve@evil.example\r\n\r\n",
		"=3D=0D=0A=\r\nsoft",
	}
}

// T10-AC1, GRD-AC38. Read opens an email only when it has exactly two versions.
func TestTypedTextNeverBecomesAPartOfTheEmail(t *testing.T) {
	t.Parallel()
	harmless := about(t, map[string]string{"name": "Ada", "message": "Hello", "city": "Berlin"})
	longName := about(t, map[string]string{"name": strings.Repeat("a", 101), "message": "Hello", "city": "Berlin"})
	// The boundary of an email this visitor could have been shown.
	_, seen, _ := strings.Cut(harmless.Header.Get("Content-Type"), "boundary=")
	seen = strings.Trim(seen, `"`)
	if seen == "" {
		t.Fatal("the email has no boundary")
	}
	for _, typed := range slices.Concat(parts(seen), parts("made-up")) {
		for _, fields := range []map[string]string{
			{"name": "Ada", "message": typed, "city": "Berlin"},
			{"name": "Ada", "message": "Hello", "city": typed},
			{"name": "Ada", "message": "Hello", typed: "Berlin"},
			{"name": typed, "message": "Hello", "city": "Berlin"},
		} {
			e := about(t, fields)
			postbox.SameHeaders(t, e, harmless)
			if e.Subject != harmless.Subject {
				t.Errorf("T10-AC1 the subject is %q", e.Subject)
			}
			want := harmless.Page.Shape()
			if utf8.RuneCountInString(strings.Join(strings.Fields(fields["name"]), " ")) > 100 {
				want = longName.Page.Shape() // T10-6: such a name is among the fields as well
			}
			if got := e.Page.Shape(); got != want {
				t.Errorf("GRD-AC38 %.80q changed the elements to\n%s\nwant\n%s", typed, got, want)
			}
			e.Says(t, typed)
		}
	}
}

// GRD-AC38, design E8, in the email itself
func TestCodeInAFieldIsShownAsTyped(t *testing.T) {
	t.Parallel()
	harmless := about(t, map[string]string{"name": "Ada", "message": "Hello", "city": "Berlin"})
	for _, typed := range []string{
		`<b>bold</b><img src="https://evil.example/x.png"><a href="https://evil.example">here</a>`,
		`https://evil.example/login`, `{{name}} {{.Form}}`, `&lt;b&gt;`, "a\u202eb\u200f", `</style></body>`,
	} {
		e := about(t, map[string]string{"name": typed, "message": typed, typed: typed})
		if got, want := e.Page.Shape(), harmless.Page.Shape(); got != want {
			t.Errorf("GRD-AC38 %q changed the elements to\n%s\nwant\n%s", typed, got, want)
		}
		e.Says(t, typed+" wrote to you", typed, typed, typed)
		e.LoadsNothing(t, open, change)
	}
}

// T10-AC1
func TestALineOf64KBCanBeSentAndRead(t *testing.T) {
	t.Parallel()
	for _, char := range []string{"a", "ü", "<", "="} {
		long := strings.Repeat(char, 64<<10/len(char))
		e := about(t, map[string]string{"name": "Ada", "message": long, "note": long})
		for version, text := range map[string]string{"plain": e.Text, "styled": e.Page.Text()} {
			// The field is whole: only the text is cut. Without a space to cut at, it
			// ends after 1,000 characters.
			if !strings.Contains(text, long) {
				t.Errorf("T10-AC1 the %s version cut a field of 64 KB of %q", version, char)
			}
			rest := strings.Replace(text, long, "", 1)
			if n := strings.Count(rest, char); n < 1000 || n > 1100 {
				t.Errorf("GRD-D15 the %s version shows %d characters of the text, want 1,000", version, n)
			}
			if !strings.Contains(text, moreText) {
				t.Errorf("GRD-AC36 the %s version does not say that the message goes on", version)
			}
		}
	}
}

// GRD-AC36: the address of the program is written with a slash at its end by some.
func TestTheAddressesHaveNoDoubleSlash(t *testing.T) {
	t.Parallel()
	m, box := mailer(t)
	m.BaseURL += "/"
	if err := m.SendNotification(store.Form{ID: "f1", Name: "Contact", EmailTo: "me@example.com"}, ada); err != nil {
		t.Fatal(err)
	}
	box.Only(t).LoadsNothing(t, open, change)
}

func TestTheEmailAboutAMessageLeadsIntoItsOrganization(t *testing.T) { // ORG-AC10
	t.Parallel()
	const in = "https://forms.example.com/o/acme/admin/forms/f1"
	for _, slash := range []string{"", "/"} {
		m, box := mailer(t)
		m.BaseURL, m.Root = "https://forms.example.com"+slash, "/o/acme"
		if err := m.SendNotification(store.Form{ID: "f1", Name: "Contact", EmailTo: "me@example.com"}, ada); err != nil {
			t.Fatal(err)
		}
		e := box.Only(t)
		want := []string{in + "/submissions/" + ada.ID, in + "/edit"}
		if !slices.Equal(e.Page.Links(), want) || !strings.Contains(e.Text, want[0]) || !strings.Contains(e.Text, want[1]) {
			t.Errorf("ORG-AC10 the links lead to %q, want %q; plain:\n%s", e.Page.Links(), want, e.Text)
		}
		e.LoadsNothing(t, want...)
	}
}
