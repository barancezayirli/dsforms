package sender

// How an email address is read, for who joins with one and for who sends to it.

import (
	"errors"
	"net/mail"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"
)

// ReadAddress is the one person a text names, their address without quotes. The
// text is read as email writes an address. When that fails, "<...>" at its end
// holds the address, and a text without that is taken as it stands:
// "john doe@b.example" is one. A second "@" or a line break inside it is refused
// rather than sent somewhere.
func ReadAddress(typed string) (name, address string, err error) {
	s := strings.TrimSpace(typed)
	switch {
	case s == "":
		return "", "", errors.New("there is none")
	case strings.IndexFunc(s, Breaks) >= 0:
		return "", "", errors.New("it has a line break or a control character in it")
	}
	a, parseErr := mail.ParseAddress(s)
	if parseErr != nil {
		s = WithoutDot(s)
		a, parseErr = mail.ParseAddress(s)
	}
	// A comment behind an address that can't be read as it stands is no part of it.
	if rest := comment.ReplaceAllString(s, ""); parseErr != nil && strings.Contains(rest, "@") {
		s = rest
		a, parseErr = mail.ParseAddress(s)
	}
	if parseErr == nil {
		return a.Name, a.Address, nil
	}
	if strings.HasSuffix(s, ">") {
		switch strings.Count(s, "<") {
		case 0:
		case 1:
			if name, address, ok := InBrackets(s, strings.Index(s, "<")); ok {
				return name, address, nil
			}
		default:
			return "", "", errors.New("it is more than one address")
		}
		return "", "", errors.New("it is not an address")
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

// InBrackets is the address behind the "<" at open, and the name before it,
// whatever that holds.
func InBrackets(s string, open int) (name, address string, ok bool) {
	for end := open + 1; end <= len(s); end++ {
		// An address in quotes may hold a ">" of its own.
		if end < len(s) && s[end] != '>' {
			continue
		}
		if address, ok := Bare(strings.TrimSpace(s[open+1 : end])); ok {
			return NameBefore(s, open), address, true
		}
	}
	return "", "", false
}

// Bare reads a text that is an address and nothing else, also one that lacks the
// quotes it needs, such as "john doe@b.example". Whatever it gives can be read by
// an email program once it is quoted.
func Bare(s string) (address string, ok bool) {
	s = strings.TrimSuffix(s, ".") // of a whole domain name
	if a, err := mail.ParseAddress("<" + s + ">"); err == nil {
		return a.Address, true
	}
	at := strings.LastIndex(s, "@")
	if at < 1 || s[:at] != strings.TrimSpace(s[:at]) || strings.ContainsAny(s[:at], `<>,;:"()[]\@`) {
		return "", false
	}
	a, err := mail.ParseAddress((&mail.Address{Address: s}).String())
	return s, err == nil && a.Address == s
}

// WithoutDot is a typed address without the dot at the end of a whole domain
// name, and the blanks beside it. The dot may stand before a last ">" or a
// comment. It is how an address is kept, shown, told to a mail server and
// compared. Anything else is as it was.
func WithoutDot(typed string) string {
	s := strings.TrimSpace(typed)
	if s == "" || !strings.ContainsRune(".>)", rune(s[len(s)-1])) || !strings.Contains(s, "@") {
		return typed // nothing else can end that way, and every value of a message is asked
	}
	at := dotAtTheEnd.FindStringSubmatchIndex(s)
	if at == nil {
		return typed
	}
	before := s[:at[0]]
	if !strings.Contains(before, "@") || strings.HasSuffix(before, ".") {
		return typed
	}
	return string(dotAtTheEnd.ExpandString([]byte(before), "$1$2", s, at))
}

// dotAtTheEnd is a dot with nothing behind it but what ends an address.
var dotAtTheEnd = regexp.MustCompile(`[\s\pZ]*\.(?:[\s\pZ]*(>(?:[\s\pZ]*\([^()<>]*\))?)|([\s\pZ]*\([^()<>]*\))?)$`)

// comment is one behind an address.
var comment = regexp.MustCompile(`[\s\pZ]*\([^()<>]*\)$`)

var inQuotes = regexp.MustCompile(`^"(?:[^"\\]|\\.)*"$`)

// NameBefore is the name in s before the address at i, without quotes around it.
func NameBefore(s string, i int) string {
	name := TrimBlank(s[:i])
	if !inQuotes.MatchString(name) {
		return name
	}
	return strings.NewReplacer(`\"`, `"`, `\\`, `\`).Replace(name[1 : len(name)-1])
}

// Setting is a value of the settings without the quotes around the whole of it,
// which YAML and .env files leave there.
func Setting(s string) string {
	s = strings.TrimSpace(s)
	for len(s) > 1 && (s[0] == '"' || s[0] == '\'') && s[len(s)-1] == s[0] {
		s = strings.TrimSpace(s[1 : len(s)-1])
	}
	return s
}

// ReadsAsItself says that an email to this address, as it is stored and shown,
// goes to it and to no other.
func ReadsAsItself(address string) bool {
	_, read, err := ReadAddress(address)
	return err == nil && read == address
}

// Dots are the characters a browser reads as the dot of an address.
const Dots = ".\u3002\uff0e\uff61\u2024\ufe52"

// Fit is s as far as it has at most so many bytes, and as many UTF-16 units, which is how
// the name of a file is measured. It ends where a reader sees a character end.
func Fit(s string, bytes, units int) string {
	var begins []int // where each rune does
	n := 0
	for i, r := range s {
		begins = append(begins, i)
		if n += utf16.RuneLen(r); n > units || i+utf8.RuneLen(r) > bytes {
			return s[:begins[WholeSigns([]rune(s), len(begins)-1)]]
		}
	}
	return s
}

// Unseen says that nobody sees this character by itself.
func Unseen(r rune) bool {
	return unicode.In(r, unicode.Cf, unicode.Other_Default_Ignorable_Code_Point, unicode.Variation_Selector)
}

// Hidden says that a name is judged without this character: an email program may
// show nothing of it.
func Hidden(r rune) bool { return Unseen(r) || unicode.IsControl(r) && !unicode.IsSpace(r) }

// Breaks says that a character can end a line.
func Breaks(r rune) bool { return unicode.IsControl(r) || r == '\u2028' || r == '\u2029' }

// BreaksOrTurns says that a character ends a line, or changes the direction of what comes
// after it.
func BreaksOrTurns(r rune) bool { return Breaks(r) || unicode.Is(unicode.Bidi_Control, r) }

// OneLine is a text somebody else typed as one line: each character that away says is a
// blank there. An email's head takes Breaks, a terminal BreaksOrTurns.
func OneLine(s string, away func(rune) bool) string {
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if away(r) {
			return ' '
		}
		return r
	}, s))
}

// anAddress is whatever reads as an email address in a text somebody else wrote: what stands
// before an "@", in quotes or not, and what stands behind it, in any letters.
var anAddress = regexp.MustCompile(`(?:\\?"[^"<>]*?\\?"|[^\s<>()\[\],;:"\\@]+)@(?:\[[^\]]*\]|[^\s<>()\[\],;:"'\\@]+)`)

// WithoutAddresses is a text, such as a mail server's answer, with every email address in it
// taken out. It is for a log, which is to keep why without keeping whom.
func WithoutAddresses(text string) string {
	return anAddress.ReplaceAllString(text, "[address]")
}
