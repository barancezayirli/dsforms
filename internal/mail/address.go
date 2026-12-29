package mail

// Who an email goes to and who it is from, as an owner or a visitor typed them.
// One address is read in internal/sender, SMTP_FROM here, and all are quoted here.

import (
	"errors"
	"fmt"
	"mime"
	netmail "net/mail"
	"regexp"
	"slices"
	"strings"

	"github.com/barancezayirli/formward/internal/sender"
)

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
	typed := sender.Setting(oneLine(from))
	name, address, found := findSender(typed)
	login := ""
	if _, a, loginErr := sender.ReadAddress(user); loginErr == nil && strings.Contains(a, "@") {
		login = quoted(a)
	}
	switch {
	case found:
		told = quoted(address)
		head = fromHead(paired(sender.TrimBlank(name)), told)
	case login != "":
		head = fromHead(paired(typed), login)
	case user != "":
		head, _ = headText(paired(typed))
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

// paired is a name without a quote at one of its ends whose partner is missing,
// as when the quotes around a whole setting were the ends of two texts.
func paired(name string) string {
	for _, q := range []string{`"`, `'`} {
		if strings.Count(name, q) != 1 {
			continue
		}
		if rest := strings.TrimSuffix(strings.TrimPrefix(name, q), q); rest != name {
			return paired(strings.TrimSpace(rest)) // the other quote may be at an end now
		}
	}
	return name
}

// word is a single word of plain ASCII that a mail server takes as a sender.
var word = regexp.MustCompile("^[A-Za-z0-9!#$%&'*+/=?^_`{|}~.-]+$")

// findSender is the sender that SMTP_FROM means, by one rule in this order:
//
//  1. the whole text is one address, as email writes it;
//  2. with one "<", the address behind it, and what stands before it is the name;
//  3. with several, the text up to the first "," or ";" that leaves one to be read;
//  4. with none, the first word that is an address, and what stands before it.
//
// A text in quotes is one word in 3 and 4, whatever it holds.
func findSender(s string) (name, address string, found bool) {
	// A word of a name that net/mail can't read it drops where it stands last, and says
	// nothing: such a text is read by the other rules, which keep it.
	if a, err := netmail.ParseAddress(s); err == nil && allRead(s) {
		return a.Name, a.Address, true
	}
	shape := s
	if strings.Count(s, "<") != 1 {
		shape = withoutQuoted(s)
	}
	if strings.Count(shape, "<") > 1 {
		for i, c := range shape {
			if c != ',' && c != ';' {
				continue
			}
			if name, address, found = firstSender(s[:i], shape[:i]); found {
				return name, address, true
			}
		}
	}
	return firstSender(s, shape)
}

// allRead says that each encoded word in s can be read here.
func allRead(s string) bool {
	return !slices.ContainsFunc(encodedWord.FindAllString(s, -1), func(w string) bool {
		_, err := new(mime.WordDecoder).Decode(w)
		return err != nil
	})
}

// firstSender is the first address in "<...>", or without one the first word that
// is an address, with the name before it. shape is s as withoutQuoted gives it.
func firstSender(s, shape string) (name, address string, found bool) {
	for i := range len(shape) {
		if shape[i] == '<' {
			if name, address, found = sender.InBrackets(s, i); found {
				return name, address, true
			}
		}
	}
	at := 0
	for _, w := range strings.FieldsFunc(shape, func(r rune) bool { return strings.ContainsRune(between, r) }) {
		at += strings.Index(shape[at:], w)
		if address, found = sender.Bare(s[at : at+len(w)]); found {
			return sender.NameBefore(s, at), address, true
		}
		at += len(w)
	}
	return "", "", false
}

// between are the characters that end a word of SMTP_FROM.
const between = " ,;<>"

// quotedWord is a word in quotes, which may be the first part of an address. A
// quote that nothing closes is a character like any other.
var quotedWord = regexp.MustCompile(`^("(?:[^"\\]|\\.)*"(?:@[^ ,;<>"]+)?)(?:[ ,;<>]|$)`)

// withoutQuoted is s with an "x" for each byte of a word in quotes, so that what
// parts s stands where it did, and nothing in quotes parts it.
func withoutQuoted(s string) string {
	shape := []byte(s)
	for i := 0; i < len(s); i++ {
		if s[i] != '"' || i > 0 && strings.IndexByte(between, s[i-1]) < 0 {
			continue
		}
		if m := quotedWord.FindStringSubmatch(s[i:]); m != nil {
			copy(shape[i:], strings.Repeat("x", len(m[1])))
			i += len(m[1])
		}
	}
	return string(shape)
}

// fromHead is the "From" of a head with an address in it.
func fromHead(name, address string) string {
	written, asItIs := headText(name)
	return writtenFrom(written, asItIs, address)
}

// underName is head, the "From" that senderOf made of from and user, with name in place of the
// configured one, and head as it is where no address is known to put it before. name is what
// somebody typed, so nothing in it is taken as an encoded word.
func underName(name, head, from, user string) string {
	typed := sender.Setting(oneLine(from))
	_, address, found := findSender(typed)
	switch _, login, err := sender.ReadAddress(user); {
	case found:
		address = quoted(address)
	case err == nil && strings.Contains(login, "@"):
		address = quoted(login)
	case word.MatchString(typed) && strings.Contains(typed, "@"):
		address = typed
	default:
		return head
	}
	name = oneLine(name)
	written := words(name)
	return writtenFrom(written, written == name, address)
}

// writtenFrom is the "From" of a head with a name that is written for one.
func writtenFrom(written string, asItIs bool, address string) string {
	switch {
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
