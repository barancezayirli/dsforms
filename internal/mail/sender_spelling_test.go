package mail_test

import (
	"mime"
	netmail "net/mail"
	"regexp"
	"slices"
	"strings"
	"testing"
	"unicode"

	"github.com/barancezayirli/formward/internal/mail"
	"github.com/barancezayirli/formward/internal/postbox"
)

// spelling is one way to write SMTP_FROM, and the sender it means.
type spelling struct{ from, name, address string }

// spellings are names, addresses, what stands behind them and quotes around the
// whole, put together in every way that matters.
func spellings() (out []spelling) {
	const hello = "hello@acme.example"
	names := []struct {
		typed, reads string
		first        string // an address in front of the name, which is the first when there are several
	}{
		{typed: ``}, {typed: `Acme`, reads: `Acme`},
		{typed: `"Acme, Inc."`, reads: `Acme, Inc.`}, {typed: `Acme, Inc.`, reads: `Acme, Inc.`}, {typed: `Acme; Co`, reads: `Acme; Co`}, {typed: `'Acme, Inc.'`, reads: `'Acme, Inc.'`},
		{typed: `Me@Home`, reads: `Me@Home`}, {typed: `me@home.example`, reads: `me@home.example`}, {typed: `Acme me@home.example`, reads: `Acme me@home.example`}, {typed: `"me@home.example"`, reads: `me@home.example`}, {typed: `"Me, me@home.example, Co"`, reads: `Me, me@home.example, Co`},
		{typed: `hello@acme.example`, reads: `hello@acme.example`}, {typed: `Acme @ Home`, reads: `Acme @ Home`}, {typed: `@acme`, reads: `@acme`},
		{typed: `me@home.example, Acme`, reads: `me@home.example, Acme`, first: "me@home.example"}, {typed: `Me@Home; Co`, reads: `Me@Home; Co`, first: "Me@Home"},
		{typed: `Acme "Inc`, reads: `Acme "Inc`}, {typed: `Acme \ Co`, reads: `Acme \ Co`}, {typed: `Acme: Forms`, reads: `Acme: Forms`}, {typed: `Acme > Co`, reads: `Acme > Co`},
		{typed: `Yılmaz & Söhne`, reads: `Yılmaz & Söhne`}, {typed: `Söhne, me@home.example!`, reads: `Söhne, me@home.example!`},
		{typed: `=?utf-8?q?Y=C4=B1ld=C4=B1z?=`, reads: `Yıldız`}, {typed: `=?iso-8859-9?q?Y=FDld=FDz?=`, reads: `Yıldız`}, {typed: `me@home.example =?utf-8?q?G=C3=BCne=C5=9F?=`, reads: `me@home.example Güneş`},
	}
	for _, n := range names {
		for _, rest := range []string{``, `, two@acme.example`, `;two@acme.example, Three`, `; Two <two@acme.example>`, `,<two@acme.example>`} {
			s := spelling{strings.TrimSpace(n.typed + " <" + hello + ">" + rest), n.reads, hello}
			if n.first != "" && strings.Contains(rest, "<") {
				s.name, s.address = "", n.first
			}
			out = append(out, s)
			// Quotes around the whole are left from a settings file (T10-9).
			if rest == `` || rest == `, two@acme.example` {
				out = append(out, spelling{"'" + s.from + "'", s.name, s.address})
				if !strings.Contains(s.from, `"`) {
					out = append(out, spelling{` "` + s.from + "\"\n", s.name, s.address})
				}
			}
		}
		for typed, address := range map[string]string{`"hello there"@acme.example`: `hello there@acme.example`, `hello there@acme.example`: `hello there@acme.example`, `"hello@home"@acme.example`: `hello@home@acme.example`} {
			out = append(out, spelling{strings.TrimSpace(n.typed + " <" + typed + ">"), n.reads, address})
		}
	}
	// Without brackets.
	for _, from := range []string{hello, `"hello"@acme.example`, hello + ", two@acme.example", hello + ";two@acme.example"} {
		out = append(out, spelling{from, "", hello}, spelling{"'" + from + "'", "", hello})
	}
	// The last word is the address, and the words before it are the name (T10-F2).
	for typed, reads := range map[string]string{
		`Acme`: `Acme`, `Acme Forms`: `Acme Forms`, `Acme, Inc.`: `Acme, Inc.`, `"Acme, Inc."`: `Acme, Inc.`, `Acme; Co`: `Acme; Co`, `Acme @ Home`: `Acme @ Home`, `@acme`: `@acme`,
		`Acme "Inc`: `Acme "Inc`, `Acme \ Co`: `Acme \ Co`, `Acme: Forms`: `Acme: Forms`, `Yılmaz & Söhne`: `Yılmaz & Söhne`, `=?utf-8?q?Y=C4=B1ld=C4=B1z?=`: `Yıldız`, `=?iso-8859-9?q?Y=FDld=FDz?=`: `Yıldız`,
	} {
		out = append(out, spelling{typed + " " + hello, reads, hello}, spelling{"'" + typed + " " + hello + "'", reads, hello}, spelling{typed + `  "hello"@acme.example`, reads, hello})
	}
	// A text in quotes behind the address is no part of the name. The quotes at the two
	// ends go, and so does the one whose partner went with them (F4-2).
	for typed, reads := range map[string]string{`"Acme"`: `Acme`, `"Acme, Inc."`: `Acme, Inc.`, `"me@home.example"`: `me@home.example`, `'Acme'`: `'Acme'`, `'Acme, Inc.'`: `'Acme, Inc.'`, `""`: ``, `Acme`: `Acme`} {
		for _, address := range []string{"<" + hello + ">", hello, `<"hello"@acme.example>`} {
			for _, rest := range []string{` "B"`, ` 'B'`, `, "Two" <two@acme.example>, "B"`} {
				if !strings.HasPrefix(address, "<") && strings.Contains(rest, "<") {
					continue // the first in brackets is another
				}
				name := reads
				if strings.HasSuffix(rest, "'") {
					name = strings.Trim(reads, "'")
				}
				out = append(out, spelling{typed + " " + address + rest, name, hello})
			}
		}
	}
	// Quotes in a name, inside of those around the whole.
	for typed, reads := range map[string]string{
		`'The Owners' Club <hello@acme.example>'`: `The Owners' Club`, `'Rock 'n' Roll <hello@acme.example>'`: `Rock 'n' Roll`, `"The "Best" Forms <hello@acme.example>"`: `The Best Forms`,
		`'Acme 'Inc' <hello@acme.example>'`: `Acme 'Inc'`, `'The Owners' Club hello@acme.example'`: `The Owners' Club`, `'"Acme" <hello@acme.example> "B"'`: `Acme`, `"'Acme' <hello@acme.example> 'B'"`: `Acme`,
		`'The Owners' Club <hello@acme.example>`: `'The Owners' Club`,
	} {
		out = append(out, spelling{typed, reads, hello})
	}
	return append(out, spelling{`"` + hello + `"`, "", hello}, spelling{` "` + hello + ", two@acme.example\" ", "", hello})
}

// before is what 1.3.0 did: the head had SMTP_FROM as it was typed, on one line,
// and the server was told SMTP_USER, or without one SMTP_FROM. Its own mail.go was
// run for each of the spellings, and did this.
func before(from, user string) (head, told string) {
	if user == "" {
		user = from
	}
	return strings.NewReplacer("\r", "", "\n", "").Replace(from), user
}

var brackets = regexp.MustCompile(`<([^<>]*)>`)

// inBrackets is the address in a head that has one in "<...>", and "" for any other.
func inBrackets(head string) string {
	found := brackets.FindAllStringSubmatch(head, -1)
	if len(found) != 1 || strings.Count(head, "<") != 1 {
		return ""
	}
	if a, err := netmail.ParseAddress("<" + found[0][1] + ">"); err == nil {
		return a.Address
	}
	return ""
}

// T10-8, T10-9: whatever stands in a name, the sender is the address behind it, for
// who reads the email and for the server. It is the one that 1.3.0 had in its head.
func TestTheSenderIsTheAddressInTheSetting(t *testing.T) {
	t.Parallel()
	box := postbox.Open(t)
	for _, tt := range spellings() {
		t.Run(tt.from, func(t *testing.T) {
			for _, user := range []string{"", login, "apikey", `"apikey"`} {
				if user == `"apikey"` && tt.name != "" { // a login keeps its quotes
					continue
				}
				m, err := sentFrom(t, box, "letter", tt.from, user)
				if err != nil {
					t.Errorf("T10-8 SMTP_FROM %q, SMTP_USER %q: %v", tt.from, user, err)
					continue
				}
				head, told := before(tt.from, user)
				if user != "" && m.From != told {
					t.Errorf("T10-8 SMTP_FROM %q, SMTP_USER %q: the server was told %q, want %q", tt.from, user, m.From, told)
				}
				if a, err := netmail.ParseAddress("<" + m.From + ">"); user == "" && (err != nil || a.Address != tt.address) {
					t.Errorf("T10-8 SMTP_FROM %q: the server was told %q, want %q", tt.from, m.From, tt.address)
				}
				e := m.Open(t)
				if want := (netmail.Address{Name: tt.name, Address: tt.address}); e.From != want {
					t.Errorf("T10-8 SMTP_FROM %q, SMTP_USER %q: the sender is %+v, want %+v", tt.from, user, e.From, want)
				}
				if a := inBrackets(head); a != "" && e.From.Address != a {
					t.Errorf("T10-8 SMTP_FROM %q: the sender is %q, and it was %q in 1.3.0", tt.from, e.From.Address, a)
				}
			}
		})
	}
}

// letters are what is left to compare of a name: no blanks, no quotes, and nothing
// that can't stand in a head.
func letters(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) || !unicode.IsGraphic(r) || strings.ContainsRune("\"'\\\ufffd", r) {
			return -1
		}
		return r
	}, s)
}

// T10-8: a name, an address in "<...>", and what stands behind them. Unless all of it
// is one address to email itself, the sender is the one in the brackets. With nothing
// behind it the same text reaches that address (T10-F3), and an address that is one
// word needs no brackets as a sender (T10-F2).
func FuzzTheSenderIsTheAddressInTheSetting(f *testing.F) {
	for _, name := range []string{"", "Acme", "Me@Home", "me@home.example, Acme", "me@home.example;", `"Acme, Inc."`, `"Acme`, `Acme "x@y.example`, "'Acme", "Acme (DE)", "me@home.example (", "Acme: ", "Yılmaz\r\nBcc: ada", "=?utf-8?q?x?=", `\`, "Ada\x00", ">", "漢字 @"} {
		f.Add(name, "hello@acme.example", "")
		f.Add(name, "hello@acme.example", ", two@acme.example")
		f.Add(name, `"a, b; \"c\" @d"@acme.example`, "")
	}
	f.Add("me@home.example (Acme", "hello@acme.example", ")")
	f.Add("'Acme", "hello@acme.example", "'")
	f.Add(`"Acme`, "hello@acme.example", `"`)
	f.Add("Acme", "hello@acme.example", " GmbH; two@acme.example")
	// Accents have their own test (T10-D2), and email has no longer addresses.
	odd := func(address string) bool {
		return len(address) > 254 || strings.ContainsFunc(address, func(r rune) bool { return r < ' ' || r > '~' })
	}
	box := postbox.Open(f)
	f.Fuzz(func(t *testing.T, name, address, rest string) {
		a, err := netmail.ParseAddress("<" + address + ">")
		if err != nil || strings.ContainsAny(name+address+rest, "<") || strings.Contains(address+rest, ">") ||
			odd(address) {
			return // another kind of setting
		}
		if _, err := new(mime.WordDecoder).DecodeHeader(name); err != nil {
			return // a character set that the reader here doesn't know
		}
		from := name + " <" + address + ">" + rest
		if whole, err := netmail.ParseAddress(oneLine(from)); err == nil && odd(whole.Address) {
			return
		}
		alone := strings.TrimSpace(rest) == ""
		readsAs(t, box, from, name, a.Address, alone)
		if !alone {
			return
		}
		if !strings.ContainsFunc(name, breaks) {
			before := len(box.Got())
			if err := kinds["letter"](&mail.Mailer{Host: box.Host, Port: box.Port, From: sender}, from, "Contact"); err != nil {
				t.Fatalf("T10-F3 to %q: %v", from, err)
			}
			want := a.Address
			if whole, err := netmail.ParseAddress(strings.TrimSpace(from)); err == nil {
				want = whole.Address
			}
			got := box.Got()[before]
			if told, err := netmail.ParseAddress("<" + got.To[0] + ">"); err != nil || told.Address != want || got.Open(t).To.Address != want {
				t.Errorf("T10-F3 the email to %q went to %q, want %q", from, got.To, want)
			}
		}
		if bare := strings.TrimSpace(name + " " + address); letters(name) != "" && !strings.Contains(name, "@") && !strings.ContainsAny(address, " \t") &&
			strings.Trim(bare, `"'`) == bare {
			readsAs(t, box, bare, name, a.Address, true)
		}
	})
}

// breaks says that a character can't stand in a line.
func breaks(r rune) bool { return unicode.IsControl(r) || r == '\u2028' || r == '\u2029' }

// asBefore sends with this SMTP_FROM and a login, and wants the address that 9bc5450
// found in it, or the login where it found none. The name is what it was, but for a
// quote at one of its ends that has no partner, and the "<" of an address.
func asBefore(t *testing.T, box *postbox.Box, from string) {
	t.Helper()
	typed := settingBefore(oneLine(from))
	name, want, found := findSenderBefore(typed)
	if !found {
		name, want = typed, login
	}
	if strings.ContainsFunc(want, func(r rune) bool { return r < ' ' || r > '~' }) || len(want) > 254 {
		return // accents have their own test (T10-D2)
	}
	m, err := sentFrom(t, box, "letter", from, login)
	if err != nil {
		t.Errorf("F4-2 SMTP_FROM %q: %v", from, err)
		return
	}
	got := m.Open(t).From
	if got.Address != want {
		t.Errorf("F4-2 SMTP_FROM %q: the sender is %q, and it was %q before", from, got.Address, want)
	}
	if !strings.Contains(from, "=?") && strings.TrimRight(letters(got.Name), "<") != strings.TrimRight(letters(name), "<") {
		t.Errorf("F4-2 SMTP_FROM %q: the name is %q, and it was %q before", from, got.Name, name)
	}
	for _, q := range []string{`"`, `'`} {
		if strings.Count(got.Name, q) == 1 && (strings.HasPrefix(got.Name, q) || strings.HasSuffix(got.Name, q)) {
			t.Errorf("F4-2 SMTP_FROM %q: the name %q has a quote at an end, and its partner is missing", from, got.Name)
		}
	}
}

func TestTheSenderIsWhoItWasBefore(t *testing.T) { // F4-2
	t.Parallel()
	box := postbox.Open(t)
	for _, first := range []string{"", "A", "A, B", "The Owners", "me@home.example"} {
		for _, address := range []string{"<me@x.example>", "me@x.example", "<me@x.example.>", `<"m e"@x.example>`, "", "<me>"} {
			for _, last := range []string{"", "B", "Club <two@x.example>"} {
				for _, q := range []string{`"`, `'`} {
					for _, from := range []string{
						q + first + q + " " + address + " " + q + last + q, q + first + " " + address + " " + last + q, q + first + q + " " + last + " " + address + q,
						q + first + " " + address, first + q + " " + address + " " + last, q + q + first + q + " " + address + " " + last + q, first + " " + q + last + q + " " + address,
					} {
						asBefore(t, box, from)
					}
				}
			}
		}
	}
}

func FuzzTheSenderIsWhoItWasBefore(f *testing.F) { // F4-2
	for _, from := range []string{`'The Owners' Club <me@x.example>'`, `"A" <a@b.example> "B"`, `"'Acme' <a@b.example> 'B'"`, `'"A`, `"A \"x\"" <a@b.example> "B"`, `a@b.example. (A)`, `A <a@b.example. >`, `"A, B" a@b.example, "c@d.example"`} {
		f.Add(from)
	}
	box := postbox.Open(f)
	f.Fuzz(func(t *testing.T, from string) {
		if _, err := new(mime.WordDecoder).DecodeHeader(from); err == nil {
			asBefore(t, box, from)
		}
	})
}

// oneLine is a setting without its line breaks.
func oneLine(s string) string {
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if breaks(r) {
			return ' '
		}
		return r
	}, s))
}

// readsAs sends with this SMTP_FROM, and wants the sender it means: this address, or
// the one that email reads in the whole of it. The name counts where it is all that
// stands beside the address.
func readsAs(t *testing.T, box *postbox.Box, from, name, address string, named bool) {
	t.Helper()
	m, err := sentFrom(t, box, "letter", from, "")
	if err != nil {
		t.Fatalf("T10-8 SMTP_FROM %q: %v", from, err)
	}
	e := m.Open(t)
	wants, names := []string{address}, []string{letters(name)}
	if whole, err := netmail.ParseAddress(oneLine(from)); err == nil {
		wants, names = []string{whole.Address}, append(names, letters(whole.Name))
	}
	if !slices.Contains(wants, e.From.Address) {
		t.Errorf("T10-8 SMTP_FROM %q: the sender is %q, want %q", from, e.From.Address, wants)
	}
	if told, err := netmail.ParseAddress("<" + m.From + ">"); err != nil || told.Address != e.From.Address {
		t.Errorf("T10-8 SMTP_FROM %q: the server was told %q, and the head has %q", from, m.From, e.From.Address)
	}
	if named && !strings.Contains(name, "=?") && !slices.Contains(names, letters(e.From.Name)) {
		t.Errorf("T10-8 SMTP_FROM %q: the name is %q, want %q", from, e.From.Name, name)
	}
}

// T10-9: quotes around the whole of SMTP_FROM are no part of it, also when there is no
// address in them.
func TestQuotesAroundASenderWithoutAnAddress(t *testing.T) {
	t.Parallel()
	box := postbox.Open(t)
	for typed, name := range map[string]string{
		`"Acme Forms"`: "Acme Forms", `'Acme, Inc.'`: "Acme, Inc.", ` "Yılmaz & Söhne" `: "Yılmaz & Söhne", `'noreply'`: "noreply", `"noreply"`: "noreply",
		`""`: "", `''`: "", `'Acme' Forms`: `'Acme' Forms`,
		`'The Owners' Club'`: `The Owners' Club`, `'"Acme"`: `"Acme"`, `Acme"`: `Acme`, // F4-2
	} {
		m, err := sentFrom(t, box, "letter", typed, login)
		if err != nil {
			t.Errorf("T10-9 SMTP_FROM %q: %v", typed, err)
			continue
		}
		if e := m.Open(t); e.From != (netmail.Address{Name: name, Address: login}) {
			t.Errorf("T10-9 SMTP_FROM %q: the sender is %+v, want the name %q", typed, e.From, name)
		}
		m, err = sentFrom(t, box, "letter", typed, "")
		if name == "noreply" {
			if err != nil || m.From != name {
				t.Errorf("T10-9 SMTP_FROM %q without a login told the server %q (%v), want %q", typed, m.From, err, name)
			}
		} else if err == nil || !strings.Contains(err.Error(), "SMTP_FROM") {
			t.Errorf("T10-9 SMTP_FROM %q without a login gave %v, want a reason that names the setting", typed, err)
		}
	}
	for _, typed := range []string{`"`, `'`} {
		if _, err := sentFrom(t, box, "letter", typed, login); err != nil {
			t.Errorf("T10-9 SMTP_FROM %q: %v", typed, err)
		}
	}
}
