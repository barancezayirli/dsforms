package mail

// An email as it is written: its head, then the plain version and the styled
// one. A person typed much of what a head holds, so compose is the one place that
// writes one, and everything in it passes through here.

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net/textproto"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/barancezayirli/formward/internal/letter"
	"github.com/barancezayirli/formward/internal/sender"
)

// compose is the whole email. sentBy is the "From" as senderOf wrote it and to is
// an address as quoted gives it; subject may hold anything.
func compose(sentBy, to, answersTo, subject string, l letter.Letter, date time.Time) ([]byte, error) {
	subject = l.SubjectLine(subject)
	text, html, err := letter.Render(l)
	if err != nil {
		return nil, err
	}
	var body bytes.Buffer
	versions := multipart.NewWriter(&body)
	for _, v := range []struct{ kind, content string }{{"text/plain", text}, {"text/html", html}} {
		if err := version(versions, v.kind, v.content); err != nil {
			return nil, fmt.Errorf("write the %s version: %w", v.kind, err)
		}
	}
	if err := versions.Close(); err != nil {
		return nil, fmt.Errorf("end the email: %w", err)
	}

	var msg bytes.Buffer
	head := [][2]string{
		{"From", sentBy},
		{"To", to},
		{"Subject", words(oneLine(subject))},
		{"Date", date.Format(time.RFC1123Z)},
		{"MIME-Version", "1.0"},
		{"Content-Type", mime.FormatMediaType("multipart/alternative", map[string]string{"boundary": versions.Boundary()})},
	}
	// The button of a mail program to leave a list (RFC 8058 §3.1), which needs https.
	if !l.Ends && oneClickable(l.Leave) {
		head = append(head, [2]string{"List-Unsubscribe", "<" + l.Leave + ">"}, [2]string{"List-Unsubscribe-Post", "List-Unsubscribe=One-Click"})
	}
	if _, answers, err := sender.ReadAddress(answersTo); err == nil {
		head = append(head, [2]string{"Reply-To", quoted(answers)})
	}
	for _, header := range head {
		msg.WriteString(header[0] + ": " + header[1] + "\r\n")
	}
	msg.WriteString("\r\n")
	msg.Write(body.Bytes())
	return msg.Bytes(), nil
}

// oneClickable says that an address to leave by is one a head may hold: https, with nothing
// that would end it or the line.
func oneClickable(address string) bool {
	return strings.HasPrefix(address, "https://") &&
		strings.IndexFunc(address, func(r rune) bool { return r <= ' ' || r > '~' || r == '<' || r == '>' || r == ',' }) < 0
}

// version adds one version of the email. Quoted-printable keeps every line short
// enough for email, however long what was typed is.
func version(to *multipart.Writer, kind, content string) error {
	part, err := to.CreatePart(textproto.MIMEHeader{
		"Content-Type":              {kind + "; charset=utf-8"},
		"Content-Transfer-Encoding": {"quoted-printable"},
	})
	if err != nil {
		return err
	}
	w := quotedprintable.NewWriter(part)
	if _, err := w.Write([]byte(content)); err != nil {
		return err
	}
	return w.Close()
}

// oneLine is s with every line break and control character as a space.
func oneLine(s string) string { return sender.OneLine(s, sender.Breaks) }

// The longest a value is written as it is, and the most bytes of it in one
// encoded word, so that a header's lines stay within what email allows.
const plainest, inOneWord = 60, 39

// words writes a value of a head: as it is when it is short plain ASCII that
// can't be read as an encoded word, and otherwise as encoded words.
func words(s string) string {
	if len(s) <= plainest && !strings.Contains(s, "=?") && strings.IndexFunc(s, func(r rune) bool { return r < ' ' || r > '~' }) < 0 {
		return s
	}
	return encoded(s)
}

// encoded is s as encoded words, one a line.
func encoded(s string) string {
	var out []string
	for s != "" {
		n := 0
		for n < len(s) {
			_, size := utf8.DecodeRuneInString(s[n:])
			if n+size > inOneWord {
				break
			}
			n += size
		}
		out = append(out, "=?utf-8?b?"+base64.StdEncoding.EncodeToString([]byte(s[:n]))+"?=")
		s = s[n:]
	}
	return strings.Join(out, "\r\n ")
}
