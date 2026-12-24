package sender

import (
	"strings"
	"unicode"
)

// Which spellings are one mailbox is answered here, for whoever compares addresses.

// ASCIILower lowercases A to Z and nothing else. strings.ToLower also folds U+212A (Kelvin
// sign) to "k" and U+0130 to "i", which would make two different mailboxes one: a way for a
// sender to step into an operator's allow entry, or to be taken for who said yes.
func ASCIILower(s string) string {
	b := []byte(s)
	for i := range b {
		if b[i] >= 'A' && b[i] <= 'Z' {
			b[i] += 'a' - 'A'
		}
	}
	return string(b)
}

// LowerDomain is a domain in small letters, any letter's: the internet reads it so (UTS 46),
// also U+212A as "k". U+0130 stays, whose small form there is two signs: another domain.
func LowerDomain(domain string) string {
	return strings.Map(func(r rune) rune {
		if r == '\u0130' {
			return r
		}
		return unicode.ToLower(r)
	}, domain)
}

// Folded is an address in the one spelling by which it is kept and compared: before the last
// "@" only A to Z have a small letter, behind it every letter but U+0130.
func Folded(address string) string {
	at := strings.LastIndex(address, "@")
	if at < 0 {
		return ASCIILower(address)
	}
	return ASCIILower(address[:at+1]) + LowerDomain(address[at+1:])
}
