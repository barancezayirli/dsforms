package sender

// How an email address is read, for who joins with one and for who sends to it.

import (
	"errors"
	"net/mail"
	"strings"
	"unicode"
)

// ReadAddress is the one person a text names, their address without quotes. The
// text is read as email writes an address, and taken as it stands when that
// fails: "john doe@b.example" is one. A second "@" or a line break inside it is
// refused rather than sent somewhere.
func ReadAddress(typed string) (name, address string, err error) {
	s := strings.TrimSpace(typed)
	switch {
	case s == "":
		return "", "", errors.New("there is none")
	case strings.IndexFunc(s, Breaks) >= 0:
		return "", "", errors.New("it has a line break or a control character in it")
	}
	if a, parseErr := mail.ParseAddress(s); parseErr == nil {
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

// ReadsAsItself says that an email to this address, as it is stored and shown,
// goes to it and to no other.
func ReadsAsItself(address string) bool {
	_, read, err := ReadAddress(address)
	return err == nil && read == address
}

// Breaks says that a character can end a line.
func Breaks(r rune) bool { return unicode.IsControl(r) || r == '\u2028' || r == '\u2029' }
