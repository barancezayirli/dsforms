package postbox

import (
	"io"
	"net"
	"net/smtp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

const good = "From: =?utf-8?q?Y=C4=B1lmaz_&_S=C3=B6hne?= <hello@acme.example>\r\n" +
	"To: ada@example.com\r\n" +
	"Subject: =?utf-8?q?Gr=C3=BC=C3=9Fe?=\r\n" +
	"Date: Wed, 15 Jan 2025 10:30:00 +0000\r\n" +
	"MIME-Version: 1.0\r\n" +
	"Content-Type: multipart/alternative; boundary=xyz\r\n" +
	"\r\n" +
	"--xyz\r\n" +
	"Content-Type: text/plain; charset=utf-8\r\n" +
	"Content-Transfer-Encoding: quoted-printable\r\n" +
	"\r\n" +
	"Gr=C3=BC=C3=9Fe,\r\nAda\r\n" +
	"--xyz\r\n" +
	"Content-Type: text/html; charset=utf-8\r\n" +
	"\r\n" +
	"<!DOCTYPE html><html><body><p>Gr&uuml;&szlig;e,<br>Ada</p><table><tr><td>a</td><td>b</td></tr></table></body></html>\r\n" +
	"--xyz--\r\n"

func TestAnEmailIsReadAsAnEmailProgramReadsIt(t *testing.T) {
	t.Parallel()
	e := Mail{Raw: good}.Open(t)
	if e.Subject != "Grüße" || e.From.Name != "Yılmaz & Söhne" || e.From.Address != "hello@acme.example" || e.To.Address != "ada@example.com" {
		t.Errorf("read %q from %v to %v", e.Subject, e.From, e.To)
	}
	if e.Text != "Grüße,\nAda" {
		t.Errorf("the plain version is %q", e.Text)
	}
	if got, want := e.Page.Text(), "Grüße,\nAda\na b"; got != want {
		t.Errorf("the styled version is %q, want %q", got, want)
	}
}

// The names a program of twenty years ago wrote, in Turkish.
func TestANameInAnOlderCharacterSetIsRead(t *testing.T) {
	t.Parallel()
	for word, want := range map[string]string{
		"=?iso-8859-9?q?Y=FDld=FDz_G=FCne=FE?=": "Yıldız Güneş",
		"=?Windows-1254?B?3WxrZXI=?=":           "İlker",
	} {
		if e := (Mail{Raw: strings.Replace(good, "=?utf-8?q?Y=C4=B1lmaz_&_S=C3=B6hne?=", word, 1)}).Open(t); e.From.Name != want {
			t.Errorf("%s is read as %q, want %q", word, e.From.Name, want)
		}
	}
	if _, err := Read(strings.Replace(good, "utf-8?q?Y", "x-none?q?Y", 1)); err == nil {
		t.Error("a name in a character set nobody knows was read")
	}
}

func TestABrokenEmailIsRefused(t *testing.T) {
	t.Parallel()
	for name, change := range map[string][2]string{
		"half a line end":            {"Ada\r\n--xyz\r\n", "Ada\n--xyz\r\n"},
		"a line that is too long":    {"Ada\r\n--xyz\r\n", strings.Repeat("a", 999) + "\r\n--xyz\r\n"},
		"an accent in a header":      {"To: ada@", "To: é@"},
		"a second subject":           {"Date:", "Subject: again\r\nDate:"},
		"two people":                 {"To: ada@example.com", "To: ada@example.com, eve@example.com"},
		"no date":                    {"Date:", "X-Date:"},
		"a third version":            {"--xyz--", "--xyz\r\nContent-Type: text/plain; charset=utf-8\r\n\r\nx\r\n--xyz--"},
		"no plain version":           {"text/plain", "text/html"},
		"an unnamed character set":   {"text/plain; charset=utf-8", "text/plain"},
		"no end":                     {"--xyz--\r\n", ""},
		"accents said to be ASCII":   {"G", "ü"},
		"a way not every server has": {"quoted-printable", "8bit"},
	} {
		raw := strings.Replace(good, change[0], change[1], 1)
		if name == "accents said to be ASCII" {
			raw = strings.Replace(good, "<p>Gr", "<p>ü", 1)
		}
		if raw == good {
			t.Fatalf("%s: nothing was changed", name)
		}
		if _, err := Read(raw); err == nil {
			t.Errorf("an email with %s was read", name)
		}
	}
}

func TestWhatLoadsOrLeadsAwayIsFound(t *testing.T) {
	t.Parallel()
	for source, faults := range map[string]int{
		`<p style="color:#123">x</p><a href="https://ours.example">y</a>`: 0,
		`<p>&lt;img src=x&gt; https://evil.example</p>`:                   0,
		`<img src="x.png">`:                                                    2,
		`<a href="https://evil.example">y</a>`:                                 1,
		`<p style="background:URL(x)">x</p>`:                                   1,
		`<style>@import "https://evil.example/x.css";</style>`:                 2,
		`<table background="x.png"></table>`:                                   1,
		`<script>1</script>`:                                                   1,
		`<p onclick="x()">x</p>`:                                               1,
		`<IMG SRC="x">`:                                                        2,
		`<link rel="stylesheet" href="https://evil.example/x.css">`:            2,
		`<meta http-equiv="refresh" content="0;url=https://evil.example"><p>x`: 2,
	} {
		page, err := Parse("<html><body>" + source + "</body></html>")
		if err != nil {
			t.Fatalf("%s: %v", source, err)
		}
		if got := page.faults([]string{"https://ours.example"}); len(got) != faults {
			t.Errorf("%s: %d faults, want %d: %q", source, len(got), faults, got)
		}
	}
}

// TestALineThatRunsTheWrongWayIsFound: a browser takes the direction of dir="auto" from the first letter, also from one between
// the signs that set a name apart.
func TestALineThatRunsTheWrongWayIsFound(t *testing.T) { // LCH-R12, UI1
	t.Parallel()
	const name, apart = "מאפייה 24!", "\u2068מאפייה 24!\u2069"
	for source, wrong := range map[string]bool{
		`<p>` + apart + ` is suspended</p>`:                                                                                   false,
		`<p dir="auto">` + apart + ` is suspended</p>`:                                                                        true,
		`<p dir="ltr">` + apart + ` is suspended</p>`:                                                                         false,
		`<p dir="ltr">` + name + ` is suspended</p>`:                                                                          true,
		`<p dir="auto"><bdi>` + name + `</bdi> is suspended</p>`:                                                              false,
		`<p dir="auto"><span dir="auto">` + name + `</span> is suspended</p>`:                                                 false,
		`<p dir="auto"><span>` + apart + `</span> is suspended</p>`:                                                           true,
		`<div dir="auto"><p>` + apart + ` is suspended</p></div>`:                                                             true,
		`<p dir="auto">` + "\u200e" + apart + ` is suspended</p>`:                                                             false,
		`<p dir="auto">A message in ` + apart + `</p>`:                                                                        false,
		`<p dir="auto">A message in ` + name + `</p>`:                                                                         true,
		`<p dir="auto">` + name + `</p>`:                                                                                      false,
		`<p dir="auto">` + name + `<br>It is closed</p>`:                                                                      true,
		`<table><tr><td><strong dir="auto">` + name + `</strong><br><span>Two links</span></td><td>score 3</td></tr></table>`: false,
		`<table><tr><td><strong dir="auto">` + name + ` has two</strong></td></tr></table>`:                                   true,
	} {
		page, err := Parse("<html><body>" + source + "</body></html>")
		if err != nil {
			t.Fatalf("%s: %v", source, err)
		}
		if got := (Email{Page: page}).turned(nil); (len(got) > 0) != wrong {
			t.Errorf("%s: found is %q, want something: %v", source, got, wrong)
		}
	}
	empty, err := Parse("<html><body></body></html>")
	if err != nil {
		t.Fatal(err)
	}
	for text, wrong := range map[string]bool{
		apart + " is suspended": true, "\u200e" + apart + " is suspended": false, "\u200e" + name + " is suspended": true,
		"New messages of “" + apart + "”": false, name: false, "Acme is suspended": false,
	} {
		for what, e := range map[string]Email{"a subject": {Subject: text, Page: empty}, "a plain version": {Text: "Hello\n\n" + text + "\n", Page: empty}} {
			if got := e.turned(nil); (len(got) > 0) != wrong {
				t.Errorf("%s %q: found is %q, want something: %v", what, text, got, wrong)
			}
		}
	}
	// What somebody typed runs its own way, and is there.
	for source, wrong := range map[string]bool{
		`<p dir="auto">` + name + `</p>`: false, `<p>` + name + `</p>`: true, `<p dir="ltr">` + name + `</p>`: true, `<p>nothing</p>`: true,
		`<td><strong dir="auto">` + name + `</strong><br>a note</td>`: false,
	} {
		page, err := Parse("<html><body>" + source + "</body></html>")
		if err != nil {
			t.Fatalf("%s: %v", source, err)
		}
		if got := (Email{Page: page}).turned([]string{name}); (len(got) > 0) != wrong {
			t.Errorf("typed, %s: found is %q, want something: %v", source, got, wrong)
		}
	}
}

// TestAnotherWayOutIsFound: an email with the way out is as it should be, and each of these is not.
func TestAnotherWayOutIsFound(t *testing.T) { // ACT-R20
	t.Parallel()
	const site, owners = "https://forms.example.com", "https://ours.example/places"
	const link, another = site + "/w/w1/leave/k3yOfHannah-_0123456789", site + "/w/w1/leave/k3yOfSomebodyElse012345"
	read := func(source, plain string, head ...string) Email {
		page, err := Parse("<html><body>" + source + "</body></html>")
		if err != nil {
			t.Fatal(err)
		}
		e := Email{Text: plain, HTML: source, Page: page, Header: map[string][]string{}}
		for _, line := range head {
			name, value, _ := strings.Cut(line, ": ")
			e.Header[name] = append(e.Header[name], value)
		}
		return e
	}
	const page, plain = `<a href="` + owners + `">x</a> <a href="` + link + `">Leave the list</a>`, "See " + owners + "\n\nLeave the list: " + link
	to, post := "List-Unsubscribe: <"+link+">", "List-Unsubscribe-Post: List-Unsubscribe=One-Click"
	if leads, faults := read(page, plain, to, post).wayOut(site, []string{owners}); leads != link || len(faults) > 0 {
		t.Errorf("a good one leads to %q, with %q", leads, faults)
	}
	const onHTTP = "http://forms.example.com"
	if _, faults := read(strings.ReplaceAll(page, site, onHTTP), strings.ReplaceAll(plain, site, onHTTP)).wayOut(onHTTP, []string{owners}); len(faults) > 0 {
		t.Errorf("a good one on http has %q", faults)
	}
	if _, faults := read(page+" Made with Formward", plain+"\n\nMade with Formward\n", to, post).wayOut(site, []string{owners}); len(faults) > 0 {
		t.Errorf("a good one with our name at its end has %q", faults)
	}
	for what, e := range map[string]Email{
		"our name twice":            read(page, plain+"\n\nMade with Formward\n\nMade with Formward", to, post),
		"our name on its line":      read(page, plain+" Made with Formward", to, post),
		"our name, and more":        read(page, plain+"\n\nMade with Formward\n\nMore", to, post),
		"our name and a link":       read(page+`<a href="https://ours.example">Made with Formward</a>`, plain+"\n\nMade with Formward", to, post),
		"no link":                   read("x", plain, to, post),
		"the owner's alone":         read(`<a href="`+owners+`">x</a>`, plain, to, post),
		"one more link":             read(`<a href="https://evil.example">x</a>`+page, plain, to, post),
		"the owner's lost":          read(`<a href="`+link+`">Leave the list</a>`, plain, to, post),
		"another site":              read(strings.ReplaceAll(page, site, "https://evil.example"), plain, to, post),
		"no key":                    read(strings.ReplaceAll(page, "k3yOfHannah-_0123456789", ""), plain, to, post),
		"the plain one of another":  read(page, strings.ReplaceAll(plain, link, another), to, post),
		"the plain one without it":  read(page, "See "+owners, to, post),
		"something after it":        read(page, plain+"\nMore", to, post),
		"it twice":                  read(page+" Leave the list", plain, to, post),
		"the site once more":        read(page+" forms.example.com", plain, to, post),
		"the site in the plain one": read(page, "At forms.example.com. "+plain, to, post),
		"no head":                   read(page, plain),
		"half a head":               read(page, plain, to),
		"the head of another":       read(page, plain, "List-Unsubscribe: <"+another+">", post),
		"the head twice":            read(page, plain, to, to, post),
	} {
		if _, faults := e.wayOut(site, []string{owners}); len(faults) == 0 {
			t.Errorf("an email with %s is taken for a good one", what)
		}
	}
}

func TestTheServerKeepsWhatCameOverTheWire(t *testing.T) {
	t.Parallel()
	b := Open(t, &Box{Answer: func(m Mail) string {
		switch {
		case strings.Contains(m.Raw, "refuse"):
			return "550 no such person"
		case strings.Contains(m.Raw, "held"):
			return "hold"
		}
		return ""
	}})
	at := b.Host + ":" + strconv.Itoa(b.Port)
	if err := smtp.SendMail(at, nil, "me@example.com", []string{"a@x.example", "b@x.example"}, []byte("one\r\n.\r\n..two\r\n")); err != nil {
		t.Fatal(err)
	}
	if err := smtp.SendMail(at, nil, "me@example.com", []string{"a@x.example"}, []byte("refuse\r\n")); err == nil || !strings.Contains(err.Error(), "550") {
		t.Errorf("a refused email gave %v", err)
	}
	got := b.Wait(t, 1)
	if len(got) != 1 || got[0].Raw != "one\r\n.\r\n..two\r\n" || got[0].From != "me@example.com" || !slices.Equal(got[0].To, []string{"a@x.example", "b@x.example"}) {
		t.Errorf("the server has %+v", got)
	}

	go smtp.SendMail(at, nil, "me@example.com", []string{"c@x.example"}, []byte("held\r\n")) //nolint:errcheck // it never hears an answer
	for deadline := time.After(30 * time.Second); len(b.Held()) == 0; {
		select {
		case <-b.arrived:
		case <-deadline:
			t.Fatal("waited for an email that is held, and there is none")
		}
	}
	if held := b.Held(); held[0].To[0] != "c@x.example" || len(b.Got()) != 1 {
		t.Errorf("held %+v, taken %d", held, len(b.Got()))
	}
}

// What a test asks for at a step happens there, and no email is taken before.
func TestTheServerStopsAtTheStepATestNames(t *testing.T) {
	t.Parallel()
	for _, step := range []string{"", "MAIL", "RCPT", "DATA"} {
		for _, stops := range []string{"end", "421 not now"} {
			b := Start(t, &Box{Step: func(at string) string { return map[bool]string{at == step: stops}[true] }})
			err := smtp.SendMail(b.Host+":"+strconv.Itoa(b.Port), nil, "me@example.com", []string{"a@x.example"}, []byte("one\r\n"))
			if err == nil || len(b.Got())+len(b.Held()) != 0 {
				t.Errorf("a server that says %q at %q took an email", stops, step)
			} else if stops != "end" && !strings.Contains(err.Error(), "not now") {
				t.Errorf("at %q the reason is %v", step, err)
			}
		}
	}
}

// A server that stops reading leaves the sender waiting, also on Linux, which
// would keep a large email for it.
func TestAServerThatReadsNothingIsSoonFull(t *testing.T) {
	t.Parallel()
	b := Start(t, &Box{Step: func(at string) string { return map[bool]string{at == "TEXT": "hold"}[true] }})
	conn, err := net.Dial("tcp", b.Host+":"+strconv.Itoa(b.Port))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if _, err := conn.Write([]byte("DATA\r\n")); err != nil {
		t.Fatal(err)
	}
	if _, err := io.ReadFull(conn, make([]byte, len("220 postbox\r\n354 go on\r\n"))); err != nil {
		t.Fatal(err)
	}
	const most = 8 << 20 // of the 13 MB that internal/mail sends to such a server
	if err := conn.SetDeadline(time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if n, err := conn.Write(make([]byte, most)); err == nil {
		t.Errorf("a server that reads nothing was handed %d bytes", n)
	}
}
