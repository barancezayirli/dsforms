package mail_test

import (
	"cmp"
	"mime"
	netmail "net/mail"
	"regexp"
	"slices"
	"strings"
	"testing"
	"testing/quick"
	"unicode"

	"github.com/barancezayirli/formward/internal/letter"
	"github.com/barancezayirli/formward/internal/mail"
	"github.com/barancezayirli/formward/internal/postbox"
)

const login = "login@acme.example"

// sentFrom sends one email with this SMTP_FROM and SMTP_USER, through a server that
// may have had others.
func sentFrom(t *testing.T, box *postbox.Box, kind, from, user string) (postbox.Mail, error) {
	t.Helper()
	before := len(box.Got())
	m := &mail.Mailer{Host: box.Host, Port: box.Port, From: from, User: user, Pass: "secret"}
	err := kinds[kind](m, "me@example.com", "Contact")
	got := box.Got()[before:]
	if err != nil {
		if len(got) != 0 {
			t.Errorf("T10-1 SMTP_FROM %q: %v, and %d emails went out", from, err, len(got))
		}
		return postbox.Mail{}, err
	}
	if len(got) != 1 || !slices.Equal(got[0].To, []string{"me@example.com"}) {
		t.Fatalf("T10-1 SMTP_FROM %q sent %d emails, want one to me@example.com alone: %+v", from, len(got), got)
	}
	return got[0], nil
}

var fromLine = regexp.MustCompile(`(?m)^From:(.*(?:\r\n[ \t].*)*)\r\n`)

// theAddress is an address at the end of a header, or alone in it. What stands
// before its "@" may be in quotes, with anything inside.
var theAddress = regexp.MustCompile(strings.ReplaceAll(`<ADDRESS>$|^ADDRESS$`, "ADDRESS", `(?:"(?:[^"\\]|\\.)*"|[^\s"<>]+)@[^\s<>]+`))

// withoutAnAddress opens an email whose "From" need not have an address in it,
// and returns what is there as it was sent, on one line. All else is read as
// strictly as ever.
func withoutAnAddress(t *testing.T, m postbox.Mail) (e postbox.Email, from string) {
	t.Helper()
	at := fromLine.FindStringSubmatchIndex(m.Raw)
	if at == nil {
		t.Fatalf("no From in\n%.500s", m.Raw)
	}
	from = strings.TrimSpace(strings.ReplaceAll(m.Raw[at[2]:at[3]], "\r\n", ""))
	// An address itself stands there as it is (T10-D2).
	if around := theAddress.ReplaceAllString(from, ""); strings.IndexFunc(around, func(r rune) bool { return r != '\t' && (r < ' ' || r > '~') }) >= 0 {
		t.Errorf("T10-1 the sender is not plain ASCII on one line: %q", from)
	}
	m.Raw = m.Raw[:at[0]] + "From: someone@example.com\r\n" + m.Raw[at[1]:]
	return m.Open(t), from
}

// T10-1: every kind of SMTP_FROM that 1.3.0 sent with. What it did was seen with
// its own mail.go and a mail server: the head had the text as it was typed, and
// the server was told SMTP_USER as it is, or without one the whole of SMTP_FROM.
// So with a login every line here went out. Without one they went to a server that
// took what it was told, all but the one with a line break.
func TestTheSenderAddressOfAnInstallKeepsWorking(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		from          string
		name, address string // who it is from, when there is an address in it
		alone         string // without an address and a login: what the server is told, or "" for a reason
	}{
		// a. an address can be read in it
		{from: `hello@acme.example`, address: "hello@acme.example"},
		{from: ` hello@acme.example `, address: "hello@acme.example"},
		{from: `<hello@acme.example>`, address: "hello@acme.example"},
		{from: `Acme <hello@acme.example>`, name: "Acme", address: "hello@acme.example"},
		{from: "Acme <hello@acme.example>\n", name: "Acme", address: "hello@acme.example"},
		{from: `"Acme, Inc." <hello@acme.example>`, name: "Acme, Inc.", address: "hello@acme.example"},
		{from: `Acme, Inc. <hello@acme.example>`, name: "Acme, Inc.", address: "hello@acme.example"},
		{from: `hello@acme.example (Acme)`, name: "Acme", address: "hello@acme.example"},
		// b. several: the first
		{from: `hello@acme.example, two@acme.example`, address: "hello@acme.example"},
		{from: `hello@acme.example,two@acme.example,three@acme.example`, address: "hello@acme.example"},
		{from: `hello@acme.example; two@acme.example`, address: "hello@acme.example"},
		{from: `hello@acme.example two@acme.example`, address: "hello@acme.example"},
		{from: `<hello@acme.example>, <two@acme.example>`, address: "hello@acme.example"},
		{from: `Acme <hello@acme.example>, Two <two@acme.example>`, name: "Acme", address: "hello@acme.example"},
		{from: `Acme <hello@acme.example>; Two <two@acme.example>`, name: "Acme", address: "hello@acme.example"},
		{from: `"Acme, Inc." <hello@acme.example>, two@acme.example`, name: "Acme, Inc.", address: "hello@acme.example"},
		{from: `Acme, Inc. <hello@acme.example>, Two <two@acme.example>`, name: "Acme, Inc.", address: "hello@acme.example"},
		// c., d. and e. none
		{from: `noreply`, alone: "noreply"},
		{from: `Acme`, alone: "Acme"},
		{from: `Acme Forms`},
		{from: `Yılmaz & Söhne`},
		{from: `Acme, Inc.`},
		{from: `"Acme"  Forms`},
		{from: `Acme <>`},
		{from: `Acme @ Home`},
		{from: strings.Repeat("Größe ", 60) + "x"},
	} {
		eachKind(t, func(t *testing.T, kind string) {
			box := postbox.Open(t)
			for _, user := range []string{login, "apikey", ""} {
				told := user
				if user == "" {
					told = tt.address + tt.alone
				}
				m, err := sentFrom(t, box, kind, tt.from, user)
				if told == "" {
					if err == nil || !strings.Contains(err.Error(), "SMTP_FROM") {
						t.Errorf("T10-1 SMTP_FROM %.80q without a login gave %v, want a reason that names the setting", tt.from, err)
					}
					continue
				}
				if err != nil {
					t.Errorf("T10-1 SMTP_FROM %.80q, SMTP_USER %q: %v. 1.3.0 sent it", tt.from, user, err)
					continue
				}
				if m.From != told {
					t.Errorf("T10-1 SMTP_FROM %.80q, SMTP_USER %q: the server was told %q, want %q", tt.from, user, m.From, told)
				}
				if tt.address == "" && user != login {
					_, from := withoutAnAddress(t, m)
					if from, err := new(mime.WordDecoder).DecodeHeader(from); err != nil || from != tt.from {
						t.Errorf("T10-1 SMTP_FROM %.80q, SMTP_USER %q stands there as %.80q (%v)", tt.from, user, from, err)
					}
					continue
				}
				want := netmail.Address{Name: tt.name, Address: tt.address}
				if tt.address == "" {
					want = netmail.Address{Name: tt.from, Address: login}
				}
				if e := m.Open(t); e.From != want {
					t.Errorf("T10-1 SMTP_FROM %.80q, SMTP_USER %q: the sender is %+v, want %+v", tt.from, user, e.From, want)
				}
			}
		})
	}
}

// T10-1: with a login 1.3.0 sent whatever stood in SMTP_FROM, so all of it still
// goes out. Without one it goes out or has a reason that names the setting. In
// both, nothing typed adds a header or a person.
func TestWhateverIsTypedAsTheSenderAnEmailGoesOut(t *testing.T) {
	t.Parallel()
	pieces := []string{"Acme", " ", ", ", "; ", "<", ">", "@", "hello@acme.example", "<two@acme.example>", `"`, `\`, "\r\n", "\n", "\u2028", "\x00",
		"Bcc: ada@example.com", "ü", "=?utf-8?q?x=0D=0AX:_y?=", "=?iso-8859-9?q?Y=FD?=", "=?", "?=", ":", "(", ")", ".", "漢字"}
	harmless := send(t, "letter", nil, "me@example.com", "Contact")
	box := postbox.Open(t) // one for all, and not too many tries: each leaves a connection behind
	holds := func(picks []uint8) bool {
		from := "x"
		for _, p := range picks[:min(len(picks), 12)] {
			from += pieces[int(p)%len(pieces)]
		}
		for _, user := range []string{login, "apikey", ""} {
			m, err := sentFrom(t, box, "letter", from, user)
			if err != nil {
				if user != "" || !strings.Contains(err.Error(), "SMTP_FROM") {
					t.Errorf("T10-1 SMTP_FROM %q, SMTP_USER %q: %v", from, user, err)
				}
				continue
			}
			if user != "" && m.From != user {
				t.Errorf("T10-1 SMTP_FROM %q: the server was told %q, want %q", from, m.From, user)
			}
			e, _ := withoutAnAddress(t, m)
			postbox.SameHeaders(t, e, harmless)
			if user == login {
				// From one person, whose address can be read. One with accents stands
				// there as it is, so it is read with an x for each.
				at := fromLine.FindStringIndex(m.Raw)
				m.Raw = m.Raw[:at[0]] + strings.Map(func(r rune) rune {
					if r > unicode.MaxASCII {
						return 'x'
					}
					return r
				}, m.Raw[at[0]:at[1]]) + m.Raw[at[1]:]
				m.Open(t)
			}
		}
		return !t.Failed()
	}
	if err := quick.Check(holds, &quick.Config{MaxCount: 100}); err != nil {
		t.Errorf("T10-1 %v", err)
	}
}

// T10-D2: an address with letters outside ASCII goes out as 1.3.0 sent it, seen with
// its own mail.go: as it was typed, to the server and in the head, whether or not
// the server offers SMTPUTF8. Where it does, Go's net/smtp asks for that. A name
// beside it is encoded like any other.
func TestAnAddressWithAccentsGoesOutAsItIs(t *testing.T) {
	t.Parallel()
	for _, address := range []string{"hallo@müller.example", "jürgen@example.com", "山田@例え.example", "ελένη.κ@example.com"} {
		eachKind(t, func(t *testing.T, kind string) {
			for _, offers := range []bool{true, false} {
				box := postbox.Start(t, &postbox.Box{UTF8: offers})
				asked := map[bool]string{true: "BODY=8BITMIME SMTPUTF8"}[offers]
				for _, tt := range []struct{ from, name, to string }{
					{address, "", "me@example.com"},
					{"Müller, Söhne <" + address + ">", "Müller, Söhne", "me@example.com"},
					{address + ", two@example.com", "", "me@example.com"},
					{"Acme <hello@acme.example>", "Acme", address},
					{"Acme <hello@acme.example>", "Acme", "Ada <" + address + ">"},
					{address, "", address},
				} {
					for _, user := range []string{"", login, "apikey"} {
						m := &mail.Mailer{Host: box.Host, Port: box.Port, From: tt.from, User: user, Pass: "secret"}
						before := len(box.Got())
						if err := kinds[kind](m, tt.to, "Contact"); err != nil {
							t.Errorf("T10-D2 from %q to %q, SMTP_USER %q, SMTPUTF8 %v: %v. 1.3.0 sent it", tt.from, tt.to, user, offers, err)
							continue
						}
						got := box.Got()[before]
						from, to := "hello@acme.example", "me@example.com"
						if strings.Contains(tt.from, address) {
							from = address
						}
						if strings.Contains(tt.to, address) {
							to = address
						}
						told := user
						if user == "" {
							told = from
						}
						if got.From != told || !slices.Equal(got.To, []string{to}) || got.Asked != asked {
							t.Errorf("T10-D2 the server was told %q to %q %q, want %q to %q %q", got.From, got.To, got.Asked, told, to, asked)
						}
						// All else is read as strictly as ever, with a plain address in its place.
						if n := strings.Count(got.Raw, address); n != strings.Count(from+to, address) {
							t.Errorf("T10-D2 the address stands %d times in\n%.300s", n, got.Raw)
						}
						const plain = "plain@example.com"
						got.Raw = strings.ReplaceAll(got.Raw, address, plain)
						e := got.Open(t)
						if e.From != (netmail.Address{Name: tt.name, Address: strings.ReplaceAll(from, address, plain)}) || e.To.Address != strings.ReplaceAll(to, address, plain) {
							t.Errorf("T10-D2 the email from %q to %q says it is from %+v to %+v", tt.from, tt.to, e.From, e.To)
						}
					}
				}
			}
		})
	}
}

// T10-D2: whether such an address will do is for the server to say, and its reason
// is what the log gets.
func TestAServerThatRefusesAnAddressIsQuoted(t *testing.T) {
	t.Parallel()
	for _, step := range []string{"MAIL", "RCPT"} {
		eachKind(t, func(t *testing.T, kind string) {
			box := postbox.Start(t, &postbox.Box{Step: at(step, "553 no accents here")})
			m := &mail.Mailer{Host: box.Host, Port: box.Port, From: "hallo@müller.example"}
			if err := kinds[kind](m, "jürgen@example.com", "Contact"); err == nil || !strings.Contains(err.Error(), "no accents here") {
				t.Errorf("T10-D2 a server that refuses at %s gave %v", step, err)
			}
			if n := len(box.Got()); n != 0 {
				t.Errorf("T10-D2 %d emails were taken", n)
			}
		})
	}
}

// T10-2: an address that needs quotes has them once, whether they were typed or
// not. Here for who gets an email and for who sends it, which one place reads.
func TestAnAddressIsQuotedOnce(t *testing.T) {
	t.Parallel()
	eachKind(t, func(t *testing.T, kind string) {
		for typed, want := range map[string]string{
			`me@example.com`:                 `me@example.com`,
			`<me@example.com>`:               `me@example.com`,
			`Ada <me@example.com>`:           `me@example.com`,
			`john doe@example.com`:           `john doe@example.com`,
			`"john doe"@example.com`:         `john doe@example.com`,
			`<"john doe"@example.com>`:       `john doe@example.com`,
			`Ada <"john doe"@example.com>`:   `john doe@example.com`,
			`"john, doe"@example.com`:        `john, doe@example.com`,
			`"john@home"@example.com`:        `john@home@example.com`,
			`"john \"jo\" doe"@example.com`:  `john "jo" doe@example.com`,
			`"\"john\""@example.com`:         `"john"@example.com`, // T10-N4: quotes that are part of it
			`"john\\doe"@example.com`:        `john\doe@example.com`,
			"\"john doe\"@example.com\r\n":   `john doe@example.com`,
			`"plain"@example.com`:            `plain@example.com`,
			`o'brien+news/x=1@example.com`:   `o'brien+news/x=1@example.com`,
			`"john doe" <me@example.com>`:    `me@example.com`,
			`"a@b.example" <me@example.com>`: `me@example.com`,
			// T10-F3: whatever stands before the brackets, as for a sender (T10-8).
			`Ops, too <me@example.com>`:                   `me@example.com`,
			`Me@Home <me@example.com>`:                    `me@example.com`,
			`two@example.com; Acme "Inc <me@example.com>`: `me@example.com`,
			`Büro, Süd <"john doe"@example.com>`:          `john doe@example.com`,
			// F4-1: the dot at the end of a whole domain name.
			`me@example.com.`:                    `me@example.com`,
			` me@example.com. `:                  `me@example.com`,
			`<me@example.com.>`:                  `me@example.com`,
			`Ada <me@example.com.>`:              `me@example.com`,
			`Ops, too <me@example.com.>`:         `me@example.com`,
			`"john doe"@example.com.`:            `john doe@example.com`,
			`john doe@example.com.`:              `john doe@example.com`,
			`"me."@example.com.`:                 `me.@example.com`,
			`me@example.com .`:                   `me@example.com`, // a blank beside it goes with it
			`Ada <me@example.com. >`:             `me@example.com`,
			`Ada <me@example.com .>`:             `me@example.com`,
			`me@example.com. (Ada)`:              `me@example.com`, // a comment is no part of it
			`me@example.com (Ada)`:               `me@example.com`,
			`'The Owners' Club <me@example.com>`: `me@example.com`, // F4-2
		} {
			for who, m := range map[string]struct {
				from, to string
			}{"the one it goes to": {sender, typed}, "the sender": {typed, "me@example.com"}} {
				want := want
				mailer, box := mailer(t)
				mailer.From = m.from
				if err := kinds[kind](mailer, m.to, "Contact"); err != nil {
					t.Errorf("T10-2 %q as %s: %v", typed, who, err)
					continue
				}
				e, got := box.Only(t), box.Got()[0]
				read, told := e.To.Address, got.To[0]
				if who == "the sender" {
					read, told = e.From.Address, got.From
					if strings.TrimSuffix(typed, ".") == `john doe@example.com` {
						want = `doe@example.com` // T10-F2: a name and an address
					}
				}
				if read != want {
					t.Errorf("T10-2 %q as %s is read as %q, want %q", typed, who, read, want)
				}
				if a, err := netmail.ParseAddress("<" + told + ">"); err != nil || a.Address != want {
					t.Errorf("T10-2 for %q as %s the server was told %q, want that address (%v)", typed, who, told, err)
				}
			}
		}
	})
}

// T10-N3: an address with a second "@" outside of quotes is not one person's.
func TestTwoAddressesInOneAreRefusedWithTheReason(t *testing.T) {
	t.Parallel()
	eachKind(t, func(t *testing.T, kind string) {
		for _, typed := range []string{"me@example.com, two@example.com", "me@example.com;two@example.com", "me@example.com two@example.com", "me@two@example.com", "me@@example.com", "Ada <me@example.com>, two@example.com", "Ada <me@example.com>, Two <two@example.com>"} {
			m, box := mailer(t)
			err := kinds[kind](m, typed, "Contact")
			if err == nil || !strings.Contains(err.Error(), "more than one address") {
				t.Errorf("T10-N3 for %q the reason is %v", typed, err)
			}
			if n := len(box.Got()); n != 0 {
				t.Errorf("T10-N3 for %q %d emails went out", typed, n)
			}
		}
	})
}

// T10-3: a name in SMTP_FROM that is already encoded, in any character set, is
// what an email program is there to read. It stands in the head as it was typed.
func TestANameThatIsAlreadyEncodedReadsRight(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name string // as it is typed
		want string // as Turkish and Unicode programs read it, or "" for a character set the test can't read
		word string // what stands in the head unchanged
	}{
		{`=?iso-8859-9?q?Y=FDld=FDz_G=FCne=FE?=`, "Yıldız Güneş", `=?iso-8859-9?q?Y=FDld=FDz_G=FCne=FE?=`},
		{`=?ISO-8859-9?Q?Y=FDlmaz?=`, "Yılmaz", `=?ISO-8859-9?Q?Y=FDlmaz?=`},
		{`=?windows-1254?B?3WxrZXI=?=`, "İlker", `=?windows-1254?B?3WxrZXI=?=`},
		{`=?iso-8859-9?q?Y=FDl?= =?iso-8859-9?q?maz?=`, "Yılmaz", `=?iso-8859-9?q?Y=FDl?=`},
		{`=?iso-8859-9?q?Y=FDlmaz?= Forms`, "Yılmaz Forms", `=?iso-8859-9?q?Y=FDlmaz?=`},
		// Words beside it that are encoded themselves: the blank between two encoded words is dropped
		// by whoever reads them (RFC 2047 6.2), and the name has one there all the same.
		{`=?iso-8859-9?q?Y=FDlmaz?= & Söhne`, "Yılmaz & Söhne", `=?iso-8859-9?q?Y=FDlmaz?=`},
		{`Öz =?iso-8859-9?q?Y=FDlmaz?= & =?iso-8859-9?q?Y=FDld=FDz?= Söhne`, "Öz Yılmaz & Yıldız Söhne", `=?iso-8859-9?q?Y=FDld=FDz?=`},
		// Wherever it stands among the words, and beside one that can be read here.
		{`Söhne & =?iso-8859-9?q?Y=FDlmaz?=`, "Söhne & Yılmaz", `=?iso-8859-9?q?Y=FDlmaz?=`},
		{`Acme =?iso-8859-9?q?Y=FDlmaz?=`, "Acme Yılmaz", `=?iso-8859-9?q?Y=FDlmaz?=`},
		{`=?iso-8859-9?q?Y=FDlmaz?= Acme Forms`, "Yılmaz Acme Forms", `=?iso-8859-9?q?Y=FDlmaz?=`},
		{`Acme =?iso-8859-9?q?Y=FDlmaz?= Forms`, "Acme Yılmaz Forms", `=?iso-8859-9?q?Y=FDlmaz?=`},
		{`=?utf-8?q?S=C3=B6hne?= & =?iso-8859-9?q?Y=FDlmaz?=`, "Söhne & Yılmaz", `=?iso-8859-9?q?Y=FDlmaz?=`},
		{`=?utf-8?q?S=C3=B6hne_?= =?iso-8859-9?q?Y=FDlmaz?=`, "Söhne Yılmaz", `=?iso-8859-9?q?Y=FDlmaz?=`},
		{`=?iso-8859-9?q?Y=FDlmaz?= & =?utf-8?q?S=C3=B6hne?=`, "Yılmaz & Söhne", `=?iso-8859-9?q?Y=FDlmaz?=`},
		{`=?iso-2022-jp?B?GyRCJUYlOSVIGyhC?=`, "", `=?iso-2022-jp?B?GyRCJUYlOSVIGyhC?=`},
		{`=?koi8-r?B?98nU?=`, "", `=?koi8-r?B?98nU?=`},
		{`=?utf-8?q?S=C3=B6hne?=`, "Söhne", ""},
		{`=?utf-8?q?S=C3=B6hne?= & Co`, "Söhne & Co", ""},
		// Not an encoded word, so letters like any other.
		{`=?iso-8859-9?q?Y=FDlmaz`, `=?iso-8859-9?q?Y=FDlmaz`, ""},
		{`=?iso-8859-9?x?Yilmaz?=`, `=?iso-8859-9?x?Yilmaz?=`, ""},
		{`=??q?Yilmaz?=`, `=??q?Yilmaz?=`, ""},
	} {
		eachKind(t, func(t *testing.T, kind string) {
			box := postbox.Open(t)
			for from, user := range map[string]string{tt.name + " <hello@acme.example>": "", tt.name: login} {
				m, err := sentFrom(t, box, kind, from, user)
				if err != nil {
					t.Errorf("T10-3 SMTP_FROM %q: %v", from, err)
					continue
				}
				_, raw := withoutAnAddress(t, m)
				if !strings.Contains(raw, tt.word) {
					t.Errorf("T10-3 SMTP_FROM %q stands in the head as %q", from, raw)
				}
				if tt.want == "" {
					continue
				}
				if e := m.Open(t); e.From.Name != tt.want {
					t.Errorf("T10-3 SMTP_FROM %q is read as %q, want %q", from, e.From.Name, tt.want)
				}
			}
		})
	}
}

// T10-3: a word in a character set that nobody knows stands in the head as it was typed,
// wherever it is in the name. No other word is lost for it, and the address is the one typed.
func TestAWordInACharacterSetNobodyKnowsStandsAsItWasTyped(t *testing.T) {
	t.Parallel()
	const word, address = `=?x-nobody?q?Y=FDlmaz?=`, "hello@acme.example"
	for _, name := range []string{
		word,
		word + ` Acme Forms`,
		`Acme ` + word + ` Forms`,
		`Acme Forms ` + word,
		`Acme ` + word + ` ` + word,
		`=?utf-8?q?S=C3=B6hne?= ` + word,
		word + ` =?utf-8?q?S=C3=B6hne?=`,
	} {
		eachKind(t, func(t *testing.T, kind string) {
			typed := name + " <" + address + ">"
			for _, user := range []string{"", login} {
				m, err := sentFrom(t, postbox.Open(t), kind, typed, user)
				if err != nil {
					t.Errorf("T10-3 SMTP_FROM %q: %v", typed, err)
					continue
				}
				if _, head := withoutAnAddress(t, m); head != typed {
					t.Errorf("T10-3 SMTP_FROM %q stands in the head as %q", typed, head)
				}
				if told := cmp.Or(user, address); m.From != told {
					t.Errorf("T10-3 for SMTP_FROM %q the server was told %q, want %q", typed, m.From, told)
				}
			}
		})
	}
}

// T10-4, T10-3: what anybody else typed is never read as an encoded word, not even
// when it is nothing but one.
func TestWhatLooksEncodedInASubjectArrivesAsThoseLetters(t *testing.T) {
	t.Parallel()
	for _, typed := range []string{`=?utf-8?q?x?=`, `=?UTF-8?B?eA==?=`, `=?iso-8859-9?q?Y=FD?=`, `=?utf-8?q?x?= =?utf-8?q?y?=`, `Re: =?utf-8?q?x?=`, `=?utf-8?q?x?=!`} {
		e := send(t, "new message", nil, "me@example.com", typed)
		if want := "[Formward] New submission: " + typed; e.Subject != want {
			t.Errorf("T10-4 the subject is %q, want %q", e.Subject, want)
		}
		m, box := mailer(t)
		if err := m.SendLetter("me@example.com", typed, letter.Letter{Title: "Hello"}); err != nil {
			t.Fatal(err)
		}
		if got := box.Only(t).Subject; got != typed {
			t.Errorf("T10-4 a subject that is only %q arrives as %q", typed, got)
		}
	}
}
