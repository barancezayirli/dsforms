package sender

// What may be typed where an email address is wanted.

import (
	"errors"
	"net/mail"
	"strings"
	"unicode"
)

// ErrNotEmail is a text that names no mailbox that an email can go to.
var ErrNotEmail = errors.New("it is not an email address")

// OneAddress is the one mailbox a text names, as it is kept: the address alone, with its domain in
// small letters. Capitals before the "@" stay. Anything else is ErrNotEmail.
//
// install says that it is asked on an install, whose own mail server may know a host of one
// word, a server by its number, and an address that needs quotes, which it then keeps.
func OneAddress(typed string, install bool) (string, error) {
	written := WithoutDot(TrimBlank(typed))
	_, address, err := ReadAddress(written)
	if err != nil {
		return "", ErrNotEmail
	}
	at := strings.Index(address, "@")
	// As it is written, the standard has read what is before the "@", also in quotes, and a
	// server's number behind it.
	standard := false
	if install {
		_, err := mail.ParseAddress(written)
		standard = err == nil
		at = strings.LastIndex(address, "@")
	}
	if at < 1 {
		return "", ErrNotEmail
	}
	local, domain := address[:at], address[at+1:]
	// A mail server takes no more bytes than these.
	const longestLocal, longest = 64, 254
	// Some of this is taken as it stands, for a mail server to judge.
	if domain == "" || len(local) > longestLocal || len(address) > longest ||
		strings.HasPrefix(domain, ".") || strings.HasSuffix(domain, ".") || strings.Contains(domain, "..") ||
		strings.ContainsFunc(address, func(r rune) bool { return Breaks(r) || unicode.Is(unicode.Bidi_Control, r) || Hidden(r) }) ||
		strings.ContainsFunc(domain, unicode.IsSpace) {
		return "", ErrNotEmail
	}
	// A domain has a dot: a name of one word is an address inside one network at most.
	if !install && (!strings.Contains(domain, ".") || strings.ContainsFunc(local, unicode.IsSpace)) {
		return "", ErrNotEmail
	}
	if !standard && (strings.ContainsAny(local, `,;:<>()[]\`) || strings.ContainsAny(domain, `@<>()[],;:"\`) ||
		install && (strings.ContainsAny(local, `@"`) || strings.ContainsFunc(local, unicode.IsSpace))) {
		return "", ErrNotEmail
	}
	kept := local + "@" + LowerDomain(domain)
	if !install {
		if !ReadsAsItself(kept) {
			return "", ErrNotEmail
		}
		return kept, nil
	}
	quoted := strings.TrimSuffix(strings.TrimPrefix((&mail.Address{Address: kept}).String(), "<"), ">")
	if _, read, err := ReadAddress(quoted); err != nil || read != kept {
		return "", ErrNotEmail
	}
	return quoted, nil
}
