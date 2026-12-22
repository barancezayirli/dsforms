package mail_test

import (
	netmail "net/mail"
	"regexp"
	"strings"
)

// The sender in SMTP_FROM as it was found at 9bc5450, before F4: its code, taken over
// as it was from internal/mail/address.go and internal/sender/address.go, but for the
// names. It is what ours is compared with, so it never changes.

var quotedWordBefore = regexp.MustCompile(`^("(?:[^"\\]|\\.)*"(?:@[^ ,;<>"]+)?)(?:[ ,;<>]|$)`)

var inQuotesBefore = regexp.MustCompile(`^"(?:[^"\\]|\\.)*"$`)

func findSenderBefore(s string) (name, address string, found bool) {
	if a, err := netmail.ParseAddress(s); err == nil {
		return a.Name, a.Address, true
	}
	shape := s
	if strings.Count(s, "<") != 1 {
		shape = withoutQuotedBefore(s)
	}
	if strings.Count(shape, "<") > 1 {
		for i, c := range shape {
			if c != ',' && c != ';' {
				continue
			}
			if name, address, found = firstSenderBefore(s[:i], shape[:i]); found {
				return name, address, true
			}
		}
	}
	return firstSenderBefore(s, shape)
}

func firstSenderBefore(s, shape string) (name, address string, found bool) {
	for i := range len(shape) {
		if shape[i] == '<' {
			if name, address, found = inBracketsBefore(s, i); found {
				return name, address, true
			}
		}
	}
	at := 0
	for _, w := range strings.FieldsFunc(shape, func(r rune) bool { return strings.ContainsRune(" ,;<>", r) }) {
		at += strings.Index(shape[at:], w)
		if address, found = bareBefore(s[at : at+len(w)]); found {
			return nameInFrontBefore(s, at), address, true
		}
		at += len(w)
	}
	return "", "", false
}

func withoutQuotedBefore(s string) string {
	shape := []byte(s)
	for i := 0; i < len(s); i++ {
		if s[i] != '"' || i > 0 && strings.IndexByte(" ,;<>", s[i-1]) < 0 {
			continue
		}
		if m := quotedWordBefore.FindStringSubmatch(s[i:]); m != nil {
			copy(shape[i:], strings.Repeat("x", len(m[1])))
			i += len(m[1])
		}
	}
	return string(shape)
}

func inBracketsBefore(s string, open int) (name, address string, ok bool) {
	for end := open + 1; end <= len(s); end++ {
		// An address in quotes may hold a ">" of its own.
		if end < len(s) && s[end] != '>' {
			continue
		}
		if address, ok := bareBefore(strings.TrimSpace(s[open+1 : end])); ok {
			return nameInFrontBefore(s, open), address, true
		}
	}
	return "", "", false
}

func bareBefore(s string) (address string, ok bool) {
	s = strings.TrimSuffix(s, ".") // of a whole domain name
	if a, err := netmail.ParseAddress("<" + s + ">"); err == nil {
		return a.Address, true
	}
	at := strings.LastIndex(s, "@")
	if at < 1 || s[:at] != strings.TrimSpace(s[:at]) || strings.ContainsAny(s[:at], `<>,;:"()[]\@`) {
		return "", false
	}
	a, err := netmail.ParseAddress((&netmail.Address{Address: s}).String())
	return s, err == nil && a.Address == s
}

func nameInFrontBefore(s string, i int) string {
	name := strings.TrimSpace(s[:i])
	if !inQuotesBefore.MatchString(name) {
		return name
	}
	return strings.NewReplacer(`\"`, `"`, `\\`, `\`).Replace(name[1 : len(name)-1])
}

func settingBefore(s string) string {
	s = strings.TrimSpace(s)
	for len(s) > 1 && (s[0] == '"' || s[0] == '\'') && s[len(s)-1] == s[0] {
		s = strings.TrimSpace(s[1 : len(s)-1])
	}
	return s
}
