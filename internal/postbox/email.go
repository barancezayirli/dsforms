package postbox

import (
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net/mail"
	"slices"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"
)

// Email is an email opened and read.
type Email struct {
	Raw     string
	Header  mail.Header
	From    mail.Address
	To      mail.Address
	Subject string
	Text    string // the plain version, its line ends as "\n"
	HTML    string // the source of the styled version
	Page    *Page  // the styled version, parsed
}

// Open reads an email, or fails the test with the rule it breaks.
func (m Mail) Open(t testing.TB) Email {
	t.Helper()
	e, err := Read(m.Raw)
	if err != nil {
		t.Fatalf("an email program can't read the email: %v\n%.3000s", err, m.Raw)
	}
	return e
}

// names reads encoded words, also in the two older character sets of Turkish: an
// SMTP_FROM written years ago can have them. They are Latin 1 but for six letters.
var names = &mime.WordDecoder{CharsetReader: func(charset string, in io.Reader) (io.Reader, error) {
	if !slices.Contains([]string{"iso-8859-9", "windows-1254"}, strings.ToLower(charset)) {
		return nil, fmt.Errorf("the character set %q", charset)
	}
	typed, err := io.ReadAll(in)
	if err != nil {
		return nil, err
	}
	var out strings.Builder
	for _, b := range typed {
		if letter, turkish := map[byte]rune{0xD0: 'Ğ', 0xDD: 'İ', 0xDE: 'Ş', 0xF0: 'ğ', 0xFD: 'ı', 0xFE: 'ş'}[b]; turkish {
			out.WriteRune(letter)
		} else {
			out.WriteRune(rune(b))
		}
	}
	return strings.NewReader(out.String()), nil
}}

// longest is the most bytes a line may have, without its end (RFC 5322, 2.1.1).
const longest = 998

// Read opens an email. It is strict: one of each header, nothing in them but
// plain ASCII, and exactly two versions in UTF-8, the plain one first.
func Read(raw string) (Email, error) {
	e := Email{Raw: raw}
	for _, line := range strings.Split(raw, "\r\n") {
		if strings.ContainsAny(line, "\r\n") {
			return e, fmt.Errorf("half a line end in %.120q", line)
		}
		if len(line) > longest {
			return e, fmt.Errorf("a line of %d bytes: %.120q…", len(line), line)
		}
	}
	head, _, found := strings.Cut(raw, "\r\n\r\n")
	if !found {
		return e, errors.New("no empty line after the headers")
	}
	for _, line := range strings.Split(head, "\r\n") {
		if i := strings.IndexFunc(line, func(r rune) bool { return r != '\t' && (r < ' ' || r > '~') }); i >= 0 {
			return e, fmt.Errorf("a header holds %q, which is not plain ASCII: %.200q", line[i], line)
		}
	}
	msg, err := mail.ReadMessage(strings.NewReader(raw))
	if err != nil {
		return e, err
	}
	e.Header = msg.Header
	for _, name := range []string{"From", "To", "Subject", "Date", "Mime-Version", "Content-Type"} {
		if n := len(msg.Header[name]); n != 1 {
			return e, fmt.Errorf("%d headers %s, want 1", n, name)
		}
	}
	if _, err := msg.Header.Date(); err != nil {
		return e, fmt.Errorf("the date: %w", err)
	}
	if e.Subject, err = names.DecodeHeader(msg.Header.Get("Subject")); err != nil {
		return e, fmt.Errorf("the subject: %w", err)
	}
	for name, into := range map[string]*mail.Address{"From": &e.From, "To": &e.To} {
		list, err := (&mail.AddressParser{WordDecoder: names}).ParseList(msg.Header.Get(name))
		if err != nil {
			return e, fmt.Errorf("%s %q: %w", name, msg.Header.Get(name), err)
		}
		if len(list) != 1 {
			return e, fmt.Errorf("%s names %d people: %v", name, len(list), list)
		}
		*into = *list[0]
	}
	return e, e.versions(msg.Body)
}

func (e *Email) versions(body io.Reader) error {
	kind, about, err := mime.ParseMediaType(e.Header.Get("Content-Type"))
	if err != nil || kind != "multipart/alternative" {
		return fmt.Errorf("the email is %q (%v), want multipart/alternative", kind, err)
	}
	parts := multipart.NewReader(body, about["boundary"])
	var kinds, texts []string
	for {
		part, err := parts.NextRawPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			return fmt.Errorf("after %d versions: %w", len(kinds), err)
		}
		kind, about, err := mime.ParseMediaType(part.Header.Get("Content-Type"))
		if err != nil {
			return fmt.Errorf("version %d: %w", len(kinds)+1, err)
		}
		if !strings.EqualFold(about["charset"], "utf-8") {
			return fmt.Errorf("%s is in %q, want UTF-8", kind, about["charset"])
		}
		if where := part.Header.Get("Content-Disposition"); where != "" && !strings.HasPrefix(where, "inline") {
			return fmt.Errorf("%s is %q, not shown", kind, where)
		}
		var in io.Reader = part
		how := strings.ToLower(part.Header.Get("Content-Transfer-Encoding"))
		switch how {
		case "quoted-printable":
			in = quotedprintable.NewReader(part)
		case "base64":
			in = base64.NewDecoder(base64.StdEncoding, part)
		case "", "7bit":
		default:
			return fmt.Errorf("%s is sent as %q, which not every server takes", kind, how)
		}
		text, err := io.ReadAll(in)
		if err != nil {
			return fmt.Errorf("%s: %w", kind, err)
		}
		if !utf8.Valid(text) {
			return fmt.Errorf("%s is not UTF-8", kind)
		}
		if how == "" || how == "7bit" {
			if i := slices.IndexFunc(text, func(b byte) bool { return b > unicode.MaxASCII }); i >= 0 {
				return fmt.Errorf("%s holds the byte %#x and says it is plain ASCII", kind, text[i])
			}
		}
		kinds, texts = append(kinds, kind), append(texts, string(text))
	}
	if !slices.Equal(kinds, []string{"text/plain", "text/html"}) {
		return fmt.Errorf("the versions are %q, want text/plain, then text/html", kinds)
	}
	e.Text, e.HTML = Newlines(texts[0]), texts[1]
	e.Page, err = Parse(e.HTML)
	return err
}

// Newlines writes every line end as "\n".
func Newlines(s string) string {
	return strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(s)
}

// words is s with every run of white space as one space.
func words(s string) string { return strings.Join(strings.Fields(s), " ") }

// Says fails unless both versions hold each of these, one after the other.
func (e Email) Says(t testing.TB, inOrder ...string) {
	t.Helper()
	for version, text := range map[string]string{"plain": e.Text, "styled": e.Page.Text()} {
		rest := words(text)
		for _, want := range inOrder {
			_, after, found := strings.Cut(rest, words(want))
			if !found {
				t.Errorf("the %s version does not say %.200q after what comes before it:\n%.3000s", version, want, text)
				break
			}
			rest = after
		}
	}
}

// NeverSays fails when a version holds one of these, in any capitals. The styled
// one is searched in its source too, where a comment or an attribute can hide.
func (e Email) NeverSays(t testing.TB, any ...string) {
	t.Helper()
	for version, text := range map[string]string{"plain": e.Text, "styled": e.Page.Text(), "source of the styled": e.HTML} {
		for _, not := range any {
			if strings.Contains(strings.ToLower(words(text)), strings.ToLower(words(not))) {
				t.Errorf("the %s version says %q:\n%.3000s", version, not, text)
			}
		}
	}
}

// Breaks are the ways to break a line. None of them may stay in a header.
var Breaks = []string{"\r\n", "\n", "\r", "\n\r", "\r\n\r\n", "\r\n ", "\v", "\f", "\u0085", "\u2028", "\u2029"}

// Unbroken fails when a line break of any kind is left in what a header says.
func Unbroken(t testing.TB, header, said string) {
	t.Helper()
	if strings.ContainsAny(said, "\r\n\v\f\u0085\u2028\u2029") {
		t.Errorf("%s still has a line break: %q", header, said)
	}
}

// SameHeaders fails unless two emails have the same headers, whatever they say.
func SameHeaders(t testing.TB, got, harmless Email) {
	t.Helper()
	names := func(e Email) (out []string) {
		for name, values := range e.Header {
			out = append(out, fmt.Sprintf("%s ×%d", name, len(values)))
		}
		slices.Sort(out)
		return out
	}
	if g, h := names(got), names(harmless); !slices.Equal(g, h) {
		t.Errorf("what was typed changed the headers to %q, want %q", g, h)
	}
}
