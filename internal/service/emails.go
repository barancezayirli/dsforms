package service

import (
	"strings"
	"unicode"

	"github.com/barancezayirli/formward/internal/sender"
)

// readEmail is the one mailbox a text names, as it is kept: the address alone, with its
// domain in small letters. Everything that takes an email reads it here, so that one
// mailbox is one account however it is typed. Capitals before the "@" stay, and A to Z
// make no difference in the database. Anything else is ErrNotAnEmail.
func readEmail(typed string) (string, error) {
	_, address, err := sender.ReadAddress(sender.WithoutDot(sender.TrimBlank(typed)))
	if err != nil {
		return "", ErrNotAnEmail
	}
	local, domain, _ := strings.Cut(address, "@")
	// sender takes some of these as they stand, for a mail server to judge.
	if local == "" || domain == "" || strings.ContainsAny(domain, `@<>()[],;:"\`) ||
		strings.HasPrefix(domain, ".") || strings.HasSuffix(domain, ".") || strings.Contains(domain, "..") ||
		strings.ContainsFunc(address, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) || r == '\uFEFF' }) {
		return "", ErrNotAnEmail
	}
	address = local + "@" + strings.ToLower(domain)
	if !sender.ReadsAsItself(address) {
		return "", ErrNotAnEmail
	}
	return address, nil
}
