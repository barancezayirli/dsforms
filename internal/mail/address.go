package mail

// Who an email goes to and who it is from, as an owner or a visitor typed them.
// Every address is read here, and quoted here, once.

import (
	"errors"
	"fmt"
	"mime"
	netmail "net/mail"
	"regexp"
	"slices"
	"strings"
)

// readAddress is the one person a text names, their address without quotes. The
// text is read as email writes an address, and taken as it stands when that
// fails: "john doe@b.example" is one. A second "@" or a line break inside it is
// refused rather than sent somewhere.
func readAddress(typed string) (name, address string, err error) {
	s := strings.TrimSpace(typed)
	switch {
	case s == "":
		return "", "", errors.New("there is none")
	case strings.IndexFunc(s, breaks) >= 0:
		return "", "", errors.New("it has a line break or a control character in it")
	}
	if a, parseErr := netmail.ParseAddress(s); parseErr == nil {
		return a.Name, a.Address, nil
	}
	at := strings.LastIndex(s, "@")
	if at < 0 {
		if strings.ContainsAny(s, ` ,;:<>"()[]\`) {
			return "", "", errors.New("it is not an address")
		}
		return "", s, nil
	}
	if strings.Contains(s[:at], "@") {
		return "", "", errors.New("it is more than one address")
	}
	return "", s, nil
}

// quoted is an address as a mail server and a head take it, in quotes where it
// must be.
func quoted(address string) string {
	if !strings.Contains(address, "@") {
		return address
	}
	s := (&netmail.Address{Address: address}).String()
	return strings.TrimSuffix(strings.TrimPrefix(s, "<"), ">")
}

// senderOf reads SMTP_FROM for the two places it goes: the "From" of the head,
// and what the server is told. Whatever an earlier version sent with still sends
// (user is SMTP_USER):
//
//   - an address in it, or the first of several: that address, with its name;
//   - none, and the login is an address: the login, with the text as the name;
//   - none in either: the text stands in the head, and the server is told the
//     login, or without one the text when it is a single word.
func senderOf(from, user string) (head, told string, err error) {
	typed := oneLine(from)
	name, address, found := findSender(typed)
	login := ""
	if _, a, loginErr := readAddress(user); loginErr == nil && strings.Contains(a, "@") {
		login = quoted(a)
	}
	switch {
	case found:
		told = quoted(address)
		head = fromHead(name, told)
	case login != "":
		head = fromHead(typed, login)
	case user != "":
		head, _ = headText(typed)
	case word.MatchString(typed):
		head, told = typed, typed
	default:
		return "", "", errors.New("SMTP_FROM has no email address in it")
	}
	// With a login the server is told that, as it is.
	if user != "" {
		told = user
	}
	if head == "" && told == "" {
		return "", "", fmt.Errorf("SMTP_FROM is empty")
	}
	return head, told, nil
}

// word is a single word of plain ASCII that a mail server takes as a sender.
var word = regexp.MustCompile("^[A-Za-z0-9!#$%&'*+/=?^_`{|}~.-]+$")

// findSender is the address in SMTP_FROM, the first when there are several, and
// the name that stands with it. A name with a comma may be without quotes.
func findSender(s string) (name, address string, found bool) {
	if a, err := netmail.ParseAddress(s); err == nil {
		return a.Name, a.Address, true
	}
	if isOne(s) {
		return "", s, true
	}
	words, open := split(s)
	for _, w := range words {
		if a, err := netmail.ParseAddress(w); err == nil {
			return "", a.Address, true
		}
	}
	if open < 0 {
		return "", "", false
	}
	inside, _, closed := strings.Cut(s[open+1:], ">")
	if !closed {
		return "", "", false
	}
	if a, err := netmail.ParseAddress(inside); err == nil {
		address = a.Address
	} else if isOne(inside) {
		address = inside
	} else {
		return "", "", false
	}
	return unquoted(strings.TrimSpace(s[:open])), address, true
}

// isOne says that the whole text is one address as it stands, such as one with a
// blank before the "@" and no quotes.
func isOne(s string) bool {
	local, domain, at := strings.Cut(s, "@")
	return at && local != "" && domain != "" && local == strings.TrimSpace(local) &&
		!strings.ContainsAny(local, `<>,;:"()[]\`) && !strings.ContainsAny(domain, ` @<>,;:"()\`)
}

// split returns the words before the first "<", parted by blanks, commas and
// semicolons, and where that "<" is, or -1. What stands in quotes is one word and
// holds neither.
func split(s string) (words []string, open int) {
	start, inQuotes := 0, false
	for i := 0; i <= len(s); i++ {
		var c byte = ' '
		if i < len(s) {
			c = s[i]
		}
		switch {
		case inQuotes && c == '\\':
			i++
		case c == '"':
			inQuotes = !inQuotes
		case !inQuotes && strings.IndexByte(" ,;<", c) >= 0 || i == len(s):
			if i > start {
				words = append(words, s[start:min(i, len(s))])
			}
			start = i + 1
			if c == '<' {
				return words, i
			}
		}
	}
	return words, -1
}

// unquoted is a name without the quotes around it.
func unquoted(s string) string {
	if len(s) < 2 || s[0] != '"' || s[len(s)-1] != '"' {
		return s
	}
	return strings.NewReplacer(`\"`, `"`, `\\`, `\`).Replace(s[1 : len(s)-1])
}

// fromHead is the "From" of a head with an address in it.
func fromHead(name, address string) string {
	switch written, asItIs := headText(name); {
	case written == "":
		return address
	case asItIs:
		return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(written) + `" <` + address + ">"
	default:
		return written + "\r\n <" + address + ">"
	}
}

// encodedWord is a well-formed encoded word (RFC 2047) with a character set.
var encodedWord = regexp.MustCompile(`=\?([A-Za-z0-9_-]+)(\*[A-Za-z-]+)?\?[qQbB]\?[A-Za-z0-9!*+/=_-]+\?=`)

// headText writes the words of SMTP_FROM, which alone may hold encoded words that
// are meant as such. Those in UTF-8 are read and written again. One in another
// character set can't be read here, and stands as it is for the email program.
// asItIs says that the words are written unchanged, so that a name before an
// address still needs its quotes.
func headText(s string) (written string, asItIs bool) {
	foreign := slices.ContainsFunc(strings.Fields(s), func(w string) bool {
		m := encodedWord.FindStringSubmatch(w)
		return isWord(w) && !slices.Contains([]string{"utf-8", "us-ascii", "iso-8859-1"}, strings.ToLower(m[1]))
	})
	if !foreign {
		if decoded, err := new(mime.WordDecoder).DecodeHeader(s); err == nil {
			s = oneLine(decoded)
		}
		written = words(s)
		return written, written == s
	}
	// Encoded words as they are, and the rest between them. A blank beside an
	// encoded word is dropped by who reads it, so it goes inside ours.
	var out, run []string
	before := false
	flush := func(after bool) {
		text := strings.Join(run, " ")
		run = run[:0]
		switch {
		case text == "":
		case word.MatchString(strings.ReplaceAll(text, " ", "")) && len(text) <= plainest:
			out = append(out, text)
		default:
			if before {
				text = " " + text
			}
			if after {
				text += " "
			}
			out = append(out, encoded(text))
		}
	}
	for _, w := range strings.Fields(s) {
		if isWord(w) {
			flush(true)
			out, before = append(out, w), true
		} else {
			run = append(run, w)
		}
	}
	flush(false)
	return strings.Join(out, "\r\n "), false
}

// isWord says that w is one encoded word and nothing else.
func isWord(w string) bool { return len(w) <= 75 && encodedWord.FindString(w) == w }
