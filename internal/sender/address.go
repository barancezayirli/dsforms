package sender

// How an email address is read, for who joins with one and for who sends to it.

import (
	"errors"
	"net/mail"
	"regexp"
	"strings"
	"unicode"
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
	s = WithoutDot(s)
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

// WithoutDot is a typed address as it is kept, shown and told to a mail server:
// without the dot at the end of a whole domain name, which may stand before a
// last ">". Anything else is as it was.
func WithoutDot(typed string) string {
	s, end := strings.TrimSpace(typed), ""
	if inner, ok := strings.CutSuffix(s, ">"); ok {
		s, end = inner, ">"
	}
	cut, ok := strings.CutSuffix(s, ".")
	if !ok || !strings.Contains(cut, "@") || strings.HasSuffix(cut, ".") {
		return typed
	}
	return cut + end
}

var inQuotes = regexp.MustCompile(`^"(?:[^"\\]|\\.)*"$`)

// NameBefore is the name in s before the address at i, without quotes around it.
func NameBefore(s string, i int) string {
	name := strings.TrimSpace(s[:i])
	if !inQuotes.MatchString(name) {
		return name
	}
	return strings.NewReplacer(`\"`, `"`, `\\`, `\`).Replace(name[1 : len(name)-1])
}

// Setting is a value of the settings without the quotes around the whole of it,
// which YAML and .env files leave there. Two texts in quotes, one at each end,
// are not quotes around the whole and stay.
func Setting(s string) string {
	s = strings.TrimSpace(s)
	for len(s) > 1 && (s[0] == '"' || s[0] == '\'') && s[len(s)-1] == s[0] && onePair(s) {
		s = strings.TrimSpace(s[1 : len(s)-1])
	}
	return s
}

// onePair says that the quotes at the two ends of s are one pair: inside, there
// is no quote of their kind, or the first one opens a text of its own. A quote
// behind a "\" in double quotes, or an apostrophe between two letters, is none.
func onePair(s string) bool {
	q, skip := s[:1], escaped
	if q == "'" {
		skip = apostrophe
	}
	inner := skip.ReplaceAllString(s[1:len(s)-1], "x")
	i := strings.Index(inner, q)
	if i < 0 {
		return true
	}
	// It opens a text: nothing or a blank is before it, and a word after it.
	return (i == 0 || strings.TrimRight(inner[:i], " \t") != inner[:i]) &&
		i+1 < len(inner) && !strings.ContainsRune(" \t,;<>", rune(inner[i+1]))
}

var (
	escaped    = regexp.MustCompile(`\\.`)
	apostrophe = regexp.MustCompile(`\pL'\pL`)
)

// ReadsAsItself says that an email to this address, as it is stored and shown,
// goes to it and to no other.
func ReadsAsItself(address string) bool {
	_, read, err := ReadAddress(address)
	return err == nil && read == address
}

// Breaks says that a character can end a line.
func Breaks(r rune) bool { return unicode.IsControl(r) || r == '\u2028' || r == '\u2029' }
