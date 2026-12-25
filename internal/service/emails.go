package service

import (
	"strings"
	"unicode"

	"github.com/barancezayirli/formward/internal/sender"
)

// ReadEmail is the one mailbox a text names, as it is kept, and ErrNotAnEmail for what is
// none. A page asks it, so that it takes what the database takes.
func ReadEmail(typed string) (string, error) { return readEmail(typed) }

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
	// A mail server takes no more bytes than these.
	const longestLocal, longest = 64, 254
	// sender takes some of these as they stand, for a mail server to judge.
	// A domain has a dot: a name of one word is an address inside one network at most.
	if local == "" || len(local) > longestLocal || len(address) > longest || !strings.Contains(domain, ".") || strings.ContainsAny(local, `,;:<>()[]\`) || strings.ContainsAny(domain, `@<>()[],;:"\`) ||
		strings.HasPrefix(domain, ".") || strings.HasSuffix(domain, ".") || strings.Contains(domain, "..") ||
		strings.ContainsFunc(address, func(r rune) bool { return sender.BreaksOrTurns(r) || unicode.IsSpace(r) || sender.Hidden(r) }) {
		return "", ErrNotAnEmail
	}
	address = local + "@" + sender.LowerDomain(domain)
	if !sender.ReadsAsItself(address) {
		return "", ErrNotAnEmail
	}
	return address, nil
}
